// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package doing

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
)

func TestProcessExitEndsWork(t *testing.T) {
	if dir := os.Getenv("INCENTRU_TEST_DOING_DIR"); dir != "" {
		_, j := Start(t.Context(), dir, Work{Kind: List, System: "Directory"})
		if j == nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessExitEndsWork$")
	cmd.Env = append(os.Environ(), "INCENTRU_TEST_DOING_DIR="+dir)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	if now, _ := Snapshot(t.Context(), dir, ""); len(now) != 0 {
		t.Fatal(now)
	}
}

func TestNestedWorkAndWait(t *testing.T) {
	state := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	ctx, outer := Start(ctx, state, Work{Kind: Task, Name: "Welcome", Tool: "Example"})
	defer outer.End()
	_, inner := Start(ctx, state, Work{Kind: Test, System: "Desk"})
	inner.End()
	now, rev := Snapshot(ctx, state, "")
	if len(now) != 1 || now[0].Stoppable || Stop(state, now[0].ID) || Stop(state, "../") {
		t.Fatal(now)
	}
	timer := time.AfterFunc(50*time.Millisecond, func() { outer.Step("Desk", "Create account", 2, 3) })
	defer timer.Stop()
	now, next := Snapshot(ctx, state, rev)
	if next == rev || len(now) != 1 || now[0].Step != "Create account" || now[0].Count != 2 || now[0].Total != 3 || now[0].Who != "Example" {
		t.Fatal(now)
	}
}

func TestWorkThatGoesOnAfterItsCallIsShown(t *testing.T) {
	state := t.TempDir()
	ctx, call := Start(t.Context(), state, Work{Kind: Call, Tool: "Example"})
	call.End()
	call.Progress(1, 2)
	ctx, job := Start(ctx, state, Work{Kind: List, System: "Directory"})
	defer job.End()
	now, _ := Snapshot(t.Context(), state, "")
	if len(now) != 1 || now[0].Kind != List || !Stop(state, now[0].ID) {
		t.Fatal(now)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("not stopped")
	}
	if !Stopped(ctx) {
		t.Fatal(context.Cause(ctx))
	}
}

func TestDoingInRomanian(t *testing.T) {
	state := t.TempDir()
	ctx, job := Start(t.Context(), state, Work{Kind: Search, System: "Desk", Query: "ana"})
	defer job.End()
	now, _ := Snapshot(i18n.WithLang(ctx, "ro"), state, "")
	if len(now) != 1 || now[0].Who != "Tu" || now[0].What != "Caută „ana” în Desk" {
		t.Fatal(now)
	}
}
