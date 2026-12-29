// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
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
		r.Plan.restorePasswords(inputs)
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

// undoUnsure is what a person reads of a change whose undo gave no clear answer.
func undoUnsure(s *System) *i18n.Msg {
	return note(i18n.F("It is not known whether this was undone: check it in %s.", i18n.V(s.Conn)))
}

// unknown says why nobody can tell the outcome of a change of the run, or nil when all are known.
func (r *Run) unknown() *i18n.Msg {
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if st.Changes && it.State == StateStopped {
					return it.Note
				}
			}
		}
	}
	return nil
}

// refusedWhole says that the failed call of the action a changed nothing: the connector says so, or
// the system refused the one request of the action that changes something.
func refusedWhole(f *agentv2.Failed, a *contract.Action) bool {
	if f.GetNoSideEffects() {
		return true
	}
	switch f.GetError().GetCode() {
	case agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED,
		agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, agentv2.ErrorCode_ERROR_CODE_CONFLICT, agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED:
		return sentOnce(a)
	}
	return false
}

// restorePasswords fills only the password fields that the file explicitly
// takes from the answer. A literal redaction marker elsewhere is never a
// request for the password.
func (p *Plan) restorePasswords(inputs map[string]any) {
	for _, key := range p.Passwords {
		if pw, _ := inputs[key].(string); pw != "" && pw != Redacted {
			p.fillPassword(key, pw)
		}
	}
}

func (p *Plan) fillPassword(key, pw string) {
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
