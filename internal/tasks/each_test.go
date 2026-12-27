// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

func people(names ...string) []Each {
	var out []Each
	for _, n := range names {
		out = append(out, Each{Person: n})
	}
	return out
}

func TestOnePlanForSeveralPeople(t *testing.T) {
	env, _ := secrets.NewEnvelope(secrets.NewOrgKey())
	e, f := newEngine(t, NewStore(t.TempDir(), env))
	// Turning ada off fails.
	run := e.cfg.Run
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		r, detail := run(ctx, task)
		if inv := task.GetInvoke(); !task.GetDryRun() && inv.GetAction() == "disable" && strings.Contains(string(inv.GetInputJson()), "ada") {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{}}}, "no such account"
		}
		return r, detail
	}
	ctx := context.Background()
	p, err := e.Plan(ctx, "task:directory:out", Request{Inputs: map[string]any{"groups": "sales"}, Each: people("ada", "omar"),
		Steps: map[string]bool{"directory/leave": true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if changes, systems := p.Changes(); changes != 6 || systems != 1 || len(p.Systems) != 2 {
		t.Fatalf("%d changes in %d systems, %d parts", changes, systems, len(p.Systems))
	}
	if s := p.Systems[1]; s.For.Name != "omar" || s.Steps[0].ID != "directory@2/off" || s.Steps[1].Items[0].ID != "directory@2/leave/1" {
		t.Fatalf("the second person: %+v, %s", s.For, s.Steps[0].ID)
	}
	if len(f.changes()) != 0 {
		t.Fatalf("the plan changed something: %v", f.changes())
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	r = wait(t, e, r.ID)
	if r.State != RunWaiting {
		t.Fatalf("state: %s", r.State)
	}
	if a := r.Plan.Systems[0]; a.Steps[0].State != StateFailed || a.Steps[1].State != StateSkipped {
		t.Fatalf("ada: %s, %s", a.Steps[0].State, a.Steps[1].State)
	}
	want := []string{`disable {"id":"ada"}`, `disable {"id":"omar"}`, `remove_member {"group":"sales","member":"omar"}`}
	if got := f.changes(); !slices.Equal(got, want) {
		t.Fatalf("changes: %v", got)
	}

	// The step that waits runs for omar only, and the run then ends as failed.
	f.mu.Lock()
	f.now = f.now.AddDate(0, 0, 31)
	f.mu.Unlock()
	if err := e.Due(ctx); err != nil {
		t.Fatal(err)
	}
	r = wait(t, e, r.ID)
	if got := f.changes(); r.State != RunFailed || len(got) != 4 || got[3] != `delete {"id":"omar"}` {
		t.Fatalf("after the wait: %s, %v", r.State, got)
	}

	// One person's step can be undone by itself.
	out, r, err := e.Undo(ctx, r.ID, []string{"directory@2/off"}, false)
	if err != nil || len(out) != 1 || !out[0].OK || out[0].For.Name != "omar" {
		t.Fatalf("undo: %+v, %v", out, err)
	}
	if r.Plan.Systems[1].Steps[0].State != StateUndone || r.Plan.Systems[1].Steps[1].State != StateDone {
		t.Fatalf("after the undo: %+v", r.Plan.Systems[1].Steps)
	}
	// Nothing brings the deleted account back.
	if stays := r.Stays(nil); len(stays) != 1 || stays[0].ID != r.Plan.Systems[1].Steps[2].Items[0].ID || stays[0].For.Name != "omar" {
		t.Fatalf("what stays: %+v", stays)
	}
	if stays := r.Stays([]string{"directory@2/off"}); len(stays) != 0 {
		t.Fatalf("what stays of a step that is undone: %+v", stays)
	}
}

func TestSeveralPeopleOnlyWhereTheTaskAllowsIt(t *testing.T) {
	e, _ := newEngine(t, nil)
	ctx := context.Background()
	for _, id := range []string{"task:directory:leaving", "task:directory:reset", "recipe:report", "action:directory:disable"} {
		if _, err := e.Plan(ctx, id, Request{Inputs: map[string]any{"who": "x"}, Each: people("ada", "omar")}, nil); !errors.Is(err, ErrNotMany) {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := e.Plan(ctx, "task:directory:out", Request{Each: people(slices.Repeat([]string{"ada"}, MaxEach+1)...)}, nil); !errors.Is(err, ErrTooMany) {
		t.Errorf("too many: %v", err)
	}
	p, err := e.Plan(ctx, "task:directory:out", Request{Each: []Each{{Person: "ada", Systems: []string{"elsewhere"}}, {Person: "omar"}}}, nil)
	if err != nil || len(p.Systems) != 1 || p.Systems[0].Steps[0].ID != "directory@2/off" {
		t.Errorf("a person's own systems: %+v, %v", p, err)
	}
}

func TestAPlanForOnePersonNamesNobody(t *testing.T) {
	e, _ := newEngine(t, nil)
	p, err := e.Plan(context.Background(), "task:directory:out", Request{Inputs: map[string]any{"person": "ada"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "@") || strings.Contains(string(b), `"for"`) || p.Systems[0].Steps[0].ID != "directory/off" {
		t.Fatalf("%s", b)
	}
}

func TestATaskTouchesOnlyTheAccountThatWasMeant(t *testing.T) {
	site := &index.Snapshot{Conn: "c1", ConnName: "site", Accounts: []index.Account{
		{ID: "u1", Name: "Mei Chen", Login: "mei", Email: "mei@example.org"},
		{ID: "u2", Name: "Mei Chen", Login: "mei-admin", Email: "mei@example.org"}}}
	s := index.NewSearcher([]*index.Snapshot{site}, nil)
	c := Conn{Connection: local.Connection{ID: "c1", Name: "site"}}
	id := s.People.List[0].ID
	for _, x := range []struct {
		accounts []any
		id       string
	}{
		{nil, "u1"},
		{[]any{"c1/u2"}, "u2"},
		{[]any{"c2/u9"}, "u1"}, // one in another system leaves this one open
		{[]any{"c1/gone"}, ""}, // never another account than the one that was meant
	} {
		b, _ := bindPerson(map[string]any{"person": id, "accounts": x.accounts}, c, s, site)
		if got, _ := b["id"].(string); got != x.id || (b["found"] == true) != (x.id != "") {
			t.Errorf("%v: %v", x.accounts, b)
		}
	}
}
