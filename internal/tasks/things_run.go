// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"
)

const (
	// thingsEvery is how often the index of a running block and its run are saved.
	thingsEvery = 2 * time.Second
	// blockStale is how long a running run with a block may go without being saved before Due looks
	// whether its process is still there. When it is not, the run goes on.
	blockStale = 30 * time.Second
	// GoOnFor is how long after its start a paused run can go on: what was checked is getting old.
	GoOnFor = 24 * time.Hour
)

// Errors of Stop, GoOn and StartUndo.
var (
	ErrNotRunning  = errors.New("the run is not running")
	ErrNoStop      = errors.New("the run cannot stop between two things: it has no list to go through")
	ErrNotPaused   = errors.New("the run is not paused")
	ErrGoOnOver    = errors.New("the run started more than 24 hours ago: run the task again, which leaves alone what is already so")
	ErrNothingUndo = errors.New("nothing here can be undone")
)

// hand is what the goroutines that work on one run share.
type hand struct {
	e    *Engine
	root *Run
	// mu guards what the root's plan says of its blocks, and saving the root while one runs.
	mu    sync.Mutex
	saved time.Time
	conns map[string]Conn
	// halt says no other thing is to start, and why says it when nobody asked for it.
	halt bool
	why  *i18n.Msg
}

func (e *Engine) handOf(ctx context.Context, r *Run) *hand {
	g := &hand{e: e, root: r, saved: e.cfg.Now(), conns: map[string]Conn{}}
	if r.Plan.HasBlock() {
		cs, _ := e.conns(ctx)
		for _, c := range cs {
			g.conns[c.Name] = c
		}
	}
	return g
}

// HasBlock says a step of the plan goes through a list, one thing at a time.
func (p *Plan) HasBlock() bool {
	return slices.ContainsFunc(p.Systems, func(s *System) bool { return s.isBlock() })
}

func (s *System) isBlock() bool { return s.Each != nil && s.Conn == "" }

// stopping says no other thing is to start.
func (g *hand) stopping() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.halt = g.halt || g.e.cfg.Store.stopAsked(g.root.ID)
	return g.halt
}

// attach finds the connections of the run of a thing.
func (g *hand) attach(r *Run) {
	for _, s := range r.Plan.Systems {
		if c, ok := g.conns[s.Conn]; ok && s.conn.C == nil && c.Connector == s.Connector {
			s.conn = c
		}
	}
}

// beat saves the run now and then, so that others see how far it is. g.mu is held.
func (g *hand) beat() {
	if now := g.e.cfg.Now(); now.Sub(g.saved) >= thingsEvery {
		g.saved = now
		_ = g.e.save(g.root)
	}
}

// runBlock runs the block's steps for each thing that still has to run. paused says some are left,
// because the run was stopped; failed that a thing failed, which stops only that thing.
func (e *Engine) runBlock(ctx context.Context, g *hand, r *Run, s *System) (paused, failed bool) {
	step := s.Steps[0]
	if s.Next > 0 {
		return false, step.State == StateFailed
	}
	sc := r.scope()
	over := func(state string, why *i18n.Msg) (bool, bool) {
		g.mu.Lock()
		s.Next, s.Later, step.Later, step.State = 1, false, false, state
		if why != nil {
			now := e.cfg.Now()
			step.Items = []*Item{{ID: step.ID, State: state, Note: why, Started: now, Ended: now}}
		}
		g.mu.Unlock()
		_ = e.save(r)
		return false, state == StateFailed
	}
	if s.Later {
		if s.Things == nil {
			if why := e.planBlockNow(ctx, r, s, sc); why != nil {
				return over(StateFailed, why)
			}
		} else if s.judge(e, sc, e.cfg.Now()) {
			s.Blocked = note(i18n.F("The task changed since it was planned."))
		}
		if why := s.Blocked; why != nil {
			s.Blocked = nil
			e.leaveThings(g, s)
			return over(StateFailed, why)
		}
		s.Later = false
	}
	if s.LeftOut != nil || s.Things == nil {
		e.leaveThings(g, s)
		return over(StateSkipped, nil)
	}
	if !step.Changes {
		return over(StateRead, nil)
	}
	all, err := e.cfg.Store.loadIndex(s.Things.ID)
	if err != nil {
		return over(StateFailed, note(i18n.V(err.Error())))
	}
	c := &clock{stop: ctx.Done()}
	paced := withPace(ctx, &pace{clock: c})
	fresh := r.Block == "" && !slices.ContainsFunc(all, func(t Thing) bool {
		return !t.todo() && !slices.Contains([]string{ThingWrong, ThingAlready, ThingLeftOut, ThingRead}, t.State)
	})
	var wg sync.WaitGroup
	sem := make(chan struct{}, max(1, s.Things.AtOnce))
	ran, lost, saved := 0, 0, e.cfg.Now()
	for i := range all {
		if !all[i].todo() {
			continue
		}
		sem <- struct{}{}
		if why := e.ruledOut(ctx, g.root.Plan); why != nil { // the plan of one thing has no uses
			g.mu.Lock()
			g.halt, g.why = true, why
			g.mu.Unlock()
		}
		if g.stopping() || !c.wait(ctx) {
			<-sem
			break
		}
		g.mu.Lock()
		line := all[i]
		all[i].State = ThingRunning
		g.mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			line, half := e.runThing(paced, g, r, s, sc, line)
			g.mu.Lock()
			defer g.mu.Unlock()
			if !half {
				all[i] = line
				ran++
				if line.State == ThingFailed || line.State == ThingCheck {
					lost++
				}
			}
			if fresh && ran == listGivesUp && lost == ran {
				g.halt, g.why = true, note(i18n.F("The first %s did not work, so incentru did not go on.", i18n.V(strconv.Itoa(listGivesUp))))
			}
			if now := e.cfg.Now(); now.Sub(saved) >= thingsEvery {
				saved = now
				s.Things.tally(all)
				_ = e.cfg.Store.saveIndex(s.Things.ID, all)
			}
			g.beat()
		}()
	}
	wg.Wait()
	g.mu.Lock()
	s.Things.tally(all)
	left := slices.ContainsFunc(all, Thing.todo)
	err = e.cfg.Store.saveIndex(s.Things.ID, all)
	bad := s.Things.Counts[ThingFailed]+s.Things.Counts[ThingCheck] > 0
	g.mu.Unlock()
	switch {
	case left:
		return true, bad
	case err != nil:
		return over(StateFailed, note(i18n.F("This computer could not keep a record of the run (%s).", i18n.V(err.Error()))))
	case bad:
		return over(StateFailed, nil)
	}
	return over(StateDone, nil)
}

// planBlockNow works out a block that waited for a step before it. It only reads: what a block
// changes is known before the run starts.
func (e *Engine) planBlockNow(ctx context.Context, r *Run, s *System, sc scope) *i18n.Msg {
	gone := note(i18n.F("The task changed since it was planned."))
	cs, err := e.conns(ctx)
	if err != nil {
		return note(i18n.V(err.Error()))
	}
	d, err := e.find(ctx, r.Plan.Task, cs)
	if err != nil {
		return gone
	}
	i := slices.IndexFunc(d.AllStages(), func(st Stage) bool { return st.Key == s.Stage })
	if i < 0 {
		return gone
	}
	st := d.AllStages()[i]
	if st.Block == nil || st.changes() || !sameJSON(st.Each, &s.Each.OwnEach) || !slices.Equal(st.on(), s.Each.On) {
		return gone
	}
	if err := e.planBlock(ctx, r.Plan, d, st, s, sc, e.searcher(ctx), e.cfg.Now()); err != nil {
		return note(i18n.V(err.Error()))
	}
	if s.Later {
		return gone
	}
	return nil
}

func sameJSON(a, b any) bool {
	x, err := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err == nil && err2 == nil && string(x) == string(y)
}

// on are the connections the block's steps run on.
func (st Stage) on() []string {
	var out []string
	for _, x := range allStages(st.Block) {
		out = append(out, x.Def.Systems()...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// leaveThings marks the things of the block that will not run.
func (e *Engine) leaveThings(g *hand, s *System) {
	if s.Things == nil || s.Things.ID == "" {
		return
	}
	all, err := e.cfg.Store.loadIndex(s.Things.ID)
	if err != nil {
		return
	}
	for i := range all {
		if t := &all[i]; t.State == ThingRunning {
			*t = e.cutThing(g, s, *t)
		} else if t.todo() {
			t.State, t.Changes = ThingNotRun, 0
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	s.Things.tally(all)
	_ = e.cfg.Store.saveIndex(s.Things.ID, all)
}

// cutThing ends a thing that was in hand when its run ended.
func (e *Engine) cutThing(g *hand, s *System, line Thing) Thing {
	t, err := e.cfg.Store.loadThing(s.Things.ID, line.N)
	if err != nil {
		line.State, line.Text = ThingCheck, err.Error()
		return line
	}
	g.attach(t)
	if t.Over() {
		return lineOf(t, line)
	}
	for _, x := range t.Plan.Systems {
		if x.Things != nil {
			e.leaveThings(g, x)
		}
	}
	e.stopped(t)
	line = lineOf(t, line)
	switch {
	case line.State == ThingCheck:
	case line.Changes > 0:
		line.State, line.Why = ThingFailed, note(i18n.F("The run ended before this one was finished."))
	default:
		line.State = ThingNotRun
	}
	return line
}

// runThing runs the steps for one thing, or those that are left when it was begun before. half says
// it is not finished, because the run was stopped inside it.
func (e *Engine) runThing(ctx context.Context, g *hand, r *Run, s *System, sc scope, line Thing) (_ Thing, half bool) {
	t, err := e.cfg.Store.loadThing(s.Things.ID, line.N)
	if err != nil {
		line.State, line.Changes, line.Text = ThingFailed, 0, err.Error()
		return line, false
	}
	t.By, t.Root, t.ReadOnly = r.By, g.root.ID, r.ReadOnly
	item := t.Thing.both()
	if !r.Plan.BySeen {
		item.seen = item.real
	}
	t.Plan.adopt(r.Plan, sc, s.Stage, item)
	t.Plan.in.folder = s.Things.ID
	g.attach(t)
	if t.Over() {
		// It ended just before its process did.
		return lineOf(t, line), false
	}
	if t.midChange() {
		// Nobody can tell whether the change was made, so it is never made again.
		e.stopped(t)
		return lineOf(t, line), false
	}
	if t.Started.IsZero() {
		t.Started = e.cfg.Now()
	}
	t.State = RunRunning
	t.again()
	if e.runStages(ctx, g, t) {
		_ = e.save(t)
		return line, true
	}
	t.State, t.Finished = RunDone, e.cfg.Now()
	if t.Lost {
		t.State = RunFailed
	}
	if err := e.save(t); err != nil {
		e.cfg.Log.Warn("a thing of a task run could not be saved", "run", g.root.ID, "thing", line.N, "err", err)
	}
	return lineOf(t, line), false
}

// midChange says a change of the run was sent and its answer never kept.
func (r *Run) midChange() bool {
	return slices.ContainsFunc(r.Plan.Systems, func(s *System) bool {
		return slices.ContainsFunc(s.Steps, func(st *Step) bool {
			return st.Changes && slices.ContainsFunc(st.Items, func(it *Item) bool { return it.State == StateRunning })
		})
	})
}

// again makes what the run was reading when its process ended wait for its turn again.
func (r *Run) again() {
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.State == "" || it.State == StateRunning && !st.Changes {
					it.State = StatePending
				}
			}
		}
	}
}

// lineOf says how the run of a thing ended.
func lineOf(r *Run, line Thing) Thing {
	line.Changes, line.Kinds, line.Undo = 0, r.ranKinds(), undoOf(r)
	line.Why, line.Text = failure(r)
	makes, same, could, check, lost := false, false, false, false, 0
	var left *i18n.Msg
	for _, s := range r.Plan.Systems {
		if s.LeftOut != nil && (left == nil || !s.unmet) {
			left = s.LeftOut
		}
		if b := s.Things; b != nil {
			line.Changes += b.Changes
			makes = makes || b.Counts[ThingMade] > 0
			same = same || b.Counts[ThingAlready] > 0
			lost += b.Counts[ThingFailed] + b.Counts[ThingCheck]
			continue
		}
		for _, st := range s.Steps {
			if !st.Changes {
				continue
			}
			could = true
			a := s.action(st.Action)
			for _, it := range st.Items {
				switch {
				case it.State == StateStopped:
					check, line.Why, line.Text = true, it.Note, ""
				case it.State != StateDone:
				case it.Unchanged:
					same = true
				default:
					line.Changes++
					makes = makes || a != nil && a.MakesNew(st.Action)
				}
			}
		}
	}
	switch {
	case check:
		line.State = ThingCheck
	case r.Lost:
		line.State = ThingFailed
		if line.Why == nil && line.Text == "" && lost > 0 {
			line.Why = note(i18n.F("%s of the things inside it did not work.", i18n.V(strconv.Itoa(lost))))
		}
	case makes:
		line.State = ThingMade
	case line.Changes > 0:
		line.State = ThingChanged
	case same:
		line.State = ThingAlready
	case could || r.Plan.HasBlock():
		line.State, line.Why = ThingLeftOut, left
	default:
		line.State = ThingRead
	}
	return line
}

// blockGave is what the block gave: a list with each thing, how it ended and what its steps gave.
func (sc scope) blockGave(s *System) (both, error) {
	rows, err := sc.blockRows(s)
	if err != nil {
		return both{}, err
	}
	s.copyLock.Lock()
	defer s.copyLock.Unlock()
	if s.gives != nil {
		return *s.gives, nil
	}
	real, seen := make([]any, rows.Len()), make([]any, rows.Len())
	if err := eachRow(rows, func(i int, x rowOf) error {
		real[i], seen[i] = x.real, x.seen
		return nil
	}); err != nil {
		return both{}, err
	}
	s.gives = &both{real, seen}
	return *s.gives, nil
}

// blockRows is what the block gave, thing by thing.
func (sc scope) blockRows(s *System) (rowSet, error) {
	step := s.Steps[0]
	switch {
	case s.Off || s.LeftOut != nil || step.State == StateSkipped || step.State == StateCancelled:
		return memRows{}, nil
	case s.Blocked != nil || step.State == StateFailed && s.Things == nil:
		return nil, whyNot(s.unreadMsg())
	case s.Things == nil || !slices.Contains([]string{StateRead, StateDone, StateFailed, StateStopped, StateUndone}, step.State):
		return nil, errWaits
	}
	store := sc.p.store
	if store == nil {
		return nil, errWaits
	}
	all, err := store.loadIndex(s.Things.ID)
	if err != nil {
		return nil, whyNot(s.unreadMsg())
	}
	return ranThings{sc, s, all}, nil
}

// ranThings are the things of a block that ran, each read from the store when it is needed.
type ranThings struct {
	sc    scope
	s     *System
	lines []Thing
}

func (r ranThings) Len() int { return len(r.lines) }

func (r ranThings) At(i int) (rowOf, error) {
	line := r.lines[i]
	t, err := r.sc.p.store.loadThing(r.s.Things.ID, line.N)
	if err != nil {
		return rowOf{}, whyNot(r.s.unreadMsg())
	}
	item := t.Thing.both()
	t.Plan.adopt(r.sc.p, r.sc, r.s.Stage, item)
	inner := t.scope()
	a, b := map[string]any{}, map[string]any{}
	for _, x := range t.Plan.Systems {
		if out, err := inner.gave(x.Stage); err == nil {
			a[x.Stage], b[x.Stage] = out.real, out.seen
		}
	}
	return rowOf{n: line.N, both: both{
		map[string]any{contract.BlockItem: item.real, contract.BlockEnded: line.ended(), contract.BlockSteps: a},
		map[string]any{contract.BlockItem: item.seen, contract.BlockEnded: line.ended(), contract.BlockSteps: b},
	}}, nil
}

// Stop asks a run to stop after the things in hand, in whatever process it runs. GoOn goes on with
// the rest.
func (e *Engine) Stop(id string) error {
	r, err := e.Get(id)
	switch {
	case err != nil:
		return err
	case !r.Plan.HasBlock():
		return ErrNoStop
	case r.State != RunRunning && r.State != RunUndoing:
		return ErrNotRunning
	}
	return e.cfg.Store.askStop(id)
}

// GoOn goes on with a paused run: with the things that did not run yet, as they were checked.
func (e *Engine) GoOn(ctx context.Context, id string) (*Run, error) {
	if !e.claim(id) {
		return nil, ErrRunning
	}
	r, done, err := e.pending(id)
	if err != nil {
		e.release(id)
		if errors.Is(err, ErrBusy) {
			err = ErrRunning
		}
		return nil, err
	}
	defer done()
	switch {
	case r.State != RunPaused:
		err = ErrNotPaused
	case e.cfg.Now().Sub(r.Started) > GoOnFor:
		err = ErrGoOnOver
	default:
		err = e.mayStart(e.as(ctx, r), r.Plan, r.By.OK, r.By)
	}
	unhold := func() {}
	if err == nil {
		unhold, err = e.hold(id)
	}
	if err == nil {
		e.cfg.Store.clearStop(id)
		r.State, r.Why = RunRunning, nil
		// A person goes on with it, so what an AI tool may see of the values no longer counts.
		r.Plan.BySeen, r.Plan.ByCarry = false, false
		if err = e.save(r); err != nil {
			unhold()
		}
	}
	if err != nil {
		e.release(id)
		return nil, err
	}
	go e.execute(context.WithoutCancel(ctx), r, false, unhold)
	return e.Get(id)
}

// goOnIfGone goes on with a run whose process ended while a block ran. Due has claimed it. It
// reports whether the claim is still needed.
func (e *Engine) goOnIfGone(ctx context.Context, id string) bool {
	unhold, err := e.cfg.Store.Hold(id)
	if err != nil {
		return false
	}
	// The process may have saved the run's last state just before it let go.
	r, err := e.cfg.Store.Load(id)
	switch {
	case err != nil || r.State != RunRunning && r.State != RunUndoing:
	case r.State == RunUndoing:
		e.undoCut(ctx, r)
	case r.midChange():
		e.endBlocks(ctx, r)
		e.stopped(r)
	case r.Plan.BySeen:
		// Only the AI tool's session knows what it may see of the values.
		r.State, r.Why = RunPaused, note(i18n.F("The AI tool's session ended before the task did."))
		_ = e.save(r)
		if e.cfg.Finished != nil {
			e.cfg.Finished(r)
		}
	default:
		r.again()
		if e.save(r) != nil {
			break
		}
		go e.execute(context.WithoutCancel(ctx), r, true, unhold)
		return true
	}
	unhold()
	return false
}

// endBlocks marks the things of the run that will not run any more.
func (e *Engine) endBlocks(ctx context.Context, r *Run) {
	g := e.handOf(ctx, r)
	for _, s := range r.Plan.Systems {
		if s.isBlock() && s.Next == 0 {
			e.leaveThings(g, s)
			s.Next = 1
			s.Steps[0].State = StateStopped
		}
	}
}

// endPaused ends a paused run: what did not run yet will not.
func (e *Engine) endPaused(ctx context.Context, r *Run) error {
	e.endBlocks(ctx, r)
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps[min(s.Next, len(s.Steps)):] {
			e.skip(st)
		}
	}
	r.State, r.Finished = RunStopped, e.cfg.Now()
	r.forgetPasswords()
	e.cfg.Store.clearStop(r.ID)
	return e.save(r)
}

// ThingQuery picks lines of a block's index.
type ThingQuery struct {
	// State is one of ThingStates, or empty for every one. Search is a part of the name or of why.
	State, Search string
	// From is how many lines to leave out, and Max the most to give; 0 is all of them.
	From, Max int
	// Sorted puts the things to look at first, by ThingStates, and keeps the list's order otherwise.
	Sorted bool
}

// Things gives lines of the index of a block, by its id, and how many there are for the query. While
// the block runs they can be thingsEvery old.
func (e *Engine) Things(block string, q ThingQuery) ([]Thing, int, error) {
	if e.cfg.Store == nil {
		return nil, 0, ErrNotFound
	}
	all, err := e.cfg.Store.loadIndex(block)
	if err != nil {
		return nil, 0, err
	}
	find := strings.ToLower(strings.TrimSpace(q.Search))
	all = slices.DeleteFunc(all, func(t Thing) bool {
		if q.State != "" && t.State != q.State {
			return true
		}
		words := t.Name + "\n" + t.Text
		if t.Why != nil {
			words += "\n" + t.Why.English()
		}
		return find != "" && !strings.Contains(strings.ToLower(words), find)
	})
	if q.Sorted {
		slices.SortStableFunc(all, func(a, b Thing) int { return problemRank(a.State) - problemRank(b.State) })
	}
	n := len(all)
	all = all[min(max(0, q.From), n):]
	if q.Max > 0 {
		all = all[:min(q.Max, len(all))]
	}
	return all, n, nil
}

// problemRank puts what a person has to look at before everything else.
func problemRank(state string) int {
	problems := []string{ThingWrong, ThingFailed, ThingCheck}
	if i := slices.Index(problems, state); i >= 0 {
		return i
	}
	return len(problems)
}

// WhoseThings is who the plan or run with the block was made for.
func (e *Engine) WhoseThings(block string) (rules.Caller, error) {
	outer, _, _ := strings.Cut(block, "/")
	has := func(p *Plan) bool {
		return slices.ContainsFunc(p.Systems, func(s *System) bool { return s.Things != nil && s.Things.ID == outer })
	}
	e.mu.Lock()
	for _, p := range e.plans {
		if has(p) {
			e.mu.Unlock()
			return p.Who, nil
		}
	}
	e.mu.Unlock()
	runs, err := e.Runs()
	if err != nil {
		return rules.Caller{}, err
	}
	for _, r := range runs {
		if has(r.Plan) {
			return r.By.Who, nil
		}
	}
	return rules.Caller{}, ErrNotFound
}

// ThingsResult is a spreadsheet, in format "csv" or "xlsx", with what happened to each thing of a
// block. say writes a message in the person's language.
func (e *Engine) ThingsResult(block, format string, say func(i18n.Msg) string) ([]byte, error) {
	if format != "csv" {
		format = "xlsx"
	}
	all, _, err := e.Things(block, ThingQuery{})
	if err != nil {
		return nil, err
	}
	out := connector.Table{Name: say(i18n.F("Rows")), Columns: []string{say(i18n.F("Row")), say(i18n.F("Name")), say(i18n.F("What happened")), say(i18n.F("Why"))}}
	for _, t := range all {
		out.Rows = append(out.Rows, []string{fmt.Sprint(cmp.Or(t.Row, t.N)), cellText(format, t.Name), say(ThingStateMsg(t.State)), cellText(format, t.WhyText(say))})
	}
	return connector.WriteTable(format, []connector.Table{out})
}

// WhyText is why the thing cannot be done, was left out or failed, with the system's own words.
func (t Thing) WhyText(say func(i18n.Msg) string) string {
	var out []string
	if t.Why != nil {
		out = append(out, say(*t.Why))
	}
	if t.Text != "" {
		out = append(out, t.Text)
	}
	return strings.Join(out, " ")
}

// CanUndo says something it changed can be taken back.
func (t Thing) CanUndo() bool { return t.canUndo() }

// ThingSeen is a thing of a block as whoever asked for the plan may see it.
type ThingSeen struct {
	Thing
	// Item is their copy of the thing, and Name what a person calls it, by that copy. What is
	// hidden without a stand-in is HiddenWord.
	Item any
	Name string
	// Outs are what the steps gave, by step. They are not their copy.
	Outs []ThingOut
}

// ThingOut is what a step gave for a thing. List says it is a list a step worked out or another
// block, and Out is then nil.
type ThingOut struct {
	Step, ConnID string
	List         bool
	Out          any
}

// SeenThings gives lines of the index of a block with what the things are and gave.
func (e *Engine) SeenThings(block string, q ThingQuery) ([]ThingSeen, int, error) {
	some, n, err := e.Things(block, q)
	if err != nil {
		return nil, 0, err
	}
	out := make([]ThingSeen, len(some))
	for i, line := range some {
		t, err := e.cfg.Store.loadThing(block, line.N)
		if err != nil {
			return nil, 0, err
		}
		x := ThingSeen{Thing: line, Item: withoutHidden(t.Thing.both().seen)}
		x.Name = thingName(x.Item)
		for _, s := range t.Plan.Systems {
			if s.List != nil || s.isBlock() {
				x.Outs = append(x.Outs, ThingOut{Step: s.Stage, List: true})
			} else if got, state := s.output(); state == StateDone {
				x.Outs = append(x.Outs, ThingOut{Step: s.Stage, ConnID: s.ConnID, Out: got})
			}
		}
		out[i] = x
	}
	return out, n, nil
}

// Thing gives thing n of a block with its steps.
func (e *Engine) Thing(block string, n int) (*Run, error) {
	if e.cfg.Store == nil {
		return nil, ErrNotFound
	}
	return e.cfg.Store.loadThing(block, n)
}
