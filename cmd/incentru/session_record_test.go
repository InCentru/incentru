// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/sessions"
)

// recordFor starts a record in ops' state directory, as `incentru mcp` does.
func recordFor(t *testing.T, ops *nodeOps, id string) (*sessions.Writer, *secrets.Envelope) {
	t.Helper()
	store, err := local.Open(ops.directory)
	if err != nil {
		t.Fatal(err)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	w, err := sessions.New(ops.directory, env, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.Begin(sessions.Start{Tool: "Example AI"})
	return w, env
}

func step(t *testing.T, w *sessions.Writer, s sessions.Step) {
	t.Helper()
	if _, err := w.Step(s); err != nil {
		t.Fatal(err)
	}
}

func TestADecisionIsInTheSessionsRecord(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"}), context.Background()
	c := heldChange(t, ops)
	w, _ := recordFor(t, ops, c.Session)
	step(t, w, sessions.Step{What: sessions.Asked, System: "directory", Action: "modify", Approval: c.ID, Until: time.Now().Add(time.Minute)})
	d, err := ops.Session(ctx, c.Session)
	if err != nil || d.Waiting != 1 || len(d.Steps) != 1 {
		t.Fatalf("%+v, %v", d, err)
	}
	if _, err := ops.DecideApproval(ctx, c.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	d, err = ops.Session(ctx, c.Session)
	if err != nil || d.Waiting != 0 || d.Steps[0].Decision == nil || d.Steps[0].Decision.State != sessions.Approved ||
		d.Steps[0].Decision.By.Kind != sessions.ByYou {
		t.Fatalf("%+v, %v", d.Steps, err)
	}
}

func TestASessionStaysReadableAfterItsValuesAreGone(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	id := approval.NewID()
	w, env := recordFor(t, ops, id)
	if err := w.Purpose("Look at Ada", "Look at [name 1]"); err != nil {
		t.Fatal(err)
	}
	n := 14
	step(t, w, sessions.Step{What: sessions.Read, System: "directory", Action: "search", Found: &n, About: []string{"[id 1]"}})
	step(t, w, sessions.Step{What: sessions.Refused, System: "directory", Action: "delete", Why: sessions.WhyLock})
	// Another session whose values are kept, from before there were records.
	old, err := reveal.New(ops.directory, env, 24*time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Add(reveal.Line{Kind: reveal.KindCall, Tool: "directory__search", Connection: "directory", Action: "search",
		Input: `{"id":"[id 1]"}`, Output: "{}", Values: map[string]any{"[id 1]": "uid=ada"}}); err != nil {
		t.Fatal(err)
	}
	v, err := ops.Sessions(ctx)
	if err != nil || len(v.Sessions) != 2 {
		t.Fatalf("%+v, %v", v, err)
	}
	var rec, only int
	for i, s := range v.Sessions {
		if s.Recorded {
			rec = i
		} else {
			only = i
		}
	}
	s := v.Sessions[rec]
	if s.ID != id || s.Values || s.Reads != 1 || s.Found != 14 || s.Refused != 1 || s.Calls != 2 || len(s.Days) == 0 ||
		s.Purposes[0].Text != "Look at Ada" || !v.Sessions[only].Values {
		t.Fatalf("%+v", v.Sessions)
	}
	before := activityLines(t, ops)
	d, err := ops.Session(ctx, id)
	if err != nil || len(d.Steps) != 2 || len(d.Lines) != 0 || d.Shown != 0 || d.Steps[0].About[0].Value != "" {
		t.Fatalf("%+v, %v", d, err)
	}
	if activityLines(t, ops) != before {
		t.Fatal("reading a record without values is no reveal")
	}

	// With the lock on what was kept, the record stays and the AI tool's own words do not show.
	lockFile := filepath.Join(t.TempDir(), "locks.json")
	if err := os.WriteFile(lockFile, []byte(`{"no_reveal":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ops.getenv = func(name string) string { return map[string]string{"INCENTRU_LOCKS_FILE": lockFile}[name] }
	if d, err = ops.Session(ctx, id); err != nil || d.Purposes[0].Text != "Look at [name 1]" {
		t.Fatalf("%+v, %v", d.Purposes, err)
	}
	if _, err := ops.ClearSessions(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.Session(ctx, id); err == nil || sessions.Has(ops.directory, id) {
		t.Fatal("a deleted session opens")
	}
}

func activityLines(t *testing.T, ops *nodeOps) int {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(ops.directory, activity.File))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(raw), "\n")
}
