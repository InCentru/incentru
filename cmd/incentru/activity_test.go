// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/chain"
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
	if code != 1 || !strings.Contains(out, "entry 3 does not follow entry 2") || !strings.Contains(out, "payroll find") {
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

func runActivityCmd(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(context.Background(), append([]string{"activity"}, args...), &out, &errb, func(string) string { return "" })
	return code, out.String(), errb.String()
}

func TestActivityVerify(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, activity.File)
	for i := 0; i < 4; i++ {
		e := &activity.Entry{Tool: "tool-a", Connection: "hr", Action: "find", OK: true}
		if err := chain.Append(path, 600, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatal("no rotation:", err)
	}
	if code, out, _ := runActivityCmd(t, "verify", "--state-dir", dir); code != 0 || !strings.Contains(out, "intact: entries 1–4") {
		t.Fatalf("intact: exit %d:\n%s", code, out)
	}

	// An edited entry in the rotated half.
	old, _ := os.ReadFile(path + ".1")
	os.WriteFile(path+".1", bytes.Replace(old, []byte(`"seq":1,`), []byte(`"seq":1,"hidden":2,`), 1), 0o600)
	code, out, _ := runActivityCmd(t, "verify", "--state-dir", dir, "--json")
	var rep struct {
		Records []struct {
			Name  string
			Break *struct {
				Seq     uint64
				File    string
				Problem string
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil || code != 1 {
		t.Fatalf("edited: exit %d, %v:\n%s", code, err, out)
	}
	if b := rep.Records[0].Break; b == nil || b.Seq != 2 || b.File != "activity.log.1" || !strings.Contains(b.Problem, "does not follow entry 1") {
		t.Fatalf("edited: %+v", b)
	}
	os.WriteFile(path+".1", old, 0o600)

	// A deleted entry.
	ls := bytes.SplitAfter(old, []byte("\n"))
	if len(ls) < 4 {
		t.Fatalf("want three entries in the rotated half, have:\n%s", old)
	}
	os.WriteFile(path+".1", bytes.Join(append(ls[:1:1], ls[2:]...), nil), 0o600)
	if code, out, _ := runActivityCmd(t, "verify", "--state-dir", dir); code != 1 || !strings.Contains(out, "entry 3 is numbered 3 where 2 was due") {
		t.Fatalf("deleted: exit %d:\n%s", code, out)
	}
}

func TestActivityExport(t *testing.T) {
	dir := t.TempDir()
	r := &activity.Recorder{Dir: dir}
	for _, conn := range []string{"hr", "helpdesk", "crm"} {
		if err := r.Record(activity.Entry{Tool: "tool-a", Connection: conn, Action: "find", OK: true}); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dir, activity.File))
	if code, out, errs := runActivityCmd(t, "export", "--state-dir", dir); code != 0 || out != string(raw) {
		t.Fatalf("jsonl: exit %d %s:\n%s", code, errs, out)
	}
	code, out, _ := runActivityCmd(t, "export", "--state-dir", dir, "--format", "cef")
	if code != 0 || strings.Count(out, "CEF:0|InCentru|incentru|") != 3 || !strings.Contains(out, "cs2=helpdesk") {
		t.Fatalf("cef: exit %d:\n%s", code, out)
	}
	file := filepath.Join(t.TempDir(), "events.log")
	if code, _, errs := runActivityCmd(t, "export", "--state-dir", dir, "--after", "2", "--output", file); code != 0 {
		t.Fatalf("--after: exit %d %s", code, errs)
	}
	if got, _ := os.ReadFile(file); strings.Count(string(got), "\n") != 1 || !strings.Contains(string(got), `"seq":3`) {
		t.Fatalf("--after 2 wrote:\n%s", got)
	}
	os.WriteFile(filepath.Join(dir, activity.File), bytes.Replace(raw, []byte(`"helpdesk"`), []byte(`"payroll"`), 1), 0o600)
	code, out, errs := runActivityCmd(t, "export", "--state-dir", dir)
	if code != 1 || !strings.Contains(errs, "entry 3 does not follow entry 2") || !strings.Contains(out, `"alert":"chain"`) || strings.Count(out, "\n") != 4 {
		t.Fatalf("edited: exit %d %s:\n%s", code, errs, out)
	}
	for _, bad := range [][]string{
		{"--format", "xml"},
		{"--output", file, "--syslog", "tls://siem.example.org"},
		{"--syslog-ca", "ca.pem"},
		{"--syslog", "udp://siem.example.org", "--syslog-ca", "ca.pem"},
		{"--cursor", "c.json"},
		{"--syslog", "http://siem.example.org"},
	} {
		if code, _, _ := runActivityCmd(t, append([]string{"export", "--state-dir", dir}, bad...)...); code != 2 {
			t.Errorf("%v: exit %d", bad, code)
		}
	}
}

func TestActivityNew(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, activity.File)
	old, term := stdin, stdinIsTerminal
	t.Cleanup(func() { stdin, stdinIsTerminal = old, term })
	stdin = strings.NewReader("yes\n")
	start := func() (int, string) {
		code, out, err := runActivityCmd(t, "new", "--state-dir", dir)
		return code, out + err
	}
	if err := chain.Append(path, activity.MaxSize, &activity.Entry{Tool: "search"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	os.WriteFile(path, append(raw, '{'), 0600)
	if code, out := runActivityCheck(t, dir, "--json"); code != 0 || !strings.Contains(out, `"cut": [`) || !strings.Contains(out, `"after": 1`) {
		t.Fatal(code, out)
	}
	if code, out := runActivityCheck(t, dir); code != 0 || !strings.Contains(out, "cut off") {
		t.Fatal(code, out)
	}
	if code, out := start(); code == 0 || !strings.Contains(out, "intact") {
		t.Fatal(code, out)
	}
	os.WriteFile(path, append(raw, []byte("{}\n")...), 0600)
	if code, out := start(); code == 0 || !strings.Contains(out, "terminal") {
		t.Fatal(code, out)
	}
	if code, _, _ := runActivityCmd(t, "new", "--state-dir", dir, "--yes"); code == 0 {
		t.Fatal("accepted --yes")
	}
	stdinIsTerminal = func() bool { return true }
	if code, out := start(); code != 0 || !strings.Contains(out, "activity-until-") {
		t.Fatal(code, out)
	}
	if code, out := runActivityCheck(t, dir); code != 0 || !strings.Contains(out, "entry 2") || !strings.Contains(out, "unnumbered") {
		t.Fatal(code, out)
	}
}
