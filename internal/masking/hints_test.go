// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"reflect"
	"slices"
	"testing"
)

func TestShape(t *testing.T) {
	for in, want := range map[string]string{
		"xk7qzp92":         ShapeRandom,
		"qwrtzplk":         ShapeRandom,
		"a8f3e9c1b2d4e5f6": ShapeRandom,
		"jane.doe":         ShapeWord,
		"admin":            ShapeWord,
		"schmidt":          ShapeWord,
		"szczepan":         ShapeWord,
		"krzysztof":        ShapeWord,
		"strzelczyk":       ShapeWord,
		"stefan_ionescu":   ShapeWord,
		"Jane.Doe+news":    ShapeWord,
		"maria1987":        ShapeWordAndNumber,
		"john.smith42":     ShapeWordAndNumber,
		"12345":            ShapeNumber,
		"...":              "",
	} {
		if got := Shape(in); got != want {
			t.Errorf("Shape(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDomainType(t *testing.T) {
	for in, want := range map[string]string{
		"gmail.com":         DomainPublic,
		"GMail.com.":        DomainPublic,
		"mailinator.com":    DomainDisposable,
		"x.mailinator.com":  DomainDisposable,
		"example.org":       DomainOwn,
		"mail.example.org":  DomainOwn,
		"mailinator.com.ro": DomainOwn,
	} {
		if got := DomainType(in); got != want {
			t.Errorf("DomainType(%q) = %q, want %q", in, got, want)
		}
	}
}

// hintSettings gives personal details and identifiers the hints rule.
func hintSettings() Settings {
	s := classed(Masked, ClassRule{Class: Personal, Rule: Hints}, ClassRule{Class: Identifier, Rule: Hints})
	s.Classes = ClassesFrom([]ClassChoice{
		{Field: "email", Class: Personal}, {Field: "login", Class: Identifier},
		{Field: "note", Class: FreeText}, {Field: "visits", Class: Personal},
	})
	s.Text = map[string]bool{"note": true}
	return s
}

func TestHintsOnEmailsAndLogins(t *testing.T) {
	cases := []struct {
		field string
		value any
		want  any
	}{
		{"email", "jane.doe@gmail.com", map[string]any{"value": "[email 1]", "domain_type": "public",
			"domain": "gmail.com", "looks": "word"}},
		{"email", "xk7qzp92@a.mailinator.com", map[string]any{"value": "[email 1]", "domain_type": "disposable",
			"domain": "mailinator.com", "looks": "random"}},
		{"email", "maria1987@example.ro", map[string]any{"value": "[email 1]", "domain_type": "own",
			"top_level": "ro", "looks": "word and number"}},
		{"login", "qwrtzplk", map[string]any{"value": "[name 1]", "looks": "random", "characters": 8}},
		{"visits", 12, "[value 1]"},
		{"login", "", "[name 1]"}, // as standin gives it
	}
	for _, c := range cases {
		got := Mask(map[string]any{c.field: c.value}, NewTable(), hintSettings(), "c1", "", 0).(map[string]any)[c.field]
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %v: got %#v, want %#v", c.field, c.value, got, c.want)
		}
	}
}

func TestHintsKeepTheStandinPlaceholder(t *testing.T) {
	tb := NewTable()
	rec := map[string]any{"email": "jane.doe@gmail.com"}
	standin := Mask(rec, tb, classed(Masked), "c1", "", 0).(map[string]any)["email"]
	hinted := Mask(rec, tb, hintSettings(), "c1", "", 0).(map[string]any)["email"].(map[string]any)
	if hinted["value"] != standin {
		t.Fatalf("hints placeholder %v, standin %v", hinted["value"], standin)
	}
	if got := tb.Reveal(hinted).(map[string]any)["value"]; got != "jane.doe@gmail.com" {
		t.Fatalf("Reveal = %v", got)
	}
}

func TestHintsOnFreeTextHoldItBack(t *testing.T) {
	s := hintSettings()
	s.Exceptions = []Exception{{Field: "note", Rule: Hints}}
	got := Mask(map[string]any{"note": englishNote}, NewTable(), s, "c1", "", 0).(map[string]any)["note"].(map[string]any)
	if got["text"] != "[text 1]" || got["value"] != nil {
		t.Fatalf("note = %#v", got)
	}
}

func TestMaskedFloorForbidsHints(t *testing.T) {
	s := hintSettings()
	s.Floor = Masked
	if got := s.Rule("email", "c1"); got != Standin {
		t.Fatalf("rule under a masked floor = %s", got)
	}
	if got := Mask(map[string]any{"email": "jane@gmail.com"}, NewTable(), s, "c1", "", 0).(map[string]any)["email"]; got != "[email 1]" {
		t.Fatalf("email = %#v", got)
	}
}

func TestHintsIsNeverADefault(t *testing.T) {
	if !ValidClassRule(Personal, Hints) || !ValidClassRule(Identifier, Hints) ||
		ValidClassRule(FreeText, Hints) || ValidClassRule(Organisational, Hints) {
		t.Error("ValidClassRule")
	}
	for _, p := range Presets {
		for c, r := range p.Rules {
			if r == Hints {
				t.Errorf("preset %s gives %s hints", p.Key, c)
			}
		}
	}
	for _, level := range []string{Layout, Masked, Real} {
		for _, c := range RuledClasses {
			if ruleAt(level, c) == Hints {
				t.Errorf("level %s gives %s hints", level, c)
			}
		}
	}
}

func TestRuleChoicesOfferHintsForPeopleOnly(t *testing.T) {
	s := hintSettings()
	if _, _, allowed := s.RuleChoices("email", "c1"); !slices.Contains(allowed, Hints) {
		t.Errorf("email: %v", allowed)
	}
	if _, _, allowed := s.RuleChoices("note", "c1"); slices.Contains(allowed, Hints) {
		t.Errorf("note: %v", allowed)
	}
}
