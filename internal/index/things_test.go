// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import "testing"

func TestThingOpensByItsRef(t *testing.T) {
	s := NewSearcher(sample(), nil)
	snap, g, r := s.Thing(ThingRef("c2", "ticket", "T-1042"))
	if r == nil || g != nil || snap.ConnName != "Helpdesk" || r.ID != "T-1042" {
		t.Fatalf("ticket: %v %v %v", snap, g, r)
	}
	if _, g, _ := s.Thing(ThingRef("c1", KindGroup, "cn=finance")); g == nil || g.Name != "finance" {
		t.Fatalf("group: %+v", g)
	}
	if snap, _, _ := s.Thing("0000"); snap != nil {
		t.Fatal("an unknown ref opened something")
	}
}

func TestPersonForFindsByIDEmailAndLogin(t *testing.T) {
	snaps := sample()
	s := NewSearcher(snaps, nil)
	dir, desk := snaps[0], snaps[1]
	for _, c := range []struct {
		snap  *Snapshot
		value string
		want  *Person
	}{
		{desk, "7", s.People.Of("c2", "7")},
		{desk, " BO@example.org ", s.People.Of("c1", "uid=bo")},
		{dir, "Bo", s.People.Of("c1", "uid=bo")},
		{desk, "bo", nil}, // a login counts only in its own system
		{desk, "", nil},
	} {
		if got := s.PersonFor(c.snap, c.value); got != c.want {
			t.Errorf("%s %q: got %+v", c.snap.ConnName, c.value, got)
		}
	}
}

func TestSearchSplitsOtherThingsByLabel(t *testing.T) {
	s := NewSearcher([]*Snapshot{
		{Conn: "c1", ConnName: "Shop", Labels: map[string]string{KindOther: "Coupons"}, Records: []Record{{Kind: KindOther, ID: "1", Title: "Spring sale"}}},
		{Conn: "c2", ConnName: "Mail", Labels: map[string]string{KindOther: "Shared mailboxes"}, Records: []Record{{Kind: KindOther, ID: "2", Title: "Sale questions"}}},
	}, nil)
	if g := s.Search("sale", Options{}); len(g) != 1 || len(g[0].Hits) != 2 || len(g[0].Systems) != 2 {
		t.Fatalf("together: %+v", g)
	}
	g := s.Search("sale", Options{SplitOther: true})
	if len(g) != 2 || g[0].Key == g[1].Key || g[0].Label == g[1].Label || len(g[0].Systems) != 1 {
		t.Fatalf("split: %+v", g)
	}
}
