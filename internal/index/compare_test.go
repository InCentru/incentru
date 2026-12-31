// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
)

func whole(conn string, accounts []Account, groups []Group) *Snapshot {
	return &Snapshot{Format: snapFormat, Conn: conn, ConnName: conn, Connector: conn, At: time.Now(), LastFull: time.Now(),
		Accounts: accounts, Groups: groups, Labels: map[string]string{KindPerson: "People", KindGroup: "Groups"},
		Entries: []SnapshotEntry{{Kind: KindPerson, Label: "People"}, {Kind: KindGroup, Label: "Groups"}}}
}

func compare(t *testing.T, pairs Pairs, module func(*Snapshot) *contract.Module, snaps ...*Snapshot) *Comparison {
	t.Helper()
	s := NewSearcher(snaps, nil)
	p := s.PersonFor(snaps[0], "ann@example.org")
	if p == nil {
		t.Fatal("nobody")
	}
	return (&Comparer{Searcher: s, Pairs: pairs, Module: module}).Person(p)
}

func wantLine(t *testing.T, c *Comparison, detail, state string) *Line {
	t.Helper()
	l := c.Line(detail)
	switch {
	case l == nil && state != "":
		t.Fatalf("no line %s in %+v", detail, c.Lines)
	case l != nil && l.State != state:
		t.Fatalf("%s is %q, want %q: %+v", detail, l.State, state, l)
	}
	return l
}

func ann(name string, facts ...Fact) Account {
	return Account{ID: "a", Name: name, Email: "ann@example.org", Facts: facts}
}

func other(facts ...Fact) Account { return Account{ID: "b", Name: "Ben Other", Facts: facts} }

func TestCompareSaysWhatDiffers(t *testing.T) {
	inA := ann("Ann Example", Fact{"Department", "Sales"}, Fact{"Job title", "Clerk"}, Fact{"Office", "Cluj"}, Fact{"Role", "Admin"}, Fact{"Phone", "1"})
	inB := ann("Example, Ann", Fact{"Department", "Marketing"}, Fact{"Job title", " clerk "}, Fact{"Role", "Viewer"})
	inB.Empty = []string{"Office", "Phone"}
	members := []string{"ann@example.org"}
	x := whole("x", []Account{inA, other()}, []Group{{ID: "1", Name: "Sales", Members: members}, {ID: "2", Name: "Twice", Members: members}, {ID: "3", Name: "Only here", Members: members}})
	y := whole("y", []Account{inB, other(Fact{"Office", "Iași"})}, []Group{{ID: "1", Name: "sales"}, {ID: "2", Name: "Twice"}, {ID: "4", Name: "Twice"}})
	facts := []contract.IndexFact{{Label: "Department"}, {Label: "Job title"}, {Label: "Office"}, {Label: "Role"}, {Label: "Phone"}}
	module := func(*Snapshot) *contract.Module {
		return &contract.Module{Index: &contract.Index{Kinds: []contract.IndexKind{
			{Kind: KindPerson, Label: "People", Fields: map[string]string{"title": "x", "email": "x"}, Facts: facts}}}}
	}
	c := compare(t, nil, module, x, y)
	wantLine(t, c, DetailName, LineSame)
	wantLine(t, c, DetailEmail, LineSame)
	wantLine(t, c, "fact:department", LineDifferent)
	wantLine(t, c, "fact:job title", LineSame)
	wantLine(t, c, "fact:office", LineOnlyIn)
	// Nobody's phone can be read in y, so it is not said to be missing there.
	wantLine(t, c, "fact:phone", LineNotKnown)
	wantLine(t, c, "fact:role", "")
	if l := wantLine(t, c, GroupPrefix+ThingRef("x", KindGroup, "1"), LineOnlyIn); l.Values[0].State != ValueIn || l.Values[1].State != ValueOut {
		t.Errorf("%+v", l)
	}
	wantLine(t, c, GroupPrefix+ThingRef("x", KindGroup, "2"), "") // a name that is there twice names nothing
	wantLine(t, c, GroupPrefix+ThingRef("x", KindGroup, "3"), "")

	y.MembersUnread = true
	c = compare(t, nil, module, x, y)
	if l := wantLine(t, c, GroupPrefix+ThingRef("x", KindGroup, "1"), LineNotKnown); l.Values[1].State != ValueNotKnown {
		t.Errorf("%+v", l)
	}
}

func TestCompareTakesLoginsWrittenWithOtherMarksAsTheSame(t *testing.T) {
	for login, want := range map[string]string{"ann-example": LineSame, "ann.exampel": LineDifferent} {
		a, b := ann("Ann Example"), ann("Ann Example")
		a.Login, b.Login = "ann.example", login
		wantLine(t, compare(t, nil, nil, whole("x", []Account{a}, nil), whole("y", []Account{b}, nil)), DetailLogin, want)
	}
}

func TestCompareNeverSaysNotFoundOfAListThatIsNotWhole(t *testing.T) {
	x, y := whole("x", []Account{ann("Ann Example")}, nil), whole("y", []Account{ann("Ann Example")}, nil)
	z := whole("z", []Account{other()}, nil)
	state := func() string { return compare(t, nil, nil, x, y, z).Systems[2].Found }
	if got := state(); got != NotFound {
		t.Fatalf("whole: %s", got)
	}
	for name, change := range map[string]func(*Snapshot){
		"cut":     func(s *Snapshot) { s.Partial = true },
		"short":   func(s *Snapshot) { s.Entries[0].Short = true },
		"refused": func(s *Snapshot) { s.Entries[0].Unread = "permission_denied" },
	} {
		z = whole("z", []Account{other()}, nil)
		change(z)
		if got := state(); got != NotKnown {
			t.Errorf("%s: %s", name, got)
		}
	}
	yes := true
	z = whole("z", []Account{{ID: "c", Name: "Cora", Outside: &yes}}, nil)
	if c := compare(t, nil, nil, x, y, z); len(c.Systems) != 2 {
		t.Errorf("a list of customers is no place to miss somebody: %+v", c.Systems)
	}
}

func TestCompareFollowsWhatAPersonSaid(t *testing.T) {
	x := whole("x", []Account{ann("Ann", Fact{"Department", "Finance"})}, []Group{{ID: "1", Name: "Sales", Members: []string{"a"}}})
	y := whole("y", []Account{ann("Ann", Fact{"Unit", "Finance & Admin"})}, []Group{{ID: "9", Name: "Sellers"}})
	wantLine(t, compare(t, nil, nil, x, y), "fact:department", "")
	pairs := Pairs{{What: PairDetail, Kind: KindPerson, A: PairEnd{Conn: "y", Label: "Unit"}, B: PairEnd{Conn: "x", Label: "Department"}, Same: true}}
	wantLine(t, compare(t, pairs, nil, x, y), "fact:department", LineDifferent)
	pairs = append(pairs, Pair{What: PairValue, Kind: KindPerson, A: PairEnd{Conn: "x", Label: "Department", Value: "finance"},
		B: PairEnd{Conn: "y", Label: "Unit", Value: "Finance & Admin"}, Same: true})
	c := compare(t, pairs, nil, x, y)
	l := wantLine(t, c, "fact:department", LineSame)
	if got := (&Comparer{Pairs: pairs}).Translate(c, &l.Values[0], &l.Values[1]); got != "Finance & Admin" {
		t.Errorf("translated to %q", got)
	}
	group := GroupPrefix + ThingRef("x", KindGroup, "1")
	wantLine(t, c, group, "")
	ends := Pair{What: PairThing, A: PairEnd{Conn: "x", Thing: ThingRef("x", KindGroup, "1")}, B: PairEnd{Conn: "y", Thing: ThingRef("y", KindGroup, "9")}, Same: true}
	wantLine(t, compare(t, Pairs{ends}, nil, x, y), group, LineOnlyIn)

	// An answer that two are not the same keeps apart what has the same name.
	y.Accounts[0].Facts[0].Label, y.Groups[0].Name = "Department", "Sales"
	wantLine(t, compare(t, nil, nil, x, y), "fact:department", LineDifferent)
	ends.Same = false
	apart := Pairs{ends, {What: PairDetail, Kind: KindPerson, A: PairEnd{Conn: "x", Label: "Department"}, B: PairEnd{Conn: "y", Label: "Department"}}}
	c = compare(t, apart, nil, x, y)
	wantLine(t, c, "fact:department", "")
	wantLine(t, c, group, "")
}

func TestTwoAccountsInOneSystemAreNotComparedWithEachOther(t *testing.T) {
	admin := ann("Ann Example (admin)", Fact{"Department", "IT"})
	admin.ID = "a2"
	x := whole("x", []Account{ann("Ann Example", Fact{"Department", "Sales"}), admin}, nil)
	if c := compare(t, nil, nil, x); len(c.Lines) != 0 || c.Several() {
		t.Errorf("one system: %+v", c.Lines)
	}
	c := compare(t, nil, nil, x, whole("y", []Account{ann("Ann Example", Fact{"Department", "Sales"})}, nil))
	wantLine(t, c, "fact:department", LineSame)
}

func TestLoginsAreComparedWhenTheyAreWrittenAlike(t *testing.T) {
	login := func(l string) *Snapshot {
		a := ann("Ann")
		a.Login = l
		return whole(l, []Account{a}, nil)
	}
	wantLine(t, compare(t, nil, nil, login("ann"), login("ann@example.org")), DetailLogin, "")
	wantLine(t, compare(t, nil, nil, login("ann"), login("aexample")), DetailLogin, LineDifferent)
}

func TestThingsAreTheSameByTheirKey(t *testing.T) {
	thing := func(conn, key, room string) *Snapshot {
		s := whole(conn, nil, nil)
		s.Records = []Record{{Kind: "device", ID: conn, Title: "Laptop", Key: key, Facts: []Fact{{"Room", room}}}}
		s.Entries = []SnapshotEntry{{Kind: "device", Label: "Devices"}}
		return s
	}
	x, y, z := thing("x", "SN-1", "2"), thing("y", "sn-1", "3"), thing("z", "", "4")
	s := NewSearcher([]*Snapshot{x, y, z}, nil)
	c := (&Comparer{Searcher: s}).Thing(x, nil, &x.Records[0])
	if len(c.Sides) != 2 || len(c.Systems) != 2 {
		t.Fatalf("%+v", c)
	}
	wantLine(t, c, "fact:room", LineDifferent)
	y.Records = append(y.Records, Record{Kind: "device", ID: "again", Key: "SN-1"})
	if c := (&Comparer{Searcher: s}).Thing(x, nil, &x.Records[0]); c.Several() {
		t.Error("a key that is there twice names nothing")
	}
}

func TestPairsAreKeptAndForgotten(t *testing.T) {
	st := testStore(t)
	p := Pair{What: PairDetail, Kind: KindPerson, A: PairEnd{Conn: "x", Label: "Department"}, B: PairEnd{Conn: "y", Label: "Unit"}, Same: true}
	back := p
	back.A, back.B, back.Same = p.B, p.A, false
	for _, x := range []Pair{p, back} {
		if err := st.SetPair(x); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := st.Pairs(); err != nil || len(got) != 1 || got[0].Same {
		t.Fatalf("%+v %v", got, err)
	}
	if err := st.SetPair(Pair{What: PairDetail, A: p.A, B: p.A}); err == nil {
		t.Error("a pair of one end was kept")
	}
	if err := st.forgetAccess("y"); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Pairs(); len(got) != 0 {
		t.Errorf("kept for a system that is gone: %+v", got)
	}
}
