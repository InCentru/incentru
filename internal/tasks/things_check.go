// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// noStoreMsg says why a block cannot run where nothing is kept.
func noStoreMsg() i18n.Msg {
	return i18n.F("This computer cannot keep a record of what the task does, which a task needs that goes through a list.")
}

// planBlock works out what the block does for each thing of its list, a few things at a time. Every
// thing is planned as a task of its own, from what the steps before the block gave, and is saved
// as soon as it is planned.
func (e *Engine) planBlock(ctx context.Context, p *Plan, d Def, st Stage, s *System, sc scope, searcher *index.Searcher, now time.Time) error {
	step := s.Steps[0]
	waits := s.judge(e, sc, now)
	if s.LeftOut != nil || s.Blocked != nil {
		return nil
	}
	if waits && !step.Changes {
		s.Later, step.Later = true, true
		return nil
	}
	// A condition that waits for a change before the block can only leave out what is shown.
	s.Later = waits
	rows, err := sc.things(st.Each.Step, st.Each.Table, st.Each.List)
	switch {
	case errors.Is(err, errWaits):
		s.Later, step.Later = true, true
		return nil
	case err != nil:
		s.Blocked = msgOf(err)
		return nil
	}
	if why := sc.unsure(d.AllStages(), st); why != nil && rows.Len() > 0 {
		s.Blocked = why
		return nil
	}
	all := rows.Len()
	if b := p.req.beside; b != nil && p.in == nil {
		if done, err := b.list(st, e.idOf(p, st), rows); err != nil || done {
			s.LeftOut = note(besideLeftOut())
			return err
		}
	}
	whole, k := rows, s.picker(st.Each.Where, now)
	if rows, err = chosen(rows, k); err != nil {
		s.Blocked = msgOf(err)
		return nil
	}
	s.NotKnown = k.out
	if p.req.beside.asides() {
		s.aside, rows = besideAside(whole, rows), whole
	}
	meet, picked, same := rows.Len(), 0, 0
	var fresh someRows
	if st.Each.Only == contract.OnlyChanged && !p.req.sample && p.req.beside == nil {
		if fresh, s.seen, err = e.unseen(p, d, st, rows); err != nil {
			s.Blocked = msgOf(err)
			return nil
		}
		rows, same = fresh, meet-fresh.Len()
	}
	left := rows.Len()
	if p.in == nil && p.req.Pick != nil && left > 0 && !(len(p.req.Pick.IDs) > 0 && p.pickedBefore(st.Key)) && !(p.req.Pick.Block == "" && p.gathers[st.Key]) {
		if rows, err = e.pick(p, st, rows); err != nil {
			s.Blocked = msgOf(err)
			return nil
		}
		picked = left - rows.Len()
	}
	s.Part = same > 0 || picked > 0
	title := i18n.M(s.Each.Title)
	switch {
	case all == 0:
		s.LeftOut = note(i18n.F("Nothing came from %s.", title))
		return nil
	case meet == 0:
		s.LeftOut = note(i18n.F("Nothing from %s meets the conditions.", title))
		return nil
	case left == 0:
		s.LeftOut = note(i18n.F("Nothing in %s is new or changed. %s", title, sameMsg(same)))
		return nil
	case rows.Len() == 0:
		s.LeftOut = note(i18n.F("None of those you chose is in %s.", title))
		return nil
	case !p.spend(rows.Len()):
		s.Blocked = note(i18n.F("The task would go through more than %s things in one run: ask for fewer.", i18n.V(strconv.Itoa(contract.MaxOwnRun))))
		return nil
	}
	s.Things = &Things{Of: rows.Len(), NotPicked: picked, Same: same, AtOnce: st.atOnce()}
	if s.Things.Read, s.Things.From, s.Things.Source, err = p.listOf(sc, st); err != nil {
		s.Blocked, s.Things = msgOf(err), nil
		return nil
	}
	if p.req.look != nil {
		return e.lookBlock(ctx, p, d, st, s, sc, rows)
	}
	if p.req.sample {
		first, err := rows.At(0)
		if err != nil {
			s.Blocked = msgOf(err)
			return nil
		}
		return e.sampleBlock(ctx, p, d, st, s, sc, first.both, searcher)
	}
	if e.cfg.Store == nil {
		s.Blocked = note(noStoreMsg())
		return nil
	}
	s.Things.ID = newID()
	if p.in != nil {
		s.Things.ID = p.in.folder + "/" + s.Things.ID
	}
	if err := e.cfg.Store.makeBlock(s.Things.ID); err != nil {
		return err
	}
	if s.seen != nil {
		for i := range rows.Len() {
			from := i
			if x, ok := rows.(someRows); ok && picked > 0 {
				from = x.at[i]
			}
			s.seen.Things[fresh.at[from]] = i + 1
		}
		if err := e.cfg.Store.writeBlock(s.Things.ID, seenFile, s.seen, true); err != nil {
			return err
		}
	}
	if err := e.checkThings(ctx, p, d, st, s, sc, rows, searcher); err != nil || s.Things.Digest == "" {
		e.cfg.Store.dropBlock(s.Things.ID)
		s.Things = nil
		return err
	}
	return nil
}

// blockSystem is the block as a part of the plan. It runs on no system of its own.
func blockSystem(p *Plan, st Stage, off bool, done map[string]*System) *System {
	title := st.Def.Title
	s := &System{Stage: st.Key, StageTitle: title, StageOptional: st.Optional, Off: off, Action: true, If: st.If, Facts: st.facts, now: p.Created,
		Each: &EachOf{OwnEach: *st.Each, On: st.on(), People: st.takesPeople()}, Spec: contract.Task{Title: title, Steps: []contract.Step{{Key: "run", Title: title}}}}
	if i := slices.IndexFunc(p.Tables, func(t *PlanTable) bool { return t.Key == st.Each.Table }); i >= 0 {
		s.Each.Title, s.Each.Conn = p.Tables[i].Label, p.Tables[i].Conn
	} else if src := p.scopeOf(done).step(st.Each.Step); src != nil {
		s.Each.Title, s.Each.Conn = src.StageTitle, src.Conn
	}
	s.Steps = []*Step{{ID: s.name() + "/run", Key: "run", Title: title, On: !off, Changes: st.changes()}}
	return s
}

// checkThings plans the things in rows and writes the index.
func (e *Engine) checkThings(ctx context.Context, p *Plan, d Def, st Stage, s *System, sc scope, rows rowSet, searcher *index.Searcher) error {
	id := e.idOf(p, st)
	n := rows.Len()
	all, sums, handed := make([]Thing, n), make([][sha256.Size]byte, n), make([][]handedValue, n)
	refs, seenNames := make([]string, n), make([]string, n)
	packs := newPacks(e.cfg.Store, s.Things.ID, n)
	checked := 0
	progress := progressOf(ctx)
	if p.in == nil {
		progress.add(n)
	}
	conns := map[string]bool{}
	can, not := false, false // some change can be undone, some cannot
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		sem    = make(chan struct{}, checkParallel)
		clk    = &clock{stop: ctx.Done()}
		early  = make([]string, min(listGivesUp, n)) // what could not be read, for the first things
		seen   = 0
		broken error
	)
	down := func() bool {
		if seen < listGivesUp || early[0] == "" {
			return false
		}
		return !slices.ContainsFunc(early, func(x string) bool { return x != early[0] })
	}
	for i := range n {
		row, err := rows.At(i)
		if err != nil {
			mu.Lock()
			broken = err
			mu.Unlock()
			break
		}
		sem <- struct{}{}
		mu.Lock()
		stop := broken != nil || down() || p.asks.stopped()
		mu.Unlock()
		if stop || ctx.Err() != nil {
			<-sem
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			var t *Plan
			var err error
			aside := s.asideAt(i)
			switch {
			case row.why != nil:
				err = &InputError{Msg: *row.why}
			case aside != besideTooMany:
				t, err = e.planThing(ctx, clk, p, d, st, s, sc, row.both, searcher)
			}
			if t != nil {
				t.hidePreviews()
			}
			var line Thing
			if aside == 0 {
				line = judgeThing(t, err)
			} else {
				line = Thing{State: ThingLeftOut, Why: note(besideLeftOut()), Unmet: true}
			}
			line.N, line.Name = i+1, rowName(row.real, id)
			refs[i], seenNames[i] = idIn(row.real, id), rowName(withoutHidden(row.seen), id)
			if row.n != line.N {
				line.Row = row.n
			}
			if t == nil {
				t = p.inner(sc, s, row.both)
			}
			sums[i], handed[i] = sumOf(line.State, t.Binding()), t.handed(e)
			kept := &Run{ID: newID(), Plan: t, State: RunPlanned, Block: s.Things.ID, Row: i + 1, Thing: keepPair(row.both), ThingIDPath: id}
			if !line.todo() {
				kept.forgetPasswords()
			}
			saveErr := packs.save(kept, line.todo())
			mu.Lock()
			defer mu.Unlock()
			all[i] = line
			if saveErr != nil && broken == nil {
				broken = saveErr
			}
			if i < len(early) {
				if row.why == nil {
					early[i] = unread(t, err)
				}
				seen++
			}
			changesIn(t, conns)
			if line.State == ThingWillMake || line.State == ThingWillChange {
				yes, no := undosIn(t)
				can, not = can || yes, not || no
			}
			if p.in == nil {
				progress.checked(1)
				if g := e.cfg.Given; g != nil && g.Checked != nil {
					checked++
					if checked%100 == 0 || checked == n {
						g.Checked(checked)
					}
				}
			}
		}()
	}
	wg.Wait()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case broken != nil:
		return broken
	case p.asks.stopped():
		s.Blocked = note(p.asks.overMsg())
		return nil
	case down():
		s.Blocked = note(i18n.F("%s could not be read, so the things in the list cannot be checked. Try again when it works.", i18n.V(early[0])))
		return nil
	}
	named, seenNamed := map[string]int{}, map[string]int{}
	for i, line := range all {
		named[line.Name]++
		seenNamed[seenNames[i]]++
	}
	for i := range all {
		line := &all[i]
		line.Shared = seenNamed[seenNames[i]] > 1
		if named[line.Name] > 1 {
			line.Name = withRowID(line.Name, refs[i])
		}
	}
	s.setAside(sc, st, all, handed)
	first := map[string]int{}
	digest := sha256.New()
	for i := range all {
		line := &all[i]
		if line.State == ThingWillMake || line.State == ThingWillChange {
			key := string(sums[i][:]) + hiddenView(handed[i]) + "\x00" + waitingValues(handed[i])
			if n, twice := first[key]; twice {
				line.State, line.Why, line.Changes, line.Same = ThingAlready, note(i18n.F("The same as number %s, so it is done once.", i18n.V(strconv.Itoa(n)))), 0, n
				line.Kinds = Kinds{}
			} else {
				first[key] = line.N
			}
		}
		digest.Write([]byte(line.State))
		digest.Write(sums[i][:])
	}
	b := s.Things
	b.Digest = hex.EncodeToString(digest.Sum(nil))
	b.look(handed)
	for c := range conns {
		b.Conns = append(b.Conns, c)
	}
	slices.Sort(b.Conns)
	b.tally(all)
	b.Undo = undoWord(can, not)
	if !s.Steps[0].Changes {
		s.Steps[0].State = StateRead
	} else if first := all[0]; b.Counts[ThingWrong] == len(all) {
		s.Blocked = note(i18n.F("None of the %s things in the list can be done.", i18n.V(strconv.Itoa(len(all)))))
		if first.Why != nil {
			s.Blocked = note(i18n.F("None of the %s things in the list can be done. The first one: %s", i18n.V(strconv.Itoa(len(all))), *first.Why))
		}
	}
	return e.cfg.Store.saveIndex(b.ID, all)
}

func sumOf(state string, binding []any) [sha256.Size]byte {
	raw, _ := json.Marshal(binding)
	return sha256.Sum256(append([]byte(state+"\n"), raw...))
}

// changesIn adds the connections the plan changes something in.
func changesIn(p *Plan, in map[string]bool) {
	for _, s := range p.Systems {
		if s.LeftOut != nil || s.Off {
			continue
		}
		if s.Things != nil {
			for _, c := range s.Things.Conns {
				in[c] = true
			}
		} else if slices.ContainsFunc(s.Steps, func(st *Step) bool { return st.Changes }) {
			in[s.Conn] = true
		}
	}
}

// undosIn says whether the plan has changes that can be undone, and whether it has others.
func undosIn(p *Plan) (can, not bool) {
	for _, s := range p.Systems {
		switch {
		case s.LeftOut != nil || s.Off:
		case s.Things != nil:
			can = can || s.Things.Undo == "yes" || s.Things.Undo == "part"
			not = not || s.Things.Undo == "no" || s.Things.Undo == "part"
		default:
			for _, st := range s.Steps {
				if st.Changes && !st.Skipped {
					can, not = can || st.Undo == "yes", not || st.Undo != "yes"
				}
			}
		}
	}
	return can, not
}

// planThing works out the block's steps for one thing. When a system says there were too many
// requests it waits and plans the thing again: a plan only reads.
func (e *Engine) planThing(ctx context.Context, c *clock, p *Plan, d Def, st Stage, s *System, sc scope, row both, searcher *index.Searcher) (*Plan, error) {
	for try := 1; ; try++ {
		if !c.wait(ctx) {
			return nil, errStopped
		}
		pc := &pace{clock: c, plans: true, before: try - 1}
		t := p.inner(sc, s, row)
		if s.Things != nil {
			t.in.folder = s.Things.ID
		}
		jobs := &previews{}
		paced := withPace(ctx, pc)
		err := e.planStages(paced, t, d, st.Block, searcher, jobs)
		jobs.run(paced, planTime(len(jobs.jobs)))
		if !pc.limited.Load() {
			if d.Written != nil {
				t.markAnyway()
			}
			return t, err
		}
		if try == paceTries {
			return nil, &InputError{Msg: i18n.F("The system had too many requests to check this one. Try again later.")}
		}
	}
}

// judgeThing says what the plan of one thing comes to.
func judgeThing(p *Plan, err error) Thing {
	t := Thing{State: ThingWrong}
	if err != nil {
		t.Why = why(err)
		return t
	}
	if i := slices.IndexFunc(p.Systems, func(s *System) bool { return s.NotSure != nil }); i >= 0 {
		t.State, t.Why = ThingUnsure, p.Systems[i].NotSure
		return t
	}
	if b := p.Stopped(); len(b) > 0 {
		t.Why = &b[0]
		return t
	}
	makes, changes, same, could := false, 0, false, false
	var left *i18n.Msg
	for _, s := range p.Systems {
		changing := slices.ContainsFunc(s.Steps, func(st *Step) bool { return st.Changes })
		could = could || changing
		if s.Off || s.LeftOut != nil {
			if s.LeftOut != nil && (left == nil || !s.unmet) {
				left = s.LeftOut
			}
			continue
		}
		if s.Things != nil {
			changes += s.Things.Changes
			same = same || s.Things.Counts[ThingAlready] > 0
			makes = makes || s.Things.Counts[ThingWillMake] > 0
			continue
		}
		for _, st := range s.Steps {
			if !st.Changes {
				for _, it := range st.Items {
					if it.State == StateFailed {
						t.Text = it.Message
						t.Why = it.Note
						if t.Why == nil {
							t.Why = note(i18n.F("%s could not be read in %s.", i18n.M(st.Title), i18n.V(s.Conn)))
						}
						return t
					}
				}
				continue
			}
			if !st.On || st.Skipped {
				continue
			}
			a := s.action(st.Action)
			n := 0
			if st.Later {
				n = 1
			}
			for _, it := range st.Items {
				if len(it.Problems) > 0 {
					t.Why, t.Text = note(i18n.F("The check found a problem in %s.", i18n.V(s.Conn))), it.Problems[0]
					return t
				}
				if it.Idle() {
					same = true
				} else {
					n++
				}
			}
			changes += n
			makes = makes || n > 0 && a != nil && a.MakesNew(st.Action)
		}
	}
	t.Changes, t.Kinds = changes, p.thingKinds()
	switch {
	case makes:
		t.State = ThingWillMake
	case changes > 0:
		t.State = ThingWillChange
	case same:
		t.State = ThingAlready
	case could:
		t.State, t.Why, t.Unmet = ThingLeftOut, left, p.unmet()
	default:
		t.State = ThingRead
	}
	return t
}

// sampleBlock works out the first thing only, and keeps nothing.
func (e *Engine) sampleBlock(ctx context.Context, p *Plan, d Def, st Stage, s *System, sc scope, row both, searcher *index.Searcher) error {
	t, err := e.planThing(ctx, &clock{stop: ctx.Done()}, p, d, st, s, sc, row, searcher)
	if err != nil {
		s.Blocked = why(err)
		return nil
	}
	s.Things.inner = t.Systems
	s.Steps[0].Later = true // later steps cannot use what one thing gives
	return nil
}

// atOnce is how many things of the block may run at the same time: as many as each of its actions
// allows.
func (st Stage) atOnce() int {
	most := contract.MaxAtOnce
	for _, x := range allStages(st.Block) {
		if a := x.Def.ActionOf(); a != nil && x.Model == nil {
			most = min(most, a.Together())
		}
	}
	return most
}

// changes says a step of the block changes something.
func (st Stage) changes() bool {
	return slices.ContainsFunc(allStages(st.Block), func(x Stage) bool { return len(x.Def.Parts) > 0 && x.Def.Changes() })
}

// Pair is a thing of a list as its run keeps it: with the copy whoever asked for the plan may see.
type Pair struct {
	Real any `json:"real"`
	// Seen is that copy, when it is not the same. What is hidden without a stand-in is Hidden.
	Seen   any  `json:"seen,omitempty"`
	Differ bool `json:"differ,omitempty"`
}

const hiddenKey = "\u0000hidden"

func keepPair(x both) *Pair {
	if !x.hides() {
		return &Pair{Real: x.real}
	}
	return &Pair{Real: x.real, Seen: markHidden(x.seen), Differ: true}
}

func (p *Pair) both() both {
	switch {
	case p == nil:
		return both{}
	case !p.Differ:
		return both{p.Real, p.Real}
	}
	return both{p.Real, unmarkHidden(p.Seen)}
}

func markHidden(v any) any {
	switch x := v.(type) {
	case hidden:
		return map[string]any{hiddenKey: true}
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = markHidden(y)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, y := range x {
			out[k] = markHidden(y)
		}
		return out
	}
	return v
}

func unmarkHidden(v any) any {
	switch x := v.(type) {
	case []any:
		for i, y := range x {
			x[i] = unmarkHidden(y)
		}
	case map[string]any:
		if x[hiddenKey] == true {
			return hidden{}
		}
		for k, y := range x {
			x[k] = unmarkHidden(y)
		}
	}
	return v
}

// Checking is how far a check is.
type Checking struct {
	// Checked things of Of were planned. Of grows while the check finds more lists.
	Checked, Of int
}

type progress struct{ done, of atomic.Int64 }

func (p *progress) add(n int) {
	if p != nil {
		p.of.Add(int64(n))
	}
}

func (p *progress) checked(n int) {
	if p != nil {
		p.done.Add(int64(n))
	}
}

type progressKey struct{}

func progressOf(ctx context.Context) *progress {
	p, _ := ctx.Value(progressKey{}).(*progress)
	return p
}

// planCheck is a plan that is being worked out in the background.
type planCheck struct {
	progress
	cancel context.CancelFunc
	over   chan struct{}
	plan   *Plan
	err    error
	at     time.Time
}

// StartCheck works out a plan as Plan does, in the background, and returns the id WaitCheck and
// StopCheck take. ctx is the context the check goes on in, not a request's.
func (e *Engine) StartCheck(ctx context.Context, id string, req Request, prepare Prepare) string {
	ctx, cancel := context.WithCancel(ctx)
	c := &planCheck{cancel: cancel, over: make(chan struct{}), at: e.cfg.Now()}
	key := newID()
	e.mu.Lock()
	for k, old := range e.checks {
		if c.at.Sub(old.at) > PlanTTL {
			select {
			case <-old.over:
				delete(e.checks, k)
			default:
			}
		}
	}
	e.checks[key] = c
	e.mu.Unlock()
	go func() {
		defer cancel()
		defer close(c.over)
		c.plan, c.err = e.Plan(context.WithValue(ctx, progressKey{}, &c.progress), id, req, prepare)
	}()
	return key
}

// WaitCheck waits until the check is over or ctx ends. The plan is nil while the check goes on.
func (e *Engine) WaitCheck(ctx context.Context, key string) (*Plan, Checking, error) {
	e.mu.Lock()
	c := e.checks[key]
	e.mu.Unlock()
	if c == nil {
		return nil, Checking{}, ErrNotFound
	}
	select {
	case <-c.over:
		return c.plan, c.reached(), c.err
	case <-ctx.Done():
	}
	// Both can be so at once.
	select {
	case <-c.over:
		return c.plan, c.reached(), c.err
	default:
		return nil, c.reached(), nil
	}
}

func (c *planCheck) reached() Checking {
	return Checking{Checked: int(c.done.Load()), Of: int(c.of.Load())}
}

// StopCheck ends the check. Nothing was changed.
func (e *Engine) StopCheck(key string) {
	e.mu.Lock()
	c := e.checks[key]
	delete(e.checks, key)
	e.mu.Unlock()
	if c != nil {
		c.cancel()
	}
}
