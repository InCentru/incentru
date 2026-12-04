// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCleanTextRemovesInvisibleCharacters(t *testing.T) {
	cases := map[string]string{
		"zero-width space":       "\u200b",
		"zero-width non-joiner":  "\u200c",
		"zero-width joiner":      "\u200d",
		"word joiner":            "\u2060",
		"byte order mark":        "\ufeff",
		"soft hyphen":            "\u00ad",
		"right-to-left override": "\u202e",
		"left-to-right isolate":  "\u2066",
		"right-to-left isolate":  "\u2067",
		"first strong isolate":   "\u2068",
		"pop isolate":            "\u2069",
		"left-to-right mark":     "\u200e",
		"right-to-left mark":     "\u200f",
		"tag characters":         "\U000e0041\U000e0042",
		"variation selector":     "\ufe0f",
		"variation selector 17":  "\U000e0100",
	}
	for name, chars := range cases {
		got, n := CleanText("pay" + chars + " now")
		if got != "pay now" || n != len([]rune(chars)) {
			t.Errorf("%s: %q, %d removed", name, got, n)
		}
	}
	for _, kept := range []string{"Café Ünïcödé", "東京の会議", "مرحبا بالعالم", "Ready 🚀", "line\nnext\ttab"} {
		if got, n := CleanText(kept); got != kept || n != 0 {
			t.Errorf("%q became %q (%d removed)", kept, got, n)
		}
	}
}

func TestShowInvisibleWritesTheCharactersOut(t *testing.T) {
	if got := ShowInvisible("a\u202eb\U000e0041"); got != "a⟨U+202E⟩b⟨U+E0041⟩" {
		t.Fatalf("%q", got)
	}
	if got := ShowInvisible("plain"); got != "plain" {
		t.Fatalf("%q", got)
	}
}

func TestMaskCleansTextSentAsWrittenAndCountsIt(t *testing.T) {
	model := &fakeModel{draft: Draft{Intent: "Wants\u200b a laptop", Facts: []string{"Needs it\u202e soon"}}}
	s := textSettings(Masked, Exception{"note", "", Record}, Exception{"description", "", Real},
		Exception{"notes", "", Summary}, Exception{"title", "", Real})
	s.Summarizer = model
	record := map[string]any{"note": "Hello\u200b there", "description": "Read\u2066 me", "title": "Lead\u00ad",
		"notes": "Please\u200d send a laptop"}
	got, rep := MaskReport(record, NewTable(), s, "1", "", 0)
	m := got.(map[string]any)
	if m["note"] != "Hello there" || m["description"] != "Read me" || m["title"] != "Lead" {
		t.Fatalf("masked %#v", m)
	}
	if strings.ContainsFunc(model.got[0], invisible) {
		t.Fatalf("the local model read %q", model.got[0])
	}
	raw, _ := json.Marshal(m["notes"])
	if strings.ContainsFunc(string(raw), invisible) || !strings.Contains(string(raw), "Wants a laptop") {
		t.Fatalf("summary %s", raw)
	}
	// note, description and title; the summary's intent and fact
	if rep.Removed != 5 || rep.Written != 2 || rep.Summaries != 1 {
		t.Fatalf("report %+v", rep)
	}
}

func TestAPlaceholderKeepsItsInvisibleCharacters(t *testing.T) {
	tb := NewTable()
	value := "ann\u200b@example.org"
	got := Mask(map[string]any{"email": value}, tb, settings(Masked), "1", "", 0).(map[string]any)
	if back := tb.Reveal(got["email"]); back != value {
		t.Fatalf("filled in as %q, want %q", back, value)
	}
}

func TestAValueSplitByAnInvisibleCharacterIsStillHidden(t *testing.T) {
	s := textSettings(Masked, Exception{"note", "", Record})
	record := map[string]any{"email": "ann@example.org", "note": "Write to ann@exam\u200bple.org today"}
	got := Mask(record, NewTable(), s, "1", "", 0).(map[string]any)
	if got["note"] != "Write to [email 1] today" {
		t.Fatalf("note %q", got["note"])
	}
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	split := secret[:10] + "\u200b" + secret[10:]
	got = Mask(map[string]any{"note": "token " + split}, NewTable(), s, "1", "", 0).(map[string]any)
	if got["note"] != "token "+Withheld {
		t.Fatalf("note %q", got["note"])
	}
}

func TestMarkTextPutsWrittenTextInADataBlock(t *testing.T) {
	s := textSettings(Masked, Exception{"note", "", Record}, Exception{"description", "", Real},
		Exception{"title", "", Real})
	s.MarkText = true
	record := map[string]any{"note": "Hello", "description": []any{"One", "Two"}, "notes": "Held back",
		"title": "Lead", "empty": "", "count": 3}
	s.Text["empty"] = true
	got, rep := MaskReport(record, NewTable(), s, "1", "", 0)
	m := got.(map[string]any)
	if b, _ := m["note"].(map[string]any); b[UntrustedKey] != "Hello" {
		t.Fatalf("note %#v", m["note"])
	}
	list, _ := m["description"].([]any)
	if len(list) != 2 || list[1].(map[string]any)[UntrustedKey] != "Two" {
		t.Fatalf("description %#v", m["description"])
	}
	if held, _ := m["notes"].(map[string]any); held["text"] != "[text 1]" {
		t.Fatalf("notes %#v", m["notes"])
	}
	if m["title"] != "Lead" || m["empty"] != "" {
		t.Fatalf("a value that is not free text, or empty text, was marked: %#v", m)
	}
	if rep.Written != 3 {
		t.Fatalf("report %+v", rep)
	}

	s.MarkText = false
	if got := Mask(record, NewTable(), s, "1", "", 0).(map[string]any); got["note"] != "Hello" {
		t.Fatalf("unmarked note %#v", got["note"])
	}
}
