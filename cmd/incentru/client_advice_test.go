// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
)

// adviceOps is a Client on a fresh state directory whose AI tools' settings are empty.
func adviceOps(t *testing.T) *nodeOps {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	return testOps(t, nil)
}

// useAI records a request of an AI tool, so one counts as connected.
func useAI(t *testing.T, ops *nodeOps) {
	t.Helper()
	if err := os.MkdirAll(ops.directory, 0o700); err != nil {
		t.Fatal(err)
	}
	rec := &activity.Recorder{Dir: ops.directory}
	if err := rec.Record(activity.Entry{Time: time.Now(), Tool: "Example Tool", OK: true}); err != nil {
		t.Fatal(err)
	}
}

func recommended(t *testing.T, ops *nodeOps) (open, dismissed []string) {
	t.Helper()
	v, err := ops.Recommendations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range v.Items {
		if it.Dismissed {
			dismissed = append(dismissed, it.ID)
		} else {
			open = append(open, it.ID)
		}
	}
	return open, dismissed
}

func TestRecommendationsOnAnEmptyMachine(t *testing.T) {
	ops := adviceOps(t)
	open, _ := recommended(t, ops)
	if want := []string{"no-connection", "no-ai-tool"}; !slices.Equal(open, want) {
		t.Fatalf("got %v, want %v", open, want)
	}
	if o, err := ops.Overview(context.Background()); err != nil || o.AIConnected {
		t.Fatalf("no AI tool is connected: %+v %v", o, err)
	}
	useAI(t, ops)
	if o, err := ops.Overview(context.Background()); err != nil || !o.AIConnected {
		t.Fatalf("an AI tool is connected: %+v %v", o, err)
	}
	if open, _ := recommended(t, ops); !slices.Equal(open, []string{"no-connection", "approve-changes-off"}) {
		t.Fatalf("with an AI tool: %v", open)
	}
	if _, err := ops.SetLocks(context.Background(), client.UserLocks{ApproveChanges: true}); err != nil {
		t.Fatal(err)
	}
	if open, _ := recommended(t, ops); slices.Contains(open, "approve-changes-off") {
		t.Fatalf("approve changes is on: %v", open)
	}
}

func TestRecommendationsOnAConnection(t *testing.T) {
	ops, ctx := adviceOps(t), context.Background()
	useAI(t, ops)
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "files", Connector: "nextcloud",
		Set:     map[string]any{"base_url": "https://files.example.org", "username": "admin"},
		Secrets: map[string]string{"password": "p"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "echo", Connector: "echo"}); err != nil {
		t.Fatal(err)
	}
	open, _ := recommended(t, ops)
	for _, want := range []string{"not-discovered:files", "not-discovered:echo", "read-only-admin:files", "egress-unlimited:files"} {
		if !slices.Contains(open, want) {
			t.Errorf("no %s in %v", want, open)
		}
	}
	if slices.Contains(open, "no-connection") || slices.Contains(open, "connection-failing:files") {
		t.Errorf("got %v", open)
	}

	ops.tests = map[string]client.TestResult{"files": {Works: false}, "echo": {Works: false}}
	if open, _ := recommended(t, ops); !slices.Contains(open, "connection-failing:files") || slices.Contains(open, "not-discovered:files") {
		t.Errorf("failing: %v", open)
	}

	if _, err := ops.SetLocks(ctx, client.UserLocks{ReadOnly: true, EgressAllow: &[]string{"files.example.org"}}); err != nil {
		t.Fatal(err)
	}
	if open, _ := recommended(t, ops); slices.Contains(open, "read-only-admin:files") || slices.Contains(open, "egress-unlimited:files") {
		t.Errorf("locked: %v", open)
	}
}

func TestDismissedRecommendationsAreRemembered(t *testing.T) {
	ops, ctx := adviceOps(t), context.Background()
	if _, err := ops.DismissRecommendation(ctx, "no-ai-tool", true); err != nil {
		t.Fatal(err)
	}
	again := testOps(t, nil)
	again.directory, again.getenv = ops.directory, ops.getenv
	open, dismissed := recommended(t, again)
	if slices.Contains(open, "no-ai-tool") || !slices.Equal(dismissed, []string{"no-ai-tool"}) {
		t.Fatalf("open %v, dismissed %v", open, dismissed)
	}
	if _, err := again.DismissRecommendation(ctx, "no-ai-tool", false); err != nil {
		t.Fatal(err)
	}
	if open, dismissed := recommended(t, ops); !slices.Contains(open, "no-ai-tool") || len(dismissed) != 0 {
		t.Fatalf("shown again: open %v, dismissed %v", open, dismissed)
	}
}

func TestFirstRunSetupClosesAndOpensAgain(t *testing.T) {
	ops, ctx := adviceOps(t), context.Background()
	if v, err := ops.Overview(ctx); err != nil || v.FirstRunClosed {
		t.Fatalf("new machine: %+v %v", v, err)
	}
	if v, err := ops.SetFirstRun(ctx, true); err != nil || !v.FirstRunClosed {
		t.Fatalf("closed: %+v %v", v, err)
	}
	if v, err := ops.SetFirstRun(ctx, false); err != nil || v.FirstRunClosed {
		t.Fatalf("opened again: %+v %v", v, err)
	}
}

func TestAStoreSavedBeforeTheFirstRunSetupIsPastIt(t *testing.T) {
	ops, ctx := adviceOps(t), context.Background()
	if err := os.MkdirAll(ops.directory, 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"version": 1, "connections": [], "settings": {"history": {"keep_days": 7}}}`
	if err := os.WriteFile(filepath.Join(ops.directory, "local.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if v, err := ops.Overview(ctx); err != nil || !v.FirstRunClosed {
		t.Fatalf("set up before the first-run setup: %+v %v", v, err)
	}
	if v, err := ops.SetFirstRun(ctx, false); err != nil || v.FirstRunClosed {
		t.Fatalf("opened again: %+v %v", v, err)
	}
}

func TestRecommendationsShowANewerRelease(t *testing.T) {
	ops := adviceOps(t)
	ops.noteUpdate(client.UpdateCheck{Current: "v1.0.0", Latest: "v1.1.0", Newer: true})
	if open, _ := recommended(t, ops); !slices.Contains(open, "update-available") {
		t.Fatalf("got %v", open)
	}
	ops.noteUpdate(client.UpdateCheck{Current: "v1.1.0", Latest: "v1.1.0"})
	if open, _ := recommended(t, ops); slices.Contains(open, "update-available") {
		t.Fatalf("got %v", open)
	}
}

func TestRecommendationsOnTheDemo(t *testing.T) {
	ops := adviceOps(t)
	ops.base, ops.demoAddrs = t.Context(), [3]string{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}
	if _, err := ops.StartDemo(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer ops.demo.stop()
	if open, _ := recommended(t, ops); !slices.Equal(open, []string{"no-ai-tool"}) {
		t.Fatalf("without an AI tool: %v", open)
	}
	// The sample directory signs in as its administrator, and nothing locks it to reading.
	useAI(t, ops)
	open, _ := recommended(t, ops)
	if want := []string{"approve-changes-off", "read-only-admin:staff-directory"}; !slices.Equal(open, want) {
		t.Fatalf("got %v, want %v", open, want)
	}
}
