// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestTasksRunForEveryRowOfAFile(t *testing.T) {
	env, _ := demoSession(t)
	dir := t.TempDir()
	file, result := filepath.Join(dir, "people.csv"), filepath.Join(dir, "result.csv")
	if err := os.WriteFile(file, []byte("First name,Last name,Room\nAda,Example,1\n,Nobody,2\nBen,Example,3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The logins and addresses incentru suggests follow those already there.
	if code, _, errOut := invoke(t, env, "index", "refresh"); code != 0 {
		t.Fatalf("index: %s", errOut)
	}
	run := []string{"tasks", "run", "recipe:someone_joining", "--rows", file, "--step", "staff-directory/groups=off"}
	// Without a yes, the rows are checked and nothing changes.
	if _, out, errOut := invoke(t, env, run...); !strings.Contains(out, "2 of 3 rows are ready.") || !strings.Contains(out, "row 3") {
		t.Fatalf("check: %s%s", out, errOut)
	}
	if _, out, _ := invoke(t, env, "tasks", "runs"); strings.Contains(out, "Someone is joining") {
		t.Fatalf("it ran without a yes: %s", out)
	}
	code, out, errOut := invoke(t, env, append(run, "--yes", "--save", result)...)
	if code != 0 || !strings.Contains(out, "2 of 2 rows done.") {
		t.Fatalf("run: %d %s%s", code, out, errOut)
	}
	b, err := os.ReadFile(result)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 4 || !regexp.MustCompile(`^Ada,Example,1,Done,ada\.example,\S{8,}$`).MatchString(strings.TrimSpace(lines[1])) || !strings.HasPrefix(lines[2], ",Nobody,2,Left out: ") {
		t.Errorf("result: %d lines, the wrong row: %s", len(lines), lines[min(2, len(lines)-1)])
	}
	id := regexp.MustCompile(`tasks undo (\w+)`).FindStringSubmatch(out)
	if id == nil {
		t.Fatalf("no id to undo: %s", out)
	}
	if code, out, errOut := invoke(t, env, "tasks", "undo", id[1]); code != 0 || !strings.Contains(out, "2 rows undone.") {
		t.Fatalf("undo: %d %s%s", code, out, errOut)
	}
}
