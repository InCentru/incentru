// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const applyText = `
systems:
  - name: demo
    type: echo
    settings: {}
    secrets: {prefix: {env: DEMO_PREFIX}}
routines:
  - id: nightly-check
    name: Nightly check
    when: {schedule: {every: day, at: "02:00"}}
    do: [{tell: {summary: true}}]
`

func runApplyTest(t *testing.T, env map[string]string, text string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	getenv := func(k string) string { return env[k] }
	code := runApply(context.Background(), append([]string{"-f", "-"}, args...), strings.NewReader(text), &out, &errOut, getenv)
	return code, out.String(), errOut.String()
}

func TestApplyAddsThenLeavesUnchanged(t *testing.T) {
	env := standaloneEnv(t)
	env["DEMO_PREFIX"] = "x:"
	code, out, errOut := runApplyTest(t, env, applyText)
	if code != 0 || !strings.Contains(out, "system demo: added (test passed)") ||
		!strings.Contains(out, "routine nightly-check: added") {
		t.Fatalf("first run: %d %q %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(env["INCENTRU_STATE_DIR"], "routines.d", "nightly-check.json")); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runApplyTest(t, env, applyText)
	if code != 0 || !strings.Contains(out, "system demo: unchanged") || !strings.Contains(out, "routine nightly-check: unchanged") {
		t.Fatalf("second run: %d %q %q", code, out, errOut)
	}
}

func TestApplyDryRunWritesNothing(t *testing.T) {
	env := standaloneEnv(t)
	env["DEMO_PREFIX"] = "x:"
	code, out, errOut := runApplyTest(t, env, applyText, "--dry-run")
	if code != 0 || !strings.Contains(out, "system demo: would be added") {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	if _, err := os.Stat(env["INCENTRU_STATE_DIR"]); err == nil {
		t.Fatal("the state directory was created")
	}
}

func TestApplyRefusesALiteralSecret(t *testing.T) {
	env := standaloneEnv(t)
	code, _, errOut := runApplyTest(t, env, "systems:\n  - {name: demo, type: echo, secrets: {prefix: hunter2}}\n")
	if code == 0 || !strings.Contains(errOut, "demo") || !strings.Contains(errOut, "prefix") {
		t.Fatalf("%d %q", code, errOut)
	}
}

func TestApplyPruneRemovesWhatItCreated(t *testing.T) {
	env := standaloneEnv(t)
	env["DEMO_PREFIX"] = "x:"
	if code, _, errOut := runApplyTest(t, env, applyText); code != 0 {
		t.Fatal(errOut)
	}
	code, out, errOut := runApplyTest(t, env, "systems:\n  - {name: demo, type: echo, secrets: {prefix: {env: DEMO_PREFIX}}}\n", "--prune")
	if code != 0 || !strings.Contains(out, "routine nightly-check: removed") {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(env["INCENTRU_STATE_DIR"], "routines.d", "nightly-check.json")); err == nil {
		t.Fatal("the routine file is still there")
	}

	// One run that adds a system and prunes another keeps the one it added.
	code, out, errOut = runApplyTest(t, env, "systems:\n  - {name: other, type: echo, secrets: {prefix: {env: DEMO_PREFIX}}}\n", "--prune")
	if code != 0 || !strings.Contains(out, "system other: added") || !strings.Contains(out, "system demo: removed") {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	if code, out, _ = runApplyTest(t, env, "systems:\n  - {name: other, type: echo, secrets: {prefix: {env: DEMO_PREFIX}}}\n"); !strings.Contains(out, "system other: unchanged") {
		t.Fatalf("the added system was pruned: %d %q", code, out)
	}
}
