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
		"different prefixes":               sides(`"formula":"'a' + item.username"`, `"formula":"'b' + item.username"`),
		"different suffixes":               sides(`"formula":"item.username + 'a'"`, `"formula":"item.username + 'b'"`),
		"same transformation":              sides(`"formula":"lower(item.username)"`, `"formula":"lower(item.username)"`),
		"two hidden fields":                sides(`"formula":"item.username + item.born"`, `"formula":"item.username + item.born"`),
		"one field twice":                  sides(`"formula":"item.username + item.username"`, `"formula":"item.username + item.username"`),
		"a list of keys":                   sides(`"formula":"[item.username, 'janedoe']"`, `"formula":"[item.username, 'nobody']"`),
		"capitals":                         sides(`"formula":"upper(item.username)"`, name),
		"accents":                          sides(`"formula":"plain(item.username)"`, name),
		"spaces":                           sides(`"formula":"trim(item.username)"`, name),
	} {
		cfg, _, j, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "run_task", compareJob(match, `]`)))
		if text := sameAnswer(t, got[2]); !strings.Contains(text, "only the user can run it") || len(j.calls) != 0 {
			t.Errorf("%s: %q, %s", title, j.calls, text)
		}
	}

	for title, match := range map[string]string{
		"same prefix and suffix": sides(`"formula":"'[' + item.username + ']!'"`, `"formula":"'[' + (item.username + (']' + '!'))"`),
		"readable formula":       sides(`"formula":"string(item.user_id) + 'x'"`, `"formula":"string(item.user_id) + 'x'"`),
		"both hidden":            sides(name, name),
		"by a number":            sides(id, id) + `,"fields":["username","registered"]`,
		"whole in a text":        sides(`"formula":"'uid=' + item.username"`, `"formula":"'uid=' + item.username"`),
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

func TestComparisonRefusesGuessesBeforeReadingEitherList(t *testing.T) {
	for title, job := range map[string]string{
		"fixed text": compareJob(sides(`"formula":"item.username + 'GUESS'"`, `"formula":"'GUESS' + item.username"`), `]`),
		"lookup": `{"dry_run":true,"rows":[{"number":1,"guess":"GUESS"}],"job":{"version":2,"name":"Compare",
			"tables":[{"key":"staff","label":"Staff","columns":[{"key":"number","label":"Number","type":"number"},{"key":"guess","label":"Guess"}]}],
			"steps":[` + listUsers + `,
			{"key":"with","list":{"table":"staff","do":"lookup","by":"number","in":{"step":"list","list":"users","by":"user_id"}}},
			{"key":"diff","list":{"do":"compare",
				"first":{"step":"with","list":"items","formula":"item.match.username + item.guess"},
				"second":{"step":"with","list":"items","formula":"item.guess + item.match.username"}}}]}}`,
	} {
		t.Run(title, func(t *testing.T) {
			cfg, _, j, _ := jobConfig(t)
			run := func(guess string) string {
				got := stepSession(t, cfg, initialize, call(2, "run_task", strings.ReplaceAll(job, "GUESS", guess)))
				return sameAnswer(t, got[2])
			}
			right, wrong := run("janedoe"), run("nobody")
			if right != wrong || !strings.Contains(right, "only the user can run it") || len(j.calls) != 0 {
				t.Errorf("calls %q, right %s, wrong %s", j.calls, right, wrong)
			}
		})
	}
}

// A field sent as it is can hold a name the session hides. Its placeholder stands for it there, and
// a formula confirms no guess at it either.
func TestAComparisonConfirmsNoNameInAReadableField(t *testing.T) {
	run := func(formulas [2]string, guess string) string {
		cfg, _, j, _ := jobConfig(t)
		j.users[1].(map[string]any)["about"] = "janedoe"
		job := compareJob(sides(`"formula":"`+formulas[0]+`"`, `"formula":"`+formulas[1]+`"`), `]`)
		got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`),
			call(3, "run_task", strings.ReplaceAll(job, "GUESS", guess)))
		return sameAnswer(t, got[3])
	}
	joined := [2]string{"item.about + 'GUESS'", "'GUESS' + item.about"}
	right, wrong := run(joined, "janedoe"), run(joined, "nobody")
	if right != wrong || !strings.Contains(right, "hidden from the AI tool") || strings.Contains(right, `counts`) {
		t.Errorf("right %s, wrong %s", right, wrong)
	}
	if text := run([2]string{"'x' + item.about", "'x' + item.about"}, ""); !strings.Contains(text, `\"same\":3`) {
		t.Errorf("the same text on both sides: %s", text)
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

func TestAComparisonKeepsItsListsForApprovalOnlyWhenValuesAreAllowed(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		cfg, st, _, _ := jobConfig(t)
		cfg.Locks.NoReveal = hidden
		job := compareJob(sides(`"by":"user_id"`, `"by":"user_id"`), `,{"key":"post","system":"site","action":"write_post","input":{"title":{"always":"Staff"}}}]`)
		got := stepSession(t, cfg, initialize, call(2, "run_task", job))
		list := mustList(t, st)
		if len(list) != 1 || len(list[0].Comparisons) != 1 {
			t.Fatalf("the comparison is missing: %s", compactJSON(got[2]))
		}
		diff := list[0].Comparisons[0]
		if len(diff.Rows) != 1 || diff.Rows[0][3] != "3" || (len(diff.Parts) == 0) != hidden {
			t.Errorf("hidden %t: %s", hidden, compactJSON(diff))
		}
	}
}

func TestComparisonChecksTheSideOfAValue(t *testing.T) {
	for _, tc := range []struct{ list, want string }{
		{"only_second", "Use item.about"},
		{"different", "use item.first.about"},
	} {
		cfg, _, _, _ := jobConfig(t)
		job := compareJob(sides(`"by":"user_id"`, `"by":"user_id"`)+`,"fields":["about"]`,
			`,{"key":"post","system":"shop","action":"write_post","each":{"step":"diff","list":"`+tc.list+`"},"input":{"title":{"item":"second.about"}}}],"stop_if":[{"more_than":5}]`)
		got := stepSession(t, cfg, initialize, call(2, "run_task", job))
		if text := compactJSON(got[2]); !strings.Contains(text, tc.want) {
			t.Errorf("%s: %s", tc.list, text)
		}
	}
}
