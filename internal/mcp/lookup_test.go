// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/tasks"
)

// lookupJob looks each user of the site up in the users of the shop.
func lookupJob(by, inBy string) string {
	return `{"job":{"version":2,"name":"Look up","steps":[` + listUsers + `,{"key":"shop","system":"shop","action":"list_users"},
	  {"key":"with","list":{"step":"list","list":"users","do":"lookup","by":"` + by + `","in":{"step":"shop","list":"users","by":"` + inBy + `"}}}]}}`
}

func TestALookupTellsNothingOfAHiddenValue(t *testing.T) {
	for title, job := range map[string]string{
		"a hidden value in a list it reads": lookupJob("username", "user_id"),
		"a value it reads in a hidden list": lookupJob("user_id", "username"),
		"in a table": overTable(`{"key":"shop","system":"shop","action":"list_users"},
		  {"key":"with","list":{"table":"people","do":"lookup","by":"number","in":{"step":"shop","list":"users","by":"username"}}}`, ""),
		"in what a lookup found": strings.Replace(lookupJob("user_id", "user_id"), `}}}]}}`,
			`}}},{"key":"again","list":{"step":"with","list":"items","do":"lookup","by":"match.username","in":{"step":"shop","list":"users","by":"about"}}}]}}`, 1),
	} {
		cfg, _, j, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "run_task", job))
		if text := sameAnswer(t, got[2]); !strings.Contains(text, "only the user can run it") || len(j.calls) != 0 {
			t.Errorf("%s: %q, %s", title, j.calls, text)
		}
	}

	for title, job := range map[string]string{
		"both hidden": lookupJob("username", "username"),
		"both read":   lookupJob("user_id", "user_id"),
	} {
		cfg, _, _, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "run_task", job))
		text, isErr := resultText(t, got[2])
		if isErr || !strings.Contains(text, `"count":3`) || !strings.Contains(text, "[name 1]") {
			t.Errorf("%s: %s", title, text)
		}
		for _, hidden := range []string{"janedoe", "xk7qzp92", "maria.pop"} {
			if strings.Contains(text, hidden) {
				t.Errorf("%s: the answer holds %s: %s", title, hidden, text)
			}
		}
	}
}

// Rows an AI tool makes up are guesses, and a list step that works on them first leaves them so.
func TestALookupOfMadeUpRowsTellsNothingOfAHiddenValue(t *testing.T) {
	const (
		staff = `{"key":"staff","label":"Staff","columns":[{"key":"login","label":"Login"},{"key":"number","label":"Number","type":"number"},{"key":"names","label":"Names","type":"list"}]}`
		right = `[{"login":"janedoe","number":1,"names":"janedoe;ana"},{"login":"xk7qzp92","number":2,"names":"bo"}]`
		wrong = `[{"login":"nobody","number":8,"names":"nobody;ana"},{"login":"none","number":9,"names":"bo"}]`
	)
	run := func(steps, rows string, hideNumbers bool) (map[string]any, int) {
		t.Helper()
		cfg, _, j, _ := jobConfig(t)
		if hideNumbers {
			cfg.Masking.Exceptions = append(cfg.Masking.Exceptions, masking.Exception{Conn: "c1", Field: "user_id", Rule: masking.Standin})
		}
		own, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Look up","systems":{"site":{"integration":"site","name":"site"}},"tables":[` + staff + `],"steps":[` + listUsers + `,` + steps + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		if own, err = cfg.Tasks.Own().Save(own); err != nil {
			t.Fatal(err)
		}
		got := stepSession(t, cfg, initialize, call(2, "run_task", `{"task":"`+tasks.PrefixOwn+own.ID+`","dry_run":true,"rows":`+rows+`}`))
		return got[2], len(j.calls)
	}
	const users = `"in":{"step":"list","list":"users","by":`
	for title, c := range map[string]struct {
		steps       string
		hideNumbers bool
	}{
		"a column":         {`{"key":"with","list":{"table":"staff","do":"lookup","by":"login",` + users + `"username"}}}`, false},
		"a list column":    {`{"key":"with","list":{"table":"staff","do":"lookup","by":"names",` + users + `"username"}}}`, false},
		"the other way":    {`{"key":"with","list":{"step":"list","list":"users","do":"lookup","by":"username","in":{"table":"staff","by":"login"}}}`, false},
		"what a list kept": {`{"key":"some","list":{"table":"staff","do":"keep","fields":["login"]}},{"key":"with","list":{"step":"some","list":"items","do":"lookup","by":"login",` + users + `"username"}}}`, false},
		"a group":          {`{"key":"some","list":{"table":"staff","do":"group","by":"login"}},{"key":"with","list":{"step":"some","list":"items","do":"lookup","by":"key",` + users + `"username"}}}`, false},
		"a sum": {`{"key":"some","list":{"table":"staff","do":"total","by":"login","add":["number"]}},{"key":"with","list":{"step":"some","list":"items","do":"lookup","by":"sums.number",` +
			users + `"user_id"}}}`, true},
		"a sum of sums": {`{"key":"some","list":{"table":"staff","do":"total","by":"login","add":["number"]}},{"key":"all","list":{"step":"some","list":"items","do":"total","by":"key","add":["sums.number"]}},
		  {"key":"with","list":{"step":"all","list":"items","do":"lookup","by":"sums.number",` + users + `"user_id"}}}`, true},
		"what a lookup found": {`{"key":"some","list":{"step":"list","list":"users","do":"lookup","by":"user_id","in":{"table":"staff","by":"number"}}},
		  {"key":"with","list":{"step":"some","list":"items","do":"lookup","by":"match.login",` + users + `"username"}}}`, false},
		"what only one list has": {`{"key":"some","list":{"do":"compare","first":{"table":"staff","by":"number"},"second":{"step":"list","list":"users","by":"registered"}}},
		  {"key":"with","list":{"step":"some","list":"only_first","do":"lookup","by":"login",` + users + `"username"}}}`, false},
		"what a block went through": {`{"key":"some","each":{"table":"staff","steps":[{"key":"post","system":"site","action":"read_post","if":[{"item":"login","is":"not_empty"}]}]}},
		  {"key":"with","list":{"step":"some","do":"lookup","by":"item.login",` + users + `"username"}}}`, false},
		"the values of a list": {`{"key":"some","each":{"table":"staff","steps":[{"key":"one","each":{"step":"some","list":"item.names","steps":[{"key":"post","system":"site","action":"read_post","if":[{"item":"value","is":"not_empty"}]}]}}]}},
		  {"key":"with","list":{"step":"some","do":"lookup","by":"steps.one.item.value",` + users + `"username"}}}`, false},
	} {
		a, read := run(c.steps, right, c.hideNumbers)
		b, readToo := run(c.steps, wrong, c.hideNumbers)
		if x, y := sameAnswer(t, a), sameAnswer(t, b); x != y || !strings.Contains(x, "only the user can run it") || read+readToo != 0 {
			t.Errorf("%s: %d reads, the answers:\n%s\n%s", title, read+readToo, x, y)
		}
	}

	// A job over rows the user gives can still be tried with made-up ones.
	try := func(by, inBy string) string {
		cfg, _, _, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "run_task", `{"dry_run":true,"rows":`+right+`,"job":{"version":2,"name":"Look up","tables":[`+staff+`],"steps":[`+listUsers+`,
		  {"key":"with","list":{"table":"staff","do":"lookup","by":"`+by+`",`+users+`"`+inBy+`"}}}]}}`))
		return sameAnswer(t, got[2])
	}
	if text := try("login", "username"); !strings.Contains(text, "only the user can run it") {
		t.Errorf("a job by a hidden value: %s", text)
	}
	if text := try("number", "user_id"); !strings.Contains(text, "[name 1]") || strings.Contains(text, "maria.pop") {
		t.Errorf("a job by a number it reads: %s", text)
	}

	got, _ := run(`{"key":"with","list":{"table":"staff","do":"lookup","by":"number",`+users+`"user_id"}}}`, right, false)
	if text, isErr := resultText(t, got); isErr || !strings.Contains(text, "[name 1]") || strings.Contains(text, "maria.pop") {
		t.Errorf("by a number it reads: %s", text)
	}
}
