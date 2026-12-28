// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package access

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/index"
)

var now = time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

func yes() *bool { b := true; return &b }
func no() *bool  { b := false; return &b }

// world is a directory, the main list, and a website that does not say whether an account is on.
func world() ([]*index.Snapshot, []System) {
	silent := []string{"off"}
	dir := &index.Snapshot{Conn: "dir", ConnName: "directory", LastFull: now, Accounts: []index.Account{
		{ID: "1", Name: "Ada Example", Email: "ada@example.org", Login: "ada", TwoStep: yes(), LastSignIn: now},
		{ID: "2", Name: "Bo Example", Email: "bo@example.org", Login: "bo", Off: true, NotKnown: []string{"admin"}},
		{ID: "3", Name: "Cy Example", Email: "cy@example.org", Login: "cy", NotKnown: []string{"admin"}},
		{ID: "4", Name: "Guest", Email: "guest@partner.example", Login: "guest"},
	}, Groups: []index.Group{{ID: "g1", Name: "administrators", Members: []string{"cy@example.org"}},
		{ID: "g2", Name: "administration", Members: []string{"ada"}}}}
	web := &index.Snapshot{Conn: "web", ConnName: "website", LastFull: now, Accounts: []index.Account{
		{ID: "10", Name: "Ada Example", Email: "ada@example.org", Roles: []string{"editor"}, NotKnown: silent, TwoStep: no(), LastSignIn: now.Add(-91 * 24 * time.Hour)},
		{ID: "11", Name: "Bo Example", Email: "bo@example.org", Roles: []string{"administrator"}, Admin: true, NotKnown: silent},
		{ID: "12", Name: "Vi Example", Email: "vi@example.org", Roles: []string{"editor"}, NotKnown: silent},
		{ID: "13", Name: "Buyer", Email: "buyer@example.org", Roles: []string{"customer"}, NotKnown: silent},
		{ID: "14", Name: "Freelancer", Email: "free@gmail.com", Roles: []string{"author"}, NotKnown: silent},
		{ID: "15", Name: "Partner", Email: "someone@partner.example", Roles: []string{"author"}, NotKnown: silent},
	}}
	return []*index.Snapshot{dir, web}, []System{{ID: "web", Name: "website", Category: "website"}, {ID: "dir", Name: "directory", Category: "directory"}}
}

func table(snaps []*index.Snapshot, systems []System, kept *index.Access, same ...index.Decision) *Table {
	return Build(index.LinkPeople(snaps, same), snaps, systems, kept, same)
}

func names(rows []*Row) string {
	var out []string
	for _, r := range rows {
		out = append(out, strings.TrimSuffix(r.Person.Name, " Example"))
	}
	return strings.Join(out, " ")
}

func find(t *Table, filter string) string { return names(t.Find(Query{Filter: filter, Now: now}).Rows) }

func leftOf(t *Table) string {
	var out []string
	for _, r := range t.Find(Query{Filter: Left, Now: now}).Rows {
		out = append(out, strings.TrimSuffix(r.Person.Name, " Example")+":"+r.Left)
	}
	return strings.Join(out, " ")
}

func TestFiltersPickThePeopleTheyName(t *testing.T) {
	tb := table(world2())
	if tb.Main == nil || tb.Main.ID != "dir" || tb.Chosen || !tb.Whole || tb.Systems[0].ID != "dir" {
		t.Fatalf("main list: %+v, chosen %v, whole %v", tb.Main, tb.Chosen, tb.Whole)
	}
	for filter, want := range map[string]string{
		"":           "Ada Bo Cy Freelancer Guest Partner Vi",
		Admins:       "Bo Cy",
		NoTwoStep:    "Ada",
		Unused:       "Ada",
		OffElsewhere: "Bo",
		NotInMain:    "Freelancer Partner Vi",
		Left:         "Bo Vi",
	} {
		if got := find(tb, filter); got != want {
			t.Errorf("%q: got %s, want %s", filter, got, want)
		}
	}
	p := tb.Find(Query{Now: now})
	if !p.Said[NoTwoStep] || !p.Said[Admins] || tb.Find(Query{Now: now, Systems: []string{"web"}}).Said[OffElsewhere] {
		t.Errorf("what the systems say: %v", p.Said)
	}
	if tb.Systems[1].People != 6 || tb.Systems[1].Own != 5 {
		t.Errorf("the website: %+v", tb.Systems[1])
	}
	if p.Counts[""] != 7 || p.Counts[Left] != 2 || p.Counts[Admins] != 2 || p.Total != 7 {
		t.Errorf("counts: %v", p.Counts)
	}
	if got := names(tb.Find(Query{Now: now, Outside: true, Text: "BUYER example.org"}).Rows); got != "Buyer" {
		t.Errorf("with customers: %s", got)
	}
	if p := tb.Find(Query{Now: now, Filter: Admins, Systems: []string{"dir"}}); names(p.Rows) != "Cy" || p.Counts[Left] != 0 {
		t.Errorf("one system: %s %v", names(p.Rows), p.Counts)
	}
	if p := tb.Find(Query{Now: now, Offset: 2, Limit: 2}); names(p.Rows) != "Cy Freelancer" || p.Total != 7 {
		t.Errorf("a page: %s of %d", names(p.Rows), p.Total)
	}
	for _, r := range tb.Rows {
		if r.Person.Name == "Cy Example" && r.Cells[0].AdminBy != "administrators" {
			t.Errorf("why Cy is an administrator: %q", r.Cells[0].AdminBy)
		}
	}
}

func world2() ([]*index.Snapshot, []System, *index.Access) {
	snaps, systems := world()
	return snaps, systems, nil
}

func TestWhatASystemDoesNotSayIsNotANo(t *testing.T) {
	tb := table(world2())
	for filter, want := range map[string]string{
		Left:      "website 5/5",
		NoTwoStep: "directory 2/3 website 4/5",
		Unused:    "directory 2/3 website 4/5",
		Admins:    "",
	} {
		var got []string
		for _, n := range tb.Find(Query{Filter: filter, Now: now}).NotSaid {
			got = append(got, fmt.Sprintf("%s %d/%d", n.System, n.Count, n.Of))
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%s: %q, want %q", filter, s, want)
		}
	}
	snaps, systems := world()
	snaps[0].Accounts[2].Email, snaps[0].Groups = "cy@example.org", nil
	for _, r := range table(snaps, systems, nil).Rows {
		if r.Person.Name == "Cy Example" && r.Cells[0].Admin != nil {
			t.Error("an account the system says nothing about is not known to be no administrator")
		}
	}
}

func TestLeftHasThreeReasons(t *testing.T) {
	snaps, systems := world()
	gone := index.GonePerson{Conn: "dir", ID: "9", Name: "Vi Example", Emails: []string{"vi@example.org"}, Login: "vi", At: now}
	if got := leftOf(table(snaps, systems, nil)); got != "Bo:off Vi:missing" {
		t.Errorf("never seen in the main list: %s", got)
	}
	if got := leftOf(table(snaps, systems, &index.Access{Gone: []index.GonePerson{gone}})); got != "Bo:off Vi:removed" {
		t.Errorf("seen gone from the main list: %s", got)
	}
	other := gone
	other.Conn = "web"
	if got := leftOf(table(snaps, systems, &index.Access{Gone: []index.GonePerson{other}})); got != "Bo:off Vi:missing" {
		t.Errorf("gone from another list: %s", got)
	}

	// Matched by login when one of the two has no address, never when both have different ones.
	snaps[1].Accounts[4].Login = "free"
	byLogin := index.GonePerson{Conn: "dir", ID: "8", Login: "Free", At: now}
	if got := leftOf(table(snaps, systems, &index.Access{Gone: []index.GonePerson{byLogin}})); got != "Bo:off Freelancer:removed Vi:missing" {
		t.Errorf("by login: %s", got)
	}
	byLogin.Emails = []string{"other@example.org"}
	if got := leftOf(table(snaps, systems, &index.Access{Gone: []index.GonePerson{byLogin}})); got != "Bo:off Vi:missing" {
		t.Errorf("by login with another address: %s", got)
	}
	if got := leftOf(table(snaps, systems, &index.Access{Gone: []index.GonePerson{byLogin}},
		index.Decision{A: "dir/8", B: "web/14", Same: true})); got != "Bo:off Freelancer:removed Vi:missing" {
		t.Errorf("said to be the same person: %s", got)
	}
}

func TestNobodyIsMissingFromAListThatIsNotWhole(t *testing.T) {
	gone := &index.Access{Gone: []index.GonePerson{{Conn: "dir", ID: "9", Emails: []string{"vi@example.org"}, At: now}}}
	for name, spoil := range map[string]func(*index.Snapshot){
		"cut at the limit": func(s *index.Snapshot) { s.Partial = true },
		"never read whole": func(s *index.Snapshot) { s.LastFull = time.Time{} },
		"refused": func(s *index.Snapshot) {
			s.Entries = []index.SnapshotEntry{{Kind: index.KindPerson, Label: "People", Unread: "permission_denied"}}
		},
		"cut by the system": func(s *index.Snapshot) { s.Entries[0].Short = true },
	} {
		snaps, systems := world()
		snaps[0].Entries = []index.SnapshotEntry{{Kind: index.KindPerson, Label: "People"}}
		spoil(snaps[0])
		tb := table(snaps, systems, gone)
		if got := leftOf(tb); got != "Bo:off" || tb.Whole || tb.Ready(NotInMain) || find(tb, NotInMain) != "" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestSomeoneBackInTheMainListIsNotGone(t *testing.T) {
	snaps, systems := world()
	for _, g := range []index.GonePerson{
		{Conn: "dir", ID: "1", Emails: []string{"vi@example.org"}},                     // the same id
		{Conn: "dir", ID: "old", Emails: []string{"vi@example.org"}, Login: "ADA"},     // renamed
		{Conn: "dir", ID: "old", Emails: []string{"vi@example.org", "cy@example.org"}}, // moved
	} {
		if got := leftOf(table(snaps, systems, &index.Access{Gone: []index.GonePerson{g}})); got != "Bo:off Vi:missing" {
			t.Errorf("%+v: %s", g, got)
		}
	}
	// A second account in the main list that is on keeps the person.
	snaps[0].Accounts = append(snaps[0].Accounts, index.Account{ID: "2b", Name: "Bo Example", Email: "bo@example.org"})
	if got := leftOf(table(snaps, systems, nil)); got != "Vi:missing" {
		t.Errorf("a second account: %s", got)
	}
}

func TestFineHidesAnAccountForItsReasonOnly(t *testing.T) {
	snaps, systems := world()
	kept := &index.Access{Fine: []index.FineAccount{{Account: "web/12", Reason: LeftMissing}}}
	tb := table(snaps, systems, kept)
	if got := leftOf(tb); got != "Bo:off" || names(tb.Fine()) != "Vi" {
		t.Errorf("fine: %s; %s", got, names(tb.Fine()))
	}
	kept.Gone = []index.GonePerson{{Conn: "dir", ID: "9", Emails: []string{"vi@example.org"}, At: now}}
	if got := leftOf(table(snaps, systems, kept)); got != "Bo:off Vi:removed" {
		t.Errorf("another reason: %s", got)
	}
}

func TestCustomersNeverLeft(t *testing.T) {
	snaps, systems := world()
	systems[0].Category = "shop"
	tb := table(snaps, systems, nil)
	// An administrator of the shop is not a customer.
	if got := leftOf(tb); got != "Bo:off" {
		t.Errorf("left: %s", got)
	}
}

func TestShopStaffWhoLeftAreShown(t *testing.T) {
	snaps, systems := world()
	systems[0].Category = "shop"
	staff := false
	for i := range snaps[1].Accounts {
		if a := &snaps[1].Accounts[i]; a.Name == "Vi Example" {
			a.Outside = &staff
		}
	}
	if got := leftOf(table(snaps, systems, nil)); got != "Bo:off Vi:missing" {
		t.Errorf("left: %s", got)
	}
}

func TestStaffOnWebmailGiveNoDomain(t *testing.T) {
	snaps, systems := world()
	for i := range snaps[0].Accounts {
		snaps[0].Accounts[i].Email = fmt.Sprintf("p%d@gmail.com", i)
	}
	if got := leftOf(table(snaps, systems, nil)); got != "" {
		t.Errorf("left: %s", got)
	}
}

func TestTheMainListIsChosenOrTheOnlyOne(t *testing.T) {
	dir, idp, web := System{ID: "d", Category: "directory"}, System{ID: "i", Category: "identity"}, System{ID: "w", Category: "website"}
	for _, c := range []struct {
		chosen  string
		systems []System
		want    string
	}{
		{"", []System{web, dir}, "d"}, {"", []System{web}, ""}, {"", []System{dir, idp, web}, ""},
		{"w", []System{dir, idp, web}, "w"}, {"gone", []System{dir, web}, ""},
	} {
		if got := PickMain(c.chosen, c.systems); got != c.want {
			t.Errorf("%q of %v: %q, want %q", c.chosen, c.systems, got, c.want)
		}
	}
}

func TestAccess50kIsQuick(t *testing.T) {
	if raceEnabled {
		t.Skip("timings under the race detector mean nothing")
	}
	dir := &index.Snapshot{Conn: "dir", ConnName: "directory", LastFull: now}
	web := &index.Snapshot{Conn: "web", ConnName: "website", LastFull: now}
	for i := range 25_000 {
		a := index.Account{ID: fmt.Sprint("d", i), Name: fmt.Sprintf("Person %d Example", i), Email: fmt.Sprintf("p%d@example.org", i), Off: i%50 == 0}
		dir.Accounts = append(dir.Accounts, a)
		a.ID, a.Off, a.NotKnown = fmt.Sprint("w", i), false, []string{"off"}
		if i%100 == 1 {
			a.Email = fmt.Sprintf("q%d@example.org", i)
		}
		web.Accounts = append(web.Accounts, a)
	}
	for g := range 500 {
		var m []string
		for i := range 200 {
			m = append(m, fmt.Sprint("d", (g*50+i)%25_000))
		}
		dir.Groups = append(dir.Groups, index.Group{ID: fmt.Sprint("g", g), Name: fmt.Sprintf("group %d", g), Members: m})
	}
	snaps := []*index.Snapshot{dir, web}
	systems := []System{{ID: "dir", Name: "directory", Category: "directory"}, {ID: "web", Name: "website"}}
	// The best of a few tries counts, so other work on the machine does not.
	quick := func(what string, most time.Duration, f func()) {
		best := time.Hour
		for i := 0; i < 5 && best > most; i++ {
			start := time.Now()
			f()
			best = min(best, time.Since(start))
		}
		if best > most {
			t.Errorf("%s took %v", what, best)
		}
	}
	var tb *Table
	quick("building", 1500*time.Millisecond, func() { tb = table(snaps, systems, nil) })
	var p Page
	quick("a page", 100*time.Millisecond, func() { p = tb.Find(Query{Filter: Left, Text: "person", Limit: 100, Now: now}) })
	if p.Total != 750 || len(p.Rows) != 100 || !slices.IsSortedFunc(p.Rows, func(a, b *Row) int {
		return strings.Compare(index.Fold(a.Person.Name), index.Fold(b.Person.Name))
	}) {
		t.Errorf("found %d, a page of %d", p.Total, len(p.Rows))
	}
}

func TestUnsaidWithGroupAdministrators(t *testing.T) {
	snaps, systems := world()
	dir := snaps[0]
	for i := range dir.Accounts {
		dir.Accounts[i].NotKnown = append(dir.Accounts[i].NotKnown, "admin")
		dir.Accounts[i].TwoStep = nil
	}
	got := table(snaps, systems, nil).Main.Unsaid
	if want := []string{SaysOtherAdmins, SaysTwoStep}; !slices.Equal(got, want) {
		t.Errorf("directory doesn't say %v, want %v", got, want)
	}
}
