// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package activity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/chain"
)

// Hosts and carried values sit next to entries without them in one intact chain.
func TestHostsAndCarriedKeepTheChain(t *testing.T) {
	dir := t.TempDir()
	r := &Recorder{Dir: dir}
	for _, e := range []Entry{
		{Tool: "tool-a", Connection: "crm", Action: "find", OK: true},
		{Tool: "tool-a", Connection: "crm", Action: "send", OK: true, Reach: true, Hosts: []string{"api.example.com"},
			Carried: []Carry{{From: []string{"hr"}, Kind: "email", N: 2}}},
	} {
		if err := r.Record(e); err != nil {
			t.Fatal(err)
		}
	}
	if rep, err := chain.Check(filepath.Join(dir, File)); err != nil || !rep.Intact() {
		t.Fatalf("Check = %+v, %v", rep, err)
	}
	got, _ := Read(dir, time.Time{})
	if len(got) != 2 || got[0].Reach || !got[1].Reach || got[1].Hosts[0] != "api.example.com" || got[1].Carried[0].From[0] != "hr" {
		t.Fatalf("Read = %+v", got)
	}
}

func TestRecordReadSummarise(t *testing.T) {
	dir := t.TempDir()
	r := &Recorder{Dir: dir}
	now := time.Now()
	for _, e := range []Entry{
		{Time: now.Add(-48 * time.Hour), Tool: "old", OK: true},
		{Time: now.Add(-2 * time.Minute), Tool: "tool-a", Connection: "hr", Action: "find", OK: true, Hidden: 3, Texts: 1},
		{Time: now.Add(-time.Minute), Tool: "tool-b", Connection: "hr", Action: "update", Change: true, OK: true, Hidden: 1},
		{Time: now, Tool: "tool-a", Connection: "hr", Action: "update", Change: true, DryRun: true, OK: true},
	} {
		if err := r.Record(e); err != nil {
			t.Fatal(err)
		}
	}
	f, _ := os.OpenFile(filepath.Join(dir, File), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("not json\n")
	f.Close()

	got, err := Read(dir, now.Add(-time.Hour))
	if err != nil || len(got) != 3 {
		t.Fatalf("Read = %d entries, %v", len(got), err)
	}
	s := Summarise(got)
	if s.Requests != 3 || s.Changes != 1 || s.Hidden != 4 || s.Texts != 1 || len(s.Tools) != 2 || s.Tools[0].Tool != "tool-a" || s.Tools[0].Requests != 2 {
		t.Fatalf("Summarise = %+v", s)
	}
	if got[0].Seq != 2 || got[2].Seq != 4 || got[2].Prev == "" {
		t.Fatalf("entries are not numbered: %+v", got)
	}
	if got, want := Describe([]byte(`{"seq":1,"time":"2026-11-26T14:03:00Z","tool":"tool-a","connection":"hr","action":"find","ok":true}`)), "2026-11-26 14:03 UTC, tool-a, hr find"; got != want {
		t.Fatalf("Describe = %q, want %q", got, want)
	}
	if st, _ := os.Stat(filepath.Join(dir, File)); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
}

func TestRotation(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, File), []byte(strings.Repeat("x", MaxSize)+"\n"), 0o600)
	r := &Recorder{Dir: dir}
	if err := r.Record(Entry{Tool: "t", OK: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, File+".1")); err != nil {
		t.Fatal("no rotated file")
	}
	got, _ := Read(dir, time.Time{})
	if len(got) != 1 {
		t.Fatalf("got %d entries", len(got))
	}
}

func TestToolName(t *testing.T) {
	if ToolName("\x01\n") != "unknown" || ToolName("a\tb") != "ab" || len(ToolName(strings.Repeat("é", 10)+strings.Repeat("a", 100))) != 64 {
		t.Fatal("ToolName")
	}
}

func TestRecordClipsNames(t *testing.T) {
	dir := t.TempDir()
	r := &Recorder{Dir: dir}
	if err := r.Record(Entry{Tool: "t", Connection: strings.Repeat("x", 5000) + "\n", Action: "find"}); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir, time.Time{})
	if err != nil || len(got) != 1 || len(got[0].Connection) != 64 || got[0].Action != "find" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSummariseSetsRevealsApart(t *testing.T) {
	s := Summarise([]Entry{
		{Tool: "a", OK: true},
		{Tool: "a", Reveal: "session", Revealed: 3, OK: true},
		{Tool: "b", Reveal: "text", Revealed: 2, OK: true},
	})
	if s.Requests != 1 || s.Reveals != 2 || s.Revealed != 5 || len(s.Tools) != 1 {
		t.Fatalf("%+v", s)
	}
}

// An approval in InCentru Cloud says so in the line a person checks.
func TestDescribeSaysWhoApproves(t *testing.T) {
	line, _ := json.Marshal(Entry{Tool: "t", Connection: "people", Action: "create", Approval: ApprovalRequested, ApprovalBy: ApprovalByOrg})
	if got := Describe(line); !strings.Contains(got, "approval requested in InCentru Cloud") {
		t.Fatalf("%q", got)
	}
	line, _ = json.Marshal(Entry{Tool: "t", Connection: "people", Action: "create", Approval: ApprovalRequested})
	if got := Describe(line); strings.Contains(got, "InCentru Cloud") || !strings.Contains(got, "approval requested") {
		t.Fatalf("%q", got)
	}
}

func TestUsedByAI(t *testing.T) {
	dir := t.TempDir()
	r := &Recorder{Dir: dir}
	if err := r.Record(Entry{Tool: ClientTool, Connection: "directory", Action: "disable", Change: true, OK: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.Record(Entry{Tool: RoutineTool, Connection: "directory", Action: "search", OK: true}); err != nil {
		t.Fatal(err)
	}
	if UsedByAI(dir) {
		t.Fatal("a change made in the Client or by a routine counts as AI use")
	}
	if err := r.Record(Entry{Tool: "Example Tool", Connection: "directory", Action: "search", OK: true}); err != nil {
		t.Fatal(err)
	}
	if !UsedByAI(dir) || LastTool(dir) != "Example Tool" {
		t.Fatalf("used %v, last %q", UsedByAI(dir), LastTool(dir))
	}
}
