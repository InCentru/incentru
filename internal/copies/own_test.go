// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package copies

import (
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
)

func TestOwnWordsAreReplacedAsWholeWords(t *testing.T) {
	sc := NewScanner(OwnWords(local.Data{
		OwnWords: []string{"Ștefan", "Blue Heron", "Blue Heron Annex", "IT", "C++", "Ana"},
		Clients:  []local.Customer{{Name: "Example Org", Emails: []string{"office@example.org"}}},
	}))
	for _, c := range []struct{ in, want string }{
		{"Ștefan, ștefan and ȘTEFAN called.", "[name 1], [name 1] and [name 1] called."},
		{"Şt\u0065fan with a cedilla, S\u0326tefan with a loose mark", "[name 1] with a cedilla, [name 1] with a loose mark"},
		{"Ștefania stays, and so does aȘtefan", "Ștefania stays, and so does aȘtefan"},
		{"The blue  heron, the Blue\nHeron and Blue\u00a0Heron.", "The [name 1], the [name 1] and [name 1]."},
		{"Blue Heron Annexes and Blue Heron Annex", "[name 1] Annexes and [name 2]"},
		{"IT did it", "[name 1] did it"},
		{"C++ and C+", "[name 1] and C+"},
		{"_Ana_ (Ana), Ana's, Ana-Maria, Anabel, banana", "_[name 1]_ ([name 1]), [name 1]'s, [name 1]-Maria, Anabel, banana"},
		{"EXAMPLE ORG: office@example.org", "[name 1]: [email 1]"},
		{"write to ana@blue.example or x@ana.example", "write to [email 1] or [email 2]"},
		{"nothing here", "nothing here"},
	} {
		if got := sc.Scan(c.in, masking.NewTable()); got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

func TestAnOwnWordInsideASecretDoesNotLeaveTheRest(t *testing.T) {
	sc := NewScanner([]Word{{Text: "Heron", Person: 1, Kind: "name", Own: true}})
	in := "https://app:Heron-2024-xyz@db.example.org/x"
	if got := sc.Scan(in, masking.NewTable()); strings.Contains(got, "2024") || !strings.Contains(got, LeftOut) {
		t.Fatalf("got %q", got)
	}
}

func TestOwnWordsAreQuickOnALongText(t *testing.T) {
	var list []string
	for i := range 500 {
		list = append(list, "Project "+strings.Repeat(string(rune('a'+i%26)), 3)+string(rune('a'+i/26)))
	}
	sc := NewScanner(OwnWords(local.Data{OwnWords: list}))
	start := time.Now()
	sc.Scan(strings.Repeat("The project was a good one, and all of it went as they had said it would when we met in the spring. ", 5_000), masking.NewTable())
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestReservedStandInsAreNotGivenOut(t *testing.T) {
	sc := NewScanner([]Word{{Text: "Mei", Person: 1, Kind: "name", Own: true}})
	tab := masking.NewTable()
	in := "[name 2] wrote to Mei, not [name 99999999999999999999]"
	tab.Reserve(Stands(in))
	if got := sc.Scan(in, tab); got != "[name 2] wrote to [name 3], not [name 99999999999999999999]" {
		t.Fatalf("got %q", got)
	}
	// A table read again goes on after its highest number.
	again := TableOf(&Copy{Table: tab.Map()})
	if got := again.Token("Jonas", "name"); got != "[name 4]" {
		t.Fatalf("got %q", got)
	}
}
