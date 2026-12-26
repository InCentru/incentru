// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/secrets"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(t.TempDir(), env)
}

func pair() (*Snapshot, *Snapshot) {
	labels := map[string]string{"person": "People", "group": "Groups", "order": "Orders"}
	prev := &Snapshot{Conn: "c1", ConnName: "Shop", Labels: labels,
		Accounts: []Account{{ID: "1", Name: "Ada Example", Email: "ada@example.org"}, {ID: "2", Name: "Bo Example"}},
		Groups:   []Group{{ID: "g1", Name: "staff", Members: []string{"1"}}},
		Records: []Record{{Kind: "order", ID: "o1", Title: "Order 1", State: "paid", Facts: []Fact{{"Total", "10"}}},
			{Kind: "order", ID: "o2", Title: "Order 2"}}}
	next := &Snapshot{Conn: "c1", ConnName: "Shop", Labels: labels,
		Accounts: []Account{{ID: "1", Name: "Ada Example", Email: "ada@example.org", Admin: true}},
		Groups:   []Group{{ID: "g1", Name: "staff", Members: []string{"1"}}, {ID: "g2", Name: "admins", Members: []string{"1"}}},
		Records:  []Record{{Kind: "order", ID: "o1", Title: "Order 1", State: "shipped", Facts: []Fact{{"Total", "12"}}}}}
	return prev, next
}

// everything says that every list was read whole.
func everything(string, string) bool { return true }

// record gives log as the activity record, and from the same time for every event.
func record(log []activity.Entry) func(time.Time) []activity.Entry {
	return func(time.Time) []activity.Entry { return log }
}

func from(t time.Time) func(Event) time.Time { return func(Event) time.Time { return t } }

func kinds(evs []Event) map[string]int {
	out := map[string]int{}
	for _, e := range evs {
		out[e.Item.Kind+" "+e.Kind]++
	}
	return out
}

func TestDiffNoticesChangesOfEveryKind(t *testing.T) {
	prev, next := pair()
	got := kinds(Diff(prev, next, everything, time.Now()))
	for _, want := range []string{"person admin_given", "person groups_changed", "person removed", "group added",
		"order state_changed", "order fact_changed", "order removed"} {
		if got[want] != 1 {
			t.Errorf("%s: %v", want, got)
		}
	}
	if got := kinds(Diff(prev, next, func(kind, _ string) bool { return kind == KindPerson }, time.Now())); got["person removed"] != 1 || got["order removed"] != 0 {
		t.Errorf("only the people were read whole: %v", got)
	}
	if Diff(nil, next, everything, time.Now()) != nil {
		t.Error("the first snapshot has nothing to compare with")
	}
}

func TestKeepMarksChangesIncentruMade(t *testing.T) {
	s := testStore(t)
	prev, next := pair()
	start := time.Now().Add(-time.Minute)
	if err := s.NoteChange("c1", []byte(`{"order_id":"O1","status":"shipped"}`)); err != nil {
		t.Fatal(err)
	}
	log := []activity.Entry{{Time: time.Now(), Connection: "Shop", Action: "ship_order", Change: true, OK: true}}
	var notOwn []Event
	for _, e := range s.Keep(Diff(prev, next, everything, time.Now()), "Shop", record(log), from(start)) {
		if !e.Own {
			notOwn = append(notOwn, e)
		}
	}
	kept := kinds(notOwn)
	if kept["order state_changed"]+kept["order fact_changed"] != 0 || kept["person admin_given"] != 1 {
		t.Fatalf("kept: %v", kept)
	}
	if err := s.Record(s.Keep(Diff(prev, next, everything, time.Now()), "Shop", record(log), from(start))); err != nil {
		t.Fatal(err)
	}
	evs := s.Events(start)
	if len(evs) == 0 || evs[0].ConnName != "Shop" {
		t.Fatalf("events: %v", evs)
	}
	for _, e := range evs {
		if e.Own {
			t.Errorf("Events gave incentru's own change %v", e)
		}
	}
	if all := s.AllEvents(start, time.Time{}); len(all) <= len(evs) {
		t.Errorf("AllEvents %d, Events %d: incentru's own changes are kept", len(all), len(evs))
	}
}

func TestKeepNoticesTheSameChangeMadeOutsideIncentru(t *testing.T) {
	s := testStore(t)
	labels := map[string]string{"order": "Orders"}
	prev := &Snapshot{Conn: "c1", ConnName: "Shop", Labels: labels, Records: []Record{
		{Kind: "order", ID: "1046", Title: "Order 1046", State: "pending"},
		{Kind: "order", ID: "1043", Title: "Order 1043", State: "on-hold"}}}
	next := &Snapshot{Conn: "c1", ConnName: "Shop", Labels: labels, Records: []Record{
		{Kind: "order", ID: "1046", Title: "Order 1046", State: "processing"},
		{Kind: "order", ID: "1043", Title: "Order 1043", State: "processing"}}}
	start := time.Now().Add(-time.Minute)
	if err := s.NoteChange("c1", []byte(`{"order_id":1046,"status":"processing"}`)); err != nil {
		t.Fatal(err)
	}
	log := []activity.Entry{{Time: time.Now(), Connection: "Shop", Action: "change_order_status", Change: true, OK: true}}
	for _, e := range s.Keep(Diff(prev, next, everything, time.Now()), "Shop", record(log), from(start)) {
		if want := e.Item.ID == "1046"; e.Own != want {
			t.Errorf("%s %s: own %v, want %v", e.Item.ID, e.Kind, e.Own, want)
		}
	}
}

func TestSnapshotsAreSealed(t *testing.T) {
	s := testStore(t)
	prev, _ := pair()
	if err := s.Save(prev); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(s.State, Dir, "c1"+snapExt))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("ada@example.org")) || bytes.Contains(raw, []byte("Ada")) {
		t.Fatal("the snapshot holds plain text")
	}
	got, err := s.Load("c1")
	if err != nil || len(got.Accounts) != 2 || got.Accounts[0].Email != "ada@example.org" {
		t.Fatalf("load: %v %+v", err, got)
	}
}
