// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"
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

// failedStates are those of a thing that did not work.
var failedStates = []string{ThingFailed, ThingCheck, ThingWrong}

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
			if !slices.Contains(failedStates, line.State) {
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
	return p.rowID(st.Each.Step, st.Each.Table, st.Each.List, p.source)
}

// rowID is the path to the id column of a table or a list made from one.
func (p *Plan) rowID(step, key, path string, source func(string) *System) string {
	inside := ""
	for key == "" {
		s := source(step)
		if s == nil || s.List == nil {
			return ""
		}
		from, ok := s.List.From(path)
		if !ok {
			return ""
		}
		if path == contract.ListDifferent || path == contract.ListSame {
			inside += contract.SideFirst + "."
		}
		key, step, path = from.Table, from.Step, from.List
	}
	if t, _, err := p.tableOf(key); err == nil && t.head.ID != "" {
		return inside + t.head.ID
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

// leftThing is what the check found for a thing that a person left out since.
type leftThing struct {
	State   string    `json:"state"`
	Why     *i18n.Msg `json:"why,omitempty"`
	Changes int       `json:"changes,omitempty"`
	Kinds   Kinds     `json:"kinds,omitzero"`
}

// LeaveOut leaves things out of a checked plan's block, or with out false takes back those that were
// left out, exactly as they were checked. Without numbers it is about all of them. Only what would
// change something counts. The plan it returns takes the place of the one before, under the same id.
func (e *Engine) LeaveOut(ctx context.Context, planID, block string, numbers []int, out bool) (*Plan, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	was := e.plans[planID]
	if was == nil || e.cfg.Now().After(was.Expires) || e.cfg.Rules.Current() != nil && was.Who != rules.From(ctx) {
		return nil, fmt.Errorf("plan %q: %w", planID, ErrNotFound)
	}
	i := slices.IndexFunc(was.Systems, func(s *System) bool { return s.Things != nil && (s.Stage == block || s.Things.ID == block) })
	if i < 0 {
		return nil, fmt.Errorf("list %q: %w", block, ErrNotFound)
	}
	// Whoever reads the plan now, or is about to start it, has it as it was.
	p, b := *was, *was.Systems[i].Things
	s, err := was.Systems[i].withThings(&b)
	if err != nil {
		return nil, err
	}
	p.Systems = slices.Clone(was.Systems)
	p.Systems[i] = s
	all, err := e.cfg.Store.loadIndex(b.ID)
	if err != nil {
		return nil, err
	}
	about := map[int]bool{}
	for _, n := range numbers {
		about[n] = true
	}
	if b.Base == "" {
		b.Base = b.Digest
	}
	digest := sha256.New()
	digest.Write([]byte(b.Base))
	b.LeftOut = 0
	for j := range all {
		t := &all[j]
		switch about := len(numbers) == 0 || about[t.N]; {
		case about && out && t.todo():
			t.Left = &leftThing{State: t.State, Why: t.Why, Changes: t.Changes, Kinds: t.Kinds}
			t.State, t.Changes, t.Kinds, t.Why = ThingLeftOut, 0, Kinds{}, note(i18n.F("You left it out."))
		case about && !out && t.Left != nil:
			t.State, t.Changes, t.Kinds, t.Why, t.Left = t.Left.State, t.Left.Changes, t.Left.Kinds, t.Left.Why, nil
		}
		if t.Left != nil {
			b.LeftOut++
			fmt.Fprintf(digest, "\n%d %s", t.N, t.Name)
		}
	}
	if b.Digest = b.Base; b.LeftOut > 0 {
		b.Digest = hex.EncodeToString(digest.Sum(nil))
	}
	undo := b.Undo
	b.tally(all)
	b.Undo = undo
	if err := e.cfg.Store.saveIndex(b.ID, all); err != nil {
		return nil, err
	}
	p.kept = slices.ContainsFunc(p.Blocks(), func(s *System) bool { return s.Things.LeftOut > 0 })
	p.Brake = p.brake(p.rules, p.last)
	e.plans[planID] = &p
	return &p, nil
}

// withThings is a copy of a block that holds b. What the block gives is worked out again.
func (s *System) withThings(b *Things) (*System, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	c := &System{}
	if err := json.Unmarshal(raw, c); err != nil {
		return nil, err
	}
	c.Things, c.unmet, c.seen, c.conn, c.now, c.after = b, s.unmet, s.seen, s.conn, s.now, s.after
	return c, nil
}

// FailedLast is how many things did not work the last time the task ran: those that Choice.FailedLast
// takes.
func (e *Engine) FailedLast(task string) int {
	if e.cfg.Store == nil {
		return 0
	}
	last, _, err := e.lastRun(task, "")
	if err != nil || last == nil {
		return 0
	}
	n := 0
	for _, s := range last.Plan.Blocks() {
		for _, state := range failedStates {
			n += s.Things.Counts[state]
		}
	}
	return n
}
