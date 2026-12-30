// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package sessions

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/secrets"
)

func envelope(t *testing.T) *secrets.Envelope {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	return env
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { c.t = c.t.Add(time.Second); return c.t }

func writer(t *testing.T, dir string, env *secrets.Envelope, id string) *Writer {
	t.Helper()
	c := &clock{time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)}
	w, err := New(dir, env, id, c.now)
	if err != nil {
		t.Fatal(err)
	}
	w.Begin(Start{Tool: "demo-tool"})
	return w
}

func add1(t *testing.T, w *Writer, s Step) {
	t.Helper()
	if _, err := w.Step(s); err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, dir string, env *secrets.Envelope, id string) Session {
	t.Helper()
	s, err := Open(dir, id, env)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const id = "abcdefgh"

func TestEqualStepsInARowAreOne(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	w := writer(t, dir, env, id)
	for range 300 {
		n := 2
		add1(t, w, Step{What: Read, System: "crm", Action: "users.get", Found: &n, About: []string{"[name 1]"}})
	}
	add1(t, w, Step{What: Changed, System: "crm", Action: "users.disable", Does: "turned_off"})
	s := open(t, dir, env, id)
	if len(s.Steps) != 2 || s.Steps[0].Times != 300 || *s.Steps[0].Found != 600 || len(s.Steps[0].About) != 1 || s.Steps[1].Times != 0 {
		t.Fatalf("%+v", s.Steps)
	}
}

func TestDecisionsAndRunsAreFoundWhateverTheirOrder(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	w := writer(t, dir, env, id)
	add1(t, w, Step{What: Prep})
	at := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	for _, l := range []Line{
		{Run: &RunEnd{Run: "r1", State: "undone", At: at.Add(time.Hour), Undone: 2, By: &By{Kind: ByYou}}},
		{Run: &RunEnd{Run: "r1", State: "done", At: at, Changes: 2, Systems: 1}},
		{Decision: &Decision{Approval: "a1", State: Approved, At: at, By: By{Kind: ByYou}}},
	} {
		if err := Append(dir, env, id, l); err != nil {
			t.Fatal(err)
		}
	}
	add1(t, w, Step{What: Asked, Approval: "a1"})
	add1(t, w, Step{What: Asked, Approval: "a1"})
	add1(t, w, Step{What: Task, Run: "r1"})
	s := open(t, dir, env, id)
	if len(s.Steps) != 3 || s.Steps[1].Decision == nil || s.Steps[1].Decision.State != Approved {
		t.Fatalf("%+v", s.Steps)
	}
	if e := s.Steps[2].Ended; e == nil || e.State != "undone" || e.Undone != 2 || e.Changes != 2 || e.By == nil {
		t.Fatalf("%+v", e)
	}
}

func TestManyProcessesAddToOneRecord(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	w := writer(t, dir, env, id)
	add1(t, w, Step{What: Prep})
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for j := range 25 {
				a := string(rune('a'+i)) + string(rune('a'+j))
				if err := Append(dir, env, id, Line{Decision: &Decision{Approval: a, State: Approved}}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	// A line cut short by a process that was stopped costs only itself.
	f, err := os.OpenFile(file(dir, id), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("incentru-env:v1:cut")
	f.Close()
	add1(t, w, Step{What: Read, System: "crm"})
	raw, _ := os.ReadFile(file(dir, id))
	if n := bytes.Count(raw, []byte("\n")); n != 1+1+100+1+1 {
		t.Fatalf("%d lines", n)
	}
	if s := open(t, dir, env, id); len(s.Steps) != 2 {
		t.Fatalf("%+v", s.Steps)
	}
}

func TestADeletedRecordStaysDeleted(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	w := writer(t, dir, env, id)
	add1(t, w, Step{What: Prep})
	if err := Delete(dir, id); err != nil {
		t.Fatal(err)
	}
	if err := Append(dir, env, id, Line{Decision: &Decision{Approval: "a"}}); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
	if err := w.End(); err != nil && !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
	if Has(dir, id) {
		t.Fatal("the record came back")
	}
	// The session goes on: what it does from now on is a new record.
	add1(t, w, Step{What: Read, System: "crm"})
	if s := open(t, dir, env, id); len(s.Steps) != 1 || s.Tool != "demo-tool" {
		t.Fatalf("%+v", s)
	}
}

func TestPurposesAreGoneThroughAgain(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	w := writer(t, dir, env, id)
	if err := w.Purpose("Offboard Ann", "Offboard Ann"); err != nil {
		t.Fatal(err)
	}
	if err := w.Clean(func(string) string { return "Offboard [name 1]" }); err != nil {
		t.Fatal(err)
	}
	if err := w.Purpose("Then check", "Then check"); err != nil {
		t.Fatal(err)
	}
	p := open(t, dir, env, id).Purposes
	if len(p) != 2 || p[0].Own != "Offboard Ann" || p[0].Clean != "Offboard [name 1]" || p[0].At.IsZero() || p[1].Clean != "Then check" {
		t.Fatalf("%+v", p)
	}
}

func TestManyStepsAreOnlyCounted(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	w := writer(t, dir, env, id)
	w.n = MaxSteps - 1
	for range 151 {
		add1(t, w, Step{What: Read})
	}
	if err := w.End(); err != nil {
		t.Fatal(err)
	}
	if s := open(t, dir, env, id); len(s.Steps) != 1 || s.More != 150 || s.Ended.IsZero() {
		t.Fatalf("%d steps, %d more, ended %v", len(s.Steps), s.More, s.Ended)
	}
}

func TestACacheOpensARecordAgainOnlyWhenItGrew(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	w := writer(t, dir, env, id)
	add1(t, w, Step{What: Read, System: "crm"})
	var c Cache
	list := func(env *secrets.Envelope, want int) {
		t.Helper()
		l, err := c.List(dir, env, time.Time{}, 10)
		if err != nil || len(l) != 1 || len(l[0].Steps) != want {
			t.Fatalf("%+v, %v", l, err)
		}
	}
	list(env, 1)
	list(envelope(t), 1) // another key can't open it, so it was not opened
	add1(t, w, Step{What: Changed, System: "crm"})
	list(env, 2)
	if err := Delete(dir, id); err != nil {
		t.Fatal(err)
	}
	if l, err := c.List(dir, env, time.Time{}, 10); err != nil || len(l) != 0 {
		t.Fatalf("a deleted record is listed: %+v, %v", l, err)
	}
}

func TestSweepForgetsTheOldestFirst(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	now := time.Now()
	ids := []string{"aaaaaaaa", "bbbbbbbb", "cccccccc"}
	var size int64
	for i, id := range ids {
		add1(t, writer(t, dir, env, id), Step{What: Prep})
		age := []time.Duration{Keep + time.Hour, 2 * time.Hour, time.Hour}[i]
		if err := os.Chtimes(file(dir, id), now, now.Add(-age)); err != nil {
			t.Fatal(err)
		}
		info, _ := os.Stat(file(dir, id))
		size = info.Size()
	}
	if err := sweep(dir, nil, 10*size); err != nil {
		t.Fatal(err)
	}
	if Has(dir, ids[0]) || !Has(dir, ids[1]) || !Has(dir, ids[2]) {
		t.Fatal("the record past its time goes, and no other")
	}
	if err := sweep(dir, nil, size+size/2); err != nil {
		t.Fatal(err)
	}
	if Has(dir, ids[1]) || !Has(dir, ids[2]) {
		t.Fatal("the oldest goes when there is too much")
	}
}

func TestARecordOpensOnlyWithItsKeyAndName(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	add1(t, writer(t, dir, env, id), Step{What: Read, System: "crm-of-example-org"})
	raw, _ := os.ReadFile(file(dir, id))
	if bytes.Contains(raw, []byte("crm-of-example-org")) {
		t.Fatal("the file is readable")
	}
	if err := os.WriteFile(filepath.Join(dir, Dir, "zzzzzzzz"+suffix), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		id  string
		env *secrets.Envelope
	}{{"zzzzzzzz", env}, {id, envelope(t)}, {"../../ab", env}} {
		if _, err := Open(dir, x.id, x.env); !errors.Is(err, ErrNoSession) {
			t.Fatalf("%s: %v", x.id, err)
		}
	}
}
