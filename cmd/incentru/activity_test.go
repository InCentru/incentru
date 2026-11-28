// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/activity"
)

func runActivityCheck(t *testing.T, dir string, extra ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	args := append([]string{"activity", "check", "--state-dir", dir}, extra...)
	code := run(context.Background(), args, &out, &errb, func(string) string { return "" })
	return code, out.String() + errb.String()
}

func TestActivityCheck(t *testing.T) {
	dir := t.TempDir()
	r := &activity.Recorder{Dir: dir}
	for _, conn := range []string{"hr", "helpdesk", "crm"} {
		if err := r.Record(activity.Entry{Tool: "tool-a", Connection: conn, Action: "find", OK: true}); err != nil {
			t.Fatal(err)
		}
	}
	code, out := runActivityCheck(t, dir)
	head := regexp.MustCompile(`head (activity:3:[0-9a-f]{64})`).FindStringSubmatch(out)
	if code != 0 || head == nil || !strings.Contains(out, "lock-refusals  no entries") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if code, out := runActivityCheck(t, dir, "--head", head[1]); code != 0 || !strings.Contains(out, "head activity:3 matches") {
		t.Fatalf("--head: exit %d:\n%s", code, out)
	}

	path := filepath.Join(dir, activity.File)
	raw, _ := os.ReadFile(path)
	os.WriteFile(path, bytes.Replace(raw, []byte(`"helpdesk"`), []byte(`"payroll"`), 1), 0o600)
	code, out = runActivityCheck(t, dir)
	if code != 1 || !strings.Contains(out, "changed: entry 3 does not follow entry 2") || !strings.Contains(out, "payroll find") {
		t.Fatalf("after a change: exit %d:\n%s", code, out)
	}
	if code, out := runActivityCheck(t, dir, "--head", head[1]); code != 1 || !strings.Contains(out, "head activity:3 matches") {
		t.Fatalf("--head after a change in the middle: exit %d:\n%s", code, out)
	}

	os.WriteFile(path, raw, 0o600)
	lines := bytes.SplitAfter(raw, []byte("\n"))
	os.WriteFile(path, bytes.Join(lines[:2], nil), 0o600)
	code, out = runActivityCheck(t, dir, "--head", head[1])
	if code != 1 || !strings.Contains(out, "newest entries were removed") {
		t.Fatalf("--head after the end was cut: exit %d:\n%s", code, out)
	}
	if code, _ := runActivityCheck(t, dir, "--head", "activity:3:xyz"); code != 2 {
		t.Fatalf("a bad --head: exit %d", code)
	}
}
