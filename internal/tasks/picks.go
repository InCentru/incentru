// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// Choice takes only some of the things a task's list has. One of First, IDs and FailedLast is set.
type Choice struct {
	// Block is the step the choice is for; empty for every one at the top of the task.
	Block string `json:"block,omitempty"`
	// First is how many to take from the start of the list.
	First int `json:"first,omitempty"`
	// IDs are the values of the column that names a row, or without one the names of the things.
	IDs []string `json:"ids,omitempty"`
	// FailedLast takes those that did not work the last time the task ran.
	FailedLast bool `json:"failed_last,omitempty"`
}

// chosen are the things that meet every condition.
func chosen(rows rowSet, k *picker) (rowSet, error) {
	if len(k.where) == 0 {
		return rows, nil
	}
	var at []int
	err := eachRow(rows, func(i int, x rowOf) error {
		if x.meetsAll(k) {
			at = append(at, i)
		}
		return nil
	})
	return someRows{rows, at}, err
}

// pick takes the things the person chose.
func (e *Engine) pick(p *Plan, st Stage, rows rowSet) (rowSet, error) {
	c := *p.req.Pick
	if c.Block != "" && c.Block != st.Key {
		return rows, nil
	}
	if c.First > 0 {
		at := make([]int, min(c.First, rows.Len()))
		for i := range at {
			at[i] = i
		}
		return someRows{rows, at}, nil
	}
	id := e.idOf(p, st)
	want := map[string]bool{}
	for _, x := range c.IDs {
		want[foldKey(x)] = true
	}
	name := func(x any) string {
		if v := foldKey(firstAt(x, id)); id != "" && v != "" {
			return v
		}
		return foldKey(thingName(x))
	}
	if c.FailedLast {
		last, b, err := e.lastRun(p.Task, st.Key)
		if err != nil {
			return nil, err
		}
		if last == nil {
			return nil, whyNot(i18n.F("The task has no finished run yet, so nothing failed the last time."))
		}
		var all []Thing
		if b != nil {
			if all, _, err = e.Things(b.ID, ThingQuery{}); err != nil {
				return nil, err
			}
		}
		for _, line := range all {
			if !slices.Contains([]string{ThingFailed, ThingCheck, ThingWrong}, line.State) {
				continue
			}
			t, err := e.cfg.Store.loadThing(b.ID, line.N)
			if err != nil {
				return nil, err
			}
			want[markOf(t.Thing.both().real, id)] = true
		}
		name = func(x any) string { return markOf(x, id) }
	}
	at := []int{}
	err := eachRow(rows, func(i int, x rowOf) error {
		if want[name(x.real)] {
			at = append(at, i)
		}
		return nil
	})
	return someRows{rows, at}, err
}

// idOf is the field that names a thing of the block, when its list is a table or was made from one.
func (e *Engine) idOf(p *Plan, st Stage) string {
	key, step := st.Each.Table, st.Each.Step
	for key == "" {
		s := p.source(step)
		if s.List == nil || s.List.Do == contract.ListGroup || s.List.Do == contract.ListTotal {
			return ""
		}
		key, step = s.List.Table, s.List.Step
	}
	if t, _, err := p.tableOf(key); err == nil {
		return t.head.ID
	}
	return ""
}

// markOf stands for a thing in another run: by the field that names it, or by all of it.
func markOf(x any, id string) string {
	if v := foldKey(firstAt(x, id)); id != "" && v != "" {
		return "id:" + v
	}
	raw, _ := json.Marshal(x)
	sum := sha256.Sum256(raw)
	return "all:" + hex.EncodeToString(sum[:])
}

// Keep leaves out, of a checked plan's block, every thing that would change something but those with
// the numbers.
func (e *Engine) Keep(planID, block string, numbers []int) (*Plan, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.plans[planID]
	if p == nil || e.cfg.Now().After(p.Expires) {
		return nil, ErrNotFound
	}
	i := slices.IndexFunc(p.Systems, func(s *System) bool { return s.Things != nil && (s.Stage == block || s.Things.ID == block) })
	if i < 0 {
		return nil, ErrNotFound
	}
	b := p.Systems[i].Things
	all, err := e.cfg.Store.loadIndex(b.ID)
	if err != nil {
		return nil, err
	}
	digest := sha256.New()
	digest.Write([]byte(b.Digest))
	for j := range all {
		t := &all[j]
		if keep := slices.Contains(numbers, t.N); t.todo() && !keep {
			t.State, t.Changes, t.Why = ThingLeftOut, 0, note(i18n.F("You left it out."))
			t.Kinds = Kinds{}
			digest.Write([]byte(t.Name + "\n"))
		}
	}
	b.Digest = hex.EncodeToString(digest.Sum(nil))
	undo := b.Undo
	b.tally(all)
	b.Undo = undo
	if err := e.cfg.Store.saveIndex(b.ID, all); err != nil {
		return nil, err
	}
	p.kept, p.Brake = true, p.brake(p.rules, p.last)
	return p, nil
}
