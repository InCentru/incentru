// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"
)

// bothWays are steps that put the hidden name and the made-up guess under each other, in the field
// first of the list different.fields. The hidden name differs from that of the first user, which is
// hidden too.
const bothWays = `{"key":"with","list":{"table":"staff","do":"lookup","by":"number","in":{"step":"list","list":"users","by":"user_id"}}},
  {"key":"cmp","list":{"do":"compare","first":{"step":"with","list":"items","by":"other"},"second":{"step":"list","list":"users","by":"user_id"},
    "fields":[{"first":"guess","second":"registered"},{"first":"match.about","second":"about"}]}}`

// sameBothWays runs the steps after bothWays with a right and with a wrong guess.
func sameBothWays(t *testing.T, steps string) string {
	t.Helper()
	job := strings.NewReplacer(`{"number":2,`, `{"number":2,"other":1,`, `"columns":[`, `"columns":[{"key":"other","label":"Other","type":"number"},`).Replace(guessJob(bothWays+steps, `,"stop_if":[{"more_than":10,"of":"removed"}]`))
	return sameBeside(t, job, "maria.pop", "GUESS")
}

func onBothWays(do string) string {
	return `,{"key":"diff","list":{"step":"cmp","list":"different.fields",` + do + `}}`
}

func TestAStepOnOneListConfirmsNoGuess(t *testing.T) {
	const keep = `,{"key":"kept","list":{"step":"cmp","list":"different.fields","do":"keep","fields":["first"]}}`
	for title, c := range map[string]struct{ steps, want string }{
		"unique by the field":         {onBothWays(`"do":"unique","by":"first"`), `\"count\":2`},
		"unique things":               {keep + `,{"key":"diff","list":{"step":"kept","list":"items","do":"unique"}}`, `\"count\":2`},
		"group":                       {onBothWays(`"do":"group","by":"first"`), `\"count\":2`},
		"total":                       {onBothWays(`"do":"total","by":"first"`), `\"count\":2`},
		"sort":                        {onBothWays(`"do":"sort","by":"first"`), "hidden from the AI tool, so those things come last"},
		"sort from the last to first": {onBothWays(`"do":"sort","by":"first","down":true`), "hidden from the AI tool, so those things come last"},
	} {
		t.Run(title, func(t *testing.T) {
			if text := sameBothWays(t, c.steps); !strings.Contains(text, c.want) {
				t.Errorf("the answer: %s", text)
			}
		})
	}
}

// Where a hidden name falls between others would spell it out, also without a made-up row.
func TestSortingShowsNothingOfAHiddenName(t *testing.T) {
	for _, down := range []string{"false", "true"} {
		run := func(name string) string {
			cfg, _, j, _ := jobConfig(t)
			j.users[0].(map[string]any)["username"] = name
			for i, about := range []string{name, "gardens", "music"} {
				j.users[i].(map[string]any)["about"] = about
			}
			job := `{"dry_run":true,"job":{"version":2,"name":"Sort","steps":[` + listUsers + `,{"key":"sorted","list":{"step":"list","list":"users","do":"sort","by":"about","down":` + down + `}}]}}`
			got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`), call(3, "run_task", job))
			text := sameAnswer(t, got[3])
			if strings.Contains(text, name) || !strings.Contains(text, "those things come last") {
				t.Fatalf("the answer: %s", text)
			}
			return text
		}
		if early, late := run("aaronsmith"), run("zoesmith"); early != late {
			t.Errorf("down %s, the answers differ:\nearly %s\nlate %s", down, early, late)
		}
	}
}

// The first of a list that is not sorted to the end can be another one, so whoever approves is told.
func TestAnApprovalSaysThatAListIsNotSortedToTheEnd(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	for i, about := range []string{"janedoe", "gardens", "music"} {
		j.users[i].(map[string]any)["about"] = about
	}
	job := `{"job":{"version":2,"name":"Sort","steps":[` + listUsers + `,{"key":"sorted","list":{"step":"list","list":"users","do":"sort","by":"about"}},
	  {"key":"out","system":"site","action":"write_post","input":{"title":{"from":{"step":"sorted","value":"items.registered","take":"first"}}}}]}}`
	got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`), call(3, "run_task", job))
	list, _ := st.List()
	if len(list) != 1 {
		t.Fatalf("nothing waits: %s", compactJSON(got[3]))
	}
	if steps := compactJSON(list[0].Steps); !strings.Contains(steps, "those things come last") {
		t.Errorf("the approval: %s", steps)
	}
}

func TestStepsForEachThingConfirmNoGuess(t *testing.T) {
	each := func(from, input string) string {
		return `,{"key":"gone","each":{` + from + `,"steps":[{"key":"out","system":"site","action":"write_post","input":{` + input + `}}]}}`
	}
	remove := func(from, input string) string {
		return strings.Replace(each(from, input), "write_post", "remove_user", 1)
	}
	const fields, rows = `"step":"cmp","list":"different.fields"`, `"step":"cmp","list":"different"`
	const several = "There are several values of First"
	for title, c := range map[string]struct {
		steps  string
		wanted []string
	}{
		"one is set aside":            {each(fields, `"title":{"item":"first"}`), []string{`\"wrong\":1`, `\"will_change\":1`}},
		"in a text":                   {each(fields, `"title":{"text":"Hello {item.first}"}`), []string{`\"wrong\":1`, `\"will_change\":1`}},
		"in a formula":                {each(fields, `"title":{"formula":"lower(item.first)"}`), []string{`\"wrong\":1`, `\"will_change\":1`}},
		"another detail differs":      {remove(fields, `"user_id":{"item":"first"},"count":{"formula":"size(item.field)"}`), []string{`\"will_change\":2`}},
		"one value of several":        {each(rows, `"title":{"item":"fields.first"}`), []string{several}},
		"one value of several, text":  {each(rows, `"title":{"text":"{item.fields.first}"}`), []string{several}},
		"one value of several, words": {each(rows, `"title":{"text":"Hello {item.fields.first}"}`), []string{several}},
		"a block inside": {`,{"key":"gone","each":{` + rows + `,"steps":[{"key":"in","each":{"step":"gone","list":"item.fields",
			"steps":[{"key":"out","system":"site","action":"write_post","input":{"title":{"item":"first"}}}]}}]}}`, []string{`\"will_change\":1`}},
	} {
		t.Run(title, func(t *testing.T) {
			text := sameBothWays(t, c.steps)
			for _, want := range c.wanted {
				if !strings.Contains(text, want) {
					t.Errorf("no %s in the answer: %s", want, text)
				}
			}
		})
	}
}
