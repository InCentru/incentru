// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// fakeModel answers with a fixed draft and keeps the text it was given.
type fakeModel struct {
	draft Draft
	err   error
	got   []string
}

func (f *fakeModel) Summarize(text string) (Draft, error) {
	f.got = append(f.got, text)
	return f.draft, f.err
}

const ticketNote = "Ada Example here. I can't get my 2FA code, I never set an alternative email. " +
	"My colleague Dan Sample said to call me on 0722 123 456 or write to dan.sample@example.org."

func ticket() map[string]any {
	return map[string]any{"name": "Ada Example", "email": "ada@example.org", "note": ticketNote}
}

func summarySettings(m Summarizer) Settings {
	s := textSettings(Masked, Exception{"note", "", Summary})
	s.Summarizer = m
	return s
}

func TestSummaryOfFreeText(t *testing.T) {
	model := &fakeModel{draft: Draft{
		Intent:   "The requester cannot get a 2FA code",
		Facts:    []string{"No alternative email is set", "Ada Example asked Dan Sample to call 0722 123 456", "Write to dan.sample@example.org"},
		Concerns: []string{"2FA", "Outlook"},
		Personal: []string{"Dan Sample", "0722 123 456", "dan.sample@example.org"},
	}}
	tb := NewTable()
	got := Mask(ticket(), tb, summarySettings(model), "1", "", 0).(map[string]any)
	note := got["note"].(map[string]any)
	if note["text"] != "[text 1]" {
		t.Fatalf("note = %#v, want its placeholder with the summary", note)
	}
	if len(model.got) != 1 || strings.Contains(model.got[0], "Ada") || !strings.Contains(model.got[0], "[name ") {
		t.Errorf("the local model read %q, want the record's values hidden", model.got)
	}
	sum := note["summary"].(map[string]any)
	raw, _ := json.Marshal(sum)
	for _, v := range []string{"Ada", "Example", "Dan", "Sample", "0722", "123 456", "dan.sample", "example.org"} {
		if strings.Contains(string(raw), v) {
			t.Errorf("summary %s holds %q in clear", raw, v)
		}
	}
	if sum["intent"] != "The requester cannot get a 2FA code" {
		t.Errorf("intent = %#v", sum["intent"])
	}
	if !reflect.DeepEqual(sum["concerns"], []any{"2FA", "Outlook"}) {
		t.Errorf("concerns = %#v", sum["concerns"])
	}
	filled := tb.Reveal(sum["facts"]).([]any)
	if filled[1] != "Ada Example asked Dan Sample to call 0722 123 456" || filled[2] != "Write to dan.sample@example.org" {
		t.Errorf("filled in facts = %#v", filled)
	}
	if _, stopped := tb.RevealFor(sum["facts"], "2", nil); len(stopped) == 0 {
		t.Errorf("a summary's placeholders were filled in on another connection")
	}
	compact, _ := json.Marshal(got)
	if n := CountSummaries(string(compact)); n != 1 {
		t.Errorf("CountSummaries = %d in %s, want 1", n, compact)
	}
	if found := FindSummaries(string(compact)); len(found) != 1 || found[0].Text != "[text 1]" || found[0].Summary["intent"] != sum["intent"] {
		t.Errorf("FindSummaries = %#v", found)
	}
}

func TestSummaryCleansWhatTheModelGetsWrong(t *testing.T) {
	model := &fakeModel{draft: Draft{
		Intent: "Help [name 7] with the code",
		Facts: []string{
			// an echo of the text: dropped
			"I can't get my 2FA code, I never set an alternative email",
			// a name the model did not list, written with a capital in the text
			"Sample is a colleague",
			strings.Repeat("long fact ", 40),
		},
	}}
	tb := NewTable()
	got := Mask(ticket(), tb, summarySettings(model), "1", "", 0).(map[string]any)
	sum := got["note"].(map[string]any)["summary"].(map[string]any)
	if sum["intent"] != "Help [removed] with the code" {
		t.Errorf("intent = %#v, want the invented placeholder removed", sum["intent"])
	}
	facts := sum["facts"].([]any)
	if len(facts) != 2 {
		t.Fatalf("facts = %#v, want the echo dropped", facts)
	}
	if strings.Contains(facts[0].(string), "Sample") || tb.Reveal(facts[0]) != "Sample is a colleague" {
		t.Errorf("fact = %#v, want the name a placeholder that fills back", facts[0])
	}
	if n := len([]rune(facts[1].(string))); n > maxFact {
		t.Errorf("a fact of %d characters, want at most %d", n, maxFact)
	}
}

func TestSummaryFallsBackToThePlaceholder(t *testing.T) {
	want := map[string]any{"text": "[text 1]", "characters": len([]rune(ticketNote)), "language": "en"}
	for name, m := range map[string]Summarizer{
		"no model":    nil,
		"error":       &fakeModel{err: errors.New("down")},
		"empty draft": &fakeModel{draft: Draft{Concerns: []string{"2FA"}}},
		"only echoes": &fakeModel{draft: Draft{Intent: "I can't get my 2FA code, I never set an alternative email"}},
	} {
		got := Mask(ticket(), NewTable(), summarySettings(m), "1", "", 0).(map[string]any)
		if !reflect.DeepEqual(got["note"], want) {
			t.Errorf("%s: note = %#v, want %#v", name, got["note"], want)
		}
	}
}

func TestSummaryRuleLimits(t *testing.T) {
	model := &fakeModel{draft: Draft{Intent: "Get a code"}}
	floor := summarySettings(model)
	floor.Floor = Masked
	got := Mask(ticket(), NewTable(), floor, "1", "", 0).(map[string]any)
	if _, ok := got["note"].(map[string]any)["summary"]; ok || len(model.got) != 0 {
		t.Errorf("under a masked floor the note was summarised: %#v", got["note"])
	}
	other := textSettings(Masked, Exception{"name", "", Summary})
	other.Summarizer = model
	got = Mask(ticket(), NewTable(), other, "1", "", 0).(map[string]any)
	if got["name"] != "[name 1]" {
		t.Errorf("summary on a field that is not text = %#v, want a placeholder", got["name"])
	}
	if !ValidRule(Summary) {
		t.Errorf("summary is not a valid rule")
	}
}
