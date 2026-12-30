// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

// hiddenPeople are a name, a login, an address and an id that the AI tool knows by placeholders,
// with a state that is also a part of common words.
func hiddenPeople() (*masking.Table, []string) {
	tb := masking.NewTable()
	secrets := []string{"Priya Nair", "priya.nair", "priya.nair@example.org", "S-1-5-21-1207"}
	for i, field := range []string{"displayName", "uid", "mail", "objectSid"} {
		tb.Token(secrets[i], field)
	}
	tb.Token("top", "tier")
	return tb, secrets
}

func TestNoTextOfAKeptStepHoldsAHiddenValue(t *testing.T) {
	tb, secrets := hiddenPeople()
	s := &server{table: tb}
	for _, secret := range secrets {
		v := i18n.V(secret)
		sentence := i18n.F("%s: %s", i18n.M("Take back the laptop"), v)
		field := i18n.F("Member of %s", v)
		kept := []approval.Preview{
			s.step(sentence, false),
			s.step(i18n.F("%s: %s", i18n.M("Laptop of "+secret), v), true),
			preview.Hidden(approval.Preview{Summary: sentence.English(), SummaryMsg: &sentence, Does: sentence.English(), DoesMsg: &sentence,
				Target: secret, Rows: []approval.PreviewRow{
					{Field: field.English(), FieldMsg: &field, Before: secret, BeforeMsg: &v, After: secret, HasBefore: true}}}, tb.HideKnown),
			preview.Hidden(approval.Preview{Summary: "Remove " + secret, Does: "Remove " + secret}, tb.HideKnown),
		}
		b, err := json.Marshal(kept)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(string(b)), strings.ToLower(secret)) {
			t.Errorf("%s is kept: %s", secret, b)
		}
		if strings.Contains(string(b), "lap[") || !strings.HasPrefix(kept[0].Summary, "Take back the laptop: [") {
			t.Errorf("the words around %s changed: %s", secret, b)
		}
	}
}

// Every answer made of incentru's words and values, and every text of a system, comes to the AI tool
// without the hidden values.
func TestNoAnswerHoldsAHiddenValue(t *testing.T) {
	tb, secrets := hiddenPeople()
	s := &server{table: tb, cfg: Config{Log: slog.New(slog.DiscardHandler)}}
	for _, secret := range secrets {
		refused, ok := s.ruled(&activity.Entry{}, &tasks.RulesError{Msg: i18n.F("You may not use \"%s\" on %s.", i18n.M("Take back the laptop"), i18n.V(secret))})
		if !ok {
			t.Fatal("not refused")
		}
		b, err := json.Marshal(refused)
		if err != nil {
			t.Fatal(err)
		}
		failed, _, _ := s.failure(&local.Connection{Name: "devices"}, "take", &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{
			Error: &agentv2.TaskError{Message: "The laptop of " + secret + " and x" + secret + "-old is taken"}}}}, "")
		for _, answer := range []string{string(b), failed} {
			if strings.Contains(strings.ToLower(answer), strings.ToLower(secret)) || !strings.Contains(answer, "laptop") {
				t.Errorf("%s: %s", secret, answer)
			}
		}
	}
}

// The title and the labels of a task a person made are that person's words, so a name in them is
// hidden in what the AI tool gets and in the change kept for approval.
func TestAnOwnTasksWordsAreSearchedInAKeptChange(t *testing.T) {
	cfg, st, _, _ := ownConfig(t, true)
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "tasks", `{"search":"tidy"}`),
		call(4, "run_task", `{"task":"own:tidy","dry_run":true}`),
		call(5, "run_task", `{"task":"own:tidy"}`))
	for id := range got {
		if id < 2 {
			continue
		}
		if text, _ := resultText(t, got[id]); strings.Contains(text, "ann@") || strings.Contains(text, "bo@") {
			t.Errorf("answer %v names a person: %s", id, text)
		}
	}
	list := mustList(t, st)
	if len(list) != 1 || list[0].Preview == nil || list[0].Preview.SummaryMsg == nil {
		t.Fatalf("kept: %+v", list)
	}
	b, _ := json.Marshal(append(list[0].Steps, *list[0].Preview))
	if strings.Contains(string(b), "ann@") {
		t.Errorf("a value the AI tool knows by a placeholder is kept: %s", b)
	}
}
