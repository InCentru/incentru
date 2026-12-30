// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"errors"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// Night is when a script starts each day on this computer and how long it usually runs.
type Night struct {
	At      string `json:"at"`
	Minutes int    `json:"minutes"`
}

// Only the id of the encrypted comparison goes in the routines' state.
type nightState struct {
	Night
	Owner    rules.Caller `json:"owner,omitzero"`
	ScriptAt time.Time    `json:"script_at"`
	Before   string       `json:"before,omitempty"`
}

const (
	beforeLead  = 5 * time.Minute
	afterMargin = 2 * time.Minute
)

func (n Night) next(from time.Time) time.Time {
	return Next(contract.Schedule{Every: "day", At: n.At}, from)
}

func (n nightState) due() time.Time {
	if n.Before == "" {
		return n.ScriptAt.Add(-beforeLead)
	}
	return n.ScriptAt.Add(time.Duration(n.Minutes)*time.Minute + afterMargin)
}

func (e *Engine) ownsNight(ctx context.Context, n nightState) bool {
	set := e.cfg.Rules.Current()
	return set == nil || rules.From(ctx).Machine || set.Asker(n.Owner) == rules.From(ctx)
}

// BesideNight returns the task's nightly comparison, or nil when it is off.
func (e *Engine) BesideNight(ctx context.Context, task string) (*Night, error) {
	st, err := e.st.state()
	if err != nil {
		return nil, err
	}
	n, ok := st.Nights[task]
	if !ok || !e.ownsNight(ctx, n) {
		return nil, nil
	}
	return &n.Night, nil
}

// SetBesideNight schedules a daily comparison, or turns it off with nil.
func (e *Engine) SetBesideNight(ctx context.Context, task string, night *Night) error {
	var next nightState
	if night != nil {
		if _, _, err := at(night.At); err != nil || len(night.At) != 5 || night.Minutes < 1 || night.Minutes > 22*60 {
			return &tasks.InputError{Msg: i18n.F("Give the script's start time as HH:MM and a duration of 1 to 1320 minutes.")}
		}
		d, err := e.cfg.Tasks.Def(ctx, task)
		if err != nil {
			return err
		}
		if why := d.NightProblem(); why != nil {
			return &tasks.InputError{Msg: *why}
		}
		task = d.ID
		next = nightState{Night: *night, Owner: rules.From(ctx), ScriptAt: night.next(e.cfg.Now())}
	}
	err := e.st.update(func(st *stateFile) error {
		if old, ok := st.Nights[task]; ok {
			if !e.ownsNight(ctx, old) {
				return ErrNotFound
			}
			if night != nil && old.Night == *night {
				return nil
			}
			if old.Before != "" {
				_ = e.cfg.Tasks.DropBeside(ctx, old.Before)
			}
			delete(st.Nights, task)
		}
		if night != nil {
			if st.Nights == nil {
				st.Nights = map[string]nightState{}
			}
			st.Nights[task] = next
		}
		return nil
	})
	if err == nil {
		e.Kick()
	}
	return err
}

// nights starts only reads that are due. A missed Before cannot be caught up like a routine.
// The reads go on in the background, so only Loop calls it: a command that ticks once may end
// before they do.
func (e *Engine) nights(ctx context.Context) {
	if e.cfg.Env == nil || e.cfg.Tasks == nil {
		return
	}
	st, err := e.st.state()
	if err != nil {
		e.cfg.Log.Warn("the nightly comparisons cannot be read", "error", err)
		return
	}
	for task, n := range st.Nights {
		if ctx.Err() != nil || e.cfg.Now().Before(n.due()) {
			continue
		}
		err := e.st.update(func(current *stateFile) error {
			now := e.cfg.Now()
			n, on := current.Nights[task]
			if !on || now.Before(n.due()) {
				return nil // turned off or changed since Tick read it
			}
			owner, ok := e.owned(rules.For(ctx, n.Owner), n.Owner)
			if !ok {
				return nil
			}
			if _, err := e.cfg.Tasks.Def(owner, task); errors.Is(err, tasks.ErrNotFound) {
				delete(current.Nights, task) // the task was deleted
				return nil
			}
			// After a long absence, remember at most the last week.
			if n.ScriptAt.Before(now.Add(-tasks.BesideKept)) {
				n.Before, n.ScriptAt = "", n.next(now.Add(-tasks.BesideKept))
			}
			for !now.Before(n.due()) {
				if err := e.nightRead(owner, task, &n, now); err != nil {
					return err
				}
				if n.Before != "" {
					break
				}
				n.ScriptAt = n.next(n.ScriptAt.In(now.Location()))
			}
			current.Nights[task] = n
			return nil
		})
		if err != nil {
			e.cfg.Log.Warn("the nightly comparison could not be kept", "error", err)
		}
	}
}

func (e *Engine) nightRead(ctx context.Context, task string, n *nightState, now time.Time) error {
	te := e.cfg.Tasks
	if n.Before == "" {
		if n.ScriptAt.In(now.Location()).Format("15:04") != n.At {
			return te.MissBeside(task, n.ScriptAt, i18n.F("Missed Before because the local clock changed."))
		}
		if !now.Before(n.ScriptAt) {
			why := i18n.F("Missed Before. The computer or incentru may have been off.")
			if now.Sub(n.ScriptAt) <= Late {
				why = i18n.F("Too late for Before. The script may already have started.")
			}
			return te.MissBeside(task, n.ScriptAt, why)
		}
		id, err := te.NightBefore(ctx, task, n.ScriptAt)
		if err != nil {
			return te.MissBeside(task, n.ScriptAt, tasks.BesideWhy(err, i18n.F("Before could not start. Check the task and its inputs.")))
		}
		n.Before = id
		return nil
	}

	id, due := n.Before, n.due()
	n.Before = ""
	b, err := te.GetBeside(ctx, id)
	switch {
	case err != nil:
		return te.MissBeside(task, n.ScriptAt, i18n.F("What Before read is no longer available."))
	case b.State != tasks.BesideWaiting:
		return nil // a Before that failed, or ends this late, is remembered with its own reason
	case now.Sub(due) > Late:
		_ = te.DropBeside(ctx, id)
		return te.MissBeside(task, n.ScriptAt, i18n.F("Missed After. Too much time has passed to compare."))
	}
	if err := te.NightAfter(ctx, id, n.ScriptAt); err != nil {
		_ = te.DropBeside(ctx, id)
		return te.MissBeside(task, n.ScriptAt, tasks.BesideWhy(err, i18n.F("After could not start.")))
	}
	return nil
}
