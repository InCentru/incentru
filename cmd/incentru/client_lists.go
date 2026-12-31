// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// listProblem turns the engine's errors about a list into what the person reads.
func listProblem(ctx context.Context, err error) error {
	var le *tasks.ListError
	switch {
	case errors.As(err, &le):
		return client.Problemf(http.StatusBadRequest, "%s", le.Msg.In(i18n.From(ctx), nil))
	case errors.Is(err, tasks.ErrNotFound):
		return client.Problemf(http.StatusNotFound, "This list is no longer here. Choose the file again.")
	case errors.Is(err, tasks.ErrListBusy):
		return client.Problemf(http.StatusConflict, "Another list is being worked on. Wait until it is done.")
	case errors.Is(err, tasks.ErrNoList):
		return client.Problemf(http.StatusBadRequest, "This task cannot be done for a list.")
	case errors.Is(err, tasks.ErrListState), errors.Is(err, tasks.ErrBusy):
		return client.Problemf(http.StatusConflict, "The list has moved on in the meantime. Open it again.")
	case errors.Is(err, tasks.ErrNoRows):
		return client.Problemf(http.StatusConflict, "There is no row left to do.")
	}
	return taskProblem(ctx, err)
}

func (o *nodeOps) ReadList(ctx context.Context, file client.ListFile) (client.ListDraft, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.ListDraft{}, err
	}
	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.File})
	defer job.End()
	name, b := file.Name, []byte(file.Text)
	if file.Data != "" {
		if b, err = base64.StdEncoding.DecodeString(file.Data); err != nil {
			return client.ListDraft{}, client.Problemf(http.StatusBadRequest, "The file could not be read. Choose it again.")
		}
	} else {
		name = i18n.Tc(ctx, "Pasted rows")
	}
	d, err := e.ReadList(ctx, file.Task, name, b, file.Sheet)
	if doing.Stopped(ctx) {
		return client.ListDraft{}, stoppedProblem(ctx)
	}
	if err != nil {
		return client.ListDraft{}, listProblem(ctx, err)
	}
	v := client.ListDraft{Draft: d.ID, Sheets: d.Sheets, Sheet: d.Sheet, Columns: d.Columns, First: d.First, Count: d.Count, Match: d.Match}
	if def, err := e.Def(ctx, file.Task); err == nil {
		v.Names = def.HasNames()
	}
	return v, nil
}

func (o *nodeOps) CheckList(ctx context.Context, req client.ListRequest) (client.ListView, error) {
	return o.listDo(ctx, func(e *tasks.Engine) (*tasks.RowList, error) {
		return e.CheckList(ctx, tasks.ListRequest{Draft: req.Draft, Match: req.Match, Inputs: req.Inputs, Steps: req.Steps,
			Systems: req.Systems, By: listBy(ctx)})
	})
}

func (o *nodeOps) List(ctx context.Context, id string) (client.ListView, error) {
	return o.listDo(ctx, func(e *tasks.Engine) (*tasks.RowList, error) { return o.myList(ctx, e, id) })
}

func (o *nodeOps) RunList(ctx context.Context, id string, without []int) (client.ListView, error) {
	return o.listDo(ctx, func(e *tasks.Engine) (*tasks.RowList, error) {
		if _, err := o.myList(ctx, e, id); err != nil {
			return nil, err
		}
		return e.StartList(o.runCtx(ctx), id, without, listBy(ctx))
	})
}

func (o *nodeOps) StopList(ctx context.Context, id string) (client.ListView, error) {
	return o.listDo(ctx, func(e *tasks.Engine) (*tasks.RowList, error) {
		if _, err := o.myList(ctx, e, id); err != nil {
			return nil, err
		}
		return e.StopList(id)
	})
}

func (o *nodeOps) UndoList(ctx context.Context, id string, rows []int) (client.ListView, error) {
	return o.listDo(ctx, func(e *tasks.Engine) (*tasks.RowList, error) {
		if _, err := o.myList(ctx, e, id); err != nil {
			return nil, err
		}
		app, key := appBy(ctx)
		return e.UndoList(tasks.UndoneBy(o.runCtx(ctx), app, key), id, rows)
	})
}

func listBy(ctx context.Context) tasks.By {
	by := tasks.By{Tool: activity.ClientTool, Who: rules.From(ctx)}
	by.App, by.AppKey = appBy(ctx)
	return by
}

func (o *nodeOps) ListResult(ctx context.Context, id, format string) (client.CopyFile, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.CopyFile{}, err
	}
	l, err := o.myList(ctx, e, id)
	if err != nil {
		return client.CopyFile{}, listProblem(ctx, err)
	}
	if format != "csv" {
		format = "xlsx"
	}
	b, err := e.ListResult(id, format, func(m i18n.Msg) string { return m.In(i18n.From(ctx), o.listWords(ctx, l)) })
	if err != nil {
		return client.CopyFile{}, listProblem(ctx, err)
	}
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < ' ' {
			return ' '
		}
		return r
	}, o.listTitle(ctx, l))
	return copyFile("", name+" "+l.Created.Local().Format("2006-01-02 15.04")+"."+format, format, b), nil
}

// listDo runs one call about a list and shows the list as it then stands.
func (o *nodeOps) listDo(ctx context.Context, do func(e *tasks.Engine) (*tasks.RowList, error)) (client.ListView, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.ListView{}, err
	}
	l, err := do(e)
	if err != nil {
		return client.ListView{}, listProblem(ctx, err)
	}
	return o.listView(ctx, l), nil
}

// listWords translates the words of the module the list's task is of.
func (o *nodeOps) listWords(ctx context.Context, l *tasks.RowList) func(string) string {
	return texts{lang: i18n.From(ctx), module: o.moduleOf(l.Connector)}.fn()
}

func (o *nodeOps) listTitle(ctx context.Context, l *tasks.RowList) string {
	t := texts{lang: i18n.From(ctx), own: strings.HasPrefix(l.Task, tasks.PrefixOwn)}
	if !t.own && !strings.HasPrefix(l.Task, tasks.PrefixRecipe) {
		t.module = o.moduleOf(l.Connector)
	}
	return t.of(l.Title)
}

func listCounts(l *tasks.RowList) client.ListCounts {
	c := client.ListCounts{Count: len(l.Rows), Checked: len(l.Rows) - l.Count(tasks.RowWaiting), Ready: l.Count(tasks.RowReady),
		Wrong: l.Count(tasks.RowWrong), Nothing: l.Count(tasks.RowNothing), Total: l.Total(), Done: l.Count(tasks.StateDone),
		Failed: l.Count(tasks.StateFailed, tasks.StateStopped), Undone: l.Count(tasks.StateUndone)}
	c.Ran = c.Done + c.Failed + c.Undone
	return c
}

func (o *nodeOps) listView(ctx context.Context, l *tasks.RowList) client.ListView {
	lang, words := i18n.From(ctx), o.listWords(ctx, l)
	v := client.ListView{ID: l.ID, Task: l.Task, Title: o.listTitle(ctx, l), State: l.State, Expires: l.Expires, Started: l.Started,
		Finished: l.Finished, Format: l.Format, ListCounts: listCounts(l), Passwords: l.Passwords, Rows: []client.ListRow{}}
	v.CanUndo, v.CannotUndo = l.CanUndo()
	if l.Problem != nil {
		v.Problem = l.Problem.In(lang, words)
	}
	modules := map[string]texts{}
	for _, r := range l.Rows {
		row := client.ListRow{N: r.N, Name: r.Name, State: r.State, CanUndo: r.Undo == "yes" || r.Undo == "part"}
		row.Problem, row.Detail = explainFailure(ctx, r.Text)
		if r.Why != nil {
			row.Problem = r.Why.In(lang, words)
		}
		for _, c := range r.Changes {
			t, ok := modules[c.Connector]
			if !ok {
				t = texts{lang: lang, module: o.moduleOf(c.Connector)}
				modules[c.Connector] = t
			}
			ch := client.ListChange{System: c.Conn, Title: t.of(c.Title), Names: c.Names, Undo: c.Undo}
			if p := translatePreview(c.Preview, lang, t.fn()); p != nil {
				ch.Values = p.Rows
			}
			row.Changes = append(row.Changes, ch)
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

// listRun is the list as one run among the others.
func (o *nodeOps) listRun(ctx context.Context, l *tasks.RowList) client.TaskRun {
	c := listCounts(l)
	v := client.TaskRun{ID: l.ID, Task: l.Task, Title: o.listTitle(ctx, l), Started: l.Started, Finished: l.Finished,
		By: i18n.Tc(ctx, "You"), ByKind: "you", Systems: []client.TaskSystemView{}, List: &c}
	switch l.State {
	case tasks.ListUndoing:
		v.State = tasks.RunRunning
	case tasks.ListDone:
		if v.State = tasks.RunDone; c.Failed > 0 {
			v.State, v.Failed = tasks.RunFailed, true
		}
	default:
		v.State = l.State
	}
	v.Summary = i18n.Tc(ctx, "%d of %d done", c.Done+c.Undone, c.Total)
	if l.Passwords {
		v.Passwords = tasks.MadeReady
	}
	return v
}

// withLists adds the lists that ran to the runs, newest first.
func (o *nodeOps) withLists(ctx context.Context, e *tasks.Engine, runs []client.TaskRun, created func(id string) int64) ([]client.TaskRun, error) {
	all, err := e.Lists()
	if err != nil {
		return nil, err
	}
	when := map[string]int64{}
	for _, r := range runs {
		when[r.ID] = created(r.ID)
	}
	for _, l := range all {
		if !o.mine(ctx, l.By.Who) {
			continue
		}
		when[l.ID] = l.Started.UnixNano()
		runs = append(runs, o.listRun(ctx, l))
	}
	slices.SortStableFunc(runs, func(a, b client.TaskRun) int {
		switch x, y := when[a.ID], when[b.ID]; {
		case x > y:
			return -1
		case x < y:
			return 1
		}
		return 0
	})
	return runs, nil
}
