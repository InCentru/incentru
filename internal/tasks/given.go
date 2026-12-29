// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"

	"github.com/InCentru/incentru/contract"
)

// GivenFile belongs to a single run in its own store. Its caller serializes
// operations on that run. It is never registered with the scheduler.
type GivenFile struct {
	ID       string
	File     contract.OwnTask
	Stop     <-chan struct{}
	Progress func(*Run)
	Checked  func(int)
}

const PrefixGiven = "given:"

func (e *Engine) stopping() bool {
	if g := e.cfg.Given; g != nil {
		select {
		case <-g.Stop:
			return true
		default:
		}
	}
	return false
}

// ContinueGiven recovers an interrupted run before another START or UNDO.
// The caller supplies the file and connections again on every attempt.
func (e *Engine) ContinueGiven(ctx context.Context, r *Run, end bool, inputs map[string]any) (*Run, error) {
	ctx = context.WithoutCancel(ctx)
	switch r.State {
	case RunUndoing:
		e.undoCut(ctx, r)
	case RunPaused, RunRunning:
		if end || r.midChange() || !r.Started.IsZero() && e.cfg.Now().Sub(r.Started) > GoOnFor {
			e.endBlocks(ctx, r)
			e.stopped(r)
			break
		}
		r.again()
		r.Why = nil
		r.Plan.restorePassword(inputs)
		if !e.claim(r.ID) {
			return nil, ErrRunning
		}
		release, err := e.hold(r.ID)
		if err != nil {
			e.release(r.ID)
			return nil, err
		}
		e.execute(ctx, r, false, release)
	}
	return e.Get(r.ID)
}

// UndoGiven waits for the selected changes to be taken back.
func (e *Engine) UndoGiven(ctx context.Context, id string, what UndoWhat) (*Run, error) {
	if !e.claim(id) {
		return nil, ErrRunning
	}
	defer e.release(id)
	r, release, err := e.readyUndo(ctx, id, what)
	if err != nil {
		return nil, err
	}
	defer release()
	e.undoAll(context.WithoutCancel(ctx), r, what)
	return r, nil
}

// VisitThings reads the index once, in plan order.
func (e *Engine) VisitThings(b *Things, visit func(Thing)) error {
	lines, err := e.cfg.Store.loadIndex(b.ID)
	for _, line := range lines {
		visit(line)
	}
	return err
}

// UndoWord describes how much of a plan or a run can be undone.
func (p *Plan) UndoWord() string { return undoWord(undosIn(p)) }
func (r *Run) UndoWord() string  { return undoOf(r) }

// restorePassword fills only the password fields that the file explicitly
// takes from the answer. A literal redaction marker elsewhere is never a
// request for the password.
func (p *Plan) restorePassword(inputs map[string]any) {
	if len(p.Passwords) != 1 {
		return
	}
	key := p.Passwords[0]
	pw, _ := inputs[key].(string)
	if pw == "" || pw == Redacted {
		return
	}
	if p.Inputs == nil {
		p.Inputs = map[string]any{}
	}
	p.Inputs[key] = pw
	for _, s := range p.Systems {
		for _, g := range s.Given {
			if g.Ask != key {
				continue
			}
			if s.Bound[g.Key] == Redacted {
				s.Bound[g.Key] = pw
			}
			if s.Known[g.Key] == Redacted {
				s.Known[g.Key] = pw
			}
			for _, st := range s.Steps {
				for _, it := range st.Items {
					if it.Input[g.Key] == Redacted {
						it.Input[g.Key] = pw
					}
				}
			}
		}
	}
}
