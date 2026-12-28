// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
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

func TestSignUpHints(t *testing.T) {
	for _, tc := range []struct {
		rule string
		name any
		want string
	}{
		{Hints, " promo22 ", "display name is the login"},
		{Standin, "promo22", "display name is the login"},
		{Never, "promo22", ""},
		{Never, nil, ""},
		{Hints, "", "no display name"},
		{Real, "  ", "no display name"},
		{Standin, nil, "no display name"},
		{Standin, "", ""},
		{Standin, "casino", ""},
		{Hints, "other", ""},
	} {
		s := hintSettings()
		s.Exceptions = []Exception{{Field: "display_name", Rule: tc.rule}}
		tb := NewTable()
		record := map[string]any{"login": "promo22", "Display_Name": tc.name, "name": "promo22",
			"email": "deals@example.org", "other": map[string]any{"login": "maria1987"}}
		got := Mask(record, tb, s, "c1", "", 0).(map[string]any)
		login := got["login"].(map[string]any)
		want := []string{PromotionalWord}
		if tc.want != "" {
			want = append(want, tc.want)
		}
		if !reflect.DeepEqual(login["signs"], want) || tb.Reveal(login).(map[string]any)["value"] != "promo22" {
			t.Errorf("%+v: %v", tc, login)
		}
		if !reflect.DeepEqual(got["email"].(map[string]any)["signs"], []string{PromotionalWord}) ||
			got["other"].(map[string]any)["login"].(map[string]any)["signs"] != nil {
			t.Errorf("signs crossed fields: %v", got)
		}
	}
}

func TestHiddenNameDoesNotGiveItsWordsAway(t *testing.T) {
	s := hintSettings()
	s.Exceptions = []Exception{{Field: "name", Rule: Standin}}
	for _, record := range []map[string]any{
		{"login": "maria1987", "name": "casino"}, {"login": "maria1987"}, {"email": "maria@example.com", "name": nil},
	} {
		raw, _ := json.Marshal(Mask(record, NewTable(), s, "c1", "", 0))
		if strings.Contains(string(raw), "signs") {
			t.Errorf("unexpected signs: %s", raw)
		}
	}
	s.Floor = Masked
	raw, _ := json.Marshal(Mask(map[string]any{"login": "promo22", "name": nil}, NewTable(), s, "c1", "", 0))
	if strings.Contains(string(raw), "signs") {
		t.Errorf("signs under floor: %s", raw)
	}
}

func TestSignDoesNotIdentifyWord(t *testing.T) {
	for _, value := range promotionalExamples {
		got := Mask(map[string]any{"login": value}, NewTable(), hintSettings(), "c1", "", 0).(map[string]any)["login"].(map[string]any)
		if !reflect.DeepEqual(got["signs"], []string{PromotionalWord}) {
			t.Errorf("unexpected signs %v", got)
		}
		delete(got, "signs")
		raw, _ := json.Marshal(got)
		for word := range promoWords {
			if strings.Contains(strings.ToLower(string(raw)), word) {
				t.Errorf("word in %s", raw)
			}
		}
	}
}

func TestSignUpsWithinMinutes(t *testing.T) {
	const close = "made within minutes of others"
	s := hintSettings()
	s.Exceptions = []Exception{{Field: "registered", Rule: Real}}
	items := make([]any, 5)
	for i, minute := range []string{"20", "00", "10", "18", "15"} {
		items[i] = map[string]any{"login": "promo22", "name": nil, "registered": "2026-03-01T10:" + minute + ":00Z",
			"email": "user@mailinator.com", "nested": map[string]any{"login": "plain"}}
	}
	items[0].(map[string]any)["email"] = "other@yopmail.com"
	check := func(label string, list []any, want bool) {
		t.Helper()
		got := Mask(list, NewTable(), s, "c1", "", 0).([]any)
		for i, row := range got {
			rec := row.(map[string]any)
			signs := rec["login"].(map[string]any)["signs"].([]string)
			expected := []string{PromotionalWord, "no display name"}
			if want && i != 1 {
				expected = append(expected, close)
			}
			if !slices.Equal(signs, expected) || rec["nested"].(map[string]any)["login"].(map[string]any)["signs"] != nil {
				t.Errorf("%s row %d: %v", label, i, rec)
			}
		}
	}
	check("overlapping providers, ten minutes inclusive", items, true)
	check("three close", items[:4], false)
	s.Exceptions[0].Rule = Standin
	check("hidden time", items, false)
	s.Exceptions[0].Rule = Real
	s.Exceptions = append(s.Exceptions, Exception{Field: "email", Rule: Standin})
	check("hidden email", items, false)
	s.Exceptions[1].Rule = Real
	for _, v := range items {
		v.(map[string]any)["email"] = "user@example.com"
	}
	check("own", items, false)
	for _, v := range items {
		v.(map[string]any)["email"] = "user@gmail.com"
	}
	check("same public provider", items, true)
	items[0].(map[string]any)["email"] = "other@yahoo.com"
	check("different public provider", items, false)
	items[0].(map[string]any)["email"] = "other@gmail.com"
	for _, v := range items {
		v.(map[string]any)["registered"] = "2026-03-01"
	}
	check("date only", items, false)
}

func TestSignUpWordsBelongOnlyToTheHintedValue(t *testing.T) {
	s := hintSettings()
	record := map[string]any{"User_Login": "jane", "full_name": "Jane Casino", "email": "jane@casino.example.org"}
	for _, rule := range []string{Hints, Standin, Never} {
		s.Exceptions = []Exception{{Field: "full_name", Rule: rule}}
		got := Mask(record, NewTable(), s, "c1", "", 0).(map[string]any)
		if got["User_Login"].(map[string]any)["signs"] != nil || got["email"].(map[string]any)["signs"] != nil {
			t.Errorf("a sign from another field or the domain: %v", got)
		}
		name, _ := got["full_name"].(map[string]any)
		if rule == Hints && !reflect.DeepEqual(name["signs"], []string{PromotionalWord}) || rule != Hints && name != nil {
			t.Errorf("name under %s: %v", rule, got)
		}
	}
}
