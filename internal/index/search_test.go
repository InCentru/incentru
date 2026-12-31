// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

func sample() []*Snapshot {
	dir := &Snapshot{Conn: "c1", ConnName: "Directory", Accounts: []Account{
		{ID: "uid=ada", Name: "Ada Lovelace", Email: "Ada@Example.org", Login: "ada"},
		{ID: "uid=bo", Name: "Bo Ștefan", Email: "bo@example.org", Login: "bo"},
		{ID: "uid=cy", Name: "Cy Example", Login: "cy"},
		{ID: "uid=dee", Name: "Dee Example", Email: "dee@example.org", Login: "dee"},
	}, Groups: []Group{{ID: "cn=finance", Name: "finance", Members: []string{"uid=ada"}}}}
	desk := &Snapshot{Conn: "c2", ConnName: "Helpdesk", Accounts: []Account{
		{ID: "7", Name: "Ada L.", Email: "ada@example.org"},
		{ID: "8", Name: "Cy", Login: "CY"},
		{ID: "9", Name: "Dee Example", Email: "dee.other@example.org", Login: "dee"},
	}, Records: []Record{{Kind: "ticket", ID: "T-1042", Title: "Printer jammed on floor two",
		Links: []Link{{Label: "Requester", Kind: "person", Values: []string{"ada@example.org"}}}}},
		Labels: map[string]string{"ticket": "Tickets"}}
	return []*Snapshot{dir, desk}
}

func TestLinkJoinsByEmailThenLoginNeverByName(t *testing.T) {
	p := LinkPeople(sample(), nil)
	ada := p.Of("c1", "uid=ada")
	if ada != p.Of("c2", "7") || len(ada.Accounts) != 2 || ada.Email != "ada@example.org" {
		t.Fatalf("ada: %+v", ada)
	}
	if p.Of("c1", "uid=cy") != p.Of("c2", "8") {
		t.Fatal("cy: the same login with no address should join")
	}
	dee, other := p.Of("c1", "uid=dee"), p.Of("c2", "9")
	if dee == other {
		t.Fatal("dee: a login shared by different addresses joined")
	}
	if len(dee.Maybe) != 1 || dee.Maybe[0] != other.ID {
		t.Fatalf("dee: same name should be a maybe: %v", dee.Maybe)
	}
	if got := ada.Groups["c1"]; len(got) != 1 || got[0] != "finance" {
		t.Fatalf("ada groups: %v", ada.Groups)
	}
	same := LinkPeople(sample(), []Decision{{A: "c1/uid=dee", B: "c2/9", Same: true}})
	if same.Of("c1", "uid=dee") != same.Of("c2", "9") {
		t.Fatal("a same decision should join")
	}
	not := LinkPeople(sample(), []Decision{{A: "c2/9", B: "c1/uid=dee", Same: false}})
	if len(not.Of("c1", "uid=dee").Maybe) != 0 {
		t.Fatal("a not-the-same decision should drop the maybe")
	}
	if ada.ID != LinkPeople(sample(), nil).Of("c2", "7").ID {
		t.Fatal("person ids are not stable")
	}
}

func TestSearchFindsByPrefixTypoAndAccents(t *testing.T) {
	s := NewSearcher(sample(), nil)
	for q, want := range map[string]string{
		"ada":             "Ada Lovelace",
		"lovel":           "Ada Lovelace",
		"lovelcae":        "Ada Lovelace",
		"ADA@EXAMPLE.ORG": "Ada Lovelace",
		"stefan":          "Bo Ștefan",
		"ștef":            "Bo Ștefan",
		"Ada / Lovelace":  "Ada Lovelace",
		"ada: lovelace":   "Ada Lovelace",
		"ada - lovelace":  "Ada Lovelace",
		"Lovelace:":       "Ada Lovelace",
	} {
		g := s.Search(q, Options{})
		if len(g) == 0 || g[0].Kind != KindPerson || g[0].Hits[0].Person.Name != want {
			t.Errorf("%q: %+v", q, g)
		}
	}
	g := s.Search("printer", Options{})
	if len(g) != 1 || g[0].Kind != "ticket" || g[0].Label != "Tickets" || g[0].Hits[0].Snap.ConnName != "Helpdesk" {
		t.Fatalf("printer: %+v", g)
	}
	if g := s.Search("1042", Options{}); len(g) != 1 || g[0].Hits[0].Record.ID != "T-1042" {
		t.Fatalf("id: %+v", g)
	}
	if g := s.Search("finance", Options{Kinds: []string{KindPerson}}); len(g) != 1 || g[0].Total != 1 || g[0].Hits[0].Person.Name != "Ada Lovelace" {
		t.Fatalf("the people of a group: %+v", g)
	}
	if g := s.Search(" / ", Options{}); len(g) != 0 {
		t.Fatalf("only punctuation is an empty search: %+v", g)
	}
	if g := s.Search("ada printer", Options{}); len(g) != 0 {
		t.Fatalf("every word must match: %+v", g)
	}
}

var firstNames = []string{"Ada", "Bogdan", "Carmen", "Dorin", "Elena", "Florin", "Gina", "Horia", "Ioana", "Mihai", "Ștefan", "Radu"}
var last = []string{"Popescu", "Ionescu", "Lovelace", "Example", "Munteanu", "Dumitru", "Stan", "Matei", "Constantin", "Marin"}

func big(n int) []*Snapshot {
	s := &Snapshot{Conn: "c1", ConnName: "Directory", Labels: map[string]string{"ticket": "Tickets"}}
	for i := 0; i < n/2; i++ {
		f, l := firstNames[i%len(firstNames)], last[(i/len(firstNames))%len(last)]
		s.Accounts = append(s.Accounts, Account{ID: fmt.Sprintf("u%06d", i), Name: fmt.Sprintf("%s %s %d", f, l, i),
			Email: fmt.Sprintf("%s.%s%d@example.org", f, l, i), Login: fmt.Sprintf("%s%d", l, i)})
		s.Records = append(s.Records, Record{Kind: "ticket", ID: fmt.Sprintf("T-%d", i),
			Title: fmt.Sprintf("Request %d about %s access", i, l)})
	}
	return []*Snapshot{s}
}

func TestSearch50kUnder50ms(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("timing")
	}
	s := NewSearcher(big(50_000), nil)
	for _, q := range []string{"a", "ion", "popescu 1234", "munteanuu", "constnatin", "example.org", "t-4242"} {
		start := time.Now()
		s.Search(q, Options{})
		if d := time.Since(start); d > 50*time.Millisecond {
			t.Errorf("%q took %v", q, d)
		}
	}
}

func BenchmarkSearch50k(b *testing.B) {
	s := NewSearcher(big(50_000), nil)
	for b.Loop() {
		s.Search("constnatin", Options{})
		s.Search("ion", Options{})
	}
}

func TestListAndCountOneSystem(t *testing.T) {
	s := NewSearcher(sample(), nil)
	if g := s.Search("", Options{Systems: []string{"Helpdesk"}}); g != nil {
		t.Fatalf("no words without List found %v", g)
	}
	g := s.Search("", Options{Systems: []string{"Helpdesk"}, Kinds: []string{"ticket"}, List: true})
	if len(g) != 1 || len(g[0].Hits) != 1 || g[0].Hits[0].Record.ID != "T-1042" {
		t.Fatalf("listing = %+v", g)
	}
	for _, grp := range s.Search("", Options{Systems: []string{"Directory"}, List: true}) {
		if grp.Kind == "ticket" {
			t.Fatal("a ticket listed under Directory")
		}
	}
	kinds := s.Kinds("Helpdesk")
	if len(kinds) != 2 || kinds[0].Kind != KindPerson || kinds[1] != (KindCount{Kind: "ticket", Label: "Tickets", Count: 1}) {
		t.Fatalf("kinds = %+v", kinds)
	}
}

func TestSearchGroupsAKindListedTwiceByLabel(t *testing.T) {
	code := &Snapshot{Conn: "c3", ConnName: "Code", Labels: map[string]string{"issue": "Issues"},
		Entries: []SnapshotEntry{{Kind: "issue", Label: "Issues"}, {Kind: "issue", Label: "Merge requests"}},
		Records: []Record{{Kind: "issue", ID: "1", Title: "Fix the login page"},
			{Kind: "issue", Entry: "Merge requests", ID: "1", Title: "Fix the login page for good"}}}
	s := NewSearcher([]*Snapshot{code}, nil)
	groups := s.Search("login", Options{})
	if len(groups) != 2 || groups[0].Label == groups[1].Label {
		t.Fatalf("groups: %+v", groups)
	}
	kinds := s.Kinds("Code")
	if len(kinds) != 2 || kinds[0].Count != 1 || kinds[1].Count != 1 {
		t.Fatalf("kinds: %+v", kinds)
	}
	a, b := EntryRef("c3", "issue", "", "1"), EntryRef("c3", "issue", "Merge requests", "1")
	if _, _, r := s.Thing(a); r == nil || r.Entry != "" {
		t.Fatalf("first entry: %+v", r)
	}
	if _, _, r := s.Thing(b); r == nil || r.Entry != "Merge requests" {
		t.Fatalf("second entry: %+v", r)
	}
	if s.ThingByID("c3", "issue", "1") != a {
		t.Fatal("a link should find the first entry's record")
	}
}

func TestWithinCountsEdits(t *testing.T) {
	// edits is the plain count, with every cell of the table filled in.
	edits := func(a, b string) int {
		d := make([][]int, len(a)+1)
		for i := range d {
			d[i] = make([]int, len(b)+1)
			for j := range d[i] {
				switch {
				case i == 0 || j == 0:
					d[i][j] = i + j
					continue
				case a[i-1] == b[j-1]:
					d[i][j] = d[i-1][j-1]
				default:
					d[i][j] = d[i-1][j-1] + 1
				}
				d[i][j] = min(d[i][j], d[i-1][j]+1, d[i][j-1]+1)
				if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
					d[i][j] = min(d[i][j], d[i-2][j-2]+1)
				}
			}
		}
		return d[len(a)][len(b)]
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	word := func() string {
		b := make([]byte, 1+rnd.IntN(8))
		for i := range b {
			b[i] = "abc"[rnd.IntN(3)]
		}
		return string(b)
	}
	for range 50_000 {
		a, b := word(), word()
		for k := 1; k <= 2; k++ {
			if got := within(a, b, k); got != (edits(a, b) <= k) {
				t.Fatalf("within(%q, %q, %d) is %v, and they are %d edits apart", a, b, k, got, edits(a, b))
			}
		}
	}
}
