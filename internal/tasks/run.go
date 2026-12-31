// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/rules"
)

// By says who started a run.
type By struct {
	// Tool is the activity entries' tool: activity.ClientTool, or the AI tool's name.
	Tool    string `json:"tool,omitempty"`
	AITool  string `json:"ai_tool,omitempty"`
	Session string `json:"session,omitempty"`
	// Routine, RoutineID and RoutineRun are the name and the id of the routine that started the run,
	// and the routine run's id, when a routine did.
	Routine    string `json:"routine,omitempty"`
	RoutineID  string `json:"routine_id,omitempty"`
	RoutineRun string `json:"routine_run,omitempty"`
	// Message says the run only sends the person a message from a routine: it is not one of their
	// tasks, and a failure shows with the routine or the way the message went.
	Message bool `json:"message,omitempty"`
	// App and AppKey are the name and key fingerprint of the app paired with the server that
	// started the run, when one did.
	App    string `json:"app,omitempty"`
	AppKey string `json:"app_key,omitempty"`
	// Who is whose rules the run keeps to (package rules): the caller that started it.
	Who rules.Caller `json:"who,omitzero"`
	// OK are the people who gave their OK for the run's changes.
	OK []string `json:"ok,omitempty"`
	// Approval is the id of the change a person approved for the run, when it waited for that.
	Approval string `json:"approval,omitempty"`
	// Released says a person let the run go on although it changes more than its rules allow
	// (Plan.Brake).
	Released bool `json:"released,omitempty"`
}

// undoKey holds, in Undo's context, the paired app that asks for the undo.
type undoKey struct{}

// UndoneBy is ctx telling Undo that the app paired with the server named app, with key
// fingerprint key, asks for the undo. Without it, the undo is recorded as done on the server.
func UndoneBy(ctx context.Context, app, key string) context.Context {
	return context.WithValue(ctx, undoKey{}, [2]string{app, key})
}

func (b By) tool() string {
	if b.Tool == "" {
		return activity.ClientTool
	}
	return b.Tool
}

// activityPreviewTool is the tool of the reads a preview makes.
const activityPreviewTool = activity.PreviewTool

func activityEntry(now time.Time, tool, conn, action string, change, ok bool, info callInfo) activity.Entry {
	return activity.Entry{Time: now, Tool: tool, Connection: conn, Action: action, Change: change, OK: ok,
		Task: info.task, Run: info.run, Step: info.step, Undo: info.undo, Routine: info.by.Routine, RoutineRun: info.by.RoutineRun,
		App: info.by.App, AppKey: info.by.AppKey}
}

// Run is a plan being run, or run.
type Run struct {
	ID    string `json:"id"`
	Plan  *Plan  `json:"plan"`
	By    By     `json:"by"`
	State string `json:"state"`
	// ReadOnly stays set across waits, even when a fresh check finds a change.
	ReadOnly bool `json:"read_only,omitempty"`
	// AskedUntil is until when a run waits for an OK, when it does.
	AskedUntil time.Time `json:"asked_until,omitzero"`
	// At is when a scheduled run starts.
	At       time.Time `json:"at,omitzero"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	// Late says the run started later than planned, because incentru was not running.
	Late bool `json:"late,omitempty"`
	// Lost says a step failed. The run goes on in its other systems and for its other people,
	// and has failed once it is over.
	Lost bool `json:"lost,omitempty"`
	// Made are the connections the run set a password on, and PasswordsShown says a person saw
	// them. The passwords themselves are never part of a run.
	Made           []string `json:"made,omitempty"`
	PasswordsShown bool     `json:"passwords_shown,omitempty"`
	// Beat is when the process running it last saved it.
	Beat time.Time `json:"beat,omitzero"`
	// List is the id of the list the run is a row of, and Row the row's number in the
	// spreadsheet.
	List string `json:"list,omitempty"`
	Row  int    `json:"row,omitempty"`
	// Block is the id of the block the run is for one thing of, and Row the thing's number. Root is
	// then the id of the whole run, and Thing the thing.
	Block string `json:"block,omitempty"`
	Root  string `json:"root,omitempty"`
	Thing *Pair  `json:"thing,omitempty"`
	// ThingIDPath is where Thing has the id column of its table, when it comes from one that has it.
	ThingIDPath string `json:"thing_id_path,omitempty"`
	// Why says why a paused run stopped, and Was is the state a run had before an undo began.
	Why *i18n.Msg `json:"why,omitempty"`
	Was string    `json:"was,omitempty"`
}

// info is who and what the call of a step is recorded for: a row counts as a step of its list.
func (r *Run) info(step string, by By) callInfo {
	if r.Block != "" {
		return callInfo{task: r.Plan.Task, run: r.Root, step: fmt.Sprintf("thing %d/%s", r.Row, step), by: by}
	}
	if r.List != "" {
		return callInfo{task: r.Plan.Task, run: r.List, step: fmt.Sprintf("row %d/%s", r.Row, step), by: by}
	}
	return callInfo{task: r.Plan.Task, run: r.ID, step: step, by: by}
}

// The states of a run.
const (
	RunScheduled = "scheduled"
	RunRunning   = "running"
	RunWaiting   = "waiting"
	RunDone      = "done"
	RunFailed    = "failed"
	RunStopped   = "stopped"
	RunUndone    = "undone"
	RunCancelled = "cancelled"
	// RunPaused stopped between two things of a block, and can go on. RunUndoing is being undone.
	// RunPlanned is the state of the run of one thing before its turn.
	RunPaused  = "paused"
	RunUndoing = "undoing"
	RunPlanned = "planned"
	// RunAsked waits for somebody's OK before it starts.
	RunAsked = "asked"
)

// Finished says the run will not run any more steps.
func (r *Run) Over() bool {
	return !slices.Contains([]string{RunScheduled, RunAsked, RunRunning, RunWaiting, RunPaused, RunUndoing, RunPlanned}, r.State)
}

// Changes counts the changes of the run and the systems they are in: what the plan makes, and once
// the run is over what it made. A step that turned out not to be needed is not one of them, nor is
// one that found everything already so.
func (r *Run) Changes() (changes, systems int) {
	if !r.Over() {
		return r.Plan.Changes()
	}
	in := map[string]bool{}
	for _, s := range r.Plan.Systems {
		if s.Things != nil && s.Things.Changes > 0 {
			changes += s.Things.Changes
			for _, c := range s.Things.Conns {
				in[c] = true
			}
		}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if st.Changes && !it.Unchanged && (it.State == StateDone || it.State == StateUndone) {
					changes++
					in[s.Conn] = true
				}
			}
		}
	}
	return changes, len(in)
}

// Failed says a step of the run failed, also while other steps still wait for their day.
func (r *Run) Failed() bool {
	return r.State == RunFailed || r.State == RunWaiting && r.Lost
}

// stale is how long a running run may go without being saved before Due checks whether the
// process running it is still there.
const stale = 10 * time.Minute

// leaveMade is how long an engine that cannot show passwords leaves a due run that makes them to
// one that can.
const leaveMade = 10 * time.Minute

// Errors of Start, Undo and Cancel.
var (
	ErrNotAsked   = errors.New("the run does not wait for an OK")
	ErrBlocked    = errors.New("some steps cannot run on this computer")
	ErrNoSchedule = errors.New("runs cannot be scheduled here")
	ErrPassword   = errors.New("a task that asks for a password runs at once")
	ErrTooLate    = errors.New("the run is too old to undo")
	ErrNotPending = errors.New("the run has already started")
	ErrRunning    = errors.New("the run is still running")
)

func (e *Engine) isActive(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.active[id]
}

// claim marks the run as in hand in this process, unless it already is.
func (e *Engine) claim(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.active[id] {
		return false
	}
	e.active[id] = true
	return true
}

func (e *Engine) release(id string) {
	e.mu.Lock()
	delete(e.active, id)
	e.mu.Unlock()
}

// hold takes the run's hold in the store, kept while this process runs the run's steps.
func (e *Engine) hold(id string) (func(), error) {
	if e.cfg.Store == nil {
		return func() {}, nil
	}
	return e.cfg.Store.Hold(id)
}

// pending reads a run that Cancel or Undo is to change. A run that may still be started by Due
// is read again under the due lock, which is then kept until done is called, so that no other
// process starts it in the meantime. A run another process is running gives ErrRunning, and a
// due lock that stays taken gives ErrBusy.
func (e *Engine) pending(id string) (r *Run, done func(), err error) {
	r, err = e.Get(id)
	if err != nil || r.Over() || e.cfg.Store == nil {
		return r, func() {}, err
	}
	unlock, err := e.cfg.Store.Lock(5 * time.Second)
	if err != nil {
		return nil, nil, err
	}
	if r, err = e.cfg.Store.Load(id); err == nil && (r.State == RunRunning || r.State == RunUndoing) {
		err = ErrRunning
	}
	if err != nil {
		unlock()
		return nil, nil, err
	}
	return r, unlock, nil
}

// Start runs the plan exactly as it was shown: now, in the background, or at at when at is later
// than now, or when the plan says when at is zero. An engine that cannot show the passwords a plan
// makes saves the run as due now, for one that can. The plan can be started once. ctx is the
// context the run goes on in, not a request's.
func (e *Engine) Start(ctx context.Context, planID string, by By, at time.Time) (*Run, error) {
	return e.start(ctx, planID, by, at, time.Time{})
}

// Ask keeps the plan as a run that waits until until for the OK that Start said it needs
// (NeedsOKError). Allow lets it run, exactly as it was shown.
func (e *Engine) Ask(ctx context.Context, planID string, by By, at, until time.Time) (*Run, error) {
	return e.start(ctx, planID, by, at, until)
}

// Allow gives the run that waits for an OK the one of people, the ids of who gave it, beside those it
// has. Due starts it.
func (e *Engine) Allow(id string, people []string) error {
	return e.answer(id, func(r *Run) {
		r.State = RunScheduled
		r.By.OK = slices.Concat(r.By.OK, people)
		if now := e.cfg.Now(); r.At.Before(now) {
			r.At = now
		}
	})
}

// Reject ends the run that waits for an OK.
func (e *Engine) Reject(ctx context.Context, id string) error {
	return e.answer(id, func(r *Run) { e.notAllowed(ctx, r, i18n.F("Nobody gave the OK for it, so nothing was changed.")) })
}

func (e *Engine) notAllowed(ctx context.Context, r *Run, why i18n.Msg) {
	e.cancel(ctx, r)
	r.Why = &why
}

func (e *Engine) answer(id string, with func(*Run)) error {
	if !e.claim(id) {
		return ErrRunning
	}
	defer e.release(id)
	r, done, err := e.pending(id)
	if err != nil {
		return err
	}
	defer done()
	if r.State != RunAsked {
		return ErrNotAsked
	}
	with(r)
	return e.save(r)
}

// start is Start, or Ask when until is set.
func (e *Engine) start(ctx context.Context, planID string, by By, at, until time.Time) (*Run, error) {
	now := e.cfg.Now()
	e.mu.Lock()
	p := e.plans[planID]
	if p == nil || now.After(p.Expires) || p.req.beside != nil {
		e.mu.Unlock()
		return nil, fmt.Errorf("plan %q: %w", planID, ErrNotFound)
	}
	if len(p.Blocked()) > 0 {
		e.mu.Unlock()
		return nil, ErrBlocked
	}
	if p.Brake != nil && !by.Released {
		e.mu.Unlock()
		return nil, &BrakeError{p.Brake.Msg}
	}
	by.Who = rules.From(ctx)
	by.OK = slices.Concat(by.OK, rules.OKs(ctx)) // the run can start or go on without ctx
	if e.cfg.Rules.Current() != nil && p.Who != by.Who {
		e.mu.Unlock()
		return nil, fmt.Errorf("plan %q: %w", planID, ErrNotFound) // worked out for somebody else
	}
	e.mu.Unlock()
	var needs *NeedsOKError
	if err := e.mayStart(ctx, p, by.OK, by); err != nil && (until.IsZero() || !errors.As(err, &needs)) {
		return nil, err
	}
	e.mu.Lock()
	if e.plans[planID] != p {
		e.mu.Unlock()
		return nil, fmt.Errorf("plan %q: %w", planID, ErrNotFound)
	}
	if at.IsZero() && e.cfg.Given == nil {
		at = p.At
	}
	later := at.After(now.Add(time.Minute)) || !until.IsZero()
	if !later && e.cfg.Made == nil && e.cfg.Store != nil && p.MakesPasswords() {
		later, at = true, now
	}
	switch {
	case later && e.cfg.Store == nil:
		e.mu.Unlock()
		return nil, ErrNoSchedule
	case later && len(p.Passwords)+len(p.MessagePasswords) > 0:
		e.mu.Unlock()
		return nil, ErrPassword
	}
	delete(e.plans, planID)
	r := &Run{ID: newID(), Plan: p, By: by, State: RunRunning}
	if g := e.cfg.Given; g != nil {
		r.ID = g.ID
	}
	if strings.HasPrefix(p.Task, PrefixWritten) || e.cfg.Given != nil {
		changes, _ := p.Changes()
		r.ReadOnly = changes == 0
	}
	if later {
		r.State, r.At = RunScheduled, at
	}
	if !until.IsZero() {
		r.State, r.AskedUntil = RunAsked, until
	}
	for _, s := range p.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.State == "" {
					it.State = StatePending
				}
			}
		}
	}
	if !later {
		e.active[r.ID] = true
	}
	e.mu.Unlock()
	unhold := func() {}
	var err error
	if !later {
		unhold, err = e.hold(r.ID)
	}
	var b []byte
	if err == nil {
		b, err = json.Marshal(r)
	}
	if err == nil {
		err = e.save(r)
	}
	if err != nil {
		unhold()
		e.release(r.ID)
		return nil, err
	}
	if e.cfg.Given != nil {
		e.execute(context.WithoutCancel(ctx), r, false, unhold)
		return e.Get(r.ID)
	}
	e.Settled(p, by, r.ID)
	if later {
		var c Run
		return &c, json.Unmarshal(b, &c)
	}
	go e.execute(context.WithoutCancel(ctx), r, false, unhold)
	return e.Get(r.ID)
}

// Wait returns the run once no process is running its steps, or when ctx ends. A run that waits
// for its time or for a step's day is returned at once.
func (e *Engine) Wait(ctx context.Context, id string) (*Run, error) {
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		if !e.isActive(id) {
			r, err := e.Get(id)
			if err != nil || r.State != RunRunning && r.State != RunUndoing {
				return r, err
			}
			if !e.heldElsewhere(id) {
				// The process may have saved the run's last state just before it let go.
				return e.Get(id)
			}
		}
		select {
		case <-ctx.Done():
			return e.Get(id)
		case <-t.C:
		}
	}
}

// heldElsewhere says another process is running the run's steps.
func (e *Engine) heldElsewhere(id string) bool {
	unhold, err := e.hold(id)
	if err != nil {
		return errors.Is(err, ErrBusy)
	}
	unhold()
	return false
}

// WaitAll waits until this engine is running no run, or until ctx ends. The steps of a run stop
// when their process does, so a command calls it before it ends.
func (e *Engine) WaitAll(ctx context.Context) {
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		e.mu.Lock()
		n := len(e.active)
		e.mu.Unlock()
		if n == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Get returns a copy of a run as last saved.
func (e *Engine) Get(id string) (*Run, error) {
	e.mu.Lock()
	b := e.snaps[id]
	e.mu.Unlock()
	if b != nil {
		var r Run
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		return &r, nil
	}
	if e.cfg.Store == nil {
		return nil, fmt.Errorf("run %q: %w", id, ErrNotFound)
	}
	return e.cfg.Store.Load(id)
}

// Runs returns the runs, newest first, without those of the rows of lists and
// those that only send the person a message.
func (e *Engine) Runs() ([]*Run, error) {
	byID := map[string]*Run{}
	if e.cfg.Store != nil {
		stored, err := e.cfg.Store.List()
		if err != nil {
			return nil, err
		}
		for _, r := range stored {
			byID[r.ID] = r
		}
	}
	e.mu.Lock()
	ids := slices.Collect(maps.Keys(e.snaps))
	e.mu.Unlock()
	for _, id := range ids {
		if r, err := e.Get(id); err == nil && r.List == "" {
			byID[id] = r
		}
	}
	out := make([]*Run, 0, len(byID))
	for _, r := range byID {
		if r.By.Message {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Plan.Created.After(out[j].Plan.Created) })
	return out, nil
}

// save keeps the run. Only the goroutine that changes a run saves it.
func (e *Engine) save(r *Run) error {
	r.Beat = e.cfg.Now()
	if g := e.cfg.Given; g != nil && g.Progress != nil && r.Block == "" {
		g.Progress(r)
	}
	if r.Block != "" {
		return e.cfg.Store.saveThing(r, r.midChange())
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	e.mu.Lock()
	if e.cfg.Store == nil || e.active[r.ID] {
		e.snaps[r.ID] = b
	} else {
		delete(e.snaps, r.ID)
	}
	e.mu.Unlock()
	if e.cfg.Store == nil {
		return nil
	}
	return e.cfg.Store.Save(r)
}

// shownTitle is title, or nothing for a task an AI tool wrote: its words are not shown while it runs.
func shownTitle(task, title string) string {
	if strings.HasPrefix(task, PrefixWritten) {
		return ""
	}
	return title
}

// showTask shows the task among the work under way: kind is doing.Plan or doing.Task.
func (e *Engine) showTask(ctx context.Context, kind, title string, by By, scheduled bool) (context.Context, *doing.Job) {
	if e.cfg.Store == nil {
		return ctx, nil
	}
	return doing.Start(ctx, e.cfg.Store.State, e.taskWork(kind, title, by, scheduled))
}

func (e *Engine) taskWork(kind, title string, by By, scheduled bool) doing.Work {
	w := doing.Work{Kind: kind, Name: title, Tool: by.AITool, Automatic: by.Routine != "" || by.Tool == activity.RoutineTool}
	if w.Tool == "" && !w.Automatic && by.tool() != activity.ClientTool {
		w.Tool = by.Tool
	}
	if scheduled && !w.Automatic {
		w.Task = title
	}
	return w
}

// showRows is showTask for a list, which counts rows.
func (e *Engine) showRows(ctx context.Context, kind string, j *listJob) (context.Context, *doing.Job) {
	if e.cfg.Store == nil {
		return ctx, nil
	}
	j.mu.Lock()
	title, by := j.list.Title, j.list.By
	j.mu.Unlock()
	if kind == doing.Undo {
		by = By{} // a person undoes it, whoever started it
	}
	w := e.taskWork(kind, title, by, false)
	w.Rows = true
	return doing.Start(ctx, e.cfg.Store.State, w)
}

// execute runs the run's steps from where it stands, until it is over or waits. unhold lets go
// of the run's hold once its last state is saved.
func (e *Engine) execute(ctx context.Context, r *Run, scheduled bool, unhold func()) {
	defer func() {
		e.mu.Lock()
		delete(e.active, r.ID)
		if e.cfg.Store != nil {
			delete(e.snaps, r.ID)
		}
		e.mu.Unlock()
		e.doneMaking(r.ID)
		unhold()
		if f := e.ended.Load(); f != nil && r.List == "" {
			(*f)()
		}
	}()
	ctx = e.as(ctx, r)
	ctx, job := e.showTask(ctx, doing.Task, r.Plan.Title, r.By, scheduled)
	defer job.End()
	if r.Started.IsZero() {
		r.Started = e.cfg.Now()
	}
	r.State, r.Plan.store = RunRunning, e.cfg.Store
	if r.Plan.open == nil {
		r.Plan.open = newOpenTables(e.cfg.Store)
	}
	r.Plan.changing = slices.ContainsFunc(r.Plan.Systems, func(s *System) bool {
		return s.Things != nil && s.Things.Changes > 0 || slices.ContainsFunc(s.Steps, func(st *Step) bool { return st.Changes })
	})
	_ = e.save(r)
	g := e.handOf(ctx, r)
	paused := e.runStages(ctx, g, r)
	switch {
	case paused:
		r.State, r.Why = RunPaused, g.why
	case r.waits():
		r.State = RunWaiting
	case r.Lost:
		r.State = RunFailed
	default:
		r.State = RunDone
	}
	if r.State != RunWaiting && !paused {
		r.Plan.dropTables()
		r.Finished = e.cfg.Now()
		r.forgetPasswords()
	}
	if r.Plan.HasBlock() {
		e.cfg.Store.clearStop(r.ID)
	}
	if e.cfg.Given == nil {
		e.keepSeen(r.Plan)
	}
	if err := e.save(r); err != nil {
		e.cfg.Log.Warn("a task run could not be saved", "run", r.ID, "err", err)
	}
	e.tellEnded(ctx, r, false)
	if e.cfg.Finished != nil && r.List == "" && !r.By.Message && (scheduled && !paused || r.Failed() || r.Why != nil) {
		e.cfg.Finished(r)
	}
}

// tellEnded tells Config.Ended of a run that is over. A row of a list and a thing of a block are part
// of a run that is told of itself.
func (e *Engine) tellEnded(ctx context.Context, r *Run, undone bool) {
	if e.cfg.Ended != nil && r.Over() && r.List == "" && r.Block == "" {
		who, _ := ctx.Value(undoKey{}).([2]string)
		e.cfg.Ended(r, undone, who[0])
	}
}

// Undone counts the changes of the run that were taken back.
func (r *Run) Undone() int {
	n := 0
	for _, s := range r.Plan.Systems {
		if s.Things != nil {
			n += s.Things.Counts[ThingUndone]
			continue
		}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if st.Changes && it.State == StateUndone {
					n++
				}
			}
		}
	}
	return n
}

// runStages runs the steps of the plan that are left, and keeps in r.Lost whether one failed. It
// reports whether the run stopped inside a block, with things left.
func (e *Engine) runStages(ctx context.Context, g *hand, r *Run) (paused bool) {
	// A step that failed stops the later steps of its own system only: turning someone's account
	// off in one system must not depend on another system.
	failed := false
	stage, stopped := "", false
	for _, s := range r.Plan.Systems {
		if e.stopping() {
			return true
		}
		if s.Stage != stage {
			// In an own task, a step that failed ends the task: no later step starts.
			stage, stopped = s.Stage, failed
		}
		if s.LeftOut != nil || s.Off {
			continue
		}
		if stopped {
			if s.isBlock() && s.Next == 0 {
				e.leaveThings(g, s)
			}
			for _, st := range s.Steps[min(s.Next, len(s.Steps)):] {
				e.skip(st)
			}
			s.Next = len(s.Steps)
			continue
		}
		doing.Current(ctx).Step(s.Conn, shownTitle(r.Plan.Task, s.StageTitle), 0, 0)
		s.now = r.Plan.Created
		if s.isBlock() {
			// A thing that failed stops neither the others nor the steps after the block.
			half, lost := e.runBlock(ctx, g, r, s)
			r.Lost = r.Lost || lost
			if half {
				return true
			}
			failed = failed || lost && s.Things == nil
			continue
		}
		if s.Model != nil {
			s.Next = len(s.Steps) // the answer is that of the check
			continue
		}
		if s.List != nil || s.Watch {
			failed = e.runListStep(r, s) || failed
			continue
		}
		if s.conn.C == nil {
			if err := e.attach(ctx, s); err != nil {
				e.stopSystem(s, i18n.F("%s is no longer set up on this computer.", i18n.V(s.Conn)))
				failed = true
				continue
			}
		}
		if s.Later {
			if ready, f := e.runLater(ctx, r, s); !ready {
				failed = failed || f
				_ = e.save(r)
				continue
			}
		}
		if e.runSystem(ctx, r, s) {
			failed = true
		}
		if e.stopping() && s.Next < len(s.Steps) {
			return true
		}
	}
	r.Lost = r.Lost || failed
	return false
}

// attach finds a stored run's connection again.
func (e *Engine) attach(ctx context.Context, s *System) error {
	cs, err := e.conns(ctx)
	if err != nil {
		return err
	}
	for _, c := range cs {
		if c.Name == s.Conn && c.Connector == s.Connector {
			s.conn = c
			return nil
		}
	}
	return ErrNotFound
}

// steps are the steps the system runs, as they were planned.
func (s *System) steps() []contract.Step { return s.Spec.Steps }

// runSystem runs the system's steps from s.Next, up to one that waits for its day. It reports
// whether a step of the system failed, now or before the wait.
func (e *Engine) runSystem(ctx context.Context, r *Run, s *System) (failed bool) {
	specs := s.steps()
	results := map[string]any{}
	for i := 0; i < s.Next && i < len(s.Steps); i++ {
		results[s.Steps[i].Key] = doneResult(specs, s.Steps[i])
		failed = failed || s.Steps[i].State == StateFailed
	}
	for i := s.Next; i < len(s.Steps); i++ {
		if e.stopping() {
			return failed
		}
		st := s.Steps[i]
		doing.Current(ctx).TaskStep(s.Conn, shownTitle(r.Plan.Task, st.Title), i+1, len(s.Steps), s.conn.Module())
		cs, ok := specOf(specs, st.Key)
		if !ok {
			e.stopSystem(s, i18n.F("The task changed since it was planned."))
			return true
		}
		switch {
		case !st.On || st.Skipped:
			e.skip(st)
		case failed && !cs.AfterFailure:
			e.skip(st)
		case st.State == StateRead:
			// It ran when the task was planned.
		default:
			if cs.WaitDays > 0 {
				due := r.Started.AddDate(0, 0, cs.WaitDays)
				if e.cfg.Now().Before(due) {
					st.State = StateWaiting
					st.Items = []*Item{{ID: st.ID, State: StateWaiting, Due: due}}
					s.Next = i
					_ = e.save(r)
					return failed
				}
				st.Items = nil
				st.Later = true
			}
			if e.runStep(ctx, r, s, st, cs, results) {
				failed = true
			}
			if e.stopping() && slices.ContainsFunc(st.Items, func(it *Item) bool { return it.State == StatePending }) {
				return failed
			}
		}
		results[st.Key] = doneResult(specs, st)
		s.Next = i + 1
		_ = e.save(r)
	}
	return failed
}

func specOf(specs []contract.Step, key string) (contract.Step, bool) {
	for _, s := range specs {
		if s.Key == key {
			return s, true
		}
	}
	return contract.Step{}, false
}

func (e *Engine) skip(st *Step) {
	st.State = StateSkipped
	for _, it := range st.Items {
		it.State = StateSkipped
	}
}

// doneResult is steps.<key> for a step that is over.
func doneResult(specs []contract.Step, st *Step) map[string]any {
	cs, _ := specOf(specs, st.Key)
	var outs []any
	ran, ok := false, len(st.Items) > 0
	for _, it := range st.Items {
		switch it.State {
		case StateDone, StateRead:
			ran = true
			outs = append(outs, it.Out)
		case StateFailed:
			ran, ok = true, false
			outs = append(outs, it.Out)
		default:
			ok = false
		}
	}
	return stepResult(cs, ok && ran, ran, outs)
}

// UnapprovedChangeMsg tells the caller how to request a fresh check and approval.
func UnapprovedChangeMsg() i18n.Msg {
	return i18n.F("This step needs a change that was not approved. Run the job again.")
}

// runStep runs one step's items and reports whether it failed.
func (e *Engine) runStep(ctx context.Context, r *Run, s *System, st *Step, cs contract.Step, results map[string]any) bool {
	vars := s.vars(results, nil)
	if st.Later && !st.Begun {
		if cs.When != "" {
			ok, err := connector.EvalTask(cs.When, vars)
			if err != nil {
				st.State = StateFailed
				st.Items = []*Item{{ID: st.ID, State: StateFailed, Note: note(i18n.F("This step could not be worked out: %s", i18n.V(err.Error())))}}
				return true
			}
			if ok != true {
				e.skip(st)
				return false
			}
		}
		items, err := e.items(st, cs, vars)
		if err != nil {
			st.State = StateFailed
			st.Items = []*Item{{ID: st.ID, State: StateFailed, Note: note(i18n.F("This step could not be worked out: %s", i18n.V(err.Error())))}}
			return true
		}
		for _, it := range items {
			it.State = StatePending
			it.Names = e.namesFor(ctx, r.Plan, s, cs, it.Item, it.Input)
		}
		st.Items = items
		if e.cfg.Given != nil {
			st.Begun = true
		}
	}
	if len(st.Items) == 0 {
		st.State = StateDone
		return false
	}
	failed := false
	for _, it := range st.Items {
		if e.stopping() {
			return failed
		}
		if it.State != StatePending {
			failed = failed || it.State == StateFailed
			continue
		}
		if it.Same {
			// An earlier step, or someone else, may have changed it since the plan was made.
			e.look(ctx, r.Plan, s, st, cs, it)
			it.Same = already(it)
		}
		if it.Same && !readsOut(s.steps(), st.Key) && !r.Plan.takesOut(s) {
			it.State, it.Ended = StateDone, e.cfg.Now()
			it.Unchanged, it.Note = true, note(i18n.F("Nothing changed: it was already so."))
			continue
		}
		if r.ReadOnly && st.Changes {
			it.State, it.Ended, it.Note = StateFailed, e.cfg.Now(), note(UnapprovedChangeMsg())
			failed = true
			continue
		}
		if hasRedacted(it.Input) {
			it.State, it.Note = StateFailed, note(i18n.F("The password is no longer kept on this computer: run the task again."))
			failed = true
			continue
		}
		it.State, it.Started = StateRunning, e.cfg.Now()
		if err := e.save(r); err != nil && st.Changes {
			// Without a record nobody could tell later that the change was made.
			it.State, it.Ended = StateFailed, e.cfg.Now()
			it.Note = note(i18n.F("Not done: this computer could not keep a record of the run first (%s).", i18n.V(err.Error())))
			failed = true
			continue
		}
		in, pw := e.sent(r, s, cs, it.Input)
		out, msg := any(nil), ""
		if st.Changes && s.Holds != "" {
			it.Ended = e.cfg.Now()
			if id, err := e.keepMessage(r, s, st, it, in, pw); err != nil {
				it.State, it.Note, failed = StateFailed, msgOf(err), true
			} else {
				it.State, it.Held, it.Unchanged, it.Note = StateDone, id, true, note(i18n.F("Kept until you say it can be sent."))
			}
			continue
		}
		if st.Changes {
			out, msg = e.call(ctx, s, in, st.Action, false, r.info(it.ID, r.By))
		} else {
			out, msg = e.readItem(ctx, s, st.Action, in, r.info(it.ID, r.By))
		}
		if pw != "" {
			out, msg = unmade(out, pw), unmade(msg, pw).(string)
		}
		it.Out, it.Ended = out, e.cfg.Now()
		if msg != "" {
			it.State, it.Message = StateFailed, msg
			failed = true
			continue
		}
		it.State = StateDone
		if pw != "" {
			e.made(r, s, out, pw)
		}
		if cs.Expect != "" {
			v, err := connector.EvalTask(cs.Expect, s.vars(results, map[string]any{"out": out, "item": it.Item}))
			if err != nil || v != true {
				it.State, it.Note = StateFailed, note(i18n.F("The check did not pass."))
				failed = true
			}
		}
		if st.Changes {
			if it.State == StateDone && (it.Same || saysUnchanged(out)) {
				// The system already was as asked: there is nothing to undo, and undoing the
				// task must leave it as it was before.
				it.Unchanged, it.Note = true, note(i18n.F("Nothing changed: it was already so."))
				continue
			}
			if e.cfg.Changed != nil {
				e.cfg.Changed(s.Conn)
			}
			it.UndoAction, it.UndoInput = undoFor(s, cs, it)
		} else {
			it.Shown = shown(ctx, cs, s, results, it, e)
		}
	}
	st.State = StateDone
	if failed {
		st.State = StateFailed
	}
	return failed
}

// readsOut says a step's expression reads what step key gave.
func readsOut(specs []contract.Step, key string) bool {
	reads := regexp.MustCompile(`steps\.` + regexp.QuoteMeta(key) + `\b(\.out\b|[^.])|steps\.` + regexp.QuoteMeta(key) + `$`)
	return slices.ContainsFunc(specs, func(cs contract.Step) bool {
		if cs.Key == key {
			return false
		}
		for _, expr := range cs.Exprs() {
			if reads.MatchString(expr) {
				return true
			}
		}
		return false
	})
}

// takesOut says a later step of an own task takes a detail or a list from what s gives.
func (p *Plan) takesOut(s *System) bool {
	return s.Stage != "" && slices.ContainsFunc(p.Systems, func(x *System) bool { return x.TakesFrom(s.Stage) })
}

// saysUnchanged says an action's output reports that it changed nothing: "changed" is false.
func saysUnchanged(out any) bool {
	m, ok := out.(map[string]any)
	return ok && m["changed"] == false
}

// undoFor is the action and input that undo an item that ran: the step's undo, or the undo its
// action declares. Their input is built from the step's input, out and before when they say how,
// or else is the input the step sent.
func undoFor(s *System, cs contract.Step, it *Item) (string, map[string]any) {
	m := s.conn.Module()
	if m == nil {
		return "", nil
	}
	build := func(action string, exprs map[string]string) (string, map[string]any) {
		if len(exprs) == 0 {
			return action, it.Input
		}
		vars := map[string]any{"input": it.Input, "out": it.Out, "before": it.Before, "steps": map[string]any{},
			"conn": settings(s.conn), "item": it.Item, "now": s.now.Format(time.RFC3339)}
		in, err := evalInput(exprs, vars)
		if err != nil {
			return "", nil
		}
		return action, in
	}
	if cs.Undo != nil {
		return build(cs.Undo.Action, cs.Undo.Input)
	}
	if a := m.Actions[cs.Action]; a != nil && a.Undo.Action != "" {
		return build(a.Undo.Action, a.Undo.Input)
	}
	return "", nil
}

// undoInput is the input an undo sends: the recorded one, without the fields whose password the
// run no longer keeps when the undo action's schema does not take them.
func undoInput(s *System, it *Item) map[string]any {
	in := it.UndoInput
	if !hasRedacted(in) && !hasMade(in) || s.conn.Module() == nil {
		return in
	}
	a := s.conn.Module().Actions[it.UndoAction]
	if a == nil {
		return in
	}
	props, ok := a.InputSchema["properties"].(map[string]any)
	if !ok {
		return in
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if _, takes := props[k]; takes || !hasRedacted(v) && !hasMade(v) {
			out[k] = v
		}
	}
	return out
}

func (e *Engine) stopSystem(s *System, why i18n.Msg) {
	for _, st := range s.Steps[min(s.Next, len(s.Steps)):] {
		for _, it := range st.Items {
			if it.State == StatePending || it.State == StateWaiting || it.State == StateRunning {
				it.State, it.Note = StateCancelled, note(why)
			}
		}
		if st.State == "" || st.State == StateWaiting {
			st.State = StateCancelled
		}
	}
	s.Next = len(s.Steps)
}

func (e *Engine) cancelWaiting(r *Run) {
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			if st.State == StateWaiting {
				st.State = StateCancelled
				for _, it := range st.Items {
					it.State = StateCancelled
				}
			}
		}
	}
}

// Cancel stops a run that has not started yet, or the steps a run still waits to run.
func (e *Engine) Cancel(ctx context.Context, id string) (*Run, error) {
	if !e.claim(id) {
		return nil, ErrRunning
	}
	defer e.release(id)
	r, done, err := e.pending(id)
	switch {
	case errors.Is(err, ErrRunning):
		return nil, ErrNotPending
	case errors.Is(err, ErrBusy):
		return nil, ErrRunning
	case err != nil:
		return nil, err
	}
	defer done()
	if r.State == RunPaused {
		return r, e.endPaused(ctx, r)
	}
	if r.State != RunScheduled && r.State != RunAsked && r.State != RunWaiting {
		return nil, ErrNotPending
	}
	e.cancel(ctx, r)
	err = e.save(r)
	e.tellEnded(ctx, r, false)
	return r, err
}

// cancel ends a run that waits, before what it waits for.
func (e *Engine) cancel(ctx context.Context, r *Run) {
	if r.Plan.HasBlock() {
		e.endBlocks(ctx, r)
	}
	e.cancelWaiting(r)
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.State == StatePending {
					it.State = StateCancelled
				}
			}
		}
	}
	r.State, r.Finished = RunCancelled, e.cfg.Now()
	r.forgetPasswords()
}

// UndoStep is one step an undo takes back, with what it does.
type UndoStep struct {
	ID string `json:"id"`
	// For is who the step was for, in a run for several people.
	For     *For              `json:"for,omitempty"`
	Conn    string            `json:"conn"`
	Title   string            `json:"title"`
	Preview *approval.Preview `json:"preview,omitempty"`
	OK      bool              `json:"ok"`
	Message string            `json:"message,omitempty"`
	Note    *i18n.Msg         `json:"note,omitempty"`
}

func note(m i18n.Msg) *i18n.Msg { return &m }

// Undo takes back the done steps of the run that can be undone, newest first: those named in
// ids (step or item ids), or all of them. The steps the run still waits to run are cancelled.
// With preview set it only shows what each undo does.
func (e *Engine) Undo(ctx context.Context, id string, ids []string, previewOnly bool) ([]UndoStep, *Run, error) {
	if len(ids) == 0 && !previewOnly {
		if r, err := e.Get(id); err == nil && r.State != RunScheduled && r.State != RunAsked && len(r.Plan.Blocks()) > 0 {
			return e.undoBlocks(ctx, id)
		}
	}
	if !e.claim(id) {
		return nil, nil, ErrRunning
	}
	defer e.release(id)
	var r *Run
	var err error
	if previewOnly {
		r, err = e.Get(id)
	} else {
		var done func()
		r, done, err = e.pending(id)
		if err == nil {
			defer done()
		}
		if errors.Is(err, ErrBusy) {
			err = ErrRunning
		}
	}
	if err != nil {
		return nil, nil, err
	}
	steps, r, err := e.undoRun(ctx, r, ids, previewOnly)
	if !previewOnly && r != nil {
		e.tellEnded(ctx, r, true)
	}
	return steps, r, err
}

// undoRun is Undo on a run nothing else works on.
func (e *Engine) undoRun(ctx context.Context, r *Run, ids []string, previewOnly bool) ([]UndoStep, *Run, error) {
	if !r.Finished.IsZero() && e.cfg.Now().Sub(r.Finished) > UndoFor {
		return nil, nil, ErrTooLate
	}
	if !previewOnly {
		var job *doing.Job
		ctx, job = e.showTask(ctx, doing.Undo, r.Plan.Title, By{}, false)
		defer job.End()
	}
	type todo struct {
		s  *System
		st *Step
		it *Item
	}
	var list []todo
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.State == StateDone && it.UndoAction != "" && isNamed(ids, st, it) {
					list = append(list, todo{s, st, it})
				}
			}
		}
	}
	slices.Reverse(list)
	sort.SliceStable(list, func(i, j int) bool { return list[i].it.Ended.After(list[j].it.Ended) })
	var out []UndoStep
	for _, t := range list {
		if e.stopping() {
			break
		}
		if t.s.conn.C == nil {
			if err := e.attach(ctx, t.s); err != nil {
				out = append(out, UndoStep{ID: t.it.ID, For: t.s.For, Conn: t.s.Conn, Title: t.st.Title,
					Note: note(i18n.F("%s is no longer set up on this computer.", i18n.V(t.s.Conn)))})
				continue
			}
		}
		u := UndoStep{ID: t.it.ID, For: t.s.For, Conn: t.s.Conn, Title: t.st.Title}
		in := undoInput(t.s, t.it)
		if hasRedacted(in) || hasMade(in) {
			// The undo needs a password the run no longer keeps.
			u.Note = note(i18n.F("This step needs a password to be undone. Undo it in the system itself."))
			out = append(out, u)
			continue
		}
		if previewOnly {
			cs, _ := specOf(t.s.steps(), t.st.Key)
			names := e.undoNames(ctx, r.Plan, t.s, cs, t.it, in)
			title := ""
			if a := t.s.action(t.it.UndoAction); a != nil {
				title = a.Title
			}
			plan := preview.For(preview.Change{Connector: t.s.conn.C, Connection: t.s.Conn, Action: t.it.UndoAction, Title: title,
				Input: in, Names: names, Name: namesIn(snapOf(e.searcher(ctx), t.s.conn))})
			var before map[string]any
			failed := false
			if plan.Read != "" {
				before, failed = preview.ReadBefore(rules.UndoOf(ctx, t.st.Action), preview.RunFunc(e.read), t.s.conn.C, &t.s.conn.Connection, plan.Read, plan.ReadInput, "task-preview-"+newID())
			}
			u.Preview, u.OK = plan.Make(before, failed, e.cfg.Now(), nil), true
			out = append(out, u)
			continue
		}
		by := r.By
		who, _ := ctx.Value(undoKey{}).([2]string)
		by.App, by.AppKey = who[0], who[1]
		info := r.info(t.it.ID, by)
		info.undo = true
		unsure := false
		if e.cfg.Given != nil {
			// Saved as unknown first: when the reply is lost, the change is never sent twice.
			info.unsure = &unsure
			t.it.State, t.it.Note = StateStopped, undoUnsure(t.s)
			if err := e.save(r); err != nil {
				t.it.State, t.it.Note = StateDone, nil
				return out, r, err
			}
		}
		_, msg := e.call(rules.UndoOf(ctx, t.st.Action), t.s, in, t.it.UndoAction, false, info)
		u.OK, u.Message = msg == "", msg
		if e.cfg.Given != nil && !unsure {
			t.it.State, t.it.Note, t.it.Message = StateDone, nil, msg
		}
		if u.OK {
			t.it.State = StateUndone
			if hasMade(t.it.Input) {
				e.cfg.Made.forget(r.ID, t.s.Conn)
			}
			if e.cfg.Changed != nil {
				e.cfg.Changed(t.s.Conn)
			}
		}
		out = append(out, u)
	}
	if previewOnly {
		for _, s := range slices.Backward(r.Plan.Systems) {
			if b := s.Things; b != nil && len(ids) == 0 && (b.Undo == "yes" || b.Undo == "part") {
				out = append(out, UndoStep{ID: s.Steps[0].ID, Conn: strings.Join(b.Conns, ", "), Title: s.Spec.Title, OK: true,
					Note: note(i18n.F("What it changed for each thing, %s changes in all.", i18n.V(plainText(float64(b.Changes)))))})
			}
		}
		return out, r, nil
	}
	if len(ids) == 0 && (r.State == RunWaiting || r.State == RunScheduled || r.State == RunAsked) {
		e.cancelWaiting(r)
		r.State, r.Finished = RunCancelled, e.cfg.Now()
	}
	if !slices.ContainsFunc(r.Plan.Systems, func(s *System) bool {
		return slices.ContainsFunc(s.Steps, func(st *Step) bool {
			return slices.ContainsFunc(st.Items, func(it *Item) bool { return it.State == StateDone && st.Changes && !it.Unchanged })
		})
	}) && r.Over() {
		r.State = RunUndone
	}
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			if st.Changes && slices.ContainsFunc(st.Items, func(it *Item) bool { return it.State == StateUndone }) &&
				!slices.ContainsFunc(st.Items, func(it *Item) bool { return it.State != StateUndone && !it.Unchanged }) {
				st.State = StateUndone
			}
		}
	}
	return out, r, e.save(r)
}

// Stays lists the changes the run made that an undo leaves in place, because nothing undoes them:
// those of the steps or items named in ids, or all of them.
func (r *Run) Stays(ids []string) []UndoStep {
	var out []UndoStep
	for _, s := range r.Plan.Systems {
		if b := s.Things; b != nil && len(ids) == 0 && (b.Undo == "no" || b.Undo == "part") {
			out = append(out, UndoStep{ID: s.Steps[0].ID, Conn: strings.Join(b.Conns, ", "), Title: s.Spec.Title})
		}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if st.Changes && it.State == StateDone && !it.Unchanged && it.UndoAction == "" && isNamed(ids, st, it) {
					out = append(out, UndoStep{ID: it.ID, For: s.For, Conn: s.Conn, Title: st.Title, Preview: it.Preview})
				}
			}
		}
	}
	return out
}

// isNamed says ids names the step or its item, or is empty and so means every one.
func isNamed(ids []string, st *Step, it *Item) bool {
	return len(ids) == 0 || slices.Contains(ids, it.ID) || slices.Contains(ids, st.ID)
}

// CanUndo says the item ran and can be undone.
func (it *Item) CanUndo() bool { return it.State == StateDone && it.UndoAction != "" }

// Due starts the scheduled runs whose time has come and the steps whose wait is over, marks as
// stopped the runs and lists a process stopped running, and removes those older than UndoFor. Only
// one process does it at a time.
func (e *Engine) Due(ctx context.Context) error {
	if e.cfg.Store == nil {
		return nil
	}
	unlock, err := e.cfg.Store.Lock(0)
	if err != nil {
		if errors.Is(err, ErrBusy) {
			return nil
		}
		return err
	}
	defer unlock()
	runs, err := e.cfg.Store.List()
	if err != nil {
		return err
	}
	now := e.cfg.Now()
	used, tables := map[string]bool{}, map[string]bool{}
	for _, r := range runs {
		if !r.Over() {
			for _, id := range r.Plan.tableIDs() {
				tables[id] = true
			}
		}
		for _, b := range r.Plan.Blocks() {
			used[b.Things.ID] = true
		}
		if !e.claim(r.ID) {
			continue
		}
		switch {
		case r.State == RunScheduled && !now.Before(r.At) && e.cfg.Made == nil && now.Sub(r.At) < leaveMade && r.Plan.MakesPasswords():
			// An engine that can show its passwords may still start it.
		case r.State == RunScheduled && !now.Before(r.At):
			r.Late = now.Sub(r.At) > 5*time.Minute
			e.begin(ctx, r)
			continue
		case r.State == RunAsked && !now.Before(r.AskedUntil):
			e.notAllowed(ctx, r, i18n.F("Nobody gave the OK for it in time, so nothing was changed."))
			_ = e.save(r)
		case r.State == RunWaiting && waitOver(r, now):
			e.begin(ctx, r)
			continue
		case (r.State == RunRunning || r.State == RunUndoing) && r.Plan.HasBlock():
			if now.Sub(r.Beat) > blockStale && e.goOnIfGone(ctx, r.ID) {
				continue
			}
		case r.State == RunPaused && now.Sub(r.Started) > GoOnFor:
			_ = e.endPaused(ctx, r)
		case r.State == RunRunning && now.Sub(r.Beat) > stale:
			e.release(r.ID)
			e.stopIfGone(r.ID)
		case r.Over() && !r.Finished.IsZero() && now.Sub(r.Finished) > UndoFor:
			e.cfg.Store.dropBlocks(r.Plan)
			_ = e.cfg.Store.Delete(r.ID)
		}
		e.release(r.ID)
	}
	e.cfg.Store.dropOldChecks(used, now)
	e.cfg.Store.dropOldTables(tables, now)
	e.cfg.Store.dropOldNotes(now)
	e.dropOldHeld(now)
	e.dropOldVersions(now)
	e.cfg.Store.dropOldBeside(now)
	return e.dueLists(now)
}

// begin starts a run Due claimed. It is held and saved as running before Due lets go of its
// lock, so another process does not start it too or take it as stopped.
func (e *Engine) begin(ctx context.Context, r *Run) {
	unhold, err := e.hold(r.ID)
	if err != nil {
		e.release(r.ID)
		return
	}
	if r.Started.IsZero() {
		if err := e.mayStart(e.as(ctx, r), r.Plan, r.By.OK, r.By); err != nil {
			r.Why = whyNotStarted(err)
			e.stopped(r)
			if e.cfg.Finished != nil {
				e.cfg.Finished(r)
			}
			unhold()
			e.release(r.ID)
			return
		}
	}
	r.State = RunRunning
	if err := e.save(r); err != nil {
		unhold()
		e.release(r.ID)
		return
	}
	go e.execute(context.WithoutCancel(ctx), r, true, unhold)
}

// stopIfGone marks a run saved as running as stopped when no process holds it any more. A run
// whose step takes long is held by its process and left alone, however old its last save.
func (e *Engine) stopIfGone(id string) {
	unhold, err := e.cfg.Store.Hold(id)
	if err != nil {
		return
	}
	defer unhold()
	// The process may have saved the run's last state just before it let go.
	r, err := e.cfg.Store.Load(id)
	if err != nil || r.State != RunRunning {
		return
	}
	e.stopped(r)
}

func waitOver(r *Run, now time.Time) bool {
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.State == StateWaiting && !now.Before(it.Due) {
					return true
				}
			}
		}
	}
	return false
}

// stopped marks a run whose process stopped: a change that started is never run again, and the
// person is asked to check it in its system.
func (e *Engine) stopped(r *Run) {
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				switch it.State {
				case StateRunning:
					it.State = StateStopped
					it.Note = note(i18n.F("incentru stopped while this step ran: check it in %s.", i18n.V(s.Conn)))
				case StatePending, StateWaiting:
					it.State = StateCancelled
				}
			}
		}
	}
	r.State, r.Finished = RunStopped, e.cfg.Now()
	r.forgetPasswords()
	_ = e.save(r)
	e.tellEnded(context.Background(), r, false)
}

// forgetPasswords removes the password inputs from a run that is over.
func (r *Run) forgetPasswords() {
	r.Plan.MessagePasswords = append(r.Plan.MessagePasswords, r.messageSecrets()...)
	if len(r.Plan.Passwords) == 0 && len(r.Plan.MessagePasswords) == 0 {
		return
	}
	if r.Block != "" {
		r.Plan.Inputs = nil // the answers are with the whole run
	}
	values := r.passwords()
	for _, k := range r.Plan.Passwords {
		delete(r.Plan.Inputs, k)
		for _, s := range r.Plan.Systems {
			delete(s.Bound, k)
		}
	}
	r.Plan.redactValues(values)
	if r.Thing != nil {
		r.Thing.Real, r.Thing.Seen = redact(r.Thing.Real, values), redact(r.Thing.Seen, values)
	}
	r.Plan.Passwords, r.Plan.MessagePasswords = nil, nil
}

// redactValues replaces the values wherever the plan holds what a person typed or a step
// worked out: its inputs, titles and items.
func (p *Plan) redactValues(values []string) {
	if len(values) == 0 {
		return
	}
	p.Title = redactString(p.Title, values)
	for k, v := range p.Inputs {
		p.Inputs[k] = redact(v, values)
	}
	for _, s := range p.Systems {
		for k, v := range s.Bound {
			s.Bound[k] = redact(v, values)
		}
		for k, v := range s.Known {
			s.Known[k] = redact(v, values)
		}
		for k, a := range s.Answers {
			a.Value = redact(a.Value, values)
			s.Answers[k] = a
		}
		for _, st := range s.Steps {
			st.Title = redactString(st.Title, values)
			for i, it := range st.Items {
				st.Items[i] = it.redacted(values)
			}
		}
	}
}

// itemFrame are the item fields incentru itself sets, which never hold a value.
var itemFrame = []string{"id", "state", "due", "started", "ended", "undo_action", "unchanged"}

// hidePreview takes the values out of the item's preview.
func (it *Item) hidePreview(values []string) {
	if it.Preview == nil {
		return
	}
	b, _ := json.Marshal(it.Preview)
	var v any
	_ = json.Unmarshal(b, &v)
	b, _ = json.Marshal(redact(v, values))
	_ = json.Unmarshal(b, it.Preview)
}

// redacted returns the item with the values replaced in everything but its frame.
func (it *Item) redacted(values []string) *Item {
	b, err := json.Marshal(it)
	if err != nil {
		return it
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return it
	}
	for k, v := range m {
		if !slices.Contains(itemFrame, k) {
			m[k] = redact(v, values)
		}
	}
	if b, err = json.Marshal(m); err != nil {
		return it
	}
	var clean Item
	if json.Unmarshal(b, &clean) != nil {
		return it
	}
	return &clean
}

func (r *Run) passwords() []string { return r.Plan.passwordValues() }

func (p *Plan) passwordValues() []string {
	var out []string
	for _, k := range p.Passwords {
		if s, ok := p.Inputs[k].(string); ok && s != "" {
			out = append(out, s)
		}
	}
	out = append(out, p.MessagePasswords...)
	// The longest first, so that no part of one is left where a shorter one was inside it.
	slices.SortFunc(out, func(a, b string) int { return len(b) - len(a) })
	return out
}

// Redacted stands for a password a run no longer keeps.
const Redacted = "(password)"

// redact replaces each of values with Redacted wherever it appears in a string v holds, such
// as a password built into a URL. Map keys are kept.
func redact(v any, values []string) any {
	switch x := v.(type) {
	case string:
		return redactString(x, values)
	case map[string]any:
		if x == nil {
			return x
		}
		out := make(map[string]any, len(x))
		for k, y := range x {
			out[k] = redact(y, values)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = redact(y, values)
		}
		return out
	}
	return v
}

func redactString(s string, values []string) string {
	for _, v := range values {
		if v != "" {
			s = strings.ReplaceAll(s, v, Redacted)
		}
	}
	return redactCut(s, values)
}

// redactCut takes out the beginning of a value at the end of a text that was cut short.
func redactCut(s string, values []string) string {
	text, short := strings.CutSuffix(s, "…")
	if !short {
		return s
	}
	for _, v := range values {
		for end := len(v) - 1; end >= minCut; end-- {
			if utf8.RuneStart(v[end]) && strings.HasSuffix(text, v[:end]) {
				return strings.TrimSuffix(text, v[:end]) + Redacted + "…"
			}
		}
	}
	return s
}

// minCut is how many bytes of a value count as its beginning. Fewer are often there by chance.
const minCut = 3

// hasRedacted says a password was taken out somewhere in v.
func hasRedacted(v any) bool { return holds(v, Redacted) }

// holds says a text in v holds mark.
func holds(v any, mark string) bool {
	switch x := v.(type) {
	case string:
		return strings.Contains(x, mark)
	case map[string]any:
		for _, y := range x {
			if holds(y, mark) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(x, func(y any) bool { return holds(y, mark) })
	}
	return false
}

// Summary is "5 changes in 3 systems" in English; the Client says it in the person's language.
func (p *Plan) Summary() string { return p.SummaryMsg().English() }

// SummaryMsg is Summary in a form any language can be made from.
func (p *Plan) SummaryMsg() i18n.Msg {
	n, systems := p.Changes()
	if n == 0 {
		return i18n.F("No changes")
	}
	return i18n.F("%s in %s", i18n.P(n, "%d change", "%d changes"), i18n.P(systems, "%d system", "%d systems"))
}
