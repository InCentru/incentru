// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// ListsDir is the folder of the state folder lists are saved in.
const ListsDir = "lists"

// Loop runs Tick every minute, and soon after Kick or the computer waking, until ctx ends. It
// looks at the wall clock, which moves on while the computer sleeps.
func (e *Engine) Loop(ctx context.Context) {
	for {
		e.mu.Lock()
		due := e.cfg.Now().Round(0).Sub(e.last) >= time.Minute
		e.mu.Unlock()
		if due {
			e.nights(ctx)
			if err := e.Tick(ctx); err != nil && !errors.Is(err, ErrBusy) {
				e.cfg.Log.Warn("the routines could not run", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-e.kick:
			e.mu.Lock()
			e.last = time.Time{}
			e.mu.Unlock()
		case <-time.After(10 * time.Second):
		}
	}
}

// Kick makes Loop tick soon, such as after the person approved a change a routine asked for.
func (e *Engine) Kick() {
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

// Tick does what is due: the runs waiting for an OK that got one, the scheduled routines whose
// time came, the changes noticed, the checks due and the morning summary. Then it sends what
// there is to tell. A scheduled run missed while the computer slept runs once, late, with a
// note. Another incentru on the machine doing the same gives ErrBusy.
func (e *Engine) Tick(ctx context.Context) error {
	e.mu.Lock()
	e.last = e.cfg.Now().Round(0)
	e.mu.Unlock()
	if e.cfg.Env == nil || e.cfg.Tasks == nil {
		return nil
	}
	if err := e.st.ensure(); err != nil {
		return err
	}
	unlock, err := fileutil.TryLock(filepath.Join(e.st.dir, "due.lock"))
	if errors.Is(err, fileutil.ErrLocked) {
		return ErrBusy
	}
	if err != nil {
		return err
	}
	defer unlock()
	e.leftOnce.Do(e.endLeft)
	e.goOn(ctx)
	e.goOnParked(ctx)
	items, err := e.List()
	if err != nil {
		return err
	}
	st, err := e.st.state()
	if err != nil {
		return err
	}
	now := e.cfg.Now()
	oldest := now
	for _, it := range items {
		if s := st.of(it.ID); it.On && it.When.Change != nil && s.Cursor.Before(oldest) {
			oldest = s.Cursor
		}
	}
	v := e.view(rules.Itself(ctx), oldest)
	for _, it := range items {
		if !it.On || ctx.Err() != nil {
			continue
		}
		s := *st.of(it.ID)
		ctx, _ := e.owned(ctx, s.Owner)
		v := e.narrow(ctx, v)
		switch w := it.When; {
		case w.Schedule != nil:
			e.scheduled(ctx, it.Routine, s, now)
		case w.Change != nil:
			e.changed(ctx, it.Routine, s, v, now)
		case w.Found != nil:
			e.checkFound(ctx, it.Routine, s, v, now)
		}
	}
	ctx = rules.Itself(ctx)
	e.summary(ctx, v, now)
	e.askOutside(now)
	e.flush(ctx)
	return nil
}

func (e *Engine) setState(id string, f func(*state)) {
	if err := e.st.update(func(sf *stateFile) error {
		f(sf.of(id))
		return nil
	}); err != nil {
		e.cfg.Log.Warn("the routine's state cannot be written", "routine", id, "error", err)
	}
}

func (e *Engine) scheduled(ctx context.Context, r contract.Routine, s state, now time.Time) {
	sched := *r.When.Schedule
	if s.Next.IsZero() {
		from := s.Since
		if s.Last != "" || from.IsZero() {
			from = now
		}
		e.setState(r.ID, func(x *state) { x.Next = Next(sched, from) })
		if next := Next(sched, from); now.Before(next) {
			return
		}
		s.Next = Next(sched, from)
	}
	if now.Before(s.Next) {
		return
	}
	run := e.newRun(r, TriggerSchedule, now)
	run.Due = s.Next
	if now.Sub(s.Next) > Late {
		run.Late = true
		note := i18n.F("Ran at %s instead of %s because the computer was asleep or incentru was not running.",
			i18n.V(now.Format("15:04")), i18n.V(s.Next.Format("15:04")))
		run.Note = &note
	}
	e.setState(r.ID, func(x *state) { x.Next = Next(sched, now) })
	if e.long(ctx, r) {
		e.apart(ctx, r, run)
		return
	}
	e.execute(ctx, r, run, map[string]any{}, nil)
}

func (e *Engine) changed(ctx context.Context, r contract.Routine, s state, v *indexView, now time.Time) {
	c := r.When.Change
	var ws []watch
	if c.Watch != "" {
		for _, w := range e.resolve(ctx, []string{c.Watch}) {
			if w.w.Index != nil && len(w.w.Index.Changes) > 0 {
				ws = append(ws, w)
			}
		}
	}
	if len(ws) > 0 {
		ok := map[string]bool{}
		for _, w := range ws {
			ok[w.ref()] = true
		}
		e.looked(ctx, ok, now)
	}
	var hits []index.Event
	items := map[string]map[string]any{}
	cursor := s.Cursor
	for _, ev := range v.events {
		if !ev.Time.After(s.Cursor) {
			continue
		}
		if ev.Time.After(cursor) {
			cursor = ev.Time
		}
		item := v.eventItem(ev)
		ok := len(ws) > 0 && slices.ContainsFunc(ws, func(w watch) bool { return w.matches(ev, item, now.Format(time.RFC3339)) })
		if c.Watch == "" {
			ok = (len(c.Systems) == 0 || slices.Contains(c.Systems, ev.Conn) || slices.Contains(c.Systems, ev.ConnName)) &&
				(len(c.Kinds) == 0 || slices.Contains(c.Kinds, ev.Item.Kind)) &&
				(len(c.Changes) == 0 || slices.Contains(c.Changes, ev.Kind))
		}
		if ok && holds(r.If, e.vars(r, map[string]any{"event": eventMap(ev), "item": item}, now)) {
			hits = append(hits, ev)
			items[ev.ID] = item
		}
	}
	if v.latest.After(cursor) {
		cursor = v.latest // what the person may not see now doesn't start it later either
	}
	e.setState(r.ID, func(x *state) { x.Cursor = cursor })
	for i, ev := range hits {
		if i == maxChangeRuns {
			run := e.newRun(r, TriggerChange, now)
			note := i18n.F("%s more changes were noticed and not acted on one by one.", i18n.V(fmt.Sprint(len(hits)-maxChangeRuns)))
			run.Note, run.State = &note, StateNothing
			e.finishRun(run, nil)
			break
		}
		run := e.newRun(r, TriggerChange, now)
		e.execute(ctx, r, run, map[string]any{"event": eventMap(ev), "item": items[ev.ID]}, nil)
	}
}

func (e *Engine) checkFound(ctx context.Context, r contract.Routine, s state, v *indexView, now time.Time) {
	gap, _ := every(r.When.Found.Every)
	if !s.Next.IsZero() && now.Before(s.Next) {
		return
	}
	ws := e.resolve(ctx, r.When.Found.Watches)
	t := e.turn(s, ws, gap, now)
	e.setState(r.ID, func(x *state) { x.Next = now.Add(gap) })
	wv := e.view(ctx, s.Cursor)
	run := e.newRun(r, TriggerFound, now)
	fs, ok := e.checkAll(ctx, t.now, wv, run)
	e.setState(r.ID, func(x *state) { t.done(x, ok, now) })
	var fresh, over []found
	if tellsBack(r) {
		var lasting []found
		lasting, fs = splitLasting(fs)
		fresh, over = e.openAndOver(ctx, r, lasting, ok, t.rest, now)
	}
	var keys []string
	for _, f := range fs {
		isNew := false
		for _, k := range f.keys {
			if !slices.Contains(s.Seen, k) {
				isNew = true
			}
			keys = append(keys, k)
		}
		if isNew {
			fresh = append(fresh, f)
		}
	}
	e.setState(r.ID, func(x *state) {
		x.Seen = append(x.Seen, keys...)
		slices.Sort(x.Seen)
		x.Seen = slices.Compact(x.Seen)
		if len(x.Seen) > maxSeen {
			x.Seen = x.Seen[len(x.Seen)-maxSeen:]
		}
	})
	if len(fresh) > 0 {
		e.execute(ctx, r, run, map[string]any{}, fresh)
	}
	if e.tellOver(ctx, r, TriggerFound, over) == nil && run.State == "" && len(ok) > 0 {
		e.setState(r.ID, func(x *state) { x.note(Ran{At: now, State: StateNothing}) })
	}
}

// RunSoon is RunNow for somebody who does not wait: a run over many systems or clients goes on by
// itself, and is given while it runs.
func (e *Engine) RunSoon(ctx context.Context, id string) (*Run, error) {
	ctx = e.asOwner(ctx, id)
	it, err := e.Get(id)
	if err != nil || it.Problem != "" || e.cfg.Env == nil || !e.long(ctx, it.Routine) {
		return e.RunNow(ctx, id)
	}
	run := e.newRun(it.Routine, TriggerByHand, e.cfg.Now())
	if !e.apart(context.WithoutCancel(ctx), it.Routine, run) {
		return nil, ErrRunning
	}
	return e.Run(run.ID)
}

// RunNow runs a routine at once, by hand, whatever starts it otherwise.
func (e *Engine) RunNow(ctx context.Context, id string) (*Run, error) {
	ctx = e.asOwner(ctx, id)
	it, err := e.Get(id)
	if err != nil {
		return nil, err
	}
	if it.Problem != "" {
		return nil, errors.New(it.Problem)
	}
	if e.cfg.Env == nil {
		return nil, errors.New("routines need the local key")
	}
	now := e.cfg.Now()
	run := e.newRun(it.Routine, TriggerByHand, now)
	var pre, over []found
	if f := it.When.Found; f != nil {
		var ok map[string]bool
		pre, ok = e.check(ctx, f.Watches, e.view(ctx, now.Add(-24*time.Hour)), run)
		if tellsBack(it.Routine) {
			lasting, _ := splitLasting(pre)
			_, over = e.openAndOver(ctx, it.Routine, lasting, ok, nil, now)
		}
	}
	e.execute(ctx, it.Routine, run, map[string]any{}, pre)
	if back := e.tellOver(ctx, it.Routine, TriggerByHand, over); back != nil && len(pre) == 0 {
		run = back
	}
	e.sendSoon(func() { e.flush(ctx) })
	return e.Run(run.ID)
}

func (e *Engine) newRun(r contract.Routine, trigger string, now time.Time) *Run {
	return &Run{ID: newRunID(), Routine: r.ID, Name: r.Name, Trigger: trigger, Started: now}
}

func (e *Engine) by(r contract.Routine, run *Run) tasks.By {
	return tasks.By{Tool: activity.RoutineTool, Routine: r.Name, RoutineID: r.ID, RoutineRun: run.ID}
}

// vars are what the routine's expressions see.
func (e *Engine) vars(r contract.Routine, extra map[string]any, now time.Time) map[string]any {
	input := map[string]any{}
	for k, v := range r.Inputs {
		input[k] = v
	}
	v := map[string]any{"input": input, "now": now.Format(time.RFC3339), "found": []any{}}
	for k, x := range extra {
		v[k] = x
	}
	return v
}

func foundList(fs []found) []any {
	out := []any{}
	for _, f := range fs {
		items := make([]any, len(f.items))
		for i, it := range f.items {
			items[i] = it
		}
		out = append(out, map[string]any{"watch": f.Watch, "system": f.System, "count": f.Count, "says": f.Says,
			"items": items, "topic": f.Topic})
	}
	return out
}

// check runs the watches refs name. It also says, for each watch, whether it could run.
func (e *Engine) check(ctx context.Context, refs []string, v *indexView, run *Run) ([]found, map[string]bool) {
	return e.checkAll(ctx, e.resolve(ctx, refs), v, run)
}

// runWatches runs the watches, those that ask a system a few at a time. It gives what each found,
// what it looked at and why it could not run.
func (e *Engine) runWatches(ctx context.Context, ws []watch, v *indexView, by tasks.By) ([][]found, [][]looked, []error) {
	each, at, errs := make([][]found, len(ws)), make([][]looked, len(ws)), make([]error, len(ws))
	sem := make(chan struct{}, checkParallel)
	var wg sync.WaitGroup
	for i, w := range ws {
		if !w.asks() {
			each[i], at[i], errs[i] = e.runWatch(ctx, w, v, by)
			continue
		}
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			each[i], at[i], errs[i] = e.runWatch(ctx, w, v, by)
		})
	}
	wg.Wait()
	return each, at, errs
}

// checkAll runs the watches and keeps what they found and whether they could run.
func (e *Engine) checkAll(ctx context.Context, ws []watch, v *indexView, run *Run) ([]found, map[string]bool) {
	by := tasks.By{Tool: activity.RoutineTool, RoutineRun: run.ID, Routine: run.Name}
	each, counts, errs := e.runWatches(ctx, ws, v, by)
	var out []found
	ok := map[string]bool{}
	for i, w := range ws {
		fs, err := each[i], errs[i]
		ok[w.ref()] = err == nil
		if errors.Is(err, errNotWhole) {
			// What it did find counts, and what it no longer finds is not over.
			err = nil
		}
		if err != nil {
			e.cfg.Log.Warn("a watch could not run", "watch", w.ref(), "error", err)
			run.Did = append(run.Did, i18n.F("Could not check %s on %s.", i18n.M(w.w.Title), i18n.V(w.conn.Name)))
			continue
		}
		if run.Trigger == TriggerByHand && ok[w.ref()] && len(fs) == 0 {
			run.Quiet = append(run.Quiet, w.quiet(counts[i])...)
		}
		run.Worked = true
		out = append(out, fs...)
	}
	e.settle(ctx, out, ok, e.cfg.Now())
	e.looked(ctx, ok, e.cfg.Now())
	return out, ok
}

// execute runs the routine's Do from the first, or goes on from a waiting run.
func (e *Engine) execute(ctx context.Context, r contract.Routine, run *Run, extra map[string]any, pre []found) {
	vars := e.vars(r, extra, run.Started)
	fs := pre
	vars["found"] = foundList(fs)
	if run.Trigger != TriggerChange && r.If != "" && !holds(r.If, vars) {
		if run.Trigger == TriggerSchedule || run.Trigger == TriggerByHand {
			run.State = StateNothing
			e.finishRun(run, fs)
		}
		return
	}
	e.continueRun(ctx, r, run, vars, fs, 0)
}

func (e *Engine) continueRun(ctx context.Context, r contract.Routine, run *Run, vars map[string]any, fs []found, from int) {
	checked := false
	for i := from; i < len(r.Do); i++ {
		d := r.Do[i]
		switch {
		case d.Check != nil:
			checked = true
			more, _ := e.check(ctx, d.Check.Watches, e.view(ctx, run.Started.Add(-24*time.Hour)), run)
			fs = append(fs, more...)
			vars["found"] = foundList(fs)
		case d.Tell != nil:
			e.tell(ctx, r, run, *d.Tell, fs)
		case d.List != nil:
			e.saveList(ctx, r, run, *d.List, fs)
		case d.Review != nil:
			f, ok := e.review(ctx, run, *d.Review)
			if !ok {
				e.finishRun(run, fs)
				return
			}
			fs = append(fs, f...)
			vars["found"] = foundList(fs)
			if len(f) > 0 {
				e.tell(ctx, r, run, contract.DoTell{Here: true}, f)
			}
		case d.CheckUp != nil:
			checked = true
			f := e.checkUps(ctx, run, *d.CheckUp)
			fs = append(fs, f...)
			vars["found"] = foundList(fs)
			if len(f) > 0 {
				e.tell(ctx, r, run, contract.DoTell{Here: true}, f)
			}
		case d.Result != nil:
			if !e.result(ctx, r, run, *d.Result, vars, i, fs) {
				return
			}
		case d.Reports != nil:
			e.clientReports(ctx, r, run, *d.Reports)
		case d.Task != nil:
			if !e.task(ctx, r, run, *d.Task, vars, i, fs) {
				e.finishRun(run, fs)
				return
			}
		}
	}
	if run.State == "" {
		run.State = StateDone
		if checked && len(fs) == 0 && run.TaskRun == "" {
			run.State = StateNothing
		}
	}
	e.finishRun(run, fs)
}

// finishRun keeps the run and writes its activity entry.
func (e *Engine) finishRun(run *Run, fs []found) {
	run.Found = nil
	for _, f := range fs {
		run.Found = append(run.Found, f.Finding)
	}
	if run.State != StateWaiting {
		run.Finished = e.cfg.Now()
		run.Waiting = nil
	}
	if err := e.st.saveRun(run); err != nil {
		e.cfg.Log.Warn("the routine run cannot be kept", "error", err)
		return
	}
	n := 0
	for _, f := range run.Found {
		if !f.Over {
			n += f.Count
		}
	}
	e.setState(run.Routine, func(x *state) {
		x.Last = run.ID
		x.note(Ran{Run: run.ID, At: run.Started, State: run.State, N: n})
	})
	if run.Summary {
		_ = e.st.update(func(f *stateFile) error {
			if !slices.Contains(f.Summary.Runs, run.ID) {
				f.Summary.Runs = append(f.Summary.Runs, run.ID)
			}
			return nil
		})
	}
	if e.cfg.Activity != nil {
		e.cfg.Activity(activity.Entry{Time: e.cfg.Now(), Tool: activity.RoutineTool, Action: "routine " + run.State,
			OK: run.State != StateFailed, Routine: run.Name, RoutineRun: run.ID, ApprovalID: run.ApprovalID, Run: run.TaskRun})
	}
}

// task plans the task and runs it, or asks for the person's OK. It says whether the routine
// goes on with what comes after.
func (e *Engine) task(ctx context.Context, r contract.Routine, run *Run, d contract.DoTask, vars map[string]any, at int, fs []found) bool {
	run.ResultOf, run.checked = "", nil
	req, err := e.request(ctx, r, d, vars)
	if err != nil {
		run.State = StateFailed
		run.Did = append(run.Did, i18n.F("Could not prepare the task: %s", i18n.V(err.Error())))
		return false
	}
	req.By = e.by(r, run)
	p, err := e.cfg.Tasks.Plan(ctx, d.ID, req, nil)
	if err != nil {
		run.State = StateFailed
		run.Did = append(run.Did, i18n.F("Could not prepare the task: %s", i18n.V(err.Error())))
		return false
	}
	title := nameOf(d.ID, p.Title)
	blocked := p.Blocked()
	// With an empty list a task of version 2 had nothing to do, and its run says so.
	if strings.HasPrefix(d.ID, tasks.PrefixAction) || strings.HasPrefix(d.ID, tasks.PrefixOwn) && !p.Version2 {
		blocked = append(blocked, p.NothingRuns()...)
	}
	if len(blocked) > 0 {
		run.State = StateBlocked
		if p.Version2 {
			run.State = StateFailed // a list could not be read, or nothing in it can be done
		}
		run.Did = append(run.Did, i18n.F("Did not run %s: %s", title, blocked[0]))
		return false
	}
	e.replaceStopped(run, d.ID)
	run.Did = append(append(run.Did, p.Cuts()...), p.NotKnown()...)
	if p.Questions != nil && p.Questions.Asked > 0 {
		run.Did = append(run.Did, p.Questions.Msg())
	}
	changes, _ := p.Changes()
	if p.Report {
		run.Did = append(run.Did, i18n.F("Made %s.", title))
		run.Summary, run.Worked, run.checked = true, true, &tasks.Run{Plan: p}
		e.cfg.Tasks.Settled(p, req.By, "")
		vars["report"] = reportOf(p)
		if page := e.cfg.Tasks.Report(ctx, p); page != nil {
			e.reportPage(run, page)
		} else {
			run.Report = e.maskReport(p.Results())
		}
		return true
	}
	if p.Nothing() {
		e.cfg.Tasks.Settled(p, req.By, "")
		run.Did = append(run.Did, i18n.F("Did not run %s: %s", title, tasks.NothingMsg()))
		return true
	}
	asks := e.asks(r) || len(p.Needs) > 0 || p.Brake != nil
	if changes > 0 && r.When.Schedule != nil {
		if kinds := e.unbraked(ctx, d); len(kinds) > 0 {
			asks = true
			run.Did = append(run.Did, i18n.F("%s can take things away and nothing says when that is too much, so on a schedule it always asks. Add stop_if to the routine.", title))
		}
	}
	if changes > 0 && !asks && p.Questions != nil && !e.trustsAnswers(ctx, d) {
		asks = true
		run.Did = append(run.Did, i18n.F("What a model answers decides what %s changes, so it asks first.", title))
	}
	if changes > 0 && asks {
		return e.ask(ctx, r, run, d.ID, title, p, req, vars, at, fs)
	}
	return e.start(ctx, r, run, p, title, nil, "")
}

// nameOf is a task's title: incentru's own words for a recipe, the person's for a task they
// made, and else its module's.
func nameOf(id, title string) i18n.Msg {
	switch {
	case strings.HasPrefix(id, tasks.PrefixRecipe):
		return i18n.F(title)
	case strings.HasPrefix(id, tasks.PrefixOwn):
		return i18n.V(title)
	}
	return i18n.M(title)
}

func (e *Engine) start(ctx context.Context, r contract.Routine, run *Run, p *tasks.Plan, title i18n.Msg, ok []string, approval string) bool {
	what := p.SummaryMsg() // read before the run starts, which fills in the plan's later steps
	by := e.by(r, run)
	by.OK, by.Approval, by.Released = ok, approval, p.Brake != nil // who said yes saw that it was stopped
	tr, err := e.cfg.Tasks.Start(ctx, p.ID, by, time.Time{})
	if err != nil {
		run.State = StateFailed
		run.Did = append(run.Did, i18n.F("Could not start %s: %s", title, i18n.V(err.Error())))
		return false
	}
	run.TaskRun, run.ResultOf = tr.ID, tr.ID
	run.Did = append(run.Did, i18n.F("Started %s: %s.", title, what))
	return true
}

// request is the task request a routine's task makes: its inputs worked out, and the systems
// it runs on.
func (e *Engine) request(ctx context.Context, r contract.Routine, d contract.DoTask, vars map[string]any) (tasks.Request, error) {
	req := tasks.Request{Inputs: map[string]any{}, Steps: d.Steps}
	if len(d.StopIf) > 0 {
		req.StopIf = d.StopIf // an empty list leaves the task its own rules
	}
	scope := withScope(vars)
	for _, k := range sortedKeys(d.Input) {
		v, err := connector.EvalTask(d.Input[k], scope)
		if err != nil {
			return req, fmt.Errorf("input %s: %w", k, err)
		}
		req.Inputs[k] = v
	}
	if len(d.Systems) > 0 {
		want := map[string]bool{}
		conns := e.conns(ctx)
		// What each step of a task a person made is limited to.
		own, steps, whole := strings.HasPrefix(d.ID, tasks.PrefixOwn), map[string]map[string]bool{}, false
		// A job runs only where somebody said it should.
		only := strings.HasPrefix(d.ID, tasks.PrefixJob)
		for _, s := range d.Systems {
			if isClient(s) {
				ids, err := e.clientSystems(ctx, strings.TrimPrefix(s, contract.ClientPrefix))
				if err != nil {
					return req, err
				}
				only = true
				for _, id := range ids {
					want[id] = true
				}
				continue
			}
			if k, ok := strings.CutPrefix(s, "input."); ok {
				s = fmt.Sprint(r.Inputs[k])
			}
			named := slices.ContainsFunc(conns, func(c tasks.Conn) bool { return s == c.ID || s == c.Name })
			if conn, step, ok := contract.StepSystem(s); own && ok && !named {
				if steps[step] == nil {
					steps[step] = map[string]bool{}
				}
				steps[step][conn] = true
				continue
			}
			want[s], whole = true, true
		}
		if only {
			req.Only = []string{}
			for _, c := range conns {
				if want[c.ID] || want[c.Name] {
					req.Only = append(req.Only, c.ID)
				}
			}
			return req, nil
		}
		req.Systems = map[string]bool{}
		for _, c := range conns {
			if whole {
				req.Systems[c.Name] = want[c.ID] || want[c.Name]
			}
			for step, on := range steps {
				req.Systems[c.Name+"@"+step] = on[c.ID] || on[c.Name]
			}
		}
	}
	return req, nil
}

// isClient says an entry of a task's systems stands for a client's.
func isClient(s string) bool { return strings.HasPrefix(s, contract.ClientPrefix) }

// client is the client with the id or the name.
func (e *Engine) client(which string) (local.Customer, bool) {
	if e.cfg.Clients == nil {
		return local.Customer{}, false
	}
	list := e.cfg.Clients()
	i := slices.IndexFunc(list, func(c local.Customer) bool { return c.ID == which })
	if i < 0 {
		i = slices.IndexFunc(list, func(c local.Customer) bool { return strings.EqualFold(c.Name, which) })
	}
	if i < 0 {
		return local.Customer{}, false
	}
	return list[i], true
}

// clientSystems are the ids of the client's connections.
func (e *Engine) clientSystems(ctx context.Context, which string) ([]string, error) {
	c, ok := e.client(which)
	if !ok {
		return nil, fmt.Errorf("the client %q is not here any more", which)
	}
	ids := []string{}
	for _, x := range e.conns(ctx) {
		if x.Client == c.ID {
			ids = append(ids, x.ID)
		}
	}
	return ids, nil
}

func reportOf(p *tasks.Plan) []any {
	var out []any
	for _, s := range p.Results() {
		raw, _ := json.Marshal(s)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		out = append(out, m)
	}
	return out
}

// shownParts are what a report shows, each thing followed by the lists it holds.
func shownParts(shown []*tasks.Shown) []*tasks.Shown {
	var out []*tasks.Shown
	for _, s := range shown {
		out = append(append(out, s), s.Parts...)
	}
	return out
}

// maskReport is a report's tables with people's details replaced.
func (e *Engine) maskReport(shown []*tasks.Shown) []*tasks.Shown {
	var out []*tasks.Shown
	for _, s := range shownParts(shown) {
		c := &tasks.Shown{Label: s.Label, Columns: s.Columns, More: s.More, Cut: s.Cut}
		vals := []any{s.Value}
		for _, line := range s.Says {
			vals = append(vals, line)
		}
		for _, row := range s.Rows {
			cells := make([]any, len(row))
			for i, x := range row {
				cells[i] = x
			}
			vals = append(vals, cells)
		}
		masked, _ := e.cfg.Mask(vals).([]any)
		for i, m := range masked {
			if i == 0 {
				c.Value, _ = m.(string)
				continue
			}
			if i <= len(s.Says) {
				c.Says = append(c.Says, fmt.Sprint(m))
				continue
			}
			cells, _ := m.([]any)
			row := make([]string, len(cells))
			for j, x := range cells {
				row[j] = fmt.Sprint(x)
			}
			c.Rows = append(c.Rows, row)
		}
		out = append(out, c)
	}
	return out
}

// reportPage keeps a report's page with people's details replaced, and saves it as a PDF copy
// that can put them back.
func (e *Engine) reportPage(run *Run, page *tasks.Report) {
	masked, id, pdf, err := e.keepReport(page)
	run.Page, run.ReportCopy, run.reportPDF = masked, id, pdf
	if err != nil {
		run.Did = append(run.Did, i18n.F("Could not save the report as a PDF."))
	}
}

// reportLabels are the words a report's PDF says about itself.
func reportLabels(lang string) copies.Labels {
	return copies.Labels{
		Footer: i18n.T(lang, "Some details in this copy are replaced by stand-ins such as [name 1]. Only the computer that made it can put them back."),
		Page:   i18n.T(lang, "Page %d of %d"),
	}
}

// ask keeps the plan's changes for the person's OK.
func (e *Engine) ask(ctx context.Context, r contract.Routine, run *Run, id string, title i18n.Msg, p *tasks.Plan, req tasks.Request, vars map[string]any, at int, fs []found) bool {
	summary := i18n.F("%s: %s", title, p.SummaryMsg())
	c := approval.Change{Session: Session, Tool: activity.RoutineTool, Task: title.English(), Routine: r.Name, RoutineRun: run.ID,
		Preview: &approval.Preview{Summary: summary.English(), SummaryMsg: &summary}}
	if e.cfg.Rules.Current() != nil {
		c.Asker, c.Needs = rules.From(ctx).Person, approval.NeedsOf(p.Needs)
	}
	if !strings.HasPrefix(id, tasks.PrefixOwn) && !strings.HasPrefix(id, tasks.PrefixWritten) {
		c.Title = title.English()
	}
	p.Describe(&c, e.cfg.NoReveal != nil && e.cfg.NoReveal())
	if b := p.Brake; b != nil {
		m := b.Plain()
		c.Stopped = &m
		c.Steps = slices.Insert(c.Steps, 0, approval.Preview{Summary: b.Msg.English(), SummaryMsg: &b.Msg})
		run.Did = append(run.Did, i18n.F("%s stopped before it changed anything. %s", title, m))
	}
	added, err := e.cfg.Approvals.AddFor(c, ApprovalWait)
	if err != nil {
		run.State = StateFailed
		run.Did = append(run.Did, i18n.F("Could not ask for your OK: %s", i18n.V(err.Error())))
		return false
	}
	e.cfg.Tasks.Stopped(p, req.By)
	run.State, run.ApprovalID = StateWaiting, added.ID
	run.Waiting = &waiting{Task: id, Title: p.Title, Request: req, Binding: p.Bound(), Next: at + 1, Vars: vars, Stopped: p.Brake != nil}
	for _, f := range fs {
		run.Waiting.Keys = append(run.Waiting.Keys, f.keys)
		run.Waiting.Lasts = append(run.Waiting.Lasts, f.lasts)
	}
	waits := i18n.F("%s waits for your OK.", title)
	if c.Others() {
		waits = i18n.F("%s waits for somebody else's OK.", title)
	}
	run.Did = append(run.Did, waits)
	// The Client announces every change that starts waiting, the routines' among them.
	_ = e.st.update(func(f *stateFile) error {
		f.Summary.Runs = append(f.Summary.Runs, run.ID)
		return nil
	})
	return false
}

// goOn goes on with the runs whose change the person decided.
func (e *Engine) goOn(ctx context.Context) {
	if e.cfg.Approvals == nil {
		return
	}
	cs, err := e.cfg.Approvals.List()
	if err != nil {
		return
	}
	now := e.cfg.Now()
	for _, c := range cs {
		if c.Session != Session || c.RoutineRun == "" {
			continue
		}
		run, err := e.st.run(c.RoutineRun)
		if err != nil || run.State != StateWaiting || run.Waiting == nil || run.ApprovalID != c.ID {
			continue
		}
		item, err := e.Get(run.Routine)
		if err != nil {
			continue
		}
		r := item.Routine
		ctx := e.asOwner(ctx, r.ID)
		switch {
		case c.State == approval.Rejected:
			run.State = StateDeclined
			run.Did = append(run.Did, i18n.F("You said no: nothing was changed."))
			e.finishRun(run, foundOf(run))
		case c.Expired(now):
			run.State = StateExpired
			run.Did = append(run.Did, i18n.F("Nobody said OK in time: nothing was changed."))
			e.finishRun(run, foundOf(run))
		case c.State == approval.Used:
			// incentru stopped between the yes and the start of the task, or just after it.
			run.State = StateFailed
			run.Did = append(run.Did, i18n.F("incentru stopped before this was finished."))
			e.finishRun(run, foundOf(run))
		case c.State == approval.Approved:
			if !e.long(ctx, r) {
				e.approved(ctx, r, run, c)
				continue
			}
			// The run keeps what it waits for, so that it goes on from there when incentru stops.
			e.aside(r, func() bool {
				run.State = StateRunning
				if err := e.st.saveRun(run); err != nil {
					e.cfg.Log.Warn("the routine run cannot be kept", "error", err)
					return false
				}
				return true
			}, func() {
				run.State = StateWaiting
				e.approved(ctx, r, run, c)
			})
		}
	}
}

// aside does what takes long apart from the caller, unless a run of the routine is still going on or
// ready says no.
func (e *Engine) aside(r contract.Routine, ready func() bool, do func()) {
	unlock, err := e.longLock(r)
	if err != nil {
		return
	}
	if !ready() {
		unlock()
		return
	}
	e.apartRuns.Go(func() {
		defer unlock()
		do()
	})
}

// approved goes on with a run whose change c got its yes, when the task still changes the same.
func (e *Engine) approved(ctx context.Context, r contract.Routine, run *Run, c approval.Change) {
	w := run.Waiting
	title := nameOf(w.Task, w.Title)
	req := w.Request
	req.By = e.by(r, run)
	p, err := e.cfg.Tasks.Plan(ctx, w.Task, req, nil)
	if err != nil {
		run.State = StateFailed
		run.Did = append(run.Did, i18n.F("Could not prepare the task: %s", i18n.V(err.Error())))
		e.finishRun(run, foundOf(run))
		return
	}
	if p.Bound() != w.Binding {
		run.Waiting.Binding = p.Bound()
		note := i18n.F("The changes are different now, so the routine asks again.")
		run.Note = &note
		e.ask(ctx, r, run, w.Task, title, p, req, w.Vars, w.Next-1, foundOf(run))
		e.finishRun(run, foundOf(run))
		return
	}
	if _, err := e.cfg.Approvals.Use(Session, c.ID); err != nil {
		run.State = StateExpired
		run.Did = append(run.Did, i18n.F("Nobody said OK in time: nothing was changed."))
		e.finishRun(run, foundOf(run))
		return
	}
	fs := foundOf(run)
	run.State, run.Waiting = "", nil
	if !e.start(ctx, r, run, p, title, c.OKs(), c.ID) {
		e.finishRun(run, foundOf(run))
		return
	}
	vars := w.Vars
	if vars == nil {
		vars = e.vars(r, nil, e.cfg.Now())
	}
	e.continueRun(ctx, r, run, vars, fs, w.Next)
}

func foundOf(run *Run) []found {
	var out []found
	for i, f := range run.Found {
		x := found{Finding: f}
		if w := run.Waiting; w != nil && i < len(w.Keys) && i < len(w.Lasts) {
			x.keys, x.lasts = w.Keys[i], w.Lasts[i]
		}
		if a := run.After; a != nil && i < len(a.Keys) && i < len(a.Lasts) {
			x.keys, x.lasts = a.Keys[i], a.Lasts[i]
		}
		out = append(out, x)
	}
	return out
}

// tell tells the person what the run found and did.
func (e *Engine) tell(ctx context.Context, r contract.Routine, run *Run, t contract.DoTell, fs []found) {
	if t.Summary {
		run.Summary = true
	}
	lang := e.cfg.Lang()
	told := t.Here || len(t.Via) > 0
	if told && len(fs) > 0 {
		e.tellFound(ctx, r, run, t, fs)
		if t.Here || slices.Contains(t.Via, wayHere) {
			run.Did = append(run.Did, i18n.F("Told you here."))
		}
	}
	if told && !overOnly(fs) {
		// The app shows the findings until the person marks them as seen; a run that found
		// nothing means there is nothing left to show.
		e.setState(run.Routine, func(x *state) {
			if len(fs) > 0 {
				x.Told = run.ID
			} else if len(x.Open) == 0 {
				x.Told = ""
			}
		})
	}
	if t.Email {
		way, _ := e.emailWay()
		to := e.recipients(r, t.To, way.To)
		run.attach = len(run.reportPDF) > 0 && e.canAttach(ctx, way)
		body := e.runText(ctx, lang, run, fs)
		var files []any
		if run.attach {
			files = append(files, reportFile(lang, run.Page, run.reportPDF))
		}
		if err := e.email(ctx, run, way, to, r.Name, body, files); err != nil {
			run.Did = append(run.Did, i18n.F("Could not send the email: %s", i18n.V(err.Error())))
		} else {
			run.Did = append(run.Did, i18n.F("Sent it by email."))
		}
	}
}

func (e *Engine) recipients(r contract.Routine, to, otherwise []string) []string {
	var out []string
	for _, a := range to {
		if k, ok := strings.CutPrefix(a, "input."); ok {
			switch v := r.Inputs[k].(type) {
			case string:
				out = append(out, splitAddresses(v)...)
			case []any:
				for _, x := range v {
					out = append(out, fmt.Sprint(x))
				}
			}
			continue
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		out = otherwise
	}
	return out
}

func splitAddresses(s string) []string {
	var out []string
	for _, a := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' }) {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// emailWay is the way a routine's own email goes, and whose addresses it goes to when the
// routine names none: the first email way in Settings.
func (e *Engine) emailWay() (local.ReachWay, bool) {
	for _, w := range e.reach().Ways {
		if w.Kind == local.ReachEmail {
			return w, true
		}
	}
	return local.ReachWay{}, false
}

// canAttach says whether the way's email connection can attach files to a message.
func (e *Engine) canAttach(ctx context.Context, w local.ReachWay) bool {
	c, ok := e.conn(ctx, w.Connection)
	if !ok {
		return false
	}
	if m := c.Module(); m != nil && m.Actions["send"] != nil {
		props, _ := m.Actions["send"].InputSchema["properties"].(map[string]any)
		return props["attachments"] != nil
	}
	return false
}

// email sends a plain-text email through the way's connection. files, when given, are attached
// if the connection's send action takes attachments.
func (e *Engine) email(ctx context.Context, run *Run, w local.ReachWay, to []string, subject, body string, files []any) error {
	lang := e.cfg.Lang()
	c, ok := e.conn(ctx, w.Connection)
	switch {
	case w.Connection == "":
		return errors.New(i18n.T(lang, "no email connection is chosen under How to reach you in Settings"))
	case !ok:
		return errors.New(i18n.T(lang, "the connection is gone"))
	case len(to) == 0:
		return errors.New(i18n.T(lang, "no address to send it to"))
	}
	if err := e.mayWrite(ctx, c, to); err != nil {
		return err
	}
	inputs := map[string]any{"to": strings.Join(to, ", "), "subject": subject, "body": body}
	if len(files) > 0 && e.canAttach(ctx, w) {
		inputs["attachments"] = files
	}
	return e.act(ctx, run, c.Name, "send", inputs)
}

// mayWrite says why the person in ctx may not send an email to the addresses in to. Whoever looks after
// this machine chose those in Settings and those of the clients; any other address takes the right
// to send with the email connection c.
func (e *Engine) mayWrite(ctx context.Context, c Conn, to []string) error {
	set := e.cfg.Rules.Current()
	if set == nil {
		return nil
	}
	var chosen []string
	for _, w := range e.reach().Ways {
		chosen = append(chosen, w.To...)
	}
	if e.cfg.Clients != nil {
		for _, x := range e.cfg.Clients() {
			chosen = append(chosen, x.Emails...)
		}
	}
	other := slices.ContainsFunc(to, func(a string) bool {
		return !slices.ContainsFunc(chosen, func(x string) bool { return strings.EqualFold(x, a) })
	})
	if other && set.May(rules.From(ctx), c.ID, "send", false, e.cfg.Now()).Level != contract.LevelChange {
		return errors.New(i18n.T(e.cfg.Lang(), "you may send email only to the addresses in Settings and those of the clients"))
	}
	return nil
}

// saveList writes a list, people's details replaced, to the lists folder.
func (e *Engine) saveList(ctx context.Context, r contract.Routine, run *Run, l contract.DoList, fs []found) {
	var rows []map[string]any
	switch l.From {
	case "found":
		for _, f := range fs {
			rows = append(rows, f.items...)
		}
	case "index":
		v := e.view(ctx, run.Started)
		if v.st != nil {
			for _, c := range e.conns(ctx) {
				if len(l.Systems) > 0 && !slices.Contains(l.Systems, c.ID) && !slices.Contains(l.Systems, c.Name) {
					continue
				}
				s := v.snap(c.ID)
				if s == nil {
					continue
				}
				for _, rec := range s.Records {
					if (len(l.Kinds) == 0 || slices.Contains(l.Kinds, rec.Kind)) &&
						(l.Text == "" || strings.Contains(strings.ToLower(rec.Title), strings.ToLower(l.Text))) {
						rows = append(rows, recordItem(rec, c.Name))
					}
				}
			}
		}
	}
	cols := []string{"system", "kind", "title", "state"}
	seen := map[string]bool{}
	for _, row := range rows {
		if facts, ok := row["facts"].(map[string]any); ok {
			for _, k := range sortedKeys(facts) {
				if !seen[k] {
					seen[k] = true
					cols = append(cols, k)
				}
			}
		}
	}
	table := make([]any, 0, len(rows))
	for _, row := range rows {
		line := make([]any, len(cols))
		facts, _ := row["facts"].(map[string]any)
		for i, c := range cols {
			v, ok := row[c]
			if !ok && facts != nil {
				v = facts[c]
			}
			if v == nil {
				v = ""
			}
			line[i] = fmt.Sprint(v)
		}
		table = append(table, line)
	}
	dir := filepath.Join(e.cfg.State, ListsDir)
	name := fmt.Sprintf("%s-%s.csv", l.Name, run.Started.Format("2006-01-02"))
	if e.cfg.Env != nil {
		e.listCopy(run, l.Name, name, dir, cols, table)
		return
	}
	masked, _ := e.cfg.Mask(table).([]any)
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write(cols)
	for _, line := range masked {
		cells, _ := line.([]any)
		rec := make([]string, len(cells))
		for i, c := range cells {
			rec[i] = fmt.Sprint(c)
		}
		_ = w.Write(rec)
	}
	w.Flush()
	if err := os.MkdirAll(dir, 0o700); err == nil {
		err = fileutil.WriteAtomic(dir, name, []byte(b.String()), 0o600)
		if err == nil {
			run.List = name
			run.Did = append(run.Did, i18n.F("Saved a list of %s rows with people's details replaced.", i18n.V(fmt.Sprint(len(masked)))))
			return
		}
	}
	run.Did = append(run.Did, i18n.F("Could not save the list."))
}

// listCopy saves a list with people's details replaced as a copy, which can put them back: the
// names, email addresses and logins of the people the index knows and every detail shaped like
// an email address, a phone number, an IBAN or a personal numeric code get stand-ins such as
// "[name 1]".
func (e *Engine) listCopy(run *Run, listName, name, dir string, cols []string, table []any) {
	var st *index.Store
	if e.cfg.Index != nil {
		st = e.cfg.Index()
	}
	sc := copies.NewScanner(e.words(st))
	tab := masking.NewTable()
	sec := copies.Section{Columns: cols, Rows: make([][]string, 0, len(table))}
	for _, line := range table {
		cells, _ := line.([]any)
		row := make([]string, len(cells))
		for i, c := range cells {
			row[i] = sc.Scan(fmt.Sprint(c), tab)
		}
		sec.Rows = append(sec.Rows, row)
	}
	sheet := &copies.Sheet{Title: fmt.Sprintf("%s, %s", listName, run.Started.Format("2006-01-02")), Sections: []copies.Section{sec}}
	c := &copies.Copy{ID: copies.NewID(), Made: e.cfg.Now(), Title: sheet.Title, Kind: copies.KindList, Format: copies.CSV,
		Table: tab.Map(), Sheet: sheet, Replaced: sheet.Replaced()}
	b, err := copies.File(copies.CSV, sheet, c.ID, copies.Labels{})
	if err == nil {
		c.Hashes = []string{copies.Hash(b)}
		err = copies.NewStore(e.cfg.State, e.cfg.Env).Save(c)
	}
	if err == nil {
		if err = os.MkdirAll(dir, 0o700); err == nil {
			err = fileutil.WriteAtomic(dir, name, b, 0o600)
		}
	}
	if err != nil {
		run.Did = append(run.Did, i18n.F("Could not save the list."))
		return
	}
	run.List, run.ListCopy = name, c.ID
	run.Did = append(run.Did, i18n.F("Saved a list of %s rows with people's details replaced.", i18n.V(fmt.Sprint(len(sec.Rows)))))
}

// ListPath is the path of a saved list, or an error when there is none by the name.
func (e *Engine) ListPath(name string) (string, error) {
	if name != filepath.Base(name) || !strings.HasSuffix(name, "."+copies.CSV) && !strings.HasSuffix(name, "."+copies.XLSX) || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("list %q: %w", name, ErrNotFound)
	}
	p := filepath.Join(e.cfg.State, ListsDir, name)
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("list %q: %w", name, ErrNotFound)
	}
	return p, nil
}

// Decide approves or declines the change a waiting run asks for, and goes on with the run at
// once when no other incentru on the machine is running the routines.
func (e *Engine) Decide(ctx context.Context, runID string, approve bool) (*Run, error) {
	run, err := e.st.run(runID)
	if err != nil {
		return nil, err
	}
	by := approval.Decider{Rules: e.cfg.Rules.Current(), Person: rules.From(ctx).Person}
	if run.State != StateWaiting || run.ApprovalID == "" || e.cfg.Approvals == nil {
		return nil, errors.New("the run does not wait for an OK")
	}
	if _, err := e.cfg.Approvals.DecideAs(run.ApprovalID, approve, "", by); err != nil {
		return nil, err
	}
	if err := e.Tick(ctx); err != nil && !errors.Is(err, ErrBusy) {
		return nil, err
	}
	return e.Run(runID)
}

// CheckFile reads a routine written as a file and says what is wrong with it, if anything.
func CheckFile(path string) (contract.Routine, error) {
	b, err := named.ReadFile(path)
	if err != nil {
		return contract.Routine{}, err
	}
	var r contract.Routine
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, err
	}
	r.ID = strings.TrimSuffix(filepath.Base(path), ".json")
	return r, Check(r)
}
