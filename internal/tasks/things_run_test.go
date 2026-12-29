// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// waitDone waits until the run is no longer going on, also when a second engine goes on with it.
func waitDone(t *testing.T, e *Engine, id string) *Run {
	t.Helper()
	r := wait(t, e, id)
	if r.State == RunRunning || r.State == RunUndoing {
		t.Fatalf("still %s", r.State)
	}
	return r
}

func manyRows(n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = row(fmt.Sprintf("Team %05d", i+1), "text")
	}
	return out
}

func TestAStoppedBlockGoesOnInAnotherProcess(t *testing.T) {
	const n = 5000
	w := newTeams(manyRows(n)...)
	var made atomic.Int64
	reached := make(chan struct{})
	w.stop = func(action string, _ map[string]any) string {
		if action == "create" && made.Add(1) == 1000 {
			close(reached)
		}
		return ""
	}
	e, dir, env := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+makeTeam))
	p := planOwnTask(t, e, "x", Request{})
	if got := counts(t, p.Systems[1]); got != fmt.Sprintf("will_make %d", n) {
		t.Fatal(got)
	}
	e.cfg.Store.quick = true
	r, err := e.Start(context.Background(), p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	<-reached
	// Another process asks for the stop, and a third one goes on.
	if err := w.engine(t, dir, env).Stop(r.ID); err != nil {
		t.Fatal(err)
	}
	r = waitDone(t, e, r.ID)
	b := r.Plan.Systems[1].Things
	if r.State != RunPaused || r.Why != nil || b.Counts[ThingMade] < 999 || b.Counts[ThingMade] == n || b.Counts[ThingMade] != len(w.groups) {
		t.Fatalf("%s: %v, %d groups", r.State, b.Counts, len(w.groups))
	}
	e2 := w.engine(t, dir, env)
	e2.cfg.Store.quick = true
	if _, err := e2.GoOn(context.Background(), r.ID); err != nil {
		t.Fatal(err)
	}
	if r = waitDone(t, e2, r.ID); r.State != RunDone || counts(t, r.Plan.Systems[1]) != fmt.Sprintf("made %d", n) || w.calls["create"] != n || len(w.groups) != n {
		t.Fatalf("%s: %s, %d calls, %d groups", r.State, counts(t, r.Plan.Systems[1]), w.calls["create"], len(w.groups))
	}
	if changes, _ := r.Changes(); changes != n {
		t.Errorf("%d changes counted", changes)
	}
	s := r.Plan.Systems[1]
	page, all, err := e2.Things(s.Things.ID, ThingQuery{From: 100, Max: 50})
	if err != nil || all != n || len(page) != 50 || page[0].N != 101 {
		t.Errorf("a page: %v, %d of %d", err, len(page), all)
	}
	if found, all, _ := e2.Things(s.Things.ID, ThingQuery{Search: "team 0123", State: ThingMade}); all != 10 || found[0].Name != "Team 01230" {
		t.Errorf("a search: %d, %+v", all, found)
	}
	if _, r, err = e2.Undo(context.Background(), r.ID, nil, false); err != nil || r.State != RunUndone || len(w.groups) != 0 || w.calls["delete"] != n {
		t.Fatalf("%v, %s: %d groups left, %d deletes", err, r.State, len(w.groups), w.calls["delete"])
	}
}

// crash runs the task until the change with the number at, in which the process ends. It gives the
// engine of the next process.
func crash(t *testing.T, w *teams, steps string, action string, at int64) (*Engine, string) {
	t.Helper()
	e, dir, env := w.with(t, steps)
	var n atomic.Int64
	gone, reached := make(chan struct{}), make(chan struct{})
	w.stop = func(a string, _ map[string]any) string {
		if a == action && n.Add(1) == at {
			close(reached)
			<-gone
		}
		return ""
	}
	r, err := e.Start(context.Background(), planOwnTask(t, e, "x", Request{}).ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	<-reached
	// The next process works on a copy of the files as they are now: the first one never ends.
	copied := t.TempDir()
	if err := os.CopyFS(copied, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		close(gone)
		wait(t, e, r.ID)
	})
	w.stop = nil
	w.at(time.Minute)
	return w.engine(t, copied, env), r.ID
}

func TestACrashInTheMiddleOfAChange(t *testing.T) {
	w := newTeams(manyRows(6)...)
	step := strings.Replace(makeTeam, `"about":{"item":"about"}`, `"about":{"always":"new"}`, 1)
	join := `{"key":"add","system":"dir","action":"join","input":{"id":{"from":{"step":"make","value":"id"}},"who":{"always":"ana"}}}`
	e, id := crash(t, w, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+step+","+join), "join", 3)
	before := w.names()
	if err := e.Due(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := waitDone(t, e, id)
	s := r.Plan.Systems[1]
	if r.State != RunFailed || counts(t, s) != "check 1, made 5" {
		t.Fatalf("%s: %s, %+v (before %s)", r.State, counts(t, s), lines(t, e, s, ""), before)
	}
	l := lines(t, e, s, ThingCheck)[0]
	if l.Why == nil || !strings.Contains(l.Why.English(), "check it in dir") {
		t.Errorf("why: %+v", l)
	}
	seen := map[string]int{}
	for _, g := range w.groups {
		seen[g.name]++
	}
	if len(seen) != 6 || len(w.groups) != 6 {
		t.Errorf("a change was made twice, or not at all: %s", w.names())
	}
}

func TestACrashWhileUndoing(t *testing.T) {
	w := newTeams(manyRows(4)...)
	e, dir, env := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+makeTeam))
	r := startPlan(t, e, planOwnTask(t, e, "x", Request{}))
	gone, reached := make(chan struct{}), make(chan struct{})
	n := 0
	w.stop = func(a string, _ map[string]any) string {
		if n++; a == "delete" && n == 2 {
			close(reached)
			<-gone
		}
		return ""
	}
	if _, err := e.StartUndo(context.Background(), r.ID, UndoWhat{}); err != nil {
		t.Fatal(err)
	}
	<-reached
	copied := t.TempDir()
	if err := os.CopyFS(copied, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { close(gone); wait(t, e, r.ID) })
	w.stop = nil
	w.at(time.Minute)
	e2 := w.engine(t, copied, env)
	if err := e2.Due(context.Background()); err != nil {
		t.Fatal(err)
	}
	r = waitDone(t, e2, r.ID)
	s := r.Plan.Systems[1]
	if got := counts(t, s); r.State != RunDone || got != "check 1, made 2, undone 1" {
		t.Fatalf("%s: %s", r.State, got)
	}
	if l := lines(t, e2, s, ThingCheck)[0]; l.N != 3 || l.Why == nil || !strings.Contains(l.Why.English(), "check it in dir") {
		t.Errorf("%+v", l)
	}
}

func TestTenThousandThingsAreCheckedQuickly(t *testing.T) {
	const n = 10_000
	w := newTeams(manyRows(n)...)
	e, _, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", makeTeamAlways))
	key := e.StartCheck(context.Background(), PrefixOwn+"x", Request{}, nil)
	p, _, err := e.WaitCheck(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	if got := counts(t, p.Systems[1]); got != fmt.Sprintf("will_make %d", n) {
		t.Fatal(got)
	}
	w.rows = append(w.rows, row("One more", ""))
	if p = planOwnTask(t, e, "x", Request{}); len(p.Blocked()) == 0 || !strings.Contains(p.Blocked()[0].English(), "10000") {
		t.Errorf("more than the limit: %v", p.Blocked())
	}
}

const makeTeamAlways = `{"key":"make","system":"dir","action":"create","input":{"name":{"item":"name"}}}`

func TestACheckCanBeStopped(t *testing.T) {
	w := newTeams(manyRows(200)...)
	e, _, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+makeTeam))
	reached, gone := make(chan struct{}), make(chan struct{})
	var n atomic.Int64
	w.stop = func(a string, _ map[string]any) string {
		if a == "search" && n.Add(1) == 50 {
			close(reached)
			<-gone
		}
		return ""
	}
	key := e.StartCheck(context.Background(), PrefixOwn+"x", Request{}, nil)
	<-reached
	now, cancel := context.WithCancel(context.Background())
	cancel()
	if p, at, err := e.WaitCheck(now, key); p != nil || err != nil || at.Of != 200 || at.Checked < 40 {
		t.Errorf("while it goes on: %v, %+v, %v", p, at, err)
	}
	e.mu.Lock()
	c := e.checks[key]
	e.mu.Unlock()
	e.StopCheck(key)
	close(gone)
	<-c.over // it writes to the test's folder until then
	if _, _, err := e.WaitCheck(context.Background(), key); err != ErrNotFound {
		t.Errorf("after the stop: %v", err)
	}
}

func TestTheSameChecksGiveTheSameBinding(t *testing.T) {
	w := newTeams(manyRows(3)...)
	e, _, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+makeTeam))
	binding := func() string {
		raw, err := json.Marshal(planOwnTask(t, e, "x", Request{}).Binding())
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	first := binding()
	if first != binding() {
		t.Error("the same plan has another binding")
	}
	for name, change := range map[string]func(){
		"another text": func() { w.rows[1] = row("Team 00002", "other") },
		"one more":     func() { w.rows = append(w.rows, row("More", "")) },
		"another order": func() {
			w.rows = manyRows(3)
			slices.Reverse(w.rows)
		},
		"one is there": func() { w.rows = manyRows(3); w.groups["x"] = &team{name: "Team 00001"} },
	} {
		change()
		if first == binding() {
			t.Errorf("%s has the same binding", name)
		}
		w.rows, w.groups = manyRows(3), map[string]*team{}
	}
}

func TestABlockThatReadsAfterAChangeRuns(t *testing.T) {
	w := newTeams(row("a", "x"))
	e, _, _ := w.with(t, `{"key":"make","system":"dir","action":"create","input":{"name":{"always":"n"}}},`+rowsStep+`,`+
		strings.Replace(forEach("look", "rows", "rows", `{"key":"find","system":"dir","action":"search","input":{"name":{"item":"name"}}}`),
			`"key":"look"`, `"key":"look","if":[{"from":{"step":"make","value":"id"},"is":"not_empty"}]`, 1))
	r := startPlan(t, e, planOwnTask(t, e, "x", Request{}))
	if s := r.Plan.Systems[2]; r.State != RunDone || s.Things == nil || s.Things.Of != 1 {
		t.Errorf("%s: %+v", r.State, s)
	}
}
