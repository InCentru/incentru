// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"fmt"
	"strings"
	"testing"
)

func TestIsValue(t *testing.T) {
	for _, name := range []string{"", "Email", "E-mail: work", "Customer account number", "CustomerAccountNumber2024",
		"extensionAttribute15", "2024", "2023-2024", "2023/2024", "2022-2023-2024", "01/2024 - 12/2024", "01/24 - 12/24",
		"2026-12-30", "2026-12-01 - 2026-12-30", "01.01-07.01.2024", "01.01.24-07.01.24", "30.12.2026", "20261230", "Period: 2023-2024", "Q1 2024", "100-200",
		"1234567.89", "192.168.10.200", "Ann Lee", "Time: 10:30"} {
		if IsValue(name) {
			t.Errorf("%q is taken for a value", name)
		}
	}
	for _, value := range []string{"ann@example.org", "Ann Lee <ann@example.org>", "+40 721 000 111", "0721000111", "0721\u00a0000\u00a0111",
		"06 12 34 56 78", "06.12.34.56.78", "0721.000.111", "Phone: +40 721 000 111", "Account: 10002000", "4111 1111 1111 1111", "20269999", "4.0721E+11",
		"RO49AAAA1B31007593840000", "1960101123456", "ghp_" + strings.Repeat("a1B2", 9)} {
		if !IsValue(value) {
			t.Errorf("%q is taken for a name", value)
		}
	}
}

func TestDetect(t *testing.T) {
	cases := map[string]string{
		"ana.pop@example.org":                   DetectEmail,
		"  ana@example.org ":                    DetectEmail,
		"write to ana@example.org":              "",
		"GB82 WEST 1234 5698 7654 32":           DetectIBAN,
		"RO49AAAA1B31007593840000":              DetectIBAN,
		"GB83 WEST 1234 5698 7654 32":           "", // wrong check number
		"1960101123456":                         DetectNationalID,
		"2851231045677":                         DetectNationalID,
		"1960101123457":                         "", // wrong control digit
		"1961301123456":                         "", // month 13
		"+40 721 000 111":                       DetectPhone,
		"(0721) 000-111":                        DetectPhone,
		"0721.000.111":                          DetectPhone,
		"07210001110":                           "", // a bare number
		"2026-12-06":                            "",
		"06.12.2026":                            "",
		"192.168.10.200":                        "",
		"1234567.89":                            "",
		"Main office":                           "",
		"https://user:hunter2@db.example.org/x": DetectSecret,
		"ghp_" + strings.Repeat("a1B2", 9):      DetectSecret,
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U": DetectSecret,
		"the token ghp_" + strings.Repeat("a1B2", 9) + " was pasted":                                   "", // free text, not a secret field
		"": "",
	}
	for in, want := range cases {
		if got := Detect(in); got != want {
			t.Errorf("Detect(%q) = %q, want %q", in, got, want)
		}
	}
}

func records(n int, field func(i int) any) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = map[string]any{"F": field(i)}
	}
	return out
}

func TestProfileDetectsEmails(t *testing.T) {
	p := ProfileResult(map[string]any{"items": records(4, func(i int) any { return fmt.Sprintf("p%d@example.org", i) })})["f"]
	c, kind, _ := p.Signal()
	if c.Class != Personal || c.Source != SourceValues || kind != "email" || c.Why != "4 of 4 values looked like email addresses" {
		t.Fatalf("%+v %q", c, kind)
	}
}

func TestProfileSecretIsCredential(t *testing.T) {
	p := ProfileResult(records(3, func(i int) any {
		if i == 0 {
			return "sk_live_" + strings.Repeat("x", 24)
		}
		return "plain"
	}))["f"]
	if c, _, _ := p.Signal(); c.Class != Credential {
		t.Fatalf("%+v", c)
	}
}

func TestProfileCardinality(t *testing.T) {
	unique := ProfileResult(records(25, func(i int) any { return fmt.Sprintf("u%03d", i) }))["f"]
	if c, kind, _ := unique.Signal(); c.Class != Identifier || kind != "" {
		t.Fatalf("unique: %+v %+v", unique, c)
	}
	sites := []string{"Main office", "Warehouse"}
	few := ProfileResult(records(25, func(i int) any { return []string{"north", "south"}[i%2] }))["f"]
	few = few.Add(ProfileResult(records(25, func(i int) any { return []string{"north", "south", "east"}[i%3] }))["f"])
	if c, _, suggest := few.Signal(); c.Class != "" || suggest != Organisational {
		t.Fatalf("few: %+v %+v %q", few, c, suggest)
	}
	if why := few.SuggestWhy(); few.Distinct != 3 || why != "at most 3 different values in 50 values read" {
		t.Fatalf("few: %+v %q", few, why)
	}
	if why := (FieldProfile{Few: 2}).SuggestWhy(); why != "a few values repeat across 2 results" {
		t.Fatalf("saved without counts: %q", why)
	}
	if got := thousands("en", 1200); got != "1,200" {
		t.Fatalf("thousands: %s", got)
	}
	// words with spaces, numbers and dates do not count towards the spread
	for _, gen := range []func(int) any{
		func(i int) any { return sites[i%2] + fmt.Sprint(i) },
		func(i int) any { return float64(i) },
		func(i int) any { return fmt.Sprintf("2026-01-%02d", i+1) },
	} {
		p := ProfileResult(records(25, gen))["f"]
		if p.Profiled != 0 {
			t.Fatalf("counted: %+v", p)
		}
	}
	// too few records say nothing
	if p := ProfileResult(records(5, func(i int) any { return fmt.Sprint("u", i) }))["f"]; p.Profiled != 0 {
		t.Fatalf("five records: %+v", p)
	}
}

func TestProfileCaps(t *testing.T) {
	p := ProfileResult(records(2000, func(i int) any { return "x" }))["f"]
	if p.Values != profileValues {
		t.Fatalf("read %d values", p.Values)
	}
}

func TestProfileMaxKeepsTheLarger(t *testing.T) {
	a := FieldProfile{Values: 5, Found: map[string]int{DetectEmail: 2}}
	b := FieldProfile{Values: 3, Found: map[string]int{DetectEmail: 3, DetectPhone: 1}}
	m := a.Max(b)
	if m.Values != 5 || m.Found[DetectEmail] != 3 || m.Found[DetectPhone] != 1 || a.Found[DetectPhone] != 0 {
		t.Fatalf("%+v (a %+v)", m, a)
	}
}

func TestSignalReasonInRomanian(t *testing.T) {
	p := FieldProfile{NonEmpty: 25, Found: map[string]int{DetectEmail: 20}}
	c, _, _ := p.SignalIn("ro")
	if c.Why != "arată ca adrese de email: 20 din 25 de valori" {
		t.Fatalf("reason: %q", c.Why)
	}
	if c, _, _ := p.Signal(); c.Why != "20 of 25 values looked like email addresses" {
		t.Fatalf("English reason: %q", c.Why)
	}
}
