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

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

// routineEngine is the Client's routine engine, made on first use with the Client's task
// engine. notify is how it tells the person; it is set once the Client starts its loop.
func (o *nodeOps) routineEngine() (*routines.Engine, error) {
	r, _, err := o.keyedRoutineEngine()
	return r, err
}

// keyedRoutineEngine is routineEngine, and whether it holds the local key and so can run
// routines. An engine made before the machine had a key is made again once it has one.
func (o *nodeOps) keyedRoutineEngine() (*routines.Engine, bool, error) {
	o.tasksMu.Lock()
	r, keyed := o.routines, o.routinesKeyed
	o.tasksMu.Unlock()
	if r != nil && (keyed || !hasLocalKey(o.directory)) {
		return r, keyed, nil
	}
	te, err := o.taskEngine()
	if err != nil {
		return nil, false, err
	}
	keyed = hasLocalKey(o.directory)
	r, err = newRoutineEngine(o.directory, o.locksFile, o.getenv, o.log, te, func(n routines.Notice) {
		o.tasksMu.Lock()
		notify := o.notify
		o.tasksMu.Unlock()
		if notify != nil {
			if err := notify(client.Notice{ID: n.ID, Title: n.Title, Body: n.Body, Route: "home"}); err != nil {
				o.log.Warn("the desktop notification could not be shown", "error", err)
			}
		}
	})
	if err != nil {
		return nil, false, err
	}
	o.tasksMu.Lock()
	defer o.tasksMu.Unlock()
	if o.routines == nil || (keyed && !o.routinesKeyed) {
		o.routines, o.routinesKeyed = r, keyed
	}
	return o.routines, o.routinesKeyed, nil
}

// hasLocalKey says the state folder holds the local key.
func hasLocalKey(directory string) bool {
	store, err := local.Open(directory)
	return err == nil && store.HasKey()
}

// ensureLocalKey makes the local key when the state folder has none, as before a routine is turned
// on: runs are kept sealed under it, and a website, which has no sign-in, does not make one.
func ensureLocalKey(directory string) error {
	store, err := local.Open(directory)
	if err != nil {
		return err
	}
	_, err = store.Key()
	return err
}

// runRoutines runs the routines while the Client runs, telling the person with notify. On a
// machine with no local key yet, it waits for one: routines run on what the key opens.
func (o *nodeOps) runRoutines(ctx context.Context, notify func(client.Notice) error) {
	o.tasksMu.Lock()
	o.notify = notify
	o.tasksMu.Unlock()
	for {
		e, keyed, err := o.keyedRoutineEngine()
		if err != nil {
			o.log.Warn("routines cannot run here", "error", err)
			return
		}
		if keyed {
			e.Loop(ctx)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

// kickRoutines makes the routines look again soon, such as after a change they asked for
// was decided.
func (o *nodeOps) kickRoutines() {
	o.tasksMu.Lock()
	r := o.routines
	o.tasksMu.Unlock()
	if r != nil {
		r.Kick()
	}
}

// routineProblem turns the engine's errors into what the person reads.
func routineProblem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, routines.ErrNotFound):
		return client.Problemf(http.StatusNotFound, "There is no such routine, or it is no longer there.")
	case errors.Is(err, routines.ErrFromFile):
		return client.Problemf(http.StatusConflict, "This routine is written in a file on this computer. Change the file to change it.")
	}
	var p *client.Problem
	if errors.As(err, &p) {
		return err
	}
	return client.Problemf(http.StatusBadRequest, "%s", err.Error())
}

// readyName is a routine's name in lang: a ready-made routine's own name is translated.
func readyName(lang string, r contract.Routine) string {
	if rr := contract.ReadyRoutineByKey(r.Ready); rr != nil && rr.Name == r.Name {
		return i18n.T(lang, r.Name)
	}
	return r.Name
}

func routineSummary(lang string, e *routines.Engine, it routines.Item) client.RoutineSummary {
	s := client.RoutineSummary{ID: it.ID, Name: readyName(lang, it.Routine), Ready: it.Ready, On: it.On, Ask: it.Ask,
		When: routines.WhenWords(it.Routine).In(lang, nil), Last: e.LastWords(lang, it.Last), Next: it.Next,
		File: it.File, Problem: it.Problem, Unseen: it.Unseen}
	switch {
	case it.When.Schedule != nil:
		s.Starts = "schedule"
	case it.When.Change != nil:
		s.Starts = "change"
	case it.When.Found != nil:
		s.Starts = "found"
	}
	if it.Last != nil {
		s.LastState = it.Last.State
	}
	if !it.Checked.IsZero() && (it.Last == nil || it.Checked.Sub(it.Last.Started) >= time.Minute) {
		s.Last, s.LastState = routines.CheckedWords(lang, it.Checked, time.Now()), routines.StateNothing
	}
	if it.When.Schedule != nil && !it.Next.IsZero() {
		s.NextWords = routines.When(lang, it.Next, time.Now())
	}
	return s
}

func routineRun(lang string, e *routines.Engine, r *routines.Run) client.RoutineRun {
	out := client.RoutineRun{ID: r.ID, Routine: r.Routine, Name: r.Name, Trigger: r.Trigger, Started: r.Started,
		Finished: r.Finished, Late: r.Late, Headline: e.Headline(lang, r), State: r.State,
		StateWords: routines.StateWords(r.State).In(lang, nil), TaskRun: r.TaskRun, ApprovalID: r.ApprovalID, List: r.List, ListCopy: r.ListCopy,
		Page: reportView(lang, r.Page, nil), ReportCopy: r.ReportCopy}
	if r.Note != nil {
		out.Note = r.Note.In(lang, nil)
	}
	for _, f := range r.Found {
		out.Found = append(out.Found, client.RoutineFinding{System: f.System, Topic: f.Topic, Says: e.Says(lang, f), Count: f.Count,
			Items: f.Items, Fix: f.Fix, Review: f.Review, CheckUp: f.CheckUp})
	}
	for _, d := range r.Did {
		out.Did = append(out.Did, d.In(lang, nil))
	}
	return out
}

func (o *nodeOps) Routines(ctx context.Context) ([]client.RoutineSummary, error) {
	e, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	items, err := e.List()
	if err != nil {
		return nil, err
	}
	out := []client.RoutineSummary{}
	for _, it := range items {
		out = append(out, routineSummary(i18n.From(ctx), e, it))
	}
	return out, nil
}

func (o *nodeOps) Routine(ctx context.Context, id string) (client.RoutineDetail, error) {
	e, err := o.routineEngine()
	if err != nil {
		return client.RoutineDetail{}, err
	}
	it, err := e.Get(id)
	if err != nil {
		return client.RoutineDetail{}, routineProblem(err)
	}
	lang := i18n.From(ctx)
	d := client.RoutineDetail{RoutineSummary: routineSummary(lang, e, it), Routine: it.Routine, Runs: []client.RoutineRun{}}
	for i, r := range e.Runs(id) {
		if i == 20 {
			break
		}
		d.Runs = append(d.Runs, routineRun(lang, e, r))
	}
	return d, nil
}

func (o *nodeOps) SaveRoutine(ctx context.Context, in client.RoutineSave) (client.RoutineSummary, error) {
	if err := ensureLocalKey(o.directory); err != nil {
		return client.RoutineSummary{}, err
	}
	e, err := o.routineEngine()
	if err != nil {
		return client.RoutineSummary{}, err
	}
	var r contract.Routine
	switch {
	case in.Ready != "":
		if r, err = e.FromReady(in.Ready, in.Inputs); err == nil && in.AskFirst != nil {
			r.AskFirst = in.AskFirst
			r, err = e.Save(r)
		}
	case in.Routine != nil:
		r, err = e.Save(*in.Routine)
	default:
		return client.RoutineSummary{}, client.Problemf(http.StatusBadRequest, "Choose a ready-made routine or describe one.")
	}
	if err != nil {
		return client.RoutineSummary{}, routineProblem(err)
	}
	it, err := e.Get(r.ID)
	if err != nil {
		return client.RoutineSummary{}, routineProblem(err)
	}
	return routineSummary(i18n.From(ctx), e, it), nil
}

// siteDown is the ready-made routine that tells when a website is down.
const siteDown = "site_down"

// tellDown turns on the routine that tells when a website is down, when the connection is a
// website and the person does not have the routine yet. One they turned off stays off.
func (o *nodeOps) tellDown(conn string) error {
	e, err := o.routineEngine()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(e.Watches(), func(w routines.WatchInfo) bool { return w.Conn == conn && w.Topic == siteDown }) {
		return nil
	}
	items, err := e.List()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(items, func(it routines.Item) bool { return it.Ready == siteDown }) {
		return nil
	}
	if err := ensureLocalKey(o.directory); err != nil {
		return err
	}
	_, err = e.FromReady(siteDown, nil)
	return err
}

func (o *nodeOps) SetRoutineOn(ctx context.Context, id string, on bool) (client.RoutineSummary, error) {
	if on {
		if err := ensureLocalKey(o.directory); err != nil {
			return client.RoutineSummary{}, err
		}
	}
	e, err := o.routineEngine()
	if err != nil {
		return client.RoutineSummary{}, err
	}
	if err := e.SetOn(id, on); err != nil {
		return client.RoutineSummary{}, routineProblem(err)
	}
	it, err := e.Get(id)
	if err != nil {
		return client.RoutineSummary{}, routineProblem(err)
	}
	return routineSummary(i18n.From(ctx), e, it), nil
}

func (o *nodeOps) RunRoutine(ctx context.Context, id string) (client.RoutineRun, error) {
	if err := ensureLocalKey(o.directory); err != nil {
		return client.RoutineRun{}, err
	}
	e, err := o.routineEngine()
	if err != nil {
		return client.RoutineRun{}, err
	}
	r, err := e.RunNow(o.runCtx(ctx), id)
	if err != nil {
		return client.RoutineRun{}, routineProblem(err)
	}
	return routineRun(i18n.From(ctx), e, r), nil
}

func (o *nodeOps) DeleteRoutine(_ context.Context, id string) error {
	e, err := o.routineEngine()
	if err != nil {
		return err
	}
	return routineProblem(e.Delete(id))
}

func (o *nodeOps) RoutineRuns(ctx context.Context, id string) ([]client.RoutineRun, error) {
	e, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	out := []client.RoutineRun{}
	for _, r := range e.Runs(id) {
		out = append(out, routineRun(i18n.From(ctx), e, r))
	}
	return out, nil
}

func (o *nodeOps) RoutineRun(ctx context.Context, id string) (client.RoutineRun, error) {
	e, err := o.routineEngine()
	if err != nil {
		return client.RoutineRun{}, err
	}
	r, err := e.Run(id)
	if err != nil {
		return client.RoutineRun{}, routineProblem(err)
	}
	return routineRun(i18n.From(ctx), e, r), nil
}

func (o *nodeOps) UnseenRoutineRuns(ctx context.Context) ([]client.RoutineRun, error) {
	e, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	runs, err := e.Unseen()
	if err != nil {
		return nil, err
	}
	out := []client.RoutineRun{}
	for _, r := range runs {
		out = append(out, routineRun(i18n.From(ctx), e, r))
	}
	return out, nil
}

func (o *nodeOps) SeeRoutineRun(ctx context.Context, id string) error {
	e, err := o.routineEngine()
	if err != nil {
		return err
	}
	return routineProblem(e.Seen(id))
}

func (o *nodeOps) ReadyRoutines(ctx context.Context) ([]client.ReadyRoutine, error) {
	e, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	te, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	return readyRoutines(ctx, i18n.From(ctx), e, te)
}

// readyRoutines are the ready-made routines, each with whether the person's systems offer
// what it needs and whether it is on.
func readyRoutines(ctx context.Context, lang string, e *routines.Engine, te *tasks.Engine) ([]client.ReadyRoutine, error) {
	have := map[string]bool{"accounts": e.HasAccounts(), "systems": e.HasSystems()}
	for _, w := range e.Watches() {
		have[w.Topic] = true
	}
	defs, err := te.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range defs {
		if k, ok := strings.CutPrefix(d.ID, tasks.PrefixRecipe); ok {
			have[k] = true
		}
	}
	items, err := e.List()
	if err != nil {
		return nil, err
	}
	out := []client.ReadyRoutine{}
	for _, rr := range contract.ReadyRoutines() {
		r := client.ReadyRoutine{Key: rr.Key, Name: i18n.T(lang, rr.Name), Description: i18n.T(lang, rr.Description)}
		for _, in := range rr.Inputs {
			in.Label, in.Help = i18n.T(lang, in.Label), i18n.T(lang, in.Help)
			r.Inputs = append(r.Inputs, in)
		}
		for _, n := range rr.Needs {
			r.Available = r.Available || have[n]
		}
		if !r.Available {
			r.Needs = i18n.T(lang, "None of your systems offers what this needs yet.")
		}
		for _, d := range rr.Routine.Do {
			if d.Task != nil && r.Task == "" {
				r.Task = d.Task.ID
			}
		}
		for _, it := range items {
			if it.Ready == rr.Key {
				r.On, r.ID = it.On, it.ID
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func (o *nodeOps) Watches(ctx context.Context) ([]client.WatchInfo, error) {
	e, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	out := []client.WatchInfo{}
	for _, w := range e.Watches() {
		out = append(out, client.WatchInfo{Ref: w.Ref, System: w.System, Title: e.WatchTitle(i18n.From(ctx), w), Topic: w.Topic, Change: w.Change, Lasts: w.Lasts})
	}
	return out, nil
}

func (o *nodeOps) RoutineList(_ context.Context, name string) (string, error) {
	e, err := o.routineEngine()
	if err != nil {
		return "", err
	}
	p, err := e.ListPath(name)
	if err != nil {
		return "", client.Problemf(http.StatusNotFound, "There is no such list.")
	}
	return p, nil
}

func (o *nodeOps) SummarySettings(ctx context.Context) (client.SummarySettings, error) {
	_, data, err := o.open()
	if err != nil {
		return client.SummarySettings{}, err
	}
	out := client.SummarySettings{At: "08:30", To: []string{}}
	if s := data.Settings.Summary; s != nil {
		out.On, out.Connection, out.To = s.On, s.Connection, append(out.To, s.To...)
		if s.At != "" {
			out.At = s.At
		}
	}
	out.Connections = o.emailConnections()
	return out, nil
}

// emailConnections are the connections that can send an email.
func (o *nodeOps) emailConnections() []client.SummaryConnection {
	out := []client.SummaryConnection{}
	te, err := o.taskEngine()
	if err != nil {
		return out
	}
	cs, _ := te.Conns()
	for _, c := range cs {
		if m := c.Module(); m != nil && m.Actions["send"] != nil && c.Connector == "smtp" {
			out = append(out, client.SummaryConnection{ID: c.ID, Name: c.Name})
		}
	}
	return out
}

func (o *nodeOps) SetSummarySettings(ctx context.Context, in client.SummarySettings) (client.SummarySettings, error) {
	if _, err := time.Parse("15:04", in.At); err != nil {
		return client.SummarySettings{}, client.Problemf(http.StatusBadRequest, "Write the time like 08:30.")
	}
	var to []string
	for _, a := range in.To {
		if a = strings.TrimSpace(a); a != "" {
			if !strings.Contains(a, "@") {
				return client.SummarySettings{}, client.Problemf(http.StatusBadRequest, "%q is not an email address.", a)
			}
			to = append(to, a)
		}
	}
	if in.On {
		if !slices.ContainsFunc(o.emailConnections(), func(c client.SummaryConnection) bool { return c.ID == in.Connection }) {
			return client.SummarySettings{}, client.Problemf(http.StatusBadRequest, "Choose the email connection the summary goes through.")
		}
		if len(to) == 0 {
			return client.SummarySettings{}, client.Problemf(http.StatusBadRequest, "Add the address the summary goes to.")
		}
	}
	store, data, err := o.open()
	if err != nil {
		return client.SummarySettings{}, err
	}
	data.Settings.Summary = &local.Summary{On: in.On, At: in.At, Connection: in.Connection, To: to}
	if err := store.Save(data); err != nil {
		return client.SummarySettings{}, err
	}
	return o.SummarySettings(ctx)
}

// routineWords says, for each routine run in the activity, what came of it.
func (o *nodeOps) routineWords(ctx context.Context, v *client.ActivityView) {
	var e *routines.Engine
	for _, en := range v.Entries {
		if en.RoutineRun == "" || en.Tool != activity.RoutineTool || !strings.HasPrefix(en.Action, "routine ") {
			continue
		}
		if e == nil {
			var err error
			if e, err = o.routineEngine(); err != nil {
				return
			}
			v.Routines = map[string]string{}
		}
		if r, err := e.Run(en.RoutineRun); err == nil {
			v.Routines[en.RoutineRun] = e.Headline(i18n.From(ctx), r)
		}
	}
}
