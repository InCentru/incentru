// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/tasks"
)

// longOver is how many systems or clients make a run long: it then goes on by itself while the
// other routines keep their times.
const longOver = 10

// long says whether the routine's run looks over many systems, reports to many clients or runs a task
// that goes through a list.
func (e *Engine) long(ctx context.Context, r contract.Routine) bool {
	for _, d := range r.Do {
		switch {
		case d.Task != nil && e.cfg.Tasks != nil && strings.HasPrefix(d.Task.ID, tasks.PrefixOwn):
			if t, err := e.cfg.Tasks.Def(ctx, d.Task.ID); err == nil && (t.HasBlock() || len(t.Tables) > 0) {
				return true
			}
		case d.CheckUp != nil && len(e.toCheckUp(ctx, *d.CheckUp)) > longOver:
			return true
		case d.Reports != nil:
			n := len(d.Reports.Clients)
			if n == 0 && e.cfg.Clients != nil {
				n = len(e.cfg.Clients())
			}
			if n > longOver {
				return true
			}
		}
	}
	return false
}

// longLock is held while a long run of the routine goes on, so that it never runs twice at once.
func (e *Engine) longLock(r contract.Routine) (func(), error) {
	if err := e.st.ensure(); err != nil {
		return nil, err
	}
	return fileutil.TryLock(filepath.Join(e.st.dir, "long-"+r.ID+".lock"))
}

// apart keeps the run as running and does it apart from the caller. It says false when a run of
// the routine is still going on, and then does nothing.
func (e *Engine) apart(ctx context.Context, r contract.Routine, run *Run) bool {
	unlock, err := e.longLock(r)
	if err != nil {
		return false
	}
	run.State = StateRunning
	if err := e.st.saveRun(run); err != nil {
		e.cfg.Log.Warn("the routine run cannot be kept", "error", err)
	}
	e.setState(r.ID, func(x *state) { x.Last = run.ID })
	e.apartRuns.Go(func() {
		defer unlock()
		mine := *run
		mine.State = ""
		e.execute(ctx, r, &mine, map[string]any{}, nil)
		e.sendSoon(func() { e.flush(ctx) })
	})
	return true
}

// WaitApart waits for the runs that go on by themselves in this process.
func (e *Engine) WaitApart() { e.apartRuns.Wait() }

// endLeft ends the runs an incentru that stopped had left running.
func (e *Engine) endLeft() {
	items, err := e.List()
	if err != nil {
		return
	}
	for _, it := range items {
		for _, run := range e.st.runs(e.cfg.Now()) {
			if run.Routine != it.ID || run.State != StateRunning || run.After != nil {
				continue // one that waits for its task goes on in goOn
			}
			unlock, err := e.longLock(it.Routine)
			if err != nil {
				break // it still goes on, in another process
			}
			if run.Waiting != nil {
				run.State = StateWaiting // goOn looks at its answer again
			} else {
				run.State = StateFailed
				run.Did = append(run.Did, i18n.F("incentru stopped before this was finished."))
				run.Finished = e.cfg.Now()
			}
			if err := e.st.saveRun(run); err != nil {
				e.cfg.Log.Warn("the routine run cannot be kept", "error", err)
			}
			unlock()
		}
	}
}
