// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"strings"
	"testing"
)

// A value that names nobody by itself is hidden in a system's text only as a whole word. What names
// someone is hidden inside a word too.
func TestHideKnownLeavesTheWordsAroundAValue(t *testing.T) {
	tb := NewTable()
	tb.Token("top", "tier")
	tb.Token("priya.nair", "uid")
	tb.Token("Tokyo", "colour")
	tb.Token("Tokyo", "uid") // met as a login too
	tb.Token("営業部", "colour")
	tb.Token("AB-1207", "tag")
	for in, want := range map[string]string{
		"Take back laptop 3":        "Take back laptop 3",
		"The top, and laptop (TOP)": "The [value 1], and laptop ([value 1])",
		"priya.nair-old is taken":   "[id 1]-old is taken",
		"xtokyo1":                   "x[value 2]1",
		"東京営業部門":                    "東京[value 3]門",
		"xAB-1207y":                 "x[value 4]y",
	} {
		if got := tb.HideKnown(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// A surname names a person, whatever its placeholder is called.
func TestASurnameIsHiddenInsideAWord(t *testing.T) {
	tb := NewTable()
	Mask(map[string]any{"sn": "Novak", "manager": "Reed", "tier": "top"}, tb, settings(Layout), "dir", "", 0)
	got := tb.HideKnown("fnovak and samreed have a laptop")
	if strings.Contains(got, "novak") || strings.Contains(got, "reed") || !strings.HasSuffix(got, " have a laptop") {
		t.Errorf("got %q", got)
	}
}

// structured is a directory whose object classes are part of its layout.
var structured = fixedSchemas{"dir": {
	"objectclass": {Class: Organisational, Source: SourceConnector, Structure: true},
	"tier":        {Class: Organisational, Source: SourceConnector},
}}

func TestWhatKindOfEntryItIsIsShownAtEveryLevel(t *testing.T) {
	classes := []any{"top", "inetOrgPerson"}
	for _, level := range []string{Never, Layout, Hints, Standin, Masked, Real} {
		for _, floor := range []string{"", Layout, Masked} {
			s := settings(level)
			s.Floor, s.Schemas = floor, structured
			if got := s.Rule("objectClass", "dir"); got != Real {
				t.Errorf("level %s, floor %q: %s", level, floor, got)
			}
			tb := NewTable()
			tb.Token("top", "tier")
			got := Mask(map[string]any{"objectClass": classes}, tb, s, "dir", "", 0).(map[string]any)["objectClass"].([]any)
			if len(got) != 2 || got[0] != "top" || got[1] != "inetOrgPerson" {
				t.Errorf("level %s, floor %q: %v", level, floor, got)
			}
		}
	}
	s := settings(Layout)
	s.Schemas = structured
	if s.Rule("tier", "dir") == Real || s.Rule("objectClass", "other") == Real {
		t.Error("another field, or the same name on another connection, is shown too")
	}
}

func TestStricterChoicesHideWhatKindOfEntryItIs(t *testing.T) {
	for name, change := range map[string]func(*Settings){
		"an exception":  func(s *Settings) { s.Exceptions = []Exception{{Field: "objectclass", Rule: Never}} },
		"another class": func(s *Settings) { s.Classes = []ClassChoice{{Field: "objectclass", Class: Personal}} },
		"the rules in force": func(s *Settings) {
			s.Allowed = func(string) ([]string, bool) { return []string{"mail"}, false }
		},
	} {
		s := settings(Layout)
		s.Schemas = structured
		change(&s)
		if s.Rule("objectClass", "dir") == Real {
			t.Errorf("%s doesn't hide it", name)
		}
	}
}
