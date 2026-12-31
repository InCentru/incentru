// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/tasks"
)

// kindWords say in an error what a kind of change does.
var kindWords = map[string]string{contract.KindRemoved: "removes", contract.KindTurnedOff: "turns off"}

// unbraked are the kinds of change that take something away which the routine's task can make for
// many things, and no rule of the routine or of the task stops.
func (e *Engine) unbraked(ctx context.Context, d contract.DoTask) []string {
	if e.cfg.Tasks == nil {
		return nil
	}
	t, err := e.cfg.Tasks.Def(ctx, d.ID)
	if err != nil {
		return nil
	}
	rules := d.StopIf
	if len(rules) == 0 && t.Own != nil {
		rules = t.Own.StopIf
	}
	lists := t.HasBlock()
	return slices.DeleteFunc(t.TakesAway(), func(kind string) bool {
		return slices.ContainsFunc(rules, func(r contract.OwnStop) bool {
			// A share is one of a list the task goes through with several steps: without one it never stops.
			return (r.MoreThan != nil || lists) && (r.Of == "" || r.Of == kind)
		})
	})
}

// stopsOf are the rules that stop the routine's task: its own, or else those of the task.
func (e *Engine) stopsOf(ctx context.Context, d contract.DoTask) []contract.OwnStop {
	if len(d.StopIf) > 0 || e.cfg.Tasks == nil {
		return d.StopIf
	}
	if t, err := e.cfg.Tasks.Def(ctx, d.ID); err == nil && t.Own != nil {
		return t.Own.StopIf
	}
	return nil
}

// trustsAnswers says the person let the task go by what a model answers without asking them, with a rule
// that stops it at a number of changes.
func (e *Engine) trustsAnswers(ctx context.Context, d contract.DoTask) bool {
	return d.TrustAnswers && contract.BoundsChanges(e.stopsOf(ctx, d))
}

// checkTrust says what a routine that goes by a model's answers without asking lacks.
func (e *Engine) checkTrust(ctx context.Context, r contract.Routine) error {
	for i, d := range r.Do {
		if d.Task == nil || !d.Task.TrustAnswers || e.trustsAnswers(ctx, *d.Task) {
			continue
		}
		return fmt.Errorf("do %d: with trust_answers nobody looks at what the model answered before anything changes: say in stop_if how many changes are too many. "+
			`Such as "stop_if": [{"more_than": 20}]`, i+1)
	}
	return nil
}

// CheckBrake says what a routine with a schedule lacks when its task can take away many things and
// nothing says how many are too many, or when it goes by a model's answers without such a number. A task that is not on this machine is not looked at.
func (e *Engine) CheckBrake(ctx context.Context, r contract.Routine) error {
	if err := e.checkTrust(ctx, r); err != nil {
		return err
	}
	if r.When.Schedule == nil {
		return nil
	}
	for i, d := range r.Do {
		if d.Task == nil {
			continue
		}
		kinds := e.unbraked(ctx, *d.Task)
		if len(kinds) == 0 {
			continue
		}
		var words []string
		for _, k := range kinds {
			words = append(words, kindWords[k])
		}
		stops, err := e.cfg.Tasks.SuggestStop(ctx, d.Task.ID, nil)
		if err != nil {
			return err
		}
		stops = slices.DeleteFunc(stops, func(s contract.OwnStop) bool { return !slices.Contains(kinds, s.Of) })
		raw, _ := json.Marshal(stops)
		return fmt.Errorf("do %d: this task %s things, and on a schedule nobody looks first: say in stop_if when that is too much. "+
			"Such as \"stop_if\": %s", i+1, strings.Join(words, " and "), raw)
	}
	return nil
}

// HasTasks says whether every task of the routine is on this machine, so that CheckBrake could look
// at it.
func (e *Engine) HasTasks(ctx context.Context, r contract.Routine) bool {
	return !slices.ContainsFunc(r.Do, func(d contract.Do) bool {
		if d.Task == nil || e.cfg.Tasks == nil {
			return d.Task != nil
		}
		_, err := e.cfg.Tasks.Def(ctx, d.Task.ID)
		return err != nil
	})
}

// replaceStopped ends the earlier runs of the routine that still wait because the task would have changed
// too much: the new run, which has worked the task out again, stands for them.
func (e *Engine) replaceStopped(run *Run, task string) {
	for _, old := range e.st.runs(e.cfg.Now()) {
		if old.Routine != run.Routine || old.ID == run.ID || old.State != StateWaiting || old.Waiting == nil || !old.Waiting.Stopped || old.Waiting.Task != task {
			continue
		}
		if err := e.cfg.Approvals.Withdraw(Session, old.ApprovalID); err != nil {
			continue // it has its answer, and goes on with that
		}
		old.State = StateExpired
		old.Did = append(old.Did, i18n.F("A newer run took its place."))
		e.finishRun(old, foundOf(old))
	}
}

// ErrNothingToCheck says a routine has no task that could be worked out now: it starts none, or what
// its task is about is only known when something changed or was found.
var ErrNothingToCheck = errors.New("there is nothing to check before this routine runs")

// CheckRequest is the first task of the routine and what a run now would ask of it, to work out what
// would change without a run.
func (e *Engine) CheckRequest(ctx context.Context, id string) (task string, req tasks.Request, err error) {
	it, err := e.Get(id)
	if err != nil {
		return "", req, err
	}
	if it.Problem != "" {
		return "", req, errors.New(it.Problem)
	}
	i := slices.IndexFunc(it.Do, func(d contract.Do) bool { return d.Task != nil })
	if i < 0 || it.When.Change != nil || it.When.Found != nil {
		return "", req, ErrNothingToCheck
	}
	d := *it.Do[i].Task
	req, err = e.request(ctx, it.Routine, d, e.vars(it.Routine, nil, e.cfg.Now()))
	return d.ID, req, err
}
