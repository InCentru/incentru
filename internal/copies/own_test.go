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

func TestAnOwnWordIsFoundHoweverItsLettersAreWritten(t *testing.T) {
	sc := NewScanner([]Word{
		{Text: "Μάριος", Person: 1, Kind: "name", Own: true},
		{Text: "Zoë Kask", Person: 2, Kind: "name", Own: true},
		{Text: "#42-Heron", Person: 3, Kind: "name", Own: true},
		{Text: "Ștefan", Person: 4, Kind: "name", Own: true},
		{Text: "Blue", Person: 5, Kind: "name", Own: true},
		{Text: "Blue Heron", Person: 6, Kind: "name", Own: true},
		{Text: "Blue-Heron Ltd", Person: 7, Kind: "name", Own: true},
		{Text: "Blue #4", Person: 8, Kind: "name", Own: true},
	})
	for in, want := range map[string]string{
		"ΜΆΡΙΟΣ, μάριος":                       "[name 1], [name 1]",
		"ZOE\u0308  \u212aASK":                 "[name 1]",
		"see #42-HERON and #42-herons":         "see [name 1] and #42-herons",
		"ŞteFan and S\u0326tefan, Ștefania":    "[name 1] and [name 1], Ștefania",
		"blue\u00a0\nheron, blue herons, blue": "[name 1], [name 2] herons, [name 2]",
		"BLUE-heron ltd or blue #4, blue #5":   "[name 1] or [name 2], [name 3] #5",
	} {
		if got := sc.Scan(in, masking.NewTable()); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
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
	text := strings.Repeat("The project was a good one, and all of it went as they had said it would when we met in the spring. ", 2_000)
	if got := sc.Scan(text+"project aaab", masking.NewTable()); got != text+"[name 1]" {
		t.Fatalf("it ends with %q", got[len(got)-40:])
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestAnOwnWordInsideALongerDetailDoesNotLeaveTheRest(t *testing.T) {
	sc := NewScanner([]Word{
		{Text: "Heron", Person: 1, Kind: "name", Own: true},
		{Text: "22", Person: 2, Kind: "name", Own: true},
		{Text: "Mei Chen Consulting", Person: 3, Kind: "name", Own: true},
		{Text: "AAAA", Person: 4, Kind: "name", Own: true},
		{Text: "Mark Heron", Person: 1, Kind: "name"},
		{Text: "Mei Chen", Person: 2, Kind: "name"},
		{Text: "ron b", Person: 3, Kind: "name"},
	})
	for in, want := range map[string]string{
		"Mark Heron works at Heron":       "[name 2] works at [name 1]",
		"Mei Chen of MEI CHEN Consulting": "[name 2] of [name 1]",
		"call 0722 22 33 44, room 22":     "call [phone 1], room [name 1]",
		"RO49 AAAA 1B31 0075 9384 0000":   "[id 1]",
		"Heron best":                      "[name 1] best",
	} {
		if got := sc.Scan(in, masking.NewTable()); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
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
