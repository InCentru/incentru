// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

// besidePage is how many differences of a group are shown at once.
const besidePage = 50

// besideProblem turns the engine's errors about a comparison into what the person reads.
func besideProblem(ctx context.Context, err error) error {
	if errors.Is(err, tasks.ErrNotFound) {
		return client.Problemf(http.StatusNotFound, "What this comparison read is no longer here. Compare again.")
	}
	return tableProblem(ctx, err)
}

func (o *nodeOps) Besides(ctx context.Context, task string) (client.BesideListView, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.BesideListView{}, err
	}
	l, err := e.Besides(ctx, task)
	if err != nil {
		return client.BesideListView{}, tableProblem(ctx, err)
	}
	v := client.BesideListView{Task: l.Task, Title: l.Title, Script: l.Script, Changes: l.Changes, InARow: l.InARow, By: l.By,
		Columns: l.Columns, Past: []client.BesidePast{}, Routines: []client.BesideRoutine{}}
	kept := map[string]bool{}
	for _, b := range l.Kept {
		kept[b.ID] = true
	}
	for _, p := range l.Past {
		var missed string
		if p.Missed != nil {
			missed = p.Missed.In(i18n.From(ctx), nil)
		}
		v.Past = append(v.Past, client.BesidePast{ID: p.ID, ScriptAt: p.ScriptAt, Missed: missed, Kind: p.Kind, At: p.At, Verdict: p.Verdict, Kept: kept[p.ID], BesideCounts: client.BesideCounts(p.BesideCounts)})
	}
	if len(l.Kept) > 0 {
		now, err := o.besideNow(ctx, e, l.Kept[0].ID)
		if err == nil {
			v.Now = &now
		} else if !errors.Is(err, tasks.ErrNotFound) {
			return client.BesideListView{}, besideProblem(ctx, err)
		}
	}
	d, err := e.Def(ctx, l.Task)
	if err != nil {
		return client.BesideListView{}, taskProblem(ctx, err)
	}
	if w := rewritten(e, d.Own); w != nil {
		v.Rewritten, v.RewrittenBy = tasks.PrefixWritten+w.ID, aitools.DisplayName(w.AITool)
	}
	re, err := o.routineEngine()
	if err != nil {
		return client.BesideListView{}, err
	}
	night, err := re.BesideNight(ctx, d.ID)
	if err != nil {
		return client.BesideListView{}, err
	}
	v.Night = (*client.BesideNight)(night)
	if why := d.NightProblem(); why != nil && (l.Changes || night != nil) {
		v.NightProblem = why.In(i18n.From(ctx), nil)
	}
	items, err := re.List()
	if err != nil {
		return client.BesideListView{}, err
	}
	for _, it := range items {
		if o.mine(ctx, it.Owner) && slices.ContainsFunc(it.Do, func(d contract.Do) bool { return d.Task != nil && d.Task.ID == l.Task }) {
			v.Routines = append(v.Routines, client.BesideRoutine{ID: it.ID, Name: it.Name, On: it.On})
		}
	}
	return v, nil
}

func (o *nodeOps) SetBesideNight(ctx context.Context, task string, night *client.BesideNight) (client.BesideListView, error) {
	re, err := o.routineEngine()
	if err != nil {
		return client.BesideListView{}, err
	}
	if err := re.SetBesideNight(ctx, task, (*routines.Night)(night)); err != nil {
		return client.BesideListView{}, taskProblem(ctx, err)
	}
	return o.Besides(ctx, task)
}

// replaces says whether the task a was written for the same script as b.
func replaces(a, b *contract.OwnTask) bool {
	return a.Script != nil && b.Script != nil && a.Script.Name != "" && strings.EqualFold(a.Script.Name, b.Script.Name)
}

// rewritten is the newest version of the task that an AI tool wrote and nobody saved, or nil.
func rewritten(e *tasks.Engine, t *contract.OwnTask) *tasks.Written {
	for _, w := range e.Written().List() {
		if w.SavedAs == "" && !w.Dismissed && t != nil && replaces(&w.Task, t) {
			return &w
		}
	}
	return nil
}

// newerThan is the person's own task that t, which an AI tool wrote, is a newer version of, or nil. A
// task in a file on this computer is changed there.
func newerThan(e *tasks.Engine, t *contract.OwnTask) *client.OwnTaskOver {
	for _, f := range e.Own().List() {
		if f.Path == "" && f.Problem == "" && replaces(t, &f.Task) {
			return &client.OwnTaskOver{ID: f.Task.ID, Name: f.Task.Name}
		}
	}
	return nil
}

// besideNow shows a comparison as it stands.
func (o *nodeOps) besideNow(ctx context.Context, e *tasks.Engine, id string) (client.BesideView, error) {
	short, cancel := context.WithTimeout(ctx, time.Millisecond)
	defer cancel()
	b, at, err := e.WaitBeside(short, id)
	if err != nil {
		return client.BesideView{}, err
	}
	return besideView(ctx, b, at), nil
}

func besideView(ctx context.Context, b *tasks.Beside, at tasks.Checking) client.BesideView {
	lang := i18n.From(ctx)
	say := func(all []i18n.Msg) (out []string) {
		for _, m := range all {
			out = append(out, m.In(lang, nil))
		}
		return out
	}
	kinds := func(k tasks.Kinds) client.BesideKinds {
		return client.BesideKinds{Made: k.Made, Changed: k.Changed, TurnedOff: k.TurnedOff, Removed: k.Removed, Any: k.Any, Open: k.Open}
	}
	v := client.BesideView{ID: b.ID, Task: b.Task, Kind: b.Kind, State: b.State, File: b.File, Sheet: b.Sheet, By: b.By, Columns: b.Columns,
		ScriptColumns: b.ScriptColumns, TaskColumns: b.TaskColumns, ScriptOnly: b.ScriptOnly, TaskOnly: b.TaskOnly,
		ScriptAt: b.ScriptAt, Started: b.Started, BeforeDone: b.BeforeDone, AfterStart: b.AfterStart, Finished: b.Finished, Kept: b.Started.Add(tasks.BesideKept),
		Verdict: b.Verdict, Why: say(b.Why), Notes: say(b.Notes), BesideCounts: client.BesideCounts(b.BesideCounts),
		ByScript: kinds(b.ByScript), ByTask: kinds(b.ByTask), Groups: []client.BesideGroup{}, Marks: b.Marks, Current: b.Current}
	if b.Error != nil {
		v.Problem = b.Error.In(lang, nil)
	}
	if !b.Over() {
		v.Checked, v.Count = at.Checked, at.Of
	}
	for _, g := range b.Groups {
		x := client.BesideGroup{N: g.N, System: g.Conn, Field: besideField(lang, g.Field), What: g.What, State: g.State, Choice: g.Choice,
			Count: g.Count, First: besideRows(lang, g.First)}
		if g.Say != nil {
			x.Say = g.Say.In(lang, nil)
		}
		v.Groups = append(v.Groups, x)
	}
	return v
}

// besideField is what a difference is about. Whether the thing exists and whether it is in the list have
// words of incentru; any other field is the system's own.
func besideField(lang, field string) string {
	switch field {
	case "Entry", "In the list", "Place":
		return i18n.T(lang, field)
	}
	return field
}

func besideRows(lang string, rows []tasks.BesideRow) []client.BesideRow {
	out := make([]client.BesideRow, len(rows))
	for i, r := range rows {
		value := func(s string) string {
			if s == "exists" && (r.Field == "" || r.Field == "Entry") || s == "yes" && r.Field == "In the list" {
				return i18n.T(lang, s)
			}
			return s
		}
		out[i] = client.BesideRow{Key: r.Key, System: r.Conn, Field: besideField(lang, r.Field), What: r.What,
			Start: value(r.Start), Script: value(r.Script), Task: value(r.Task)}
	}
	return out
}

// besideDo runs one call about a comparison, and shows the comparison it names as it then stands.
func (o *nodeOps) besideDo(ctx context.Context, do func(e *tasks.Engine) (string, error)) (client.BesideView, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.BesideView{}, err
	}
	id, err := do(e)
	if err != nil {
		return client.BesideView{}, tableProblem(ctx, err)
	}
	v, err := o.besideNow(ctx, e, id)
	return v, besideProblem(ctx, err)
}

func (o *nodeOps) ReadBesideFile(ctx context.Context, task string, file client.BesideFile) (client.BesideView, error) {
	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.File})
	defer job.End()
	name, b := file.Name, []byte(file.Text)
	if file.Data != "" {
		var err error
		if b, err = base64.StdEncoding.DecodeString(file.Data); err != nil {
			return client.BesideView{}, client.Problemf(http.StatusBadRequest, "The file could not be read. Choose it again.")
		}
	} else {
		name = ""
	}
	v, err := o.besideDo(ctx, func(e *tasks.Engine) (string, error) {
		x, err := e.ReadScriptFile(ctx, task, name, b, file.Sheet)
		if err != nil {
			return "", err
		}
		return x.ID, nil
	})
	if ctx.Err() == context.Canceled {
		return client.BesideView{}, stoppedProblem(ctx)
	}
	if err == nil && name != "" && !strings.HasSuffix(strings.ToLower(name), ".txt") {
		if v.Sheets, err = connector.SheetNames(name, strings.NewReader(string(b))); err != nil {
			return v, client.Problemf(http.StatusBadRequest, "The file could not be read. Choose it again.")
		}
	}
	return v, err
}

// besideGivenFor is what the person gave the task for a comparison, as the engine takes it.
func besideGivenFor(ctx context.Context, e *tasks.Engine, task string, in client.BesideGiven) (g tasks.BesideGiven, err error) {
	g.Inputs = maps.Clone(in.Inputs)
	if g.Tables, err = rowsFor(ctx, e, task, in.Tables); err != nil {
		return g, err
	}
	if in.List != nil {
		g.Columns, g.Rows, err = e.ListGiven(ctx, task, in.List.Draft, in.List.Match)
	}
	if errors.Is(err, tasks.ErrNotFound) {
		err = &tasks.InputError{Msg: i18n.F("The rows are no longer here. Choose the file again.")}
	}
	return g, err
}

func (o *nodeOps) CompareBeside(ctx context.Context, task string, ask client.BesideCompare) (client.BesideView, error) {
	return o.besideDo(ctx, func(e *tasks.Engine) (string, error) {
		b, err := e.GetBeside(ctx, ask.ID)
		if err != nil {
			return "", besideProblem(ctx, err)
		}
		if b.Task != task {
			return "", tasks.ErrNotFound
		}
		g, err := besideGivenFor(ctx, e, task, ask.BesideGiven)
		if err != nil {
			return "", err
		}
		return ask.ID, e.CompareFile(ctx, ask.ID, ask.By, ask.Columns, g)
	})
}

func (o *nodeOps) BesideBefore(ctx context.Context, task string, given client.BesideGiven) (client.BesideView, error) {
	return o.besideDo(ctx, func(e *tasks.Engine) (string, error) {
		g, err := besideGivenFor(ctx, e, task, given)
		if err != nil {
			return "", err
		}
		return e.StartBefore(ctx, task, g)
	})
}

func (o *nodeOps) BesideAfter(ctx context.Context, id string) (client.BesideView, error) {
	return o.besideOn(ctx, id, func(e *tasks.Engine) error { return e.StartAfter(ctx, id) })
}

func (o *nodeOps) BesideAgain(ctx context.Context, id string) (client.BesideView, error) {
	return o.besideOn(ctx, id, func(e *tasks.Engine) error { return e.CompareAgain(ctx, id) })
}

func (o *nodeOps) Beside(ctx context.Context, id string) (client.BesideView, error) {
	return o.besideOn(ctx, id, func(*tasks.Engine) error { return nil })
}

func (o *nodeOps) ChooseBeside(ctx context.Context, id string, group int, choice string) (client.BesideView, error) {
	return o.besideOn(ctx, id, func(e *tasks.Engine) error {
		_, err := e.ChooseBeside(ctx, id, group, choice)
		return err
	})
}

// besideOn is besideDo for a comparison that is there already.
func (o *nodeOps) besideOn(ctx context.Context, id string, do func(e *tasks.Engine) error) (client.BesideView, error) {
	return o.besideDo(ctx, func(e *tasks.Engine) (string, error) {
		if err := do(e); errors.Is(err, tasks.ErrNotFound) {
			return "", besideProblem(ctx, err)
		} else if err != nil {
			return "", err
		}
		return id, nil
	})
}

func (o *nodeOps) StopBeside(ctx context.Context, id string) error {
	e, err := o.taskEngine()
	if err != nil {
		return err
	}
	return besideProblem(ctx, e.StopBeside(ctx, id))
}

func (o *nodeOps) DeleteBeside(ctx context.Context, id string) error {
	e, err := o.taskEngine()
	if err != nil {
		return err
	}
	return besideProblem(ctx, e.DropBeside(ctx, id))
}

func (o *nodeOps) BesideRows(ctx context.Context, id string, group, from int) (client.BesideRows, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.BesideRows{}, err
	}
	rows, of, err := e.BesideRows(ctx, id, group, from, besidePage)
	if err != nil {
		return client.BesideRows{}, besideProblem(ctx, err)
	}
	return client.BesideRows{Rows: besideRows(i18n.From(ctx), rows), Of: of}, nil
}

func (o *nodeOps) SaveBeside(ctx context.Context, id, format string) (client.CopyFile, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.CopyFile{}, err
	}
	b, err := e.GetBeside(ctx, id)
	if err != nil {
		return client.CopyFile{}, besideProblem(ctx, err)
	}
	if format != "csv" {
		format = "xlsx"
	}
	lang := i18n.From(ctx)
	data, err := e.SaveBeside(ctx, id, format, func(m i18n.Msg) string { return m.In(lang, nil) })
	if err != nil {
		return client.CopyFile{}, besideProblem(ctx, err)
	}
	name := fmt.Sprintf("%s %s.%s", i18n.Tc(ctx, "Differences"), b.Started.Local().Format("2006-01-02 15.04"), format)
	return copyFile("", name, format, data), nil
}
