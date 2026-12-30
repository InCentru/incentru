// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"
)

const (
	// aboutSide are the users of the site. What one of them says about themselves is a name the
	// session hides. guessSide is the row the AI tool makes up, with its guess at that name.
	aboutSide = `{"step":"list","list":"users",BY}`
	guessSide = `{"table":"staff",BY}`
)

// guessJob is a job over one made-up row, with a guess in it.
func guessJob(steps, more string) string {
	return `{"dry_run":true,"rows":[{"number":2,"guess":"GUESS"}],"job":{"version":2,"name":"Compare",
	  "tables":[{"key":"staff","label":"Staff","columns":[{"key":"number","label":"Number","type":"number"},{"key":"guess","label":"Guess"}]}],
	  "steps":[` + listUsers + `,` + steps + `]` + more + `}}`
}

func diffOf(first, second, more string) string {
	return `{"key":"diff","list":{"do":"compare","first":` + first + `,"second":` + second + more + `}}`
}

func matchedBy(side, by string) string { return strings.Replace(side, "BY", by, 1) }

// sameForGuesses runs the job with a right and with a wrong guess at the name in the field about,
// and gives the answer, which has to be the same for both.
func sameForGuesses(t *testing.T, job, text string) string {
	t.Helper()
	return sameBeside(t, job, "one", text)
}

// sameBeside is sameForGuesses with what the first user says about themselves.
func sameBeside(t *testing.T, job, first, text string) string {
	t.Helper()
	run := func(guess string) string {
		cfg, _, j, _ := jobConfig(t)
		for i, about := range []string{first, strings.ReplaceAll(strings.TrimPrefix(text, `\u0000`), "GUESS", "janedoe"), "three"} {
			j.users[i].(map[string]any)["about"] = about
		}
		got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`), call(3, "run_task", strings.ReplaceAll(job, "GUESS", strings.ReplaceAll(text, "GUESS", guess))))
		if seen := compactJSON(got[2]); strings.Contains(seen, "janedoe") || !strings.Contains(seen, "[name 1]") {
			t.Fatalf("the name is not hidden: %s", seen)
		}
		if n := len(j.changes()); n != 0 {
			t.Errorf("it changed something: %q", j.changes())
		}
		// The answer has the rows the AI tool gave, and so the guess itself.
		if got[3]["error"] != nil {
			t.Fatalf("the job was refused: %s", compactJSON(got[3]["error"]))
		}
		return strings.ReplaceAll(sameAnswer(t, got[3]), guess, "GUESS")
	}
	right, wrong := run("janedoe"), run("nobody")
	if right != wrong {
		t.Fatalf("the answers differ:\nright %s\nwrong %s", right, wrong)
	}
	return right
}

func TestAComparisonConfirmsNoGuessOfMadeUpRows(t *testing.T) {
	const fields = `,"fields":[{"first":"about","second":"guess"}]`
	about, guess := matchedBy(aboutSide, `"by":"about"`), matchedBy(guessSide, `"by":"guess"`)
	for title, c := range map[string]struct{ first, second, more, text, want string }{
		"by the field":             {about, guess, "", "GUESS", `\"apart\":1,`},
		"the other way":            {guess, about, "", "GUESS", `\"apart\":1,`},
		"inside a longer text":     {about, guess, "", "call GUESS", `\"apart\":1,`},
		"with an odd character":    {about, guess, "", `\u0000GUESS`, `\"apart\":1,`},
		"by a formula":             {matchedBy(aboutSide, `"formula":"'x' + item.about"`), matchedBy(guessSide, `"formula":"'x' + item.guess"`), "", "GUESS", `\"apart\":1,`},
		"a field of matched rows":  {matchedBy(aboutSide, `"by":"user_id"`), matchedBy(guessSide, `"by":"number"`), fields, "GUESS", `\"apart\":2,`},
		"a longer text in a field": {matchedBy(aboutSide, `"by":"user_id"`), matchedBy(guessSide, `"by":"number"`), fields, "call GUESS", `\"apart\":2,`},
	} {
		t.Run(title, func(t *testing.T) {
			text := sameForGuesses(t, guessJob(diffOf(c.first, c.second, c.more), ""), c.text)
			if !strings.Contains(text, c.want) || !strings.Contains(text, `\"same\":0`) || !strings.Contains(text, `\"different\":0`) {
				t.Errorf("the answer: %s", text)
			}
		})
	}
}

// What a comparison is not sure of is not taken away, and why says nothing of the guess either.
func TestNothingIsRemovedForAHiddenNameInAReadableField(t *testing.T) {
	remove := func(list, field string) string {
		return `,{"key":"gone","each":{"step":"diff","list":"` + list + `","steps":[{"key":"out","system":"site","action":"remove_user","input":{"user_id":{"text":"{item.` + field + `}"}}}]}}`
	}
	about, guess := matchedBy(aboutSide, `"by":"about"`), matchedBy(guessSide, `"by":"guess"`)
	const stops = `,"stop_if":[{"more_than":10,"of":"removed"}]`
	for title, steps := range map[string]string{
		"only in the second": diffOf(about, guess, "") + remove("only_second", "number"),
		"only in the first":  diffOf(guess, about, "") + remove("only_first", "number"),
	} {
		t.Run(title, func(t *testing.T) {
			if text := sameForGuesses(t, guessJob(steps, stops), "GUESS"); !strings.Contains(text, "cannot see what they are matched by") || !strings.Contains(text, "nothing is taken away") {
				t.Errorf("the answer: %s", text)
			}
		})
	}
}

func TestALookupConfirmsNoGuessInAReadableField(t *testing.T) {
	const (
		change = `,{"key":"gone","each":{"step":"with","list":"items","where":[{"field":"match","is":"empty"}],"steps":[{"key":"out","system":"site","action":"remove_user","input":{"user_id":{"text":"{item.FIELD}"}}}]}}`
		why    = "is hidden from the AI tool in only one of the two lists"
	)
	for title, c := range map[string]struct{ look, field string }{
		"made-up rows in the users": {`{"key":"with","list":{"table":"staff","do":"lookup","by":"guess","in":{"step":"list","list":"users","by":"about"}}}`, "number"},
		"the users in made-up rows": {`{"key":"with","list":{"step":"list","list":"users","do":"lookup","by":"about","in":{"table":"staff","by":"guess"}}}`, "user_id"},
	} {
		t.Run(title, func(t *testing.T) {
			text := sameForGuesses(t, guessJob(c.look, ""), "GUESS")
			if !strings.Contains(text, why) || !strings.Contains(text, `\"count\":`) || strings.Contains(text, `\"match\":{`) {
				t.Errorf("a task that reads: %s", text)
			}
			if text = sameForGuesses(t, guessJob(c.look+strings.Replace(change, "FIELD", c.field, 1), ""), "GUESS"); !strings.Contains(text, why) {
				t.Errorf("a task that changes something: %s", text)
			}
		})
	}
}
