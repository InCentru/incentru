// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/suggest"
	"github.com/InCentru/incentru/internal/tasks"
)

func collectSuggestions(cfg *Config) *[]suggest.Entry {
	var entries []suggest.Entry
	cfg.Masking.Level = masking.Layout
	cfg.ShowField = func(c, f string) string { return "privacy/" + c + ":" + f }
	cfg.Suggest = func(e suggest.Entry) { entries = append(entries, e) }
	cfg.Needed = func(_ local.Connection, fields []string) []string {
		return slices.DeleteFunc(slices.Clone(fields), func(f string) bool { return f != "status" })
	}
	return &entries
}

func TestAskToSeeRespectsDismissalAndSessionLimit(t *testing.T) {
	cfg, _, _, data := jobConfig(t)
	entries := collectSuggestions(&cfg)
	ask := func(i int, f string) string {
		return call(i, toolAsk, fmt.Sprintf(`{"connection":"site","field":%q,"why":"choose one"}`, f))
	}
	got := stepSession(t, cfg, initialize, ask(2, "username"), ask(3, "status"), func() { data.Settings.Dismissed = []string{suggest.Key("c1", "status")} }, ask(4, "status"), ask(5, "registered"), ask(6, "count"))
	for i, want := range map[int]string{2: "placeholder", 3: "privacy/site:status", 4: "keeps this field hidden", 5: "privacy/site:registered", 6: "two fields"} {
		if out := compactJSON(got[float64(i)]); !strings.Contains(out, want) {
			t.Fatalf("%d: %s", i, out)
		}
	}
	if len(*entries) != 2 || (*entries)[0].Moment != "asked" || (*entries)[0].Session == "" || (*entries)[1].Session != (*entries)[0].Session {
		t.Fatal(*entries)
	}
}

func TestSuggestForAFilterAndJob(t *testing.T) {
	cfg, j := filterConfig(t)
	entries := collectSuggestions(&cfg)
	ms := cfg.Masking
	cfg.Refresh = func() (masking.Settings, bool) { return ms, true }
	var id string
	got := stepSession(t, cfg, initialize,
		call(2, toolRunTask, runArgs("task:site:spam", `{"since":"2020-01-01"}`, dry)),
		call(3, toolRunTask, removeWhere(`{"field":"registered","is":"is","value":"2020-01-01"}`)),
		func() {
			jobs := cfg.Tasks.Written().List()
			if len(jobs) == 1 {
				id = tasks.PrefixWritten + jobs[0].ID
			}
			ms.Exceptions = []masking.Exception{{Field: "registered", Conn: "c1", Rule: masking.Real}}
		},
		func() string { return call(4, toolRunTask, runArgs(id, "{}", dry)) })
	if len(*entries) != 2 || (*entries)[0].Moment != "pick" || (*entries)[1].Moment != "job" {
		t.Fatal(*entries, got)
	}
	for _, i := range []float64{2, 3} {
		if !strings.Contains(compactJSON(got[i]), "privacy/site:registered") {
			t.Fatal(got[i])
		}
	}
	if len(j.calls) == 0 || strings.Contains(compactJSON(got[4]), "only the user") {
		t.Fatal(got[4], id)
	}
}

func TestSuggestWhenAGuessFails(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	entries := collectSuggestions(&cfg)
	j.users = []any{}
	got := session(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{"since":"(status=unknown)"}}`))
	if len(*entries) != 1 || (*entries)[0].Moment != "not_found" || !strings.Contains(compactJSON(got[2]), "privacy/site:status") {
		t.Fatal(*entries, got[2])
	}
}

func TestHiddenValuesNeverEnterASuggestionNote(t *testing.T) {
	var first string
	for _, hidden := range []string{"unpublished", "reviewed"} {
		cfg, _, j, _ := jobConfig(t)
		j.users = []any{user(1, "private", hidden)}
		entries := collectSuggestions(&cfg)
		cfg.Locks.NoReveal = true
		got := session(t, cfg, initialize, call(2, "read_site__list_users", `{"count_by":"registered"}`), call(3, toolAsk, `{"connection":"site","field":"registered","why":"quoted text"}`))
		if len(*entries) != 2 || (*entries)[0].Moment != "count" {
			t.Fatal(*entries)
		}
		for _, e := range *entries {
			if len(e.Examples) != 0 || e.Why != "" {
				t.Fatal(e)
			}
		}
		text := compactJSON(got[2])
		if strings.Contains(text, hidden) || !strings.Contains(text, "privacy/site:registered") {
			t.Fatal(text)
		}
		if first != "" && first != text {
			t.Fatal(first, text)
		}
		first = text
	}
}

func TestNoOfferWhenShowingOneFieldWouldStillLeaveAPersonalFilter(t *testing.T) {
	cfg, _ := filterConfig(t)
	entries := collectSuggestions(&cfg)
	got := session(t, cfg, initialize, call(2, toolRunTask, runArgs("task:site:spam", `{"since":"2020-01-01","contains":"a"}`, dry)))
	if len(*entries) != 0 || strings.Contains(compactJSON(got[2]), "privacy/site:") {
		t.Fatal(*entries, got[2])
	}
}

func TestCountingBooleansNeedsNoSuggestion(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	j.users = []any{map[string]any{"active": true}, map[string]any{"active": false}}
	entries := collectSuggestions(&cfg)
	got := session(t, cfg, initialize, call(2, "read_site__list_users", `{"count_by":"active"}`))
	if len(*entries) != 0 || !strings.Contains(compactJSON(got[2]), "true") {
		t.Fatal(*entries, got[2])
	}
}

func TestADocumentedValueIsNoGuess(t *testing.T) {
	schema := map[string]any{"properties": map[string]any{"input": map[string]any{"properties": map[string]any{
		"status": map[string]any{"enum": []any{"hold", "spam"}}, "kind": map[string]any{"type": "string"}}}}}
	got := undocumented(map[string]any{"status": "hold", "kind": "hold"}, schema)
	if len(got) != 1 || got["kind"] != "hold" {
		t.Fatal(got)
	}
	if got := undocumented(map[string]any{"status": "opened"}, schema); got["status"] != "opened" {
		t.Fatal(got)
	}
}

func TestAnAnswerSaysOnceThatAFieldIsHidden(t *testing.T) {
	cfg, _, _, _ := jobConfig(t)
	entries := collectSuggestions(&cfg)
	count := func(i int) string { return call(i, "read_site__list_users", `{"count_by":"registered"}`) }
	got := session(t, cfg, initialize, count(2), count(3))
	first, second := compactJSON(got[2]), compactJSON(got[3])
	if !strings.Contains(first, "privacy/site:registered") || strings.Contains(second, "privacy/site:registered") || len(*entries) != 2 {
		t.Fatal(first, second, *entries)
	}
}

func TestAskingForAHiddenFieldByNameSaysSo(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	j.users = []any{map[string]any{"status": "active", "registered": "2020-01-01", "username": "ann"}}
	entries := collectSuggestions(&cfg)
	got := session(t, cfg, initialize,
		call(2, "read_site__list_users", `{"fields":["username","registered"]}`),
		call(3, "read_site__list_users", `{"fields":["registered","status"]}`),
		call(4, "read_site__list_users", `{"fields":["status"]}`))
	for i, want := range map[float64]bool{2: false, 3: true, 4: false} {
		if out := compactJSON(got[i]); strings.Contains(out, "privacy/site:status") != want || strings.Contains(out, "privacy/site:registered") {
			t.Fatal(i, out)
		}
	}
	if len(*entries) != 2 || (*entries)[0].Moment != "asked" || (*entries)[0].Field != "status" {
		t.Fatal(*entries)
	}
}
