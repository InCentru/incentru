// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
)

// hiringModule makes an account, gives it a laptop when one was picked, and adds it to teams that
// only the new account's answer tells.
const hiringModule = `{"contract":1,"key":"hr","name":"Example HR","kind":"builtin","version":"1","language":9,
"actions":{"create":{"undo":{"action":"remove","input":{"id":"out.id"}}},"remove":{"undo":false},
  "hand_out":{"undo":"take_back"},"take_back":{},"add_member":{"undo":"remove_member"},"remove_member":{}},
"tasks":[{"key":"hire","title":"Add a colleague","inputs":[
    {"key":"who","label":"Who","type":"text","required":true},{"key":"laptop","label":"Laptop","type":"text"}],
  "steps":[
    {"key":"create","title":"Make the account","action":"create","input":{"name":"input.who"}},
    {"key":"laptop","title":"Give them the laptop","action":"hand_out","when":"present(input.laptop)",
     "input":{"laptop":"input.laptop","to":"steps.create.out.id"}},
    {"key":"teams","title":"Add them to the teams","action":"add_member","each":"steps.create.out.teams",
     "input":{"team":"item","id":"steps.create.out.id"}}]}]}`

// The number of changes leaves out a step that is not needed, and once the task ran it is what the
// task did.
func TestTheNumberOfChangesIsWhatTheTaskMakes(t *testing.T) {
	m, err := contract.Parse([]byte(hiringModule))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name          string
		laptop        any
		teams         []any
		planned, made int
		did           []string
	}{
		{"without a laptop", nil, []any{"a", "b", "c"}, 2, 4,
			[]string{`create {"name":"ana"}`, `add_member {"id":"u7","team":"a"}`, `add_member {"id":"u7","team":"b"}`, `add_member {"id":"u7","team":"c"}`}},
		{"with a laptop", "LAP-1", []any{}, 3, 2,
			[]string{`create {"name":"ana"}`, `hand_out {"laptop":"LAP-1","to":"u7"}`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, f := newEngine(t, nil)
			e.cfg.Conns = func() ([]Conn, error) {
				return []Conn{{Connection: local.Connection{ID: "c1", Name: "staff", Connector: "hr"}, C: fakeConn{m}}}, nil
			}
			f.outs["create"] = map[string]any{"id": "u7", "teams": c.teams}
			in := map[string]any{"who": "ana"}
			if c.laptop != nil {
				in["laptop"] = c.laptop
			}
			ctx := context.Background()
			p, err := e.Plan(ctx, "task:staff:hire", Request{Inputs: in}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if n, _ := p.Changes(); n != c.planned || p.Systems[0].Steps[1].Skipped != (c.laptop == nil) {
				t.Errorf("planned: %d, the laptop %+v", n, p.Systems[0].Steps[1])
			}
			r, err := e.Start(ctx, p.ID, By{}, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if r = wait(t, e, r.ID); r.State != RunDone || !slices.Equal(f.changes(), c.did) {
				t.Fatalf("run: %s %v", r.State, f.changes())
			}
			if n, systems := r.Changes(); n != c.made || systems != 1 {
				t.Errorf("made: %d in %d systems", n, systems)
			}
			if _, r, err = e.Undo(ctx, r.ID, nil, false); err != nil || r.State != RunUndone {
				t.Fatalf("undo: %v %+v", err, r)
			}
			if n, _ := r.Changes(); n != c.made {
				t.Errorf("after the undo: %d", n)
			}
		})
	}
}
