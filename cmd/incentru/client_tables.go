// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/tasks"
)

// tableProblem turns the engine's errors about the rows of a table into what the person reads.
func tableProblem(ctx context.Context, err error) error {
	var bad *tasks.ListError
	if errors.As(err, &bad) {
		return client.Problemf(http.StatusBadRequest, "%s", bad.Msg.In(i18n.From(ctx), nil))
	}
	return taskProblem(ctx, err)
}

func (o *nodeOps) ReadTable(ctx context.Context, file client.TableFile) (client.TableDraft, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TableDraft{}, err
	}
	if file.System != "" {
		by := tasks.By{Tool: activity.ClientTool}
		by.App, by.AppKey = appBy(ctx)
		d, err := e.ReadSource(ctx, file.System, file.Action, file.Input, by)
		if err != nil {
			return client.TableDraft{}, tableProblem(ctx, err)
		}
		v := client.TableDraft{Columns: []string{}, First: [][]string{}, Match: map[string]string{}}
		for _, l := range d.Lists {
			v.Lists = append(v.Lists, client.TableSource{List: l.Path, Columns: l.Columns, First: l.First, Count: l.Count, More: l.More})
		}
		return v, nil
	}
	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.File})
	defer job.End()
	name, b := "", []byte(file.Text)
	if file.Data != "" {
		if name = file.Name; name == "" {
			name = "rows.csv"
		}
		if b, err = base64.StdEncoding.DecodeString(file.Data); err != nil {
			return client.TableDraft{}, client.Problemf(http.StatusBadRequest, "The file could not be read. Choose it again.")
		}
	}
	d, err := e.ReadTable(ctx, file.Task, file.Table, name, b, file.Sheet)
	if doing.Stopped(ctx) {
		return client.TableDraft{}, stoppedProblem(ctx)
	}
	if err != nil {
		return client.TableDraft{}, tableProblem(ctx, err)
	}
	v := client.TableDraft{Draft: d.ID, Sheets: d.Sheets, Sheet: d.Sheet, Columns: d.Columns, First: d.First, Count: d.Count, Match: d.Match, Alone: d.Alone}
	if v.First == nil {
		v.First = [][]string{}
	}
	if v.Match == nil {
		v.Match = map[string]string{}
	}
	return v, nil
}

// rowsFor are the rows the person gave for the task's tables, as the engine takes them.
func rowsFor(ctx context.Context, e *tasks.Engine, id string, given map[string]client.TaskTableGiven) (map[string]tasks.TableGiven, error) {
	if len(given) == 0 {
		return nil, nil
	}
	out := map[string]tasks.TableGiven{}
	for key, x := range given {
		g, err := e.Given(ctx, x.Draft, x.Match)
		if err != nil {
			return nil, err
		}
		if task, table := g.TableOf(); task != id || table != key {
			return nil, tasks.ErrNotFound
		}
		out[key] = g
	}
	return out, nil
}

func (o *nodeOps) LeaveOut(ctx context.Context, what client.TaskLeaveOut) (client.TaskPlan, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskPlan{}, err
	}
	p, err := e.LeaveOut(o.runCtx(ctx), what.Plan, blockFromID(what.List), what.Things, what.Out)
	if err != nil {
		return client.TaskPlan{}, taskProblem(ctx, err)
	}
	return o.planView(ctx, e, p), nil
}

func (o *nodeOps) TaskBrake(ctx context.Context, id string) (client.TaskBrake, error) {
	v := client.TaskBrake{TakesAway: []string{}, Rules: []client.BrakeRule{}, Suggested: []contract.OwnStop{}}
	e, err := o.taskEngine()
	if err != nil {
		return v, err
	}
	d, err := e.Def(ctx, id)
	if err != nil {
		return v, taskProblem(ctx, err)
	}
	v.AsksModel = d.AsksModel()
	v.TakesAway = append(v.TakesAway, d.TakesAway()...)
	if d.Own != nil {
		for _, r := range d.Own.StopIf {
			v.Rules = append(v.Rules, client.BrakeRule{OwnStop: r, Words: tasks.StopWords(r).In(i18n.From(ctx), nil)})
		}
	}
	suggested, err := e.SuggestStop(ctx, id, nil)
	if err != nil {
		return v, taskProblem(ctx, err)
	}
	v.Suggested = append(v.Suggested, suggested...)
	v.Runs = brakeRuns(e.History(id))
	return v, nil
}

func brakeRuns(notes []tasks.Counts) []client.BrakeRun {
	out := []client.BrakeRun{}
	for _, c := range notes {
		r := client.BrakeRun{At: c.At, Made: c.Kinds.Made, Changed: c.Kinds.Changed, TurnedOff: c.Kinds.TurnedOff,
			Removed: c.Kinds.Removed, Read: c.Read, Released: c.Released, Picked: c.Picked}
		if c.Stopped != nil {
			r.Stopped = &client.BrakeOver{OwnStop: c.Stopped.OwnStop, N: c.Stopped.N}
		}
		out = append(out, r)
	}
	return out
}

// stoppedRuns fills in what helps to decide about a task that stopped: the routine to run again, and how
// much its last runs were to change.
func (o *nodeOps) stoppedRuns(ctx context.Context, c approval.Change, d *client.ApprovalDetail) {
	if c.Stopped == nil {
		return
	}
	e, err := o.taskEngine()
	if err != nil {
		return
	}
	var in struct {
		Task string `json:"task"`
	}
	_ = json.Unmarshal([]byte(c.Input), &in)
	if c.RoutineRun != "" {
		re, err := o.routineEngine()
		if err != nil {
			return
		}
		r, err := re.Run(c.RoutineRun)
		if err != nil {
			return
		}
		if _, err := o.myRoutineRun(ctx, re, r.ID); err == nil {
			d.RoutineID, d.StoppedTask = r.Routine, re.StoppedTask(r.ID)
		}
		in.Task = re.StoppedTask(r.ID)
	}
	if in.Task != "" {
		notes := e.History(in.Task)
		// The task may have run again since it asked.
		if i := slices.IndexFunc(notes, func(n tasks.Counts) bool { return n.Stopped != nil && n.RoutineRun == c.RoutineRun }); i > 0 {
			notes = notes[i:]
		}
		d.Runs = brakeRuns(notes)
	}
}

// stoppedStep is the place of the step of a change that only says that the task stopped, or -1.
func stoppedStep(c approval.Change) int {
	if c.Stopped == nil {
		return -1
	}
	if i := slices.IndexFunc(c.Steps, func(p approval.Preview) bool { return p.Summary == c.Stopped.English() }); i >= 0 || c.Routine == "" || len(c.Steps) == 0 {
		return i
	}
	return 0 // a routine says it first, with the name of the list
}

// taskTables are the tables of a task for its form.
func taskTables(ctx context.Context, d tasks.Def) []client.TaskTable {
	var out []client.TaskTable
	lang := i18n.From(ctx)
	for _, t := range d.Tables {
		v := client.TaskTable{Key: t.Key, Label: t.Label, Given: t.From == nil, Columns: []client.TaskTableColumn{}}
		if t.Source != nil {
			v.From = i18n.T(lang, "%s in %s", texts{lang: lang, module: t.Source.Def.Module()}.of(t.Source.Def.Title), strings.Join(t.Source.Def.Systems(), ", "))
		} else if t.From != nil && t.From.Result != nil {
			v.From = resultOfWords(lang, t.From.Result.Task)
		}
		for _, c := range t.Columns {
			v.Columns = append(v.Columns, client.TaskTableColumn{Key: c.Key, Label: c.Label, Type: c.Kind(), Required: c.Required || c.Key == t.OwnTable.ID})
		}
		out = append(out, v)
	}
	return out
}

func resultOfWords(lang, name string) string {
	return i18n.T(lang, "What “%s” did the last time it ran", name)
}

// lookAtTable says where a table of a task is read, as a step says what it does.
func (o *nodeOps) lookAtTable(ctx context.Context, e *tasks.Engine, t contract.OwnTask, tb contract.OwnTable, d tasks.Def) client.OwnTaskTable {
	lang := i18n.From(ctx)
	v := client.OwnTaskTable{Label: tb.Label, Columns: []string{}}
	for _, c := range tb.Columns {
		v.Columns = append(v.Columns, c.Label)
	}
	switch {
	case tb.From == nil:
	case tb.From.Result != nil:
		name := tb.From.Result.Task
		if x, err := e.Def(ctx, name); err == nil {
			name = x.Title
		}
		v.From = resultOfWords(lang, name)
		if len(tb.From.Result.Ended) > 0 {
			var ended []string
			for _, s := range tb.From.Result.Ended {
				ended = append(ended, tasks.ThingStateMsg(s).In(lang, nil))
			}
			v.Details = append(v.Details, client.TaskDetail{Label: i18n.T(lang, "Only"), Kind: "always", Says: strings.Join(ended, ", ")})
		}
	default:
		var def tasks.Def
		if i := slices.IndexFunc(d.Tables, func(x tasks.TableDef) bool { return x.Key == tb.Key }); i >= 0 && d.Tables[i].Source != nil {
			def = d.Tables[i].Source.Def
		}
		st := o.lookAtStep(ctx, t, contract.OwnStep{Key: tb.Key, System: tb.From.System, Action: tb.From.Action, Input: tb.From.Input}, def, map[string]string{}, nil, nil, o.anyModule(d))
		where := strings.Join(st.Systems, ", ")
		if where == "" {
			where = t.Systems[tb.From.System].Integration
			if m := o.moduleOf(where); m != nil {
				where = m.Name
			}
		}
		v.From, v.Details = i18n.T(lang, "%s in %s", st.Title, cmp.Or(where, tb.From.System)), st.Details
	}
	return v
}
