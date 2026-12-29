// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/secrets"
)

// Two engines on one state directory stand for two incentru processes on the machine.
func TestRunStateAcrossProcesses(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store := NewStore(dir, env)
	e, f := newEngine(t, store)
	ctx := context.Background()

	// A run another process still runs is left alone however old its last save; once that
	// process is gone, it is marked stopped.
	long := &Run{ID: "0123456789abcdef", Plan: &Plan{ID: "p1", Created: f.now}, State: RunRunning, Beat: f.now.Add(-time.Hour)}
	if err := store.Save(long); err != nil {
		t.Fatal(err)
	}
	unhold, err := store.Hold(long.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Due(ctx); err != nil {
		t.Fatal(err)
	}
	if r, _ := store.Load(long.ID); r.State != RunRunning {
		t.Fatalf("live run marked %s", r.State)
	}
	// Waiting for it lasts until that process lets go.
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if r, err := e.Wait(short, long.ID); err != nil || r.State != RunRunning || short.Err() == nil {
		t.Fatalf("did not wait for the other process: %v %+v", err, r)
	}
	unhold()
	if r, err := e.Wait(ctx, long.ID); err != nil || r.State != RunRunning {
		t.Fatalf("waited for a process that is gone: %v %+v", err, r)
	}
	if err := e.Due(ctx); err != nil {
		t.Fatal(err)
	}
	if r, _ := store.Load(long.ID); r.State != RunStopped {
		t.Fatalf("gone run: %s", r.State)
	}

	// A cancel waits while another process starts due runs, and leaves a run it started alone.
	p, err := e.Plan(ctx, "recipe:update_website", Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(ctx, p.ID, By{}, f.now.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := store.Lock(0)
	if err != nil {
		t.Fatal(err)
	}
	cancelled := make(chan error, 1)
	go func() {
		_, err := e.Cancel(t.Context(), r.ID)
		cancelled <- err
	}()
	time.Sleep(200 * time.Millisecond)
	started, _ := store.Load(r.ID)
	started.State = RunRunning
	if err := store.Save(started); err != nil {
		t.Fatal(err)
	}
	unlock()
	if err := <-cancelled; !errors.Is(err, ErrNotPending) {
		t.Fatalf("cancel of a started run: %v", err)
	}
	if got, _ := store.Load(r.ID); got.State != RunRunning {
		t.Fatalf("cancel wrote %s", got.State)
	}
}

func TestAPasswordInsideALargerValueIsNotKept(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store := NewStore(dir, env)
	it := &Item{ID: "s1", State: StateDone, UndoAction: "remove",
		Input:     map[string]any{"url": "https://admin:Tr1cky-Secret@example.org/hook"},
		Out:       "sent Tr1cky-Secret",
		UndoInput: map[string]any{"body": "key=Tr1cky-Secret"}}
	r := &Run{ID: "fedcba9876543210", State: RunRunning, Plan: &Plan{
		ID: "p1", Passwords: []string{"password"}, Inputs: map[string]any{"password": "Tr1cky-Secret"},
		Systems: []*System{{Conn: "directory", Steps: []*Step{{ID: "s1", Items: []*Item{it}}}}},
	}}
	if err := store.Save(r); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, Dir, "runs", r.ID))
	_, plain, err := env.Get(strings.TrimSpace(string(b)))
	if err != nil || strings.Contains(plain, "Tr1cky-Secret") || !strings.Contains(plain, "https://admin:(password)@example.org/hook") {
		t.Fatalf("stored run: %v %s", err, plain)
	}
	if r.Plan.Inputs["password"] != "Tr1cky-Secret" {
		t.Fatal("saving changed the run in memory")
	}

	r.forgetPasswords()
	got := r.Plan.Systems[0].Steps[0].Items[0]
	if got.ID != "s1" || got.UndoAction != "remove" || got.Out != "sent (password)" || !hasRedacted(undoInput(r.Plan.Systems[0], got)) {
		t.Fatalf("forgotten: %+v", got)
	}
}
