// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package health

import (
	"strings"
	"testing"
	"time"
)

func fine() State {
	return State{
		Version: "1.4.0", NodeRunning: true,
		Tools:   []Tool{{ID: "cursor", Name: "Cursor", Found: true, Writable: true, Entry: EntryCurrent, Used: true}},
		Systems: []System{{Name: "Example Directory", Tested: true, Works: true}, {Name: "Example Wiki", Tested: true, Works: true}},
		Update:  Update{Known: true, Latest: "1.4.0"},
	}
}

func find(v View, id string) (Item, bool) {
	for _, a := range v.Areas {
		for _, it := range a.Items {
			if it.ID == id {
				return it, true
			}
		}
	}
	return Item{}, false
}

func TestAllFine(t *testing.T) {
	v := Evaluate(fine())
	if len(v.Areas) != 4 || v.Problems() != 0 {
		t.Fatalf("got %+v", v)
	}
	want := []string{"Running, version 1.4.0.", "Cursor is connected. Cursor has used incentru.", "All 2 systems answer.", "You have the latest version."}
	for i, a := range v.Areas {
		if !a.OK || a.Summary != want[i] {
			t.Errorf("%s: %v %q", a.ID, a.OK, a.Summary)
		}
	}
}

func TestProblems(t *testing.T) {
	cases := []struct {
		name   string
		change func(*State)
		id     string
		fix    string // action or link
	}{
		{"paused", func(s *State) { s.Paused = true }, "paused", ActionResume},
		{"clock", func(s *State) { s.ClockKnown, s.Clock = true, -12*time.Minute }, "clock", ActionClock},
		{"phone", func(s *State) { s.PhoneProblem = true }, "phone", ActionRetryPhone},
		{"no tool, one found", func(s *State) { s.Tools[0].Entry = EntryNone }, "ai-none", ActionSetUpAI},
		{"no tool found", func(s *State) { s.Tools[0].Entry, s.Tools[0].Found = EntryNone, false }, "ai-none", "#ai-tools"},
		{"stale", func(s *State) { s.Tools[0].Entry = EntryStale }, "ai-stale", ActionUpdateAITool},
		{"stale, added by command", func(s *State) { s.Tools[0].Entry, s.Tools[0].Writable = EntryStale, false }, "ai-stale", "#ai-tools"},
		{"unreachable", func(s *State) { s.Systems[1] = System{Name: "Example Wiki", Tested: true, Problem: "timeout"} }, "system-unreachable", ActionTestSystem},
		{"withdrawn", func(s *State) {
			s.Withdrawn = []Withdrawn{{Name: "Example Wiki", Version: "1.2.0", Reason: "It lost pages."}}
		}, "integration-withdrawn", "#systems"},
		{"denied", func(s *State) { s.Systems[1] = System{Name: "Example Wiki", Tested: true, Problem: "denied"} }, "system-signin", "#connections/Example%20Wiki"},
		{"no system", func(s *State) { s.Systems = nil }, "system-none", "#connect"},
	}
	for _, c := range cases {
		s := fine()
		c.change(&s)
		v := Evaluate(s)
		it, ok := find(v, c.id)
		if !ok || !it.Problem || it.Fix == nil || (it.Fix.Action != c.fix && it.Fix.Link != c.fix) {
			t.Errorf("%s: got %+v in %+v", c.name, it, v)
			continue
		}
		for _, bad := range []string{"timeout", "denied", "masked", "layout", "MCP"} {
			if strings.Contains(it.Text, bad) {
				t.Errorf("%s: %q says %q", c.name, it.Text, bad)
			}
		}
	}
	s := fine()
	s.ClockKnown, s.Clock = true, 12*time.Minute
	if it, _ := find(Evaluate(s), "clock"); !strings.Contains(it.Text, "12 minutes fast") {
		t.Errorf("clock text: %q", it.Text)
	}
}

func TestNotes(t *testing.T) {
	s := fine()
	s.Port, s.UsualPort = 50123, 7437
	s.Update = Update{Known: true, Newer: true, Latest: "1.5.0", CanApply: true}
	s.Systems[0].Tested = false
	v := Evaluate(s)
	if v.Problems() != 0 {
		t.Fatalf("notes counted as problems: %+v", v)
	}
	if it, _ := find(v, "port"); !strings.Contains(it.Text, "port 50123") {
		t.Errorf("port note: %+v", it)
	}
	if it, _ := find(v, "update"); it.Fix == nil || it.Fix.Action != ActionUpdate {
		t.Errorf("update: %+v", it)
	}
	if a := v.Areas[2]; a.Summary != "1 of 2 systems answer so far." {
		t.Errorf("systems summary: %q", a.Summary)
	}
}

func TestToolPointsToAnotherCopy(t *testing.T) {
	s := fine()
	s.Tools[0].Entry = EntryStale
	for _, tc := range []struct{ lang, want string }{
		{"en", "Cursor's settings point to another copy of incentru, so it can't reach your systems."},
		{"ro", "Setările Cursor indică o altă copie a incentru, așa că nu poate ajunge la sistemele tale."},
	} {
		s.Lang = tc.lang
		if it, _ := find(Evaluate(s), "ai-stale"); it.Text != tc.want {
			t.Errorf("%s: got %q, want %q", tc.lang, it.Text, tc.want)
		}
	}
}
