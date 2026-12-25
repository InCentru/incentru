// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

// inOwnProcess runs `incentru` with args as a process of its own, so that what it leaves
// unfinished stops with it.
func inOwnProcess(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := ownProcess(t, env, args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), out.String(), errOut.String()
}

// startSlowDesk starts a desk that takes most of a second to add a note, with the routines
// "now", which adds one, "ask", which asks first, and "later", whose second note waits for two
// days.
func startSlowDesk(t *testing.T) (map[string]string, *nodeOps, *desk) {
	t.Helper()
	env, ops, d := startDesk(t)
	d.mu.Lock()
	d.slow = 800 * time.Millisecond
	d.mu.Unlock()
	dir := filepath.Join(ops.directory, routines.FilesDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"now":   `"ask_first":false,"do":[{"task":{"id":"action:desk:add_note","input":{"text":"'Hi'"}}}]`,
		"ask":   `"ask_first":true,"do":[{"task":{"id":"action:desk:add_note","input":{"text":"'Hi'"}}}]`,
		"later": `"ask_first":false,"do":[{"task":{"id":"task:desk:note_twice"}}]`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(`{"name":"Note `+name+`",
			"when":{"schedule":{"every":"day","at":"02:00"}},`+body+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return env, ops, d
}

type routineRunJSON struct {
	client.RoutineRun
	Tasks []*tasks.Run `json:"tasks"`
}

// waitingRun runs the routine that asks first and gives the run that waits for the answer.
func waitingRun(t *testing.T, env map[string]string) string {
	t.Helper()
	code, out, errOut := inOwnProcess(t, env, "routines", "run", "ask", "--json")
	var r routineRunJSON
	if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil || r.State != routines.StateWaiting || len(r.Tasks) != 0 {
		t.Fatalf("ask: %d %v %s%s", code, err, out, errOut)
	}
	return r.ID
}

func TestRoutinesRunAndApproveReturnOnceASlowSystemMadeTheChange(t *testing.T) {
	env, _, d := startSlowDesk(t)
	code, out, errOut := inOwnProcess(t, env, "routines", "run", "now")
	if got := d.last(t); got != noteAsDefault {
		t.Errorf("run sent %s", got)
	}
	if code != 0 || !strings.Contains(out, ": done") {
		t.Fatalf("run: %d %s%s", code, out, errOut)
	}
	code, out, errOut = inOwnProcess(t, env, "routines", "approve", waitingRun(t, env), "--json")
	var r routineRunJSON
	if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil || len(r.Tasks) != 1 || r.Tasks[0].State != tasks.RunDone {
		t.Fatalf("approve: %d %v %s%s", code, err, out, errOut)
	}
	if got := d.last(t); got != noteAsDefault {
		t.Errorf("approve sent %s", got)
	}
}

func TestRoutinesRunAndApproveFailWithTheChange(t *testing.T) {
	env, _, d := startSlowDesk(t)
	d.mu.Lock()
	d.broken = true
	d.mu.Unlock()
	for _, args := range [][]string{{"run", "now"}, {"approve", waitingRun(t, env)}} {
		if code, out, errOut := inOwnProcess(t, env, append([]string{"routines"}, args...)...); code != 1 || !strings.Contains(out, ": failed") {
			t.Errorf("%v: %d %s%s", args, code, out, errOut)
		}
	}
}

func TestRoutinesRunLeavesAStepThatWaitsForItsDay(t *testing.T) {
	env, _, d := startSlowDesk(t)
	code, out, errOut := inOwnProcess(t, env, "routines", "run", "later")
	if code != 0 || !strings.Contains(out, ": waiting") {
		t.Fatalf("run: %d %s%s", code, out, errOut)
	}
	if got := d.last(t); got != noteAsDefault {
		t.Errorf("sent %s", got)
	}
}

func TestRoutinesApproveWaitsForAnotherIncentruRunningTheRoutines(t *testing.T) {
	env, ops, d := startSlowDesk(t)
	id := waitingRun(t, env)
	unlock, err := fileutil.TryLock(filepath.Join(ops.directory, routines.Dir, "due.lock"))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(1500*time.Millisecond, unlock)
	if code, out, errOut := inOwnProcess(t, env, "routines", "approve", id); code != 0 || !strings.Contains(out, ": done") {
		t.Fatalf("approve: %d %s%s", code, out, errOut)
	}
	if got := d.last(t); got != noteAsDefault {
		t.Errorf("sent %s", got)
	}
}
