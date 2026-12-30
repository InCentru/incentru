// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/i18n"
)

// UndoWhat picks what StartUndo takes back. Its zero value is everything the run changed.
type UndoWhat struct {
	// Block is the key of the block to undo things of; empty is every block.
	Block string
	// State takes back only the things that ended so, and Numbers only those things.
	State   string
	Numbers []int
	// Picks uses the index of each block separately. Items names plain changes.
	Picks map[string]map[int]bool
	Items map[string]bool
}

func (w UndoWhat) all() bool {
	return w.Picks == nil && w.Items == nil && w.Block == "" && w.State == "" && len(w.Numbers) == 0
}

// PicksThing says whether the undo includes this row of the block.
func (w UndoWhat) PicksThing(s *System, t Thing) bool {
	return t.canUndo() && (w.Picks == nil || w.Picks[s.Things.ID][t.N]) && (w.Block == "" || w.Block == s.Stage) && (w.State == "" || w.State == t.State) &&
		(len(w.Numbers) == 0 || slices.Contains(w.Numbers, t.N))
}

func (t Thing) canUndo() bool { return t.Undo == "yes" || t.Undo == "part" }

// StartUndo takes back what a run with a block changed, in the background: the last change first.
// Stop stops it between two things. A paused run ends first.
func (e *Engine) StartUndo(ctx context.Context, id string, what UndoWhat) (*Run, error) {
	if !e.claim(id) {
		return nil, ErrRunning
	}
	r, unhold, err := e.readyUndo(ctx, id, what)
	if err != nil {
		e.release(id)
		return nil, err
	}
	go func() {
		defer func() {
			e.release(id)
			e.mu.Lock()
			delete(e.snaps, id)
			e.mu.Unlock()
			unhold()
		}()
		e.undoAll(context.WithoutCancel(ctx), r, what)
	}()
	return e.Get(id)
}

func (e *Engine) readyUndo(ctx context.Context, id string, what UndoWhat) (*Run, func(), error) {
	r, done, err := e.pending(id)
	if errors.Is(err, ErrBusy) {
		err = ErrRunning
	}
	if err != nil {
		return nil, nil, err
	}
	defer done()
	if !r.Finished.IsZero() && e.cfg.Now().Sub(r.Finished) > UndoFor {
		return nil, nil, ErrTooLate
	}
	found := len(what.Items) > 0 || what.all() && slices.ContainsFunc(r.Plan.Systems, func(s *System) bool {
		return slices.ContainsFunc(s.Steps, func(st *Step) bool { return slices.ContainsFunc(st.Items, (*Item).CanUndo) })
	})
	for _, s := range r.Plan.Blocks() {
		if found {
			break
		}
		all, err := e.cfg.Store.loadIndex(s.Things.ID)
		if err != nil {
			return nil, nil, err
		}
		found = slices.ContainsFunc(all, func(t Thing) bool {
			// A thing in hand when the run paused gets its state when the run ends.
			return what.PicksThing(s, t) || t.State == ThingRunning
		})
	}
	if !found {
		return nil, nil, ErrNothingUndo
	}
	unhold, err := e.hold(id)
	if err != nil {
		return nil, nil, err
	}
	switch r.State {
	case RunPaused:
		err = e.endPaused(ctx, r)
	case RunWaiting:
		e.cancelWaiting(r)
		r.State, r.Finished = RunCancelled, e.cfg.Now()
	}
	if err == nil {
		e.cfg.Store.clearStop(id)
		r.Was, r.State, r.Why = r.State, RunUndoing, nil
		err = e.save(r)
	}
	if err != nil {
		unhold()
		return nil, nil, err
	}
	return r, unhold, nil
}

func (e *Engine) undoAll(ctx context.Context, r *Run, what UndoWhat) {
	g := e.handOf(ctx, r)
	e.undoSystems(ctx, g, r, what)
	left, undone := false, false
	for _, s := range r.Plan.Systems {
		if b := s.Things; b != nil {
			undone = undone || b.Counts[ThingUndone] > 0
			left = left || b.Changes > 0 && slices.ContainsFunc([]string{ThingMade, ThingChanged, ThingFailed, ThingCheck}, func(x string) bool { return b.Counts[x] > 0 })
			continue
		}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				undone = undone || it.State == StateUndone
				left = left || st.Changes && it.State == StateDone && !it.Unchanged
			}
		}
	}
	r.State, r.Was = r.Was, ""
	if undone && !left {
		r.State = RunUndone
	}
	e.cfg.Store.clearStop(r.ID)
	if err := e.save(r); err != nil {
		e.cfg.Log.Warn("a task run could not be saved", "run", r.ID, "err", err)
	}
	e.tellEnded(ctx, r, true)
}

// undoSystems takes back what the run changed, its last step first, and says why a part of it could
// not be.
func (e *Engine) undoSystems(ctx context.Context, g *hand, r *Run, what UndoWhat) (why *i18n.Msg, text string) {
	for _, s := range slices.Backward(r.Plan.Systems) {
		if s.Things != nil {
			if n := e.undoThings(ctx, g, s, what); n > 0 && why == nil && text == "" {
				why = note(i18n.F("%s of the things inside it could not be undone.", i18n.V(plainText(float64(n)))))
			}
			continue
		}
		if !what.all() && len(what.Items) == 0 {
			continue
		}
		var ids []string
		for _, st := range s.Steps {
			if !what.all() {
				for _, it := range st.Items {
					if what.Items[it.ID] && it.CanUndo() {
						ids = append(ids, it.ID)
					}
				}
			} else if slices.ContainsFunc(st.Items, (*Item).CanUndo) {
				ids = append(ids, st.ID)
			}
		}
		if len(ids) == 0 {
			continue
		}
		steps, _, err := e.undoRun(ctx, r, ids, false)
		if err != nil && why == nil && text == "" {
			text = err.Error()
		}
		for _, u := range steps {
			if !u.OK && why == nil && text == "" {
				why, text = u.Note, u.Message
			}
		}
	}
	return why, text
}

// undoThings takes back the things of the block that what picks, the last one first, and returns
// how many could not be.
func (e *Engine) undoThings(ctx context.Context, g *hand, s *System, what UndoWhat) (lost int) {
	all, err := e.cfg.Store.loadIndex(s.Things.ID)
	if err != nil {
		return 1
	}
	c := &clock{stop: ctx.Done()}
	if e.cfg.Given != nil {
		c.stop = e.cfg.Given.Stop
	}
	paced := withPace(ctx, &pace{clock: c})
	saved := e.cfg.Now()
	for i := range slices.Backward(all) {
		if !what.PicksThing(s, all[i]) {
			continue
		}
		if g.stopping() || !c.wait(ctx) {
			break
		}
		line := e.undoThing(paced, g, s, all[i])
		if line.State != ThingUndone {
			lost++
		}
		g.mu.Lock()
		all[i] = line
		if now := e.cfg.Now(); now.Sub(saved) >= thingsEvery {
			saved = now
			s.Things.tally(all)
			_ = e.cfg.Store.saveIndex(s.Things.ID, all)
		}
		g.beat()
		g.mu.Unlock()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	s.Things.tally(all)
	_ = e.cfg.Store.saveIndex(s.Things.ID, all)
	return lost
}

func (e *Engine) undoThing(ctx context.Context, g *hand, s *System, line Thing) Thing {
	line.Why, line.Text = nil, ""
	t, err := e.cfg.Store.loadThing(s.Things.ID, line.N)
	if err != nil {
		line.Text = err.Error()
		return line
	}
	t.Root = g.root.ID
	g.attach(t)
	// The file says that the undo began, for when this process ends in the middle of it.
	was := t.State
	t.State = RunUndoing
	if err := e.cfg.Store.saveThing(t, true); err != nil {
		line.Text = err.Error()
		return line
	}
	t.State = was
	line.Why, line.Text = e.undoSystems(ctx, g, t, UndoWhat{})
	line.Undo = undoOf(t)
	if why := t.unknown(); e.cfg.Given != nil && why != nil {
		line.State, line.Why, line.Text = ThingCheck, why, ""
	}
	if line.Why == nil && line.Text == "" && !line.canUndo() {
		line.State, t.State = ThingUndone, RunUndone
		if line.Undo != "" {
			line.Why = note(i18n.F("A part of what it changed can't be undone from here."))
		}
	}
	if err := e.save(t); err != nil {
		e.cfg.Log.Warn("a thing of a task run could not be saved", "run", g.root.ID, "thing", line.N, "err", err)
	}
	return line
}

// undoCut ends an undo whose process stopped. A thing whose undo had begun is for the person to
// check: nobody can tell how far it got.
func (e *Engine) undoCut(ctx context.Context, r *Run) {
	g := e.handOf(ctx, r)
	for _, s := range r.Plan.Blocks() {
		all, err := e.cfg.Store.loadIndex(s.Things.ID)
		if err != nil {
			continue
		}
		for i := range all {
			line := &all[i]
			if !line.canUndo() {
				continue
			}
			t, err := e.cfg.Store.loadThing(s.Things.ID, line.N)
			switch {
			case err != nil:
			case t.State == RunUndone:
				line.State, line.Undo = ThingUndone, undoOf(t)
			case t.State == RunUndoing:
				line.State, line.Undo = ThingCheck, ""
				line.Why, line.Text = note(i18n.F("incentru stopped while this was undone: check it in %s.", i18n.V(strings.Join(s.Things.Conns, ", ")))), ""
				t.State = RunStopped
				_ = e.cfg.Store.saveThing(t, true)
			}
		}
		g.mu.Lock()
		s.Things.tally(all)
		g.mu.Unlock()
		_ = e.cfg.Store.saveIndex(s.Things.ID, all)
	}
	r.State, r.Was = r.Was, ""
	_ = e.save(r)
}

// undoBlocks is Undo of a whole run with a block: it waits until everything is undone.
func (e *Engine) undoBlocks(ctx context.Context, id string) ([]UndoStep, *Run, error) {
	if _, err := e.StartUndo(ctx, id, UndoWhat{}); err != nil {
		return nil, nil, err
	}
	r, err := e.Wait(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	var out []UndoStep
	for _, s := range slices.Backward(r.Plan.Systems) {
		if s.Things != nil {
			out = append(out, s.undoneThings())
			continue
		}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.State == StateUndone || it.CanUndo() {
					out = append(out, UndoStep{ID: it.ID, Conn: s.Conn, Title: st.Title, OK: it.State == StateUndone})
				}
			}
		}
	}
	return out, r, nil
}

func (s *System) undoneThings() UndoStep {
	return UndoStep{ID: s.Steps[0].ID, Conn: strings.Join(s.Things.Conns, ", "), Title: s.Spec.Title, OK: s.Things.Undo != "yes" && s.Things.Undo != "part",
		Note: note(i18n.F("%s: %s", ThingStateMsg(ThingUndone), i18n.V(plainText(float64(s.Things.Counts[ThingUndone])))))}
}
