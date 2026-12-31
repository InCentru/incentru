// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"slices"
	"testing"
	"time"
)

func TestAboutSaysWhereSomebodyBelongs(t *testing.T) {
	s := company()
	p := s.People.Of("d", "u0")
	var got []string
	for _, v := range s.About(p) {
		got = append(got, v.Label+"="+v.Text)
	}
	if want := []string{"Department=Finance", "Contract=Employee", "Office=Berlin"}; !slices.Equal(got, want) {
		t.Errorf("about: %q, not %q", got, want)
	}
	if n := s.Namesakes(p); n != 30_000/400-1 {
		t.Errorf("%d namesakes", n)
	}
	if off := s.People.Of("d", "u30").Off(); !slices.Equal(off, []string{"Code hosting"}) {
		t.Errorf("off in %q", off)
	}
}

func TestRequestsFindSomething(t *testing.T) {
	s := company()
	for _, lang := range []string{"en", "ro"} {
		w := WordsIn(lang)
		start := time.Now()
		got := s.Requests(w, 5)
		t.Logf("%q in %v", got, time.Since(start))
		if len(got) != 5 {
			t.Fatalf("%q", got)
		}
		for _, q := range got {
			if a := s.Ask(q, Options{Words: w, Exact: true}); a.Total == 0 {
				t.Errorf("%q finds nothing", q)
			}
		}
	}
}

func TestKindsAreFoundByTheirQuery(t *testing.T) {
	s := company()
	for _, lang := range []string{"en", "ro"} {
		w := WordsIn(lang)
		for _, sn := range s.Snaps {
			for _, k := range s.Kinds(sn.ConnName) {
				q := s.KindQuery(w, k.Kind, k.Label, sn)
				if a := s.Ask(q, Options{Words: w, Exact: true}); q == "" || a.Total != k.Count {
					t.Errorf("%q finds %d, not the %d of kind %s in %s", q, a.Total, k.Count, k.Kind, sn.ConnName)
				}
			}
		}
		if q := s.WithKind(w, "0001", KindGroup, "", s.Snaps[0]); s.Ask(q, Options{Words: w}).Total != 1 {
			t.Errorf("%q", q)
		}
	}
}

func TestAskGoesOnFromWhereItWas(t *testing.T) {
	s := company()
	all := s.Ask("ana popescu", Options{Limit: 50})
	var got []string
	for from := 0; from < 50; from += 20 {
		a := s.Ask("ana popescu", Options{Limit: 20, From: from})
		if a.Total != all.Total || a.Groups[0].More != all.Total-from-20 {
			t.Fatalf("from %d: %d in all, %d more", from, a.Total, a.Groups[0].More)
		}
		for _, h := range a.Rows {
			got = append(got, h.Person.ID)
		}
	}
	for i, h := range all.Rows {
		if got[i] != h.Person.ID {
			t.Fatalf("row %d is another one", i)
		}
	}
	if a := s.Ask("ana popescu", Options{From: 1000}); len(a.Rows)+len(a.Groups) != 0 || a.Total != all.Total {
		t.Errorf("past the end: %+v", a)
	}
}

func TestNamesakesInOneSystemAreNotMaybeTheSame(t *testing.T) {
	acc := func(id, email string) Account { return Account{ID: id, Name: "Ana Popescu", Email: email} }
	dir := &Snapshot{Conn: "d", ConnName: "Directory", Accounts: []Account{acc("1", "ana1@example.org"), acc("2", "ana2@example.org")}}
	shop := &Snapshot{Conn: "s", ConnName: "Shop", Accounts: []Account{acc("9", "ana@example.com")}}
	p := LinkPeople([]*Snapshot{dir, shop}, nil)
	if got := p.Of("d", "1").Maybe; !slices.Equal(got, []string{p.Of("s", "9").ID}) {
		t.Errorf("of one in the directory: %q", got)
	}
	if got := p.Of("s", "9").Maybe; len(got) != 2 {
		t.Errorf("of the one in the shop: %q", got)
	}
	dir.Accounts = append(dir.Accounts, acc("3", "ana3@example.org"), acc("4", "ana4@example.org"))
	if got := LinkPeople([]*Snapshot{dir, shop}, nil).Of("s", "9").Maybe; len(got) != 0 {
		t.Errorf("with four of the name elsewhere: %q", got)
	}
}
