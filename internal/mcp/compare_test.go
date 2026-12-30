// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/masking"
)

// compareJob compares the users of the site with those of the shop. SIDES are the two sides.
func compareJob(match, more string) string {
	return `{"job":{"version":2,"name":"Compare","steps":[` + listUsers + `,{"key":"shop","system":"shop","action":"list_users"},
	  {"key":"diff","list":{"do":"compare",` + match + `}}` + more + `}}`
}

func sides(first, second string) string {
	return `"first":{"step":"list","list":"users",` + first + `},"second":{"step":"shop","list":"users",` + second + `}`
}

func TestAComparisonTellsNothingOfAHiddenValue(t *testing.T) {
	name, id := `"by":"username"`, `"by":"user_id"`
	for title, match := range map[string]string{
		"matched with a value it reads":    sides(name, id),
		"matched the other way":            sides(id, name),
		"a field with one it reads":        sides(id, id) + `,"fields":[{"first":"username","second":"about"}]`,
		"a formula that works on it":       sides(`"formula":"first(item.username, 1)"`, name),
		"a formula that works on it twice": sides(`"formula":"first(item.username, 1)"`, `"formula":"first(item.username, 1)"`),
		"a formula with words of its own":  sides(`"formula":"'jane' + item.user_id"`, name),
	} {
		cfg, _, j, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "run_task", compareJob(match, `]`)))
		if text := sameAnswer(t, got[2]); !strings.Contains(text, "only the user can run it") || len(j.calls) != 0 {
			t.Errorf("%s: %q, %s", title, j.calls, text)
		}
	}

	for title, match := range map[string]string{
		"both hidden":     sides(name, name),
		"by a number":     sides(id, id) + `,"fields":["username","registered"]`,
		"whole in a text": sides(`"formula":"'uid=' + item.username"`, `"formula":"'uid=' + item.username"`),
	} {
		cfg, _, _, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "run_task", compareJob(match, `]`)))
		text, isErr := resultText(t, got[2])
		if isErr || !strings.Contains(text, `"same":3`) || !strings.Contains(text, "[name 1]") {
			t.Errorf("%s: %s", title, text)
		}
		for _, hidden := range []string{"janedoe", "xk7qzp92", "maria.pop"} {
			if strings.Contains(text, hidden) {
				t.Errorf("%s: the answer holds %s: %s", title, hidden, text)
			}
		}
	}

	cfg, _, _, _ := jobConfig(t)
	got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`),
		call(3, "run_task", compareJob(sides(`"formula":"'[name 1]' + item.username"`, name), `]`)))
	if text := compactJSON(got[3]); !strings.Contains(text, "a formula cannot hold a placeholder") {
		t.Errorf("a placeholder in a formula: %s", text)
	}
}

func TestTheResultOfAComparisonNamesItsLists(t *testing.T) {
	cfg, _, _, _ := jobConfig(t)
	cfg.Rows = 2
	run := func(results string) string {
		t.Helper()
		got := stepSession(t, cfg, initialize, call(2, "run_task", compareJob(sides(`"by":"user_id"`, `"by":"user_id"`), `],"results":{"diff":[`+results+`]}`)))
		text, isErr := resultText(t, got[2])
		if isErr {
			t.Fatal(text)
		}
		return text
	}
	if text := run(`"same.first.user_id"`); !strings.Contains(text, `"same":{"not_shown":1,"rows":[{"first.user_id":1},{"first.user_id":2}]}`) {
		t.Errorf("one field: %s", text)
	}
	if text := run(`"only_second.user_id"`); strings.Contains(text, "rows") || !strings.Contains(text, `"counts":{`) {
		t.Errorf("an empty list: %s", text)
	}
}

// A sum of rows an AI tool makes up is a guess too.
func TestAComparisonWithASumOfMadeUpRowsIsForTheUser(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	cfg.Masking.Exceptions = append(cfg.Masking.Exceptions, masking.Exception{Conn: "c1", Field: "user_id", Rule: masking.Standin})
	got := stepSession(t, cfg, initialize, call(2, "run_task", `{"dry_run":true,"rows":[{"login":"a","number":1}],"job":{"version":2,"name":"Compare",
	  "tables":[{"key":"staff","label":"Staff","columns":[{"key":"login","label":"Login"},{"key":"number","label":"Number","type":"number"}]}],"steps":[`+listUsers+`,
	  {"key":"some","list":{"table":"staff","do":"total","by":"login","add":["number"]}},
	  {"key":"diff","list":{"do":"compare","first":{"step":"some","list":"items","by":"sums.number"},"second":{"step":"list","list":"users","by":"user_id"}}}]}}`))
	if text := sameAnswer(t, got[2]); !strings.Contains(text, "only the user can run it") || len(j.calls) != 0 {
		t.Errorf("%q, %s", j.calls, text)
	}
}

// Why a row could not be read can quote a hidden cell.
func TestWhyARowIsSetApartTellsNoHiddenValue(t *testing.T) {
	cfg, _, _, _ := jobConfig(t)
	job := `{"job":{"version":2,"name":"Compare","tables":[{"key":"people","label":"People","id":"number","columns":[
	  {"key":"number","label":"Number","name":"user_id","type":"number"},{"key":"seats","label":"Seats","name":"username","type":"number"}],
	  "from":{"system":"site","action":"list_users","list":"users"}}],"steps":[{"key":"shop","system":"shop","action":"list_users"},
	  {"key":"diff","list":{"do":"compare","first":{"table":"people","by":"number"},"second":{"step":"shop","list":"users","by":"user_id"}}}],
	  "results":{"diff":["apart.why","apart.side","apart.item.number"]}}}`
	got := stepSession(t, cfg, initialize, call(2, "run_task", job))
	text, isErr := resultText(t, got[2])
	if isErr || !strings.Contains(text, `"apart":`) || strings.Contains(text, `"apart":0`) {
		t.Fatalf("nothing is set apart: %s", text)
	}
	if all := compactJSON(got[2]["result"]); strings.Contains(all, "janedoe") || strings.Contains(all, "xk7qzp92") {
		t.Errorf("the answer holds a hidden value: %s", all)
	}
}
