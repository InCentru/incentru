// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/tasks"
)

// filterTasks are tasks with a filter of their own: over what is hidden by default (username), over
// what is not (registered), and by a whole value.
const filterTasks = `,"tasks":[
 {"key":"spam","title":"Find spam accounts","description":"List the accounts and remove them.","family":"website",
  "inputs":[{"key":"since","label":"Signed up since","type":"text"},{"key":"contains","label":"Username contains","type":"text"}],
  "steps":[{"key":"find","title":"Find the accounts","action":"list_users"},
   {"key":"remove","title":"Remove them","action":"remove_user","when":"steps.find.ok",
    "each":"steps.find.out.users.filter(u, u.registered >= input.since && (input.contains == '' || u.username.contains(input.contains)))",
    "input":{"user_id":"string(item.user_id)"}}]},
 {"key":"remove_one","title":"Remove one account","description":"Remove the account with a username.","family":"website",
  "inputs":[{"key":"username","label":"Username","type":"text","required":true}],
  "steps":[{"key":"find","title":"Find the account","action":"list_users"},
   {"key":"remove","title":"Remove it","action":"remove_user","when":"steps.find.ok",
    "each":"steps.find.out.users.filter(u, u.username == input.username)","input":{"user_id":"string(item.user_id)"}}]},
 {"key":"must","title":"Remove by a word","description":"Remove the accounts with a word.","family":"website",
  "inputs":[{"key":"word","label":"Word","type":"text","required":true}],
  "steps":[{"key":"find","title":"Find the accounts","action":"list_users"},
   {"key":"remove","title":"Remove them","action":"remove_user","when":"steps.find.ok",
    "each":"steps.find.out.users.filter(u, u.username.contains(input.word))","input":{"user_id":"string(item.user_id)"}}]}]}`

func filterConfig(t *testing.T) (Config, *jobSite) {
	t.Helper()
	cfg, _, j, _ := jobConfig(t)
	m, err := contract.Parse([]byte(strings.TrimSuffix(jobModule, "}") + filterTasks))
	if err != nil {
		t.Fatal(err)
	}
	j.m = m
	return cfg, j
}

func runArgs(task, inputs, more string) string {
	return fmt.Sprintf(`{"task":%q,"inputs":%s%s}`, task, inputs, more)
}

const dry = `,"dry_run":true`

// A task's own filter over a hidden field would tell the AI tool about it by what the task finds.
// The answer is the same for every text, and nothing is read.
func TestATaskCannotTellAHiddenValueByItsOwnFilter(t *testing.T) {
	for _, rule := range []string{"", masking.Hints} {
		cfg, j := filterConfig(t)
		if rule != "" {
			cfg.Masking.Exceptions = append(cfg.Masking.Exceptions, masking.Exception{Field: "username", Rule: rule})
		}
		var want string
		for _, id := range []string{"task:site:spam", "task:shop:spam"} {
			want = ""
			for _, text := range []string{"jane", "qqqq", "j", " a", "[name 1]"} {
				for _, more := range []string{"", dry} {
					got := session(t, cfg, initialize, call(2, "run_task", runArgs(id, fmt.Sprintf(`{"contains":%q}`, text), more)))
					answer := sameAnswer(t, got[2])
					if want == "" {
						want = answer
					}
					if answer != want || !strings.Contains(answer, "only the user can give it") || !strings.Contains(answer, "`contains` picks by username") {
						t.Errorf("%s %q%s: %s\nwant %s", id, text, more, answer, want)
					}
				}
			}
		}
		if len(j.calls) != 0 {
			t.Errorf("it read %q", j.calls)
		}
	}
}

func TestATaskRunsWithoutItsHiddenFilter(t *testing.T) {
	cfg, j := filterConfig(t)
	for inputs, items := range map[string]int{`{}`: 3, `{"contains":""}`: 3, `{"contains":"  "}`: 3, `{"since":"2099-01-01"}`: 1} {
		j.calls = nil
		got := session(t, cfg, initialize, call(2, "run_task", runArgs("task:site:spam", inputs, dry)))
		text, isErr := resultText(t, got[2])
		if n := strings.Count(text, `"input":{"user_id"`); isErr || n != items || len(j.calls) == 0 {
			t.Errorf("%s: %d items, want %d: %s", inputs, n, items, text)
		}
	}
}

// Where the user lets the AI tool see the field, it can filter by it.
func TestATaskFiltersByAFieldTheAIToolSees(t *testing.T) {
	cfg, _ := filterConfig(t)
	cfg.Masking.Exceptions = append(cfg.Masking.Exceptions, masking.Exception{Field: "username", Rule: masking.Real})
	got := session(t, cfg, initialize, call(2, "run_task", runArgs("task:site:spam", `{"contains":"jane"}`, dry)), call(3, "tasks", `{"search":"spam"}`))
	if text, isErr := resultText(t, got[2]); isErr || strings.Count(text, `"input":{"user_id"`) != 1 {
		t.Errorf("the filter: %s", text)
	}
	if text, _ := resultText(t, got[3]); strings.Contains(text, "only_the_user_fills_in") || !strings.Contains(text, `"contains"`) {
		t.Errorf("the list: %s", text)
	}
}

// One system can hide what another shows: only the systems of the call count.
func TestAHiddenFilterCountsOnTheSystemsOfTheCall(t *testing.T) {
	cfg, j := filterConfig(t)
	cfg.Masking.Exceptions = append(cfg.Masking.Exceptions, masking.Exception{Field: "username", Conn: "c2", Rule: masking.Real})
	got := session(t, cfg, initialize, call(2, "tasks", `{"search":"spam"}`),
		call(3, "run_task", runArgs("every:site:spam", `{"contains":"jane"}`, dry)))
	list, _ := resultText(t, got[2])
	if !strings.Contains(list, "every:site:spam") || !strings.Contains(list, "Only the user can give it on site, where") {
		t.Errorf("the list: %s", list)
	}
	if text := sameAnswer(t, got[3]); !strings.Contains(text, "only the user can give it") || len(j.calls) != 0 {
		t.Errorf("on both: %s, read %q", text, j.calls)
	}
	got = session(t, cfg, initialize, call(2, "run_task", runArgs("every:site:spam", `{"contains":"jane"}`, dry+`,"systems":["shop"]`)))
	if text, isErr := resultText(t, got[2]); isErr || strings.Count(text, `"input":{"user_id"`) != 1 {
		t.Errorf("on the one that shows it: %s", text)
	}
	if slices.ContainsFunc(j.calls, func(c string) bool { return strings.HasPrefix(c, "site ") }) {
		t.Errorf("it read %q", j.calls)
	}
}

// A whole value says no more than a search for it does.
func TestATaskTakesAWholeHiddenValue(t *testing.T) {
	cfg, _ := filterConfig(t)
	got := session(t, cfg, initialize, call(2, "run_task", runArgs("task:site:remove_one", `{"username":"janedoe"}`, dry)))
	if text, isErr := resultText(t, got[2]); isErr || strings.Count(text, `"input":{"user_id"`) != 1 {
		t.Errorf("%s", text)
	}
}

func TestTheListSaysWhichFiltersAreTheUsers(t *testing.T) {
	cfg, _ := filterConfig(t)
	got := session(t, cfg, initialize, call(2, "tasks", `{"search":"spam"}`), call(3, "tasks", `{"search":"word"}`))
	text, _ := resultText(t, got[2])
	if !strings.Contains(text, `"only_the_user_fills_in":["contains"]`) || strings.Contains(text, `"contains":{`) || !strings.Contains(text, `"since":{`) || strings.Contains(text, "run_by") {
		t.Errorf("an optional filter: %s", text)
	}
	if text, _ = resultText(t, got[3]); !strings.Contains(text, `"only_the_user_fills_in":["word"]`) || !strings.Contains(text, `"run_by":"the user only: it needs`) {
		t.Errorf("a required one: %s", text)
	}
}

// A job, or a task a person saved, is no way around it, however the word gets in.
func TestAJobCannotFillInAHiddenFilter(t *testing.T) {
	step := func(input, more string) string {
		return `{"key":"spam","system":"site","task":"spam"` + more + `,"input":{"contains":` + input + `}}`
	}
	ask := `"inputs":[{"key":"word","label":"Word","type":"text"%s}],`
	cases := map[string][2]string{ // the job, and the inputs given
		"always":           {`"steps":[` + step(`{"always":"WORD"}`, "") + `]`, `{}`},
		"ask":              {fmt.Sprintf(ask, "") + `"steps":[` + step(`{"ask":"word"}`, "") + `]`, `{"word":"WORD"}`},
		"ask with default": {fmt.Sprintf(ask, `,"default":"WORD"`) + `"steps":[` + step(`{"ask":"word"}`, "") + `]`, `{}`},
		"from":             {`"steps":[{"key":"post","system":"site","action":"read_post"},` + step(`{"from":{"step":"post","value":"title","take":"first"}}`, "") + `]`, `{}`},
	}
	for name, c := range cases {
		var answers []string
		for _, word := range []string{"jane", "qqqq"} {
			cfg, j := filterConfig(t)
			job := strings.ReplaceAll(`{"job":{"name":"Spam",`+c[0]+`},"inputs":`+c[1]+`,"dry_run":true}`, "WORD", word)
			got := session(t, cfg, initialize, call(2, "run_task", job))
			answers = append(answers, sameAnswer(t, got[2]))
			if len(j.calls) != 0 {
				t.Errorf("%s: it read %q", name, j.calls)
			}
		}
		if answers[0] != answers[1] || !strings.Contains(answers[0], "only the user can") {
			t.Errorf("%s:\n%s\n%s", name, answers[0], answers[1])
		}
	}

	// The same question left empty runs, and so does a job without the filter.
	cfg, j := filterConfig(t)
	got := session(t, cfg, initialize,
		call(2, "run_task", `{"job":{"name":"Spam",`+cases["ask"][0]+`},"dry_run":true}`),
		call(3, "run_task", `{"job":{"name":"Spam","steps":[{"key":"spam","system":"site","task":"spam"}]},"dry_run":true}`))
	for id := 2.0; id < 4; id++ {
		if text, isErr := resultText(t, got[id]); isErr || strings.Contains(text, "only the user") {
			t.Errorf("without a word: %s", text)
		}
	}
	if len(j.calls) == 0 {
		t.Error("nothing ran")
	}
}

// An object compared as a whole can hold more than its action describes, so it is hidden unless
// everything is shown.
func TestAFilterOverAWholeObjectIsHidden(t *testing.T) {
	cfg, _ := filterConfig(t)
	cfg.Masking.Exceptions = append(cfg.Masking.Exceptions, masking.Exception{Field: "title", Rule: masking.Real})
	leaf := tasks.Filter{Conn: tasks.Conn{Connection: local.Connection{ID: "c1"}}, Field: "title", Paths: []tasks.Output{{Path: "posts.title"}}}
	whole := leaf
	whole.Field = "posts"
	s := &server{cfg: cfg}
	if s.filterHidden(leaf) || !s.filterHidden(whole) {
		t.Errorf("the field %v, the object %v", s.filterHidden(leaf), s.filterHidden(whole))
	}
	s.cfg.Masking = masking.Settings{Level: masking.Real}
	if s.filterHidden(whole) {
		t.Error("hidden with everything shown")
	}
}
