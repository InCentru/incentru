// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
)

// peopleRefresher refreshes a directory whose people are what rows gives.
func peopleRefresher(t *testing.T, s *Store, directory bool, rows func() []any) *Refresher {
	spec := &contract.Index{Kinds: []contract.IndexKind{{Kind: "person", Label: "People", Action: "people", Rows: "out.rows",
		Fields: map[string]string{"id": "row.id", "title": "row.name", "email": "row.email", "off": "row.off",
			"outside": "row.outside"}}}}
	return &Refresher{Store: s, Activity: t.TempDir(),
		Conns: func() ([]Conn, error) {
			return []Conn{{ID: "c1", Name: "Directory", Connector: "dir", Spec: spec, Directory: directory}}, nil
		},
		Read: func(context.Context, Conn, string, map[string]any) (map[string]any, error) {
			return map[string]any{"rows": rows()}, nil
		}}
}

func person(id string, off any) map[string]any {
	return map[string]any{"id": id, "name": "Person " + id, "email": id + "@example.org", "off": off, "outside": false}
}

func TestRefreshKeepsWhatTheSystemDoesNotSay(t *testing.T) {
	s := testStore(t)
	r := peopleRefresher(t, s, true, func() []any {
		customer := person("d", nil)
		customer["outside"] = true
		silent := person("c", nil)
		silent["outside"] = nil
		return []any{person("a", false), person("b", true), silent, customer}
	})
	if err := r.Refresh(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	snap, err := s.Load("c1")
	if err != nil {
		t.Fatal(err)
	}
	show := func(b *bool) string {
		if b == nil {
			return "not known"
		}
		return fmt.Sprint(*b)
	}
	for i, want := range []string{"true", "false", "not known", "not known"} {
		if got := show(snap.Accounts[i].On()); got != want {
			t.Errorf("account %d is on: %s, want %s", i, got, want)
		}
		if snap.Accounts[i].AdminFlag() != nil {
			t.Errorf("account %d: a field the module does not map is known", i)
		}
	}
	for i, want := range []string{"false", "false", "not known", "true"} {
		if got := show(snap.Accounts[i].Outside); got != want {
			t.Errorf("account %d is outside: %s, want %s", i, got, want)
		}
	}
}

func TestTheSystemsOwnAnswerSaysWhoIsOutside(t *testing.T) {
	yes, no := true, false
	people, customers := map[string]string{KindPerson: "People"}, map[string]string{KindPerson: "Customers"}
	for name, c := range map[string]struct {
		account  Account
		labels   map[string]string
		category string
		want     bool
	}{
		"staff of a shop":                 {Account{Outside: &no}, people, "shop", false},
		"a shop that does not say":        {Account{}, people, "shop", true},
		"staff in a list of customers":    {Account{Outside: &no}, customers, "", false},
		"a list of customers":             {Account{}, customers, "", true},
		"staff with a customer's role":    {Account{Outside: &no, Roles: []string{"customer"}}, people, "website", false},
		"only a customer's role":          {Account{Roles: []string{"customer"}}, people, "website", true},
		"a customer with another role":    {Account{Outside: &yes, Roles: []string{"editor"}}, people, "website", true},
		"nothing says so":                 {Account{Roles: []string{"editor"}}, people, "website", false},
		"an administrator, said to be so": {Account{Outside: &yes, Admin: true}, people, "shop", false},
	} {
		if got := (&Snapshot{Labels: c.labels}).IsOutside(&c.account, c.category); got != c.want {
			t.Errorf("%s: outside %v, want %v", name, got, c.want)
		}
	}
}

func TestASnapshotWithoutStaffAnswersIsReadInFull(t *testing.T) {
	s := testStore(t)
	old := &Snapshot{Format: 1, Conn: "c1", ConnName: "Shop", At: time.Now().UTC(), LastFull: time.Now().UTC().Add(-time.Minute),
		Labels: map[string]string{KindPerson: "People"}, Accounts: []Account{{ID: "a", Name: "Person a"}}}
	if err := s.Save(old); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("c1")
	if err != nil {
		t.Fatal(err)
	}
	if a := &got.Accounts[0]; a.Outside != nil || a.On() == nil || a.AdminFlag() == nil {
		t.Errorf("the kept account: %+v", a)
	}
	if err := peopleRefresher(t, s, true, func() []any { return []any{person("a", false)} }).Refresh(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	next, _ := s.Load("c1")
	if a := next.Accounts[0]; !next.LastFull.After(old.LastFull) || a.Outside == nil || *a.Outside {
		t.Errorf("not read in full: last full %v, %+v", next.LastFull, a)
	}
}

func TestAnOlderSnapshotSaysOnlyWhatItKnowsAndIsReadInFull(t *testing.T) {
	s := testStore(t)
	old := &Snapshot{Conn: "c1", ConnName: "Directory", At: time.Now().UTC(), LastFull: time.Now().UTC().Add(-time.Minute),
		Labels:   map[string]string{KindPerson: "People"},
		Accounts: []Account{{ID: "a", Name: "Person a"}, {ID: "b", Name: "Person b", Off: true, Admin: true}}}
	if err := s.Save(old); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("c1")
	if err != nil {
		t.Fatal(err)
	}
	if a, b := &got.Accounts[0], &got.Accounts[1]; a.On() != nil || a.AdminFlag() != nil || b.On() == nil || *b.On() || !*b.AdminFlag() {
		t.Errorf("an older snapshot: %+v", got.Accounts)
	}
	if err := peopleRefresher(t, s, true, func() []any { return []any{person("a", false)} }).Refresh(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	next, _ := s.Load("c1")
	if next.Format != snapFormat || !next.LastFull.After(old.LastFull) {
		t.Errorf("not read in full: format %d, last full %v", next.Format, next.LastFull)
	}
}

func TestPeopleGoneFromTheMainListAreRemembered(t *testing.T) {
	s := testStore(t)
	rows := []any{person("a", false), person("b", false), person("c", false)}
	r := peopleRefresher(t, s, true, func() []any { return rows })
	refresh := func() []GonePerson {
		t.Helper()
		if err := r.Refresh(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
		a, err := s.Access()
		if err != nil {
			t.Fatal(err)
		}
		return a.Gone
	}
	if got := refresh(); len(got) != 0 {
		t.Fatalf("after the first refresh: %+v", got)
	}
	// The next refresh is minutes later, not a full one, and incentru itself removed b.
	if err := s.NoteChange("c1", []byte(`{"id":"b","email":"b@example.org"}`)); err != nil {
		t.Fatal(err)
	}
	rows = []any{rows[0], rows[2]}
	got := refresh()
	if len(got) != 1 || got[0].ID != "b" || got[0].Emails[0] != "b@example.org" {
		t.Fatalf("b is gone: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir(), accessFile)); bytes.Contains(b, []byte("example.org")) {
		t.Error("the file holds an address in the open")
	}
	// An empty answer is not everyone leaving.
	all := rows
	rows = nil
	if got := refresh(); len(got) != 1 {
		t.Errorf("after an empty list: %+v", got)
	}
	rows = append(all, person("b", false))
	if got := refresh(); len(got) != 0 {
		t.Errorf("b is back: %+v", got)
	}
}

func TestOnlyAListOfPeopleRemembersWhoIsGone(t *testing.T) {
	s := testStore(t)
	rows := []any{person("a", false), person("b", false)}
	r := peopleRefresher(t, s, false, func() []any { return rows })
	for range 2 {
		if err := r.Refresh(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
		rows = rows[:1]
	}
	if a, _ := s.Access(); len(a.Gone) != 0 {
		t.Errorf("an ordinary system: %+v", a.Gone)
	}
	// Once it is chosen as the main list, the people seen to leave it before count.
	if err := s.Record([]Event{{ID: "1", Time: time.Now().UTC(), Conn: "c1", Kind: Removed,
		Item: EventItem{Kind: KindPerson, ID: "b", Email: "B@example.org"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMain("c1"); err != nil {
		t.Fatal(err)
	}
	a, _ := s.Access()
	if a.Main != "c1" || len(a.Gone) != 1 || a.Gone[0].Emails[0] != "b@example.org" {
		t.Errorf("chosen: %+v", a)
	}
	now := time.Now().UTC()
	if err := s.SetFine("c1/a", "off", true, now); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFine("c2/a", "off", true, now); err != nil {
		t.Fatal(err)
	}
	// Taking the system's list away clears what was kept of it, and nothing else.
	if err := s.Remove("c1"); err != nil {
		t.Fatal(err)
	}
	if a, _ = s.Access(); a.Main != "" || len(a.Gone) != 0 || len(a.Fine) != 1 {
		t.Errorf("after its list is gone: %+v", a)
	}
	if err := s.SetFine("c2/a", "", false, now); err != nil {
		t.Fatal(err)
	}
	if a, _ = s.Access(); len(a.Fine) != 0 {
		t.Errorf("taken back: %+v", a.Fine)
	}
}
