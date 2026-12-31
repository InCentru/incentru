// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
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
	}, o.server)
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
	case errors.Is(err, routines.ErrRunning):
		return client.Problemf(http.StatusConflict, "This routine is still running. Try again when it is done.")
	case errors.Is(err, routines.ErrFromFile):
		return client.Problemf(http.StatusConflict, "This routine is written in a file on this computer. Change the file to change it.")
	}
	var p *client.Problem
	if errors.As(err, &p) {
		return err
	}
	return client.Problemf(http.StatusBadRequest, "%s", err.Error())
}

// olderNames are names a ready-made routine may be saved under that are not the one it has.
var olderNames = map[string]string{"big_orders": "Big orders to Slack"}

// readyName is a routine's name in lang. One that has a ready-made routine's own name shows it as it
// is now, translated.
func readyName(lang string, e *routines.Engine, r contract.Routine) string {
	if rr := e.Ready().Routine(r.Ready); rr != nil && (rr.Name == r.Name || olderNames[r.Ready] == r.Name) {
		return i18n.T(lang, rr.Name)
	}
	return r.Name
}

func routineSummary(ctx context.Context, lang string, e *routines.Engine, it routines.Item) client.RoutineSummary {
	s := client.RoutineSummary{ID: it.ID, Name: readyName(lang, e, it.Routine), Ready: it.Ready, On: it.On, Ask: it.Ask,
		When: routines.WhenWords(it.Routine).In(lang, nil), Last: e.LastWords(ctx, lang, it.Last), Next: it.Next,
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

func routineRun(ctx context.Context, lang string, e *routines.Engine, r *routines.Run) client.RoutineRun {
	out := client.RoutineRun{ID: r.ID, Routine: r.Routine, Name: r.Name, Trigger: r.Trigger, Started: r.Started,
		Finished: r.Finished, Late: r.Late, Headline: e.Headline(ctx, lang, r), State: r.State,
		StateWords: routines.StateWords(r.State).In(lang, nil), TaskRun: r.TaskRun, ApprovalID: r.ApprovalID, List: r.List, ListCopy: r.ListCopy,
		Page: reportView(lang, r.Page, nil), ReportCopy: r.ReportCopy}
	if r.Note != nil {
		out.Note = r.Note.In(lang, nil)
	}
	for _, f := range r.Found {
		out.Found = append(out.Found, client.RoutineFinding{System: f.System, Topic: f.Topic, Says: e.Says(ctx, lang, f), Count: f.Count,
			Items: f.Items, Fix: f.Fix, Review: f.Review, CheckUp: f.CheckUp})
	}
	for _, c := range r.Reports {
		v := client.RoutineReport{Client: c.Client, Name: c.Name, Page: reportView(lang, c.Page, nil), Copy: c.Copy, To: c.To, Sent: c.Sent}
		if v.To == nil {
			v.To = []string{}
		}
		if c.Problem != nil {
			v.Problem = c.Problem.In(lang, nil)
		}
		out.Reports = append(out.Reports, v)
	}
	out.Quiet = e.QuietLines(ctx, lang, r)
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
		if !o.mine(ctx, it.Owner) {
			continue
		}
		out = append(out, routineSummary(ctx, i18n.From(ctx), e, it))
	}
	return out, nil
}

func (o *nodeOps) Routine(ctx context.Context, id string) (client.RoutineDetail, error) {
	e, err := o.routineEngine()
	if err != nil {
		return client.RoutineDetail{}, err
	}
	it, err := o.myRoutine(ctx, e, id)
	if err != nil {
		return client.RoutineDetail{}, routineProblem(err)
	}
	lang := i18n.From(ctx)
	d := client.RoutineDetail{RoutineSummary: routineSummary(ctx, lang, e, it), Routine: it.Routine, Answers: routineAnswers(lang, e, it), Runs: []client.RoutineRun{}}
	for i, r := range e.Runs(id) {
		if i == 20 {
			break
		}
		d.Runs = append(d.Runs, routineRun(ctx, lang, e, r))
	}
	return d, nil
}

// routineAnswers are what the person filled in when they turned the ready-made routine on.
func routineAnswers(lang string, e *routines.Engine, it routines.Item) (out []client.RoutineAnswer) {
	ready := e.Ready().Routine(it.Ready)
	if ready == nil {
		return nil
	}
	for _, in := range ready.Inputs {
		all, many := it.Inputs[in.Key].([]any)
		if !many {
			all = []any{it.Inputs[in.Key]}
		}
		var says []string
		for _, v := range all {
			if s := answerWords(v); s != "" {
				says = append(says, s)
			}
		}
		if len(says) > 0 {
			out = append(out, client.RoutineAnswer{Label: i18n.T(lang, in.Label), Value: strings.Join(says, ", ")})
		}
	}
	return out
}

func answerWords(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func (o *nodeOps) SaveRoutine(ctx context.Context, in client.RoutineSave) (client.RoutineSummary, error) {
	if err := ensureLocalKey(o.directory); err != nil {
		return client.RoutineSummary{}, err
	}
	e, err := o.routineEngine()
	if err != nil {
		return client.RoutineSummary{}, err
	}
	if err := o.notTheirs(ctx, e, in); err != nil {
		return client.RoutineSummary{}, routineProblem(err)
	}
	var r contract.Routine
	switch {
	case in.Ready != "":
		if r, err = e.FromReady(ctx, in.Ready, in.Inputs); err == nil && in.AskFirst != nil {
			r.AskFirst = in.AskFirst
			r, err = e.Save(ctx, r)
		}
	case in.Routine != nil:
		r, err = e.Save(ctx, *in.Routine)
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
	return routineSummary(ctx, i18n.From(ctx), e, it), nil
}

// siteDown is the ready-made routine that tells when a website is down.
const siteDown = "site_down"

// tellDown turns on the routine that tells when a website is down, when the connection is a
// website and the person does not have the routine yet. One they turned off stays off.
func (o *nodeOps) tellDown(ctx context.Context, conn string) error {
	e, err := o.routineEngine()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(e.Watches(ctx), func(w routines.WatchInfo) bool { return w.Conn == conn && w.Topic == siteDown }) {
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
	_, err = e.FromReady(ctx, siteDown, nil)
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
	if _, err := o.myRoutine(ctx, e, id); err != nil {
		return client.RoutineSummary{}, routineProblem(err)
	}
	if err := e.SetOn(ctx, id, on); err != nil {
		return client.RoutineSummary{}, routineProblem(err)
	}
	it, err := e.Get(id)
	if err != nil {
		return client.RoutineSummary{}, routineProblem(err)
	}
	return routineSummary(ctx, i18n.From(ctx), e, it), nil
}

func (o *nodeOps) RunRoutine(ctx context.Context, id string) (client.RoutineRun, error) {
	if err := ensureLocalKey(o.directory); err != nil {
		return client.RoutineRun{}, err
	}
	e, err := o.routineEngine()
	if err != nil {
		return client.RoutineRun{}, err
	}
	if _, err := o.myRoutine(ctx, e, id); err != nil {
		return client.RoutineRun{}, routineProblem(err)
	}
	r, err := e.RunSoon(o.runCtx(ctx), id)
	if err != nil {
		return client.RoutineRun{}, routineProblem(err)
	}
	return routineRun(ctx, i18n.From(ctx), e, r), nil
}

func (o *nodeOps) DeleteRoutine(ctx context.Context, id string) error {
	e, err := o.routineEngine()
	if err != nil {
		return err
	}
	if _, err := o.myRoutine(ctx, e, id); err != nil {
		return routineProblem(err)
	}
	return routineProblem(e.Delete(id))
}

func (o *nodeOps) RoutineRuns(ctx context.Context, id string) ([]client.RoutineRun, error) {
	e, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	if id != "" {
		if _, err := o.myRoutine(ctx, e, id); err != nil {
			return nil, routineProblem(err)
		}
	}
	out := []client.RoutineRun{}
	for _, r := range e.Runs(id) {
		if !o.mine(ctx, e.Owner(r.Routine)) {
			continue
		}
		out = append(out, routineRun(ctx, i18n.From(ctx), e, r))
	}
	return out, nil
}

func (o *nodeOps) RoutineRun(ctx context.Context, id string) (client.RoutineRun, error) {
	e, err := o.routineEngine()
	if err != nil {
		return client.RoutineRun{}, err
	}
	r, err := o.myRoutineRun(ctx, e, id)
	if err != nil {
		return client.RoutineRun{}, routineProblem(err)
	}
	return routineRun(ctx, i18n.From(ctx), e, r), nil
}

func (o *nodeOps) SendRoutineReport(ctx context.Context, run, under string) (client.RoutineRun, error) {
	e, err := o.routineEngine()
	if err != nil {
		return client.RoutineRun{}, err
	}
	if _, err := o.myRoutineRun(ctx, e, run); err != nil {
		return client.RoutineRun{}, routineProblem(err)
	}
	r, err := e.SendReport(o.runCtx(ctx), run, under)
	if err != nil {
		return client.RoutineRun{}, routineProblem(err)
	}
	return routineRun(ctx, i18n.From(ctx), e, r), nil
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
		if !o.mine(ctx, e.Owner(r.Routine)) {
			continue
		}
		out = append(out, routineRun(ctx, i18n.From(ctx), e, r))
	}
	return out, nil
}

func (o *nodeOps) SeeRoutineRun(ctx context.Context, id string) error {
	e, err := o.routineEngine()
	if err != nil {
		return err
	}
	if _, err := o.myRoutineRun(ctx, e, id); err != nil {
		return routineProblem(err)
	}
	return routineProblem(e.Seen(id))
}

// suggestedRoutines are the routines a saved task suggests, each with the one the person already
// made from it.
func (o *nodeOps) suggestedRoutines(ctx context.Context, id string, t contract.OwnTask) ([]client.ReadyRoutine, error) {
	e, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	items, err := e.List()
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(slices.Clone(items), func(it routines.Item) bool {
		return len(it.Do) == 0 || it.Do[0].Task == nil || it.Do[0].Task.ID != id || !o.mine(ctx, it.Owner)
	})
	var out []client.ReadyRoutine
	for _, w := range t.When {
		r := w.Routine(id)
		look := lookAtWhen(ctx, t, w)
		s := client.ReadyRoutine{Key: w.Key, Name: w.Name, Description: w.Description, When: look.When, Details: look.Details,
			Task: id, Inputs: w.Asks, Suggested: &r, Available: e.CanStart(ctx, r)}
		if !s.Available {
			s.Needs = i18n.Tc(ctx, "None of your systems offers what this needs yet.")
		}
		if i := madeFrom(items, t.When, w); i >= 0 {
			s.ID, s.On = items[i].ID, items[i].On
		}
		out = append(out, s)
	}
	return out, nil
}

// madeFrom finds the routine made from w among those that run its task, or gives -1. One that was
// renamed is known by what starts it.
func madeFrom(items []routines.Item, all []contract.OwnWhen, w contract.OwnWhen) int {
	if i := slices.IndexFunc(items, func(it routines.Item) bool { return it.Name == w.Name }); i >= 0 {
		return i
	}
	return slices.IndexFunc(items, func(it routines.Item) bool {
		return reflect.DeepEqual(it.When, w.On) &&
			!slices.ContainsFunc(all, func(x contract.OwnWhen) bool { return x.Name == it.Name })
	})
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
	seen, err := o.seen(ctx)
	if err != nil {
		return nil, err
	}
	return readyRoutines(ctx, i18n.From(ctx), e, te, demoNames(seen.data), func(it routines.Item) bool { return o.mine(ctx, it.Owner) })
}

// readyRoutines are the ready-made routines, each with whether the person's systems offer
// what it needs, which of its checks work with them, leaving out the systems called invented,
// and whether one that is theirs, by mine, is on.
func readyRoutines(ctx context.Context, lang string, e *routines.Engine, te *tasks.Engine, invented []string, mine func(routines.Item) bool) ([]client.ReadyRoutine, error) {
	have := e.TopicSystems(ctx)
	checks := e.EnabledChecks(ctx, lang, invented)
	defs, err := te.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range defs {
		if k, ok := strings.CutPrefix(d.ID, tasks.PrefixRecipe); ok && len(e.Ready().Task(k).Watches()) == 0 {
			have[k] = d.Systems()
		}
	}
	items, err := e.List()
	if err != nil {
		return nil, err
	}
	out := []client.ReadyRoutine{}
	for _, rr := range e.Ready().Routines() {
		r := client.ReadyRoutine{Key: rr.Key, Name: i18n.T(lang, rr.Name), Description: i18n.T(lang, rr.Description), When: routines.Cadence(rr.Routine).In(lang, nil)}
		if f := rr.Routine.When.Found; f != nil {
			for _, topic := range f.Watches {
				r.Checks = append(r.Checks, checks[topic]...)
			}
		}
		for _, in := range rr.Inputs {
			in.Label, in.Help = i18n.T(lang, in.Label), i18n.T(lang, in.Help)
			r.Inputs = append(r.Inputs, in)
		}
		covered := map[string]bool{}
		for _, n := range rr.Needs {
			for _, s := range have[n] {
				covered[s] = true
			}
		}
		r.Available = len(covered) > 0
		for _, d := range rr.Routine.Do {
			if d.Check != nil {
				for _, topic := range d.Check.Watches {
					r.Checks = append(r.Checks, checks[topic]...)
				}
			}
			if d.Task != nil && r.Task == "" {
				r.Task = d.Task.ID
				if k, ok := strings.CutPrefix(r.Task, tasks.PrefixRecipe); ok {
					r.Available = r.Available && len(have[k]) > 0
					for _, s := range have[k] {
						covered[s] = true
					}
				}
			}
		}
		r.Coverage = len(covered)
		if rr.Clients && r.Available && !e.HasClients() {
			r.Available = false
			r.Needs = i18n.T(lang, "This needs a client: add one under Systems.")
		} else if !r.Available {
			r.Needs = i18n.T(lang, "None of your systems offers what this needs yet.")
		}
		for _, it := range items {
			if it.Ready == rr.Key && mine(it) {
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
	for _, w := range e.Watches(ctx) {
		out = append(out, client.WatchInfo{Ref: w.Ref, System: w.System, Title: e.WatchTitle(ctx, i18n.From(ctx), w), Topic: w.Topic, Change: w.Change, Lasts: w.Lasts})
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
		if r, err := o.myRoutineRun(ctx, e, en.RoutineRun); err == nil {
			v.Routines[en.RoutineRun] = e.Headline(ctx, i18n.From(ctx), r)
		}
	}
}

// SystemWatches are what incentru can watch for on the connection.
func (o *nodeOps) SystemWatches(ctx context.Context, name string) ([]client.SystemWatch, error) {
	seen, err := o.seen(ctx)
	if err != nil {
		return nil, err
	}
	data := seen.data
	i := data.Find(name)
	if i < 0 {
		return nil, noSystem(name)
	}
	e, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	list, err := e.SystemWatches(ctx, data.Connections[i].ID)
	if err != nil {
		return nil, err
	}
	out := []client.SystemWatch{}
	for _, w := range list {
		title := e.WatchTitle(ctx, i18n.From(ctx), routines.WatchInfo{Conn: data.Connections[i].ID, Key: w.Key, Title: w.Title})
		out = append(out, client.SystemWatch{Key: w.Key, Title: title, On: w.On, Last: w.Last, Routine: w.Routine})
	}
	return out, nil
}

// SetSystemWatch turns a watch on or off for the connection.
func (o *nodeOps) SetSystemWatch(ctx context.Context, name, key string, on bool) ([]client.SystemWatch, error) {
	list, err := o.SystemWatches(ctx, name)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(list, func(w client.SystemWatch) bool { return w.Key == key }) {
		return nil, client.Problemf(http.StatusNotFound, "incentru does not watch for this on %s.", name)
	}
	if err := ensureLocalKey(o.directory); err != nil {
		return nil, err
	}
	e, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	_, data, err := o.open()
	if err != nil {
		return nil, err
	}
	i := data.Find(name)
	if i < 0 {
		return nil, client.Problemf(http.StatusNotFound, "There is no system called %q.", name)
	}
	id := data.Connections[i].ID
	err = e.SetSystemWatch(ctx, id, key, i18n.Tc(ctx, "Watching %s", name), on, func(off bool) error {
		store, data, err := o.open()
		if err != nil {
			return err
		}
		i := data.FindID(id)
		if i < 0 || slices.Contains(data.Connections[i].WatchOff, key) == off {
			return nil
		}
		c := &data.Connections[i]
		c.WatchOff = slices.DeleteFunc(slices.Clone(c.WatchOff), func(k string) bool { return k == key })
		if off {
			c.WatchOff = append(c.WatchOff, key)
		}
		return store.Save(data)
	})
	if err != nil {
		return nil, routineProblem(err)
	}
	return o.SystemWatches(ctx, name)
}
