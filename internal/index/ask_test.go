// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	givenNames = []string{"Ana", "Nora", "Mihai", "Lena", "Omar", "Priya", "Tomas", "Ingrid", "Kofi", "Yuki", "Bruno", "Clara",
		"Davor", "Elif", "Farid", "Greta", "Hugo", "Irina", "Jonas", "Katya"}
	familyNames = []string{"Popescu", "Example", "Nair", "Okafor", "Lindqvist", "Moreau", "Tanaka", "Weber", "Silva", "Novak",
		"Haddad", "Jensen", "Kowalski", "Marin", "Rossi", "Berlin", "Castro", "Dufour", "Eriksen", "Fischer"}
	departments = []string{"Finance", "Sales", "Legal and compliance", "Research", "Support"}
	contracts   = []string{"Employee", "Employee", "Employee", "Contractor"}
	offices     = []string{"Berlin", "Oslo", "Lagos", "Kyoto"}
)

// company is 30,000 made-up people in a directory, a third of them in a second system too, with
// 5,000 groups and 2,000 tickets.
var company = sync.OnceValue(func() *Searcher {
	now := time.Now()
	yes, no := true, false
	dir := &Snapshot{Conn: "d", ConnName: "Directory", Connector: "dir", At: now.Add(-time.Hour), Labels: map[string]string{KindPerson: "Users", KindGroup: "Groups"}}
	code := &Snapshot{Conn: "k", ConnName: "Code hosting", Connector: "code", At: now, Labels: map[string]string{KindPerson: "Members"}}
	desk := &Snapshot{Conn: "h", ConnName: "Helpdesk", Connector: "desk", Labels: map[string]string{"ticket": "Tickets", "device": "Laptops"}}
	staff := Group{ID: "g-staff", Name: "Staff"}
	teams := make([]Group, 4999)
	for i := range teams {
		teams[i] = Group{ID: fmt.Sprintf("g%d", i), Name: fmt.Sprintf("Project %04d", i)}
	}
	for i := range 30_000 {
		given, family := givenNames[i%20], familyNames[(i/20)%20]
		a := Account{ID: fmt.Sprintf("u%d", i), Name: given + " " + family, Email: fmt.Sprintf("%s.%s%d@example.org", given, family, i),
			Login: fmt.Sprintf("p%05d", i), Off: i%10 == 3, Admin: i%500 == 7, LastSignIn: now.Add(-time.Duration(i%600) * 24 * time.Hour),
			TwoStep: &yes, Facts: []Fact{{"Department", departments[i/7%5]}, {"Contract", contracts[i/3%4]}, {"Office", offices[i/11%4]},
				{"Number", fmt.Sprintf("N-%d", 100_000+i)}}}
		if i%50 == 1 {
			a.TwoStep = &no
		}
		dir.Accounts = append(dir.Accounts, a)
		if i%5 == 0 {
			staff.Members = append(staff.Members, a.ID)
		}
		teams[i%4999].Members = append(teams[i%4999].Members, a.ID)
		if i%3 == 0 {
			code.Accounts = append(code.Accounts, Account{ID: a.Login, Name: a.Name, Email: a.Email, Off: i%30 == 0, NotKnown: []string{"admin"}})
		}
	}
	dir.Groups = append(teams, staff)
	for i := range 2_000 {
		open := i%2 == 0
		desk.Records = append(desk.Records, Record{Kind: "ticket", ID: fmt.Sprint(i), Title: fmt.Sprintf("Printer %d is out of paper", i), Open: &open,
			State: map[bool]string{true: "In progress", false: "Done"}[open],
			Links: []Link{{"Requester", KindPerson, []string{dir.Accounts[i].Email}}}})
	}
	desk.Records = append(desk.Records, Record{Kind: "device", ID: "l1", Title: "LT-0001",
		Links: []Link{{"User", KindPerson, []string{dir.Accounts[1].Email}}}})
	return NewSearcher([]*Snapshot{dir, code, desk}, nil)
})

func fact(p *Person, label, value string) bool {
	return slices.ContainsFunc(p.Accounts, func(r Ref) bool { return FactValue(r.Account.Facts, label) == value })
}

func off(p *Person) bool {
	return slices.ContainsFunc(p.Accounts, func(r Ref) bool { return r.Account.Off })
}

func staffed(p *Person) bool { return slices.Contains(p.Groups["d"], "Staff") }

func (a Answer) of(kind string) ResultGroup {
	for _, g := range a.Groups {
		if g.Kind == kind {
			return g
		}
	}
	return ResultGroup{}
}

func said(a Answer) string {
	var out []string
	for _, c := range a.Conditions {
		out = append(out, strings.Trim(c.What+" "+c.Label, " ")+"="+c.Value+" <"+c.From+">")
	}
	return strings.Join(out, ", ")
}

func TestAskFindsTheRightPeople(t *testing.T) {
	s := company()
	for _, c := range []struct {
		q, said string
		fits    func(*Person) bool
	}{
		{"contractors in finance", "fact Contract=Contractor <contractors>, fact Department=Finance <finance>",
			func(p *Person) bool { return fact(p, "Contract", "Contractor") && fact(p, "Department", "Finance") }},
		{"who is in Staff", "group=Staff <Staff>", staffed},
		{"disabled accounts", "state=off <disabled>, kind=person <accounts>", off},
		{"conturi dezactivate", "kind=person <conturi>, state=off <dezactivate>", off},
		{"members of staff", "group=Staff <members of staff>", staffed},
		{"administrators in oslo", "state=admin <administrators>, fact Office=Oslo <oslo>", func(p *Person) bool {
			return fact(p, "Office", "Oslo") && slices.ContainsFunc(p.Accounts, func(r Ref) bool { return r.Account.Admin })
		}},
		{"people with no second step in legal", "kind=person <people>, state=one_step <no second step>, fact Department=Legal and compliance <legal>",
			func(p *Person) bool {
				return fact(p, "Department", "Legal and compliance") && slices.ContainsFunc(p.Accounts, func(r Ref) bool { return r.Account.TwoStep != nil && !*r.Account.TwoStep })
			}},
		{"finance or sales office: berlin", "fact Department=Finance <finance>, fact Department=Sales <sales>, fact Office=Berlin <office: berlin>",
			func(p *Person) bool {
				return fact(p, "Office", "Berlin") && (fact(p, "Department", "Finance") || fact(p, "Department", "Sales"))
			}},
		{"turned off in code hosting", "state=off <turned off>, system=Code hosting <code hosting>", func(p *Person) bool {
			return slices.ContainsFunc(p.Accounts, func(r Ref) bool { return r.Snap.Conn == "k" && r.Account.Off })
		}},
	} {
		a := s.Ask(c.q, Options{Words: WordsIn("ro"), Limit: 100_000})
		if got := said(a); got != c.said {
			t.Errorf("%q was understood as %s", c.q, got)
		}
		want := 0
		for _, p := range s.People.List {
			if c.fits(p) {
				want++
			}
		}
		people := a.of(KindPerson)
		if want == 0 || people.Total != want || a.Closest {
			t.Errorf("%q found %d people, not %d", c.q, people.Total, want)
		}
		for _, h := range people.Hits {
			if !c.fits(h.Person) {
				t.Errorf("%q found %+v", c.q, h.Person.Accounts[0].Account)
				break
			}
		}
	}
}

func TestAskFindsWhatBelongsToSomebody(t *testing.T) {
	s := company()
	o := Options{Words: WordsIn("en"), Limit: 1000}
	p := s.People.Of("d", "u1") // Nora Popescu
	a := s.Ask("group of "+p.Email, o)
	if len(a.Groups) != 1 || a.Total != 1 || a.Rows[0].Group.Name != "Project 0001" {
		t.Fatalf("group of one: %+v", a)
	}
	want := map[string]bool{}
	for _, x := range s.People.List {
		if x.Name == "Ana Popescu" {
			for _, g := range x.Groups["d"] {
				want[g] = true
			}
		}
	}
	a = s.Ask("group of ana popescu", o)
	if len(want) == 0 || a.Total != len(want) || slices.ContainsFunc(a.Rows, func(h Hit) bool { return !want[h.Group.Name] }) {
		t.Fatalf("the groups of the people called so: %d, not %d", a.Total, len(want))
	}
	few := NewSearcher([]*Snapshot{{Conn: "d", ConnName: "Directory", Accounts: []Account{{ID: "1", Name: "Ana Popescu", Email: "ana@example.org"}, {ID: "2", Name: "Bo Example"}},
		Groups: []Group{{ID: "a", Name: "Writers", Members: []string{"ana@example.org"}}, {ID: "b", Name: "Readers", Members: []string{"2"}}}}}, nil)
	a = few.Ask("group of ana popescu", o)
	if a.Total != 1 || a.Rows[0].Group.Name != "Writers" || said(a) != "kind=group <group>, person=Ana Popescu <ana popescu>" {
		t.Fatalf("group of ana popescu: %s %+v", said(a), a.Rows)
	}
	for _, q := range []string{"tickets of " + p.Email, "laptop " + p.Email} {
		if a = s.Ask(q, o); a.Total != 1 || a.Rows[0].Record == nil {
			t.Errorf("%q: %+v", q, a.Rows)
		}
	}
	if a = s.Ask("printers", o); a.Total != 2000 || a.Closest {
		t.Errorf("printers: %d", a.Total)
	}
	if a = s.Ask("open tickets", o); a.Total != 1000 {
		t.Errorf("open tickets: %d", a.Total)
	}
	if a = s.Ask("tickets in progress", o); a.Total != 1000 {
		t.Errorf("tickets in progress: %d, %s", a.Total, said(a))
	}
}

func TestAskOrdersAndOffersBoth(t *testing.T) {
	s := company()
	o := Options{Words: WordsIn("en"), Limit: 50}
	if a := s.Ask("staff", o); a.Rows[0].Group == nil || a.Rows[0].Group.Name != "Staff" || a.Rows[1].Person == nil || a.Total != 6001 {
		t.Errorf("staff: %d, %+v", a.Total, a.Rows[:2])
	}
	a := s.Ask("ana", o)
	for i := 1; i < len(a.Rows); i++ {
		x, y := a.Rows[i-1].Person, a.Rows[i].Person
		if x == nil || y == nil || x.Accounts[0].Account.LastSignIn.Before(y.Accounts[0].Account.LastSignIn) {
			t.Fatalf("ana: row %d is out of order", i)
		}
	}
	a = s.Ask("berlin", Options{Words: WordsIn("en"), Limit: 100_000})
	named, there := false, false
	for _, h := range a.Rows {
		named = named || (strings.HasSuffix(h.Person.Name, " Berlin") && !fact(h.Person, "Office", "Berlin"))
		there = there || (!strings.HasSuffix(h.Person.Name, " Berlin") && fact(h.Person, "Office", "Berlin"))
	}
	if !named || !there || !strings.HasSuffix(a.Rows[0].Person.Name, " Berlin") {
		t.Errorf("berlin: people called so %v, people there %v", named, there)
	}
	// The rows with one name differ in the facts each carries, and never in a number of their own.
	a = s.Ask("nora popescu", o)
	for _, h := range a.Rows {
		if len(h.Differ) != 2 || h.Differ[0].Label == "Number" || h.Differ[1].Label == "Number" {
			t.Fatalf("namesakes: %+v", h.Differ)
		}
	}
}

func TestAskNarrows(t *testing.T) {
	s := company()
	o := Options{Words: WordsIn("en"), Narrow: true}
	for _, q := range []string{"finance", "ana", "disabled accounts", "contractors in oslo"} {
		a := s.Ask(q, o)
		if len(a.Narrow) == 0 || len(a.Narrow) > maxNarrow {
			t.Errorf("%q has %d values to narrow it", q, len(a.Narrow))
		}
		facts := false
		for _, n := range a.Narrow {
			if facts = facts || n.What != WhatState; facts && n.What == WhatState {
				t.Errorf("%q: %s comes after a fact", q, n.Value)
			}
			if got := s.Ask(n.Query, o).Total; got != n.Count || got == 0 || got >= a.Total {
				t.Errorf("%q finds %d, not %d of %d", n.Query, got, n.Count, a.Total)
			}
		}
	}
}

func TestAskTakesAConditionOut(t *testing.T) {
	a := company().Ask("contractors in finance", Options{Words: WordsIn("en")})
	if a.Conditions[0].Without != "in finance" || a.Conditions[1].Without != "contractors" {
		t.Fatalf("without: %q, %q", a.Conditions[0].Without, a.Conditions[1].Without)
	}
}

func TestAskGivesTheClosestNames(t *testing.T) {
	s := company()
	for q, want := range map[string]string{"ingird lindqvist": "Ingrid Lindqvist", "kowalksi greta": "Greta Kowalski", "finance ingird": "Ingrid"} {
		a := s.Ask(q, Options{Words: WordsIn("en")})
		if !a.Closest || a.Total != 0 || len(a.Rows) == 0 || !strings.HasPrefix(a.Rows[0].Person.Name, want) {
			t.Errorf("%q: closest %v, %d rows", q, a.Closest, len(a.Rows))
		}
	}
	if a := s.Ask("zzzzqqqq", Options{Words: WordsIn("en")}); len(a.Rows) != 0 || a.Total != 0 {
		t.Errorf("nothing is close to it: %+v", a.Rows)
	}
}

func TestDoing(t *testing.T) {
	s := NewSearcher(sample(), nil)
	list := []Doable{{ID: "groups", Titles: []string{"Change groups"}, Kinds: []string{KindPerson}},
		{ID: "password", Titles: []string{"Set a new password", "Setează o parolă nouă"}, Kinds: []string{KindPerson}},
		{ID: "links", Titles: []string{"Find broken links"}}}
	for q, want := range map[string]string{
		"set a new password for ada":  "password: Ada Lovelace",
		"ada lovelace reset password": "password: Ada Lovelace",
		"setează parola lui stefan":   "password: Bo Ștefan",
		"change groups of dee":        "groups: Dee Example",
		"quickly change ada groups":   "groups: Ada Lovelace",
		"broken links":                "links: ",
		"password":                    "password: ",
		"group of ada":                "",
		"ada":                         "",
		"new password for nobody":     "",
	} {
		got := ""
		if d := s.Doing(t.Context(), q, list, Options{Words: WordsIn("ro")}); len(d) > 0 {
			got = d[0].ID + ": "
			if len(d[0].For.Rows) > 0 {
				got += d[0].For.Rows[0].Person.Name
			}
		}
		if got != want {
			t.Errorf("%q: %q", q, got)
		}
	}
}

func TestWorthALook(t *testing.T) {
	s := company()
	w := WordsIn("ro")
	looks := s.WorthALook(w)
	got := map[string]int{}
	for _, l := range looks {
		got[l.Snap.ConnName+" "+strings.Join(l.States, "+")] = l.Count
		if n := s.Ask(l.Query, Options{Words: w}).Total; n != l.Count {
			t.Errorf("%q finds %d, not %d", l.Query, n, l.Count)
		}
	}
	// The second system says nothing of groups, administrators, second steps and sign-ins.
	if len(looks) != 4 || got["Directory off+in_groups"] != 3000 || got["Directory admin"] != 60 || got["Directory one_step"] != 600 || got["Directory stale"] == 0 {
		t.Fatalf("looks: %v", got)
	}
}

func TestAskUnder50ms(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("timing")
	}
	s := company()
	w := WordsIn("ro")
	for _, q := range []string{"a", "contractors in finance", "who is in Staff", "disabled accounts", "group of ana popescu", "ana", "berlin",
		"set a new password for nora", "ingird lindqvist", "people in legal", "not signed in for a year"} {
		best := time.Hour
		for range 3 { // another process may hold the processor for a moment
			start := time.Now()
			s.Ask(q, Options{Words: w, Narrow: true, SplitOther: true})
			best = min(best, time.Since(start))
		}
		t.Logf("%q took %v", q, best)
		if best > 50*time.Millisecond {
			t.Errorf("%q took %v", q, best)
		}
	}
}

func TestOpened(t *testing.T) {
	st := testStore(t)
	at := time.Now()
	for i, o := range []Opened{{ID: "p1"}, {Ref: "t1"}, {ID: "p1"}} {
		o.At = at.Add(time.Duration(i) * time.Second)
		if err := st.Open("", o); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.Opened("")
	if err != nil || len(got) != 2 || got[0].ID != "p1" || got[1].Ref != "t1" {
		t.Fatalf("opened: %+v, %v", got, err)
	}
	if other, _ := st.Opened("somebody else"); len(other) != 0 {
		t.Fatalf("somebody else opened %+v", other)
	}
}

func TestAskByWholeWordsOnly(t *testing.T) {
	s := company()
	o := Options{Words: WordsIn("en"), WholeWords: true}
	for q, found := range map[string]bool{"finance": true, "contractors in finance": true, "people in legal": true, "people in lega": false,
		"n-100007": true, "n-10000": false, "people in fin": false, "ingr": true} {
		if a := s.Ask(q, o); a.Total > 0 != found {
			t.Errorf("%q finds %d: %s", q, a.Total, said(a))
		}
	}
	if a := s.Ask("inactive accounts", o); len(a.Conditions) != 2 || a.Conditions[0].Value != StateOffAccount || len(a.Conditions[0].Others) != 1 {
		t.Errorf("inactive is either turned off or not signed in for a year: %s", said(a))
	}
}
