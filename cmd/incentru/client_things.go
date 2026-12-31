// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/tasks"
)

// checkWait is how long one request waits for a check, well under the time a request may take.
const (
	checkWait     = 20 * time.Second
	checkAskAgain = 2 * time.Second
)

// startCheck plans a task that goes through a list. A check that takes longer than a request may
// goes on, and TaskCheck asks after it.
func (o *nodeOps) startCheck(ctx context.Context, e *tasks.Engine, id string, req tasks.Request) (client.TaskPlan, error) {
	return o.waitCheck(ctx, e, e.StartCheck(o.runCtx(ctx), id, req, nil), checkWait)
}

func (o *nodeOps) TaskCheck(ctx context.Context, key string) (client.TaskPlan, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskPlan{}, err
	}
	return o.waitCheck(ctx, e, key, checkAskAgain)
}

func (o *nodeOps) waitCheck(ctx context.Context, e *tasks.Engine, key string, wait time.Duration) (client.TaskPlan, error) {
	c, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	p, at, err := e.WaitCheck(c, key)
	switch {
	case err != nil:
		return client.TaskPlan{}, taskProblem(ctx, err)
	case p != nil && !o.mine(ctx, p.Who):
		return client.TaskPlan{}, taskProblem(ctx, tasks.ErrNotFound)
	case p == nil:
		return client.TaskPlan{Systems: []client.TaskSystemView{}, Checking: &client.TaskChecking{Key: key, Checked: at.Checked, Of: at.Of}}, nil
	}
	return o.planView(ctx, e, p), nil
}

// The id of a list inside another one has a slash, which an address has no place for.
func listID(id string) string     { return strings.ReplaceAll(id, "/", "-") }
func blockFromID(s string) string { return strings.ReplaceAll(s, "-", "/") }

func thingsSum(lang, id string, of int, counts map[string]int) client.ThingsSum {
	v := client.ThingsSum{ID: listID(id), Of: of, Counts: []client.ThingCount{}}
	for _, s := range tasks.ThingStates {
		if n := counts[s]; n > 0 {
			v.Counts = append(v.Counts, client.ThingCount{State: s, Words: tasks.ThingStateMsg(s).In(lang, nil), N: n})
		}
	}
	return v
}

// thingsView is the list a step of a plan goes through, or nil.
func thingsView(lang string, s *tasks.System) *client.ThingsSum {
	if s.Things == nil {
		return nil
	}
	v := thingsSum(lang, s.Things.ID, s.Things.Of, s.Things.Counts)
	v.Systems, v.Undo, v.LeftOut = s.Things.Conns, s.Things.Undo, s.Things.LeftOut
	return &v
}

func approvalLists(lang string, c approval.Change) []client.ApprovalList {
	var out []client.ApprovalList
	for _, t := range c.Things {
		l := client.ApprovalList{Title: i18n.T(lang, t.Title), ThingsSum: thingsSum(lang, t.ID, t.Of, t.Counts)}
		l.Undo = t.Undo
		out = append(out, l)
	}
	return out
}

// mayShow says the list, or the list it is inside, is one the waiting change is about. The names in
// it were hidden from the AI tool, so nothing is shown when this computer keeps no values.
func (o *nodeOps) mayShow(ctx context.Context, id, block string) error {
	st, inForce, err := o.approvals()
	if err != nil {
		return err
	}
	if st == nil {
		return errNoChange
	}
	c, err := st.Find(id)
	if errors.Is(err, approval.ErrNotFound) {
		return errNoChange
	}
	if err != nil {
		return err
	}
	if !o.sharesChange(ctx, c) {
		return errNoChange
	}
	inForce = o.valuesFor(ctx, c, inForce)
	outer, _, _ := strings.Cut(block, "/")
	if inForce.NoReveal || !slices.ContainsFunc(c.Things, func(t approval.Things) bool { return t.ID == outer }) {
		return client.Problemf(http.StatusForbidden, "This list is not shown here.")
	}
	return nil
}

func (o *nodeOps) ListThings(ctx context.Context, approval, id string, q client.ThingQuery) (client.ThingsView, error) {
	v := client.ThingsView{Things: []client.Thing{}, Page: q.Page, Size: client.ThingsPage}
	e, err := o.taskEngine()
	if err != nil {
		return v, err
	}
	block := blockFromID(id)
	if approval != "" {
		if err := o.mayShow(ctx, approval, block); err != nil {
			return v, err
		}
	} else if err := o.myBlock(ctx, e, block); err != nil {
		return v, thingProblem(ctx, err)
	}
	some, found, err := e.Things(block, tasks.ThingQuery{State: q.State, Search: q.Search, From: q.Page * client.ThingsPage, Max: client.ThingsPage, Sorted: true})
	if err != nil {
		return v, thingProblem(ctx, err)
	}
	lang := i18n.From(ctx)
	say := func(m i18n.Msg) string { return m.In(lang, nil) }
	for _, t := range some {
		problem, detail := explainFailure(ctx, t.WhyText(say))
		v.Things = append(v.Things, client.Thing{N: t.N, Name: t.Name, State: t.State, Words: say(tasks.ThingStateMsg(t.State)),
			Problem: problem, Detail: detail, CanUndo: t.CanUndo(), Out: t.Left != nil})
	}
	v.Found = found
	if approval != "" && len(some) > 0 {
		o.recordReveal(ctx, "approval", "", len(some))
	}
	return v, nil
}

func (o *nodeOps) ListThing(ctx context.Context, approval, id string, n int) (client.ThingDetail, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.ThingDetail{}, err
	}
	block := blockFromID(id)
	if approval != "" {
		if err := o.mayShow(ctx, approval, block); err != nil {
			return client.ThingDetail{}, err
		}
	} else if err := o.myBlock(ctx, e, block); err != nil {
		return client.ThingDetail{}, thingProblem(ctx, err)
	}
	r, err := e.Thing(block, n)
	if err != nil {
		return client.ThingDetail{}, thingProblem(ctx, err)
	}
	if approval != "" {
		o.recordReveal(ctx, "approval", "", 1)
	}
	return client.ThingDetail{Systems: o.systemViews(ctx, r.Plan), Cut: o.noteViews(ctx, r.Plan, r.Plan.Cuts())}, nil
}

func (o *nodeOps) ThingsResult(ctx context.Context, id, format string) (client.CopyFile, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.CopyFile{}, err
	}
	if format != "csv" {
		format = "xlsx"
	}
	if err := o.myBlock(ctx, e, blockFromID(id)); err != nil {
		return client.CopyFile{}, thingProblem(ctx, err)
	}
	b, err := e.ThingsResult(ctx, blockFromID(id), format, func(m i18n.Msg) string { return m.In(i18n.From(ctx), nil) })
	if err != nil {
		return client.CopyFile{}, thingProblem(ctx, err)
	}
	return copyFile("", i18n.Tc(ctx, "Result")+" "+o.now().Local().Format("2006-01-02 15.04")+"."+format, format, b), nil
}

func (o *nodeOps) StopTaskRun(ctx context.Context, id string) (client.TaskRun, error) {
	return o.runDo(ctx, id, func(e *tasks.Engine) (*tasks.Run, error) {
		if err := e.Stop(id); err != nil {
			return nil, err
		}
		return e.Get(id)
	})
}

func (o *nodeOps) GoOnTaskRun(ctx context.Context, id string) (client.TaskRun, error) {
	return o.runDo(ctx, id, func(e *tasks.Engine) (*tasks.Run, error) { return e.GoOn(o.runCtx(ctx), id) })
}

func (o *nodeOps) UndoThings(ctx context.Context, id string, what client.UndoThings) (client.TaskRun, error) {
	w := tasks.UndoWhat{Block: what.Of, State: what.Outcome, Numbers: what.Things}
	if what.Of == "all" {
		w.Block = ""
	}
	return o.runDo(ctx, id, func(e *tasks.Engine) (*tasks.Run, error) {
		app, key := appBy(ctx)
		return e.StartUndo(tasks.UndoneBy(o.runCtx(ctx), app, key), id, w)
	})
}

// runDo runs one call about the run id and shows the run as it then stands.
func (o *nodeOps) runDo(ctx context.Context, id string, do func(e *tasks.Engine) (*tasks.Run, error)) (client.TaskRun, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskRun{}, err
	}
	if err := o.myRun(ctx, e, id); err != nil {
		return client.TaskRun{}, thingProblem(ctx, err)
	}
	r, err := do(e)
	if err != nil {
		return client.TaskRun{}, thingProblem(ctx, err)
	}
	return o.runView(ctx, r), nil
}

// thingProblem is taskProblem for the calls about a run that goes through a list.
func thingProblem(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, tasks.ErrNotFound):
		return client.Problemf(http.StatusNotFound, "This list is no longer kept here.")
	case errors.Is(err, tasks.ErrNotRunning), errors.Is(err, tasks.ErrNoStop):
		return client.Problemf(http.StatusConflict, "This task is not running.")
	case errors.Is(err, tasks.ErrNotPaused):
		return client.Problemf(http.StatusConflict, "This task is not paused.")
	case errors.Is(err, tasks.ErrGoOnOver):
		return client.Problemf(http.StatusConflict, "This task started more than 24 hours ago. Run it again: it leaves alone what is already so.")
	case errors.Is(err, tasks.ErrNothingUndo):
		return client.Problemf(http.StatusConflict, "Nothing here can be undone.")
	}
	return taskProblem(ctx, err)
}
