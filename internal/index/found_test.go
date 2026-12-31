// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"context"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
)

func TestWhatASystemNamesStaysInItsListUntilAReadSettlesIt(t *testing.T) {
	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	s := testStore(t)
	person := func(id, name string) any {
		return map[string]any{"id": id, "name": name, "made": "2026-03-01T08:59:00Z"}
	}
	people := []any{person("1", "Mei Chen")}
	extra := person("3", "Unrelated Person")
	spec := &contract.Index{Kinds: []contract.IndexKind{{Kind: "person", Label: "People", Action: "people", Rows: "out.rows",
		Fields: map[string]string{"id": "row.id", "title": "row.name", "created": "row.made"},
		Find:   &contract.IndexFind{Input: map[string]string{"name": "q"}}}}}
	conn := Conn{ID: "c1", Name: "Directory", Connector: "directory", Spec: spec}
	var during func()
	r := &Refresher{Store: s, Activity: t.TempDir(), Now: func() time.Time { return now },
		Conns: func() ([]Conn, error) { return []Conn{conn}, nil },
		Read: func(_ context.Context, _ Conn, _ string, in map[string]any) (map[string]any, error) {
			rows := append([]any{}, people...)
			if in["name"] != nil {
				return map[string]any{"rows": append(rows, extra)}, nil
			}
			if during != nil {
				during()
			}
			return map[string]any{"rows": rows}, nil
		}}
	refresh := func() {
		t.Helper()
		if err := r.Refresh(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(q string, want Asked) {
		t.Helper()
		got, err := r.Ask(t.Context(), conn, q, func(*contract.IndexKind) bool { return true })
		if err != nil || got != want {
			t.Fatalf("%q: %+v %v, want %+v", q, got, err, want)
		}
	}
	cache := &Cache{Store: s}
	listed := func(q string, there, isNew bool) {
		t.Helper()
		search, err := cache.Searcher(nil)
		if err != nil {
			t.Fatal(err)
		}
		a := search.Ask(q, Options{Exact: true})
		if (a.Total == 1) != there {
			t.Fatalf("%q: %d found, want it there %v", q, a.Total, there)
		}
		if !there {
			return
		}
		ref := a.Rows[0].Person.Accounts[0]
		made, ok := ref.Snap.New(KindPerson, "", ref.Account.ID)
		if ok != isNew || ok && made.Minute() != 59 {
			t.Fatalf("%q: new %v, made %v", q, ok, made)
		}
	}

	// Before the first read, what the system names is all there is.
	ask("chen mei", Asked{Found: 1, New: 1})
	listed("mei chen", true, true)
	now = now.Add(time.Minute)
	refresh()
	listed("mei chen", true, false)
	if f, err := s.loadFound("c1"); f != nil || err != nil {
		t.Fatalf("settled, but kept: %+v %v", f, err)
	}
	ask("mei", Asked{Found: 1})

	people = append(people, person("2", "Ana Popescu"))
	listed("ana", false, false)
	// A refresh that read the list before she was added ends after she was found.
	later := person("2", "Ana Popescu")
	people = people[:1]
	during = func() {
		people = append(people, later)
		now = now.Add(time.Second)
		ask("ana", Asked{Found: 1, New: 1})
	}
	now = now.Add(time.Minute)
	refresh()
	during = nil
	listed("ana popescu", true, true)
	listed("unrelated", false, false)

	// Renamed there: the list has her under the old name.
	now = now.Add(time.Minute)
	refresh()
	listed("ana popescu", true, false)
	people[1] = person("2", "Ana Ionescu")
	ask("ionescu", Asked{Found: 1})
	listed("ana ionescu", true, false)

	now = now.Add(time.Minute)
	people = append(people, person("4", "Ion Marin"))
	ask("marin", Asked{Found: 1, New: 1})
	people = people[:2]
	now = now.Add(time.Minute)
	refresh()
	listed("marin", false, false)
	if err := s.Remove("c1"); err != nil || len(s.Known()) != 0 {
		t.Fatalf("removed: %v %v", err, s.Known())
	}
}

func TestRecentAnswersWhileAListIsTakenIn(t *testing.T) {
	s := testStore(t)
	save := func(names ...string) {
		t.Helper()
		sn := &Snapshot{Format: snapFormat, Conn: "c1", ConnName: "Directory", Connector: "directory", At: time.Now()}
		for i, n := range names {
			sn.Accounts = append(sn.Accounts, Account{ID: string(rune('1' + i)), Name: n})
		}
		if err := s.Save(sn); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond) // the next file has another time
	}
	all := func(string) (Kinds, bool) { return nil, true }
	cache := &Cache{Store: s}
	total := func(got *Searcher, q string) int { return got.Ask(q, Options{Exact: true}).Total }
	save("Mei Chen")
	if got, behind, err := cache.Recent(all); err != nil || behind || total(got, "mei") != 1 {
		t.Fatalf("first: behind %v, %v", behind, err)
	}
	save("Mei Chen", "Ana Popescu")
	if got, behind, err := cache.Recent(all); err != nil || !behind || total(got, "ana") != 0 {
		t.Fatalf("while it is taken in: behind %v, %v", behind, err)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		got, behind, err := cache.Recent(all)
		if err != nil || time.Now().After(end) {
			t.Fatalf("never taken in: %v", err)
		}
		if !behind {
			if total(got, "ana") != 1 {
				t.Fatal("the new list lacks Ana Popescu")
			}
			break
		}
	}
	// What somebody may not see any more is gone at once.
	save("Mei Chen")
	if got, behind, err := cache.Recent(func(string) (Kinds, bool) { return Kinds{}, true }); err != nil || behind || total(got, "mei") != 0 {
		t.Fatalf("not allowed: behind %v, %v", behind, err)
	}
	if got, behind, err := cache.Recent(func(string) (Kinds, bool) { return nil, false }); err != nil || behind || total(got, "mei") != 0 {
		t.Fatalf("not there: behind %v, %v", behind, err)
	}
}
