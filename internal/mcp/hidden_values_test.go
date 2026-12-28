// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	vals "github.com/InCentru/incentru/internal/values"
)

// job2 is a job of version 2: the users are read, then the steps run.
func job2(steps, more string) string {
	return `{"job":{"version":2,"name":"Work","steps":[` + listUsers + `,` + steps + `]` + more + `}}`
}

func post(title string) string {
	return `{"key":"post","system":"site","action":"write_post","input":{"title":` + title + `}}`
}

// What a job does with a hidden value would tell the AI tool about it: whether a condition held,
// how long the value is, where it comes in an order. Two jobs that differ only in what they would
// find out get the same bytes, and nothing is read for either.
func TestAJobCannotWorkOnAHiddenValue(t *testing.T) {
	cond := func(is string) string {
		return `{"key":"post","system":"site","action":"write_post","if":[{"from":{"step":"list","value":"users.username"},` + is + `}],"input":{"title":{"always":"x"}}}`
	}
	list := func(do string) string {
		return `{"key":"work","list":{"step":"list","list":"users",` + do + `}}`
	}
	for name, pair := range map[string][2]string{
		"condition is":     {cond(`"is":"is","value":"janedoe"`), cond(`"is":"is","value":"nobody"`)},
		"condition starts": {cond(`"is":"starts_with","value":"j"`), cond(`"is":"starts_with","value":"q"`)},
		"condition empty":  {cond(`"is":"empty"`), cond(`"is":"not_empty"`)},
		"length":           {post(`{"formula":"string(size(steps.list.users[0].username))"}`), post(`{"formula":"string(size(steps.list.users[1].username))"}`)},
		"first letter":     {post(`{"formula":"first(steps.list.users[0].username, 1)"}`), post(`{"formula":"first(steps.list.users[1].username, 1)"}`)},
		"compare":          {post(`{"formula":"steps.list.users[0].username == 'janedoe' ? 'a' : 'b'"}`), post(`{"formula":"steps.list.users[0].username == 'nobody' ? 'a' : 'b'"}`)},
		"capitals":         {post(`{"formula":"steps.list.users[0].username.lower() == 'janedoe' ? 'a' : 'b'"}`), post(`{"formula":"'x' in steps.list.users[0].username.split('') ? 'a' : 'b'"}`)},
		"pick in formula":  {post(`{"formula":"steps.list.users.exists(u, u.username.contains('j')) ? 'a' : 'b'"}`), post(`{"formula":"steps.list.users.exists(u, u.username.contains('q')) ? 'a' : 'b'"}`)},
		"a secret":         {post(`{"formula":"string(size(steps.list.users[0].api_token))"}`), post(`{"formula":"string(size(steps.list.users[1].api_token))"}`)},
		"list filter":      {list(`"do":"filter","where":[{"field":"username","is":"contains","value":"j"}]`), list(`"do":"filter","where":[{"field":"username","is":"contains","value":"q"}]`)},
		"list sort":        {list(`"do":"sort","by":"username"`), list(`"do":"sort","by":"username","down":true`)},
		"list sort born":   {list(`"do":"sort","by":"born"`), list(`"do":"sort","by":"born","down":true`)},
		"list total":       {list(`"do":"total","add":["username"]`), list(`"do":"total","by":"user_id","add":["username"]`)},
		"through a list": {list(`"do":"keep","fields":["username"]`) + `,` + post(`{"formula":"first(steps.work.items[0].username, 1)"}`),
			list(`"do":"keep","fields":["username"]`) + `,` + post(`{"formula":"first(steps.work.items[1].username, 1)"}`)},
		"a hidden value in a condition": {`{"key":"post","system":"site","action":"write_post","if":[{"from":{"step":"list","value":"users.registered"},"is":"is","value":"[name 1]"}],"input":{"title":{"always":"x"}}}`,
			`{"key":"post","system":"site","action":"write_post","if":[{"from":{"step":"list","value":"users.registered"},"is":"is_not","value":"[name 1]"}],"input":{"title":{"always":"x"}}}`},
	} {
		cfg, _, j, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`), func() { j.calls = nil },
			call(3, "run_task", job2(pair[0], "")), call(4, "run_task", job2(pair[1], "")),
			call(5, "run_task", strings.Replace(job2(pair[0], ""), `{"job"`, `{"dry_run":true,"job"`, 1)))
		a, b, c := sameAnswer(t, got[3]), sameAnswer(t, got[4]), sameAnswer(t, got[5])
		want := "only the user can run it"
		if name == "a secret" {
			want = "is never given to an AI tool"
		}
		if a != b || a != c || !strings.Contains(a, want) {
			t.Errorf("%s: the answers differ:\n%s\n%s\n%s", name, a, b, c)
		}
		if len(j.calls) != 0 {
			t.Errorf("%s: it read %q", name, j.calls)
		}
	}
}

// A job that runs steps for each thing in a list is the user's to run, and reads nothing before.
func TestAJobWithABlockIsTheUsers(t *testing.T) {
	for name, steps := range map[string]string{
		"several steps": `{"key":"each","each":{"step":"list","list":"users","steps":[` + post(`{"text":"{item.user_id}"}`) + `]}}`,
		"one action":    `{"key":"post","system":"site","action":"write_post","each":{"step":"list","list":"users"},"input":{"title":{"item":"user_id"}}}`,
	} {
		cfg, _, j, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "run_task", job2(steps, "")), call(3, "run_task", strings.Replace(job2(steps, ""), `{"job"`, `{"dry_run":true,"job"`, 1)))
		for _, n := range []float64{2, 3} {
			if a := sameAnswer(t, got[n]); !strings.Contains(a, "only the user can run it") || !strings.Contains(a, "Nothing was read") {
				t.Errorf("%s: %s", name, a)
			}
		}
		if len(j.calls) != 0 {
			t.Errorf("%s: it read %q", name, j.calls)
		}
	}
}

// Passing a hidden value on whole, alone or put together with others, is allowed. What comes out
// is hidden: the AI tool gets a placeholder for it wherever it comes back.
func TestAJobPassesAHiddenValueOnWhole(t *testing.T) {
	for title, want := range map[string]string{
		`{"text":"Hello {steps.keep.items.username}!"}`:                         "Hello janedoe!",
		`{"formula":"'Hello ' + steps.list.users[0].username"}`:                 "Hello janedoe",
		`{"formula":"steps.keep.items[0].username + steps.keep.items[0].born"}`: "janedoe1987-04-02",
	} {
		cfg, st, j, _ := jobConfig(t)
		j.users = j.users[:1]
		job := job2(`{"key":"keep","list":{"step":"list","list":"users","do":"keep","fields":["username","born"]}},`+post(title)+`,
		 {"key":"back","system":"site","action":"read_post"}`, `,"results":{"post":[],"keep":[],"back":["title"]}`)
		got := stepSession(t, cfg, initialize, call(2, "run_task", job), func() {
			for _, a := range mustList(t, st) {
				if raw := compactJSON(a); strings.Contains(raw, "Hello janedoe") && !strings.Contains(raw, "[") {
					t.Errorf("the approval as the AI tool's log has it: %s", raw)
				}
			}
		}, decide(t, st, true), call(3, "run_task", job), call(4, "read_site__read_post", `{"input":{}}`))
		if j.title != want {
			t.Fatalf("%s: the post is called %v: %s", title, j.title, compactJSON(got[3]["result"]))
		}
		for id := range got {
			if text := compactJSON(got[id]["result"]); strings.Contains(text, "janedoe") || strings.Contains(text, "1987") {
				t.Errorf("%s: answer %v: %s", title, id, text)
			}
		}
		if text := compactJSON(got[3]["result"]); !strings.Contains(text, "[name 1]") || !strings.Contains(text, `count`) {
			t.Errorf("%s: %s", title, text)
		}
	}
}

func TestAJobWorksOnWhatTheAIToolSees(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	job := job2(`{"key":"old","list":{"step":"list","list":"users","do":"filter","where":[{"field":"registered","is":"older_than_days","value":30}]}},
	 {"key":"last","list":{"step":"old","list":"items","do":"sort","by":"registered","down":true}},
	 {"key":"names","list":{"step":"list","list":"users","do":"group","by":"username"}},
	 {"key":"post","system":"site","action":"write_post","if":[{"from":{"step":"old","value":"items"},"is":"not_empty"}],
	  "input":{"title":{"formula":"string(steps.old.count) + ' old, last ' + string(steps.last.items[0].user_id) + ', ' + first(steps.last.items[0].registered, 4) + ' ' + string(size(steps.list.users)) + ' ' + steps.list.users.map(u, string(u.user_id)).join('+')"}}}`,
		`,"results":{"last":["items.user_id"],"names":["count"],"post":["title"]}`)
	got := stepSession(t, cfg, initialize, call(2, "run_task", job), decide(t, st, true), call(3, "run_task", job))
	text, isErr := resultText(t, got[3])
	if isErr || j.title != "2 old, last 2, 2020 3 1+2+3" || !strings.Contains(text, "2 old, last 2") || strings.Contains(text, "janedoe") {
		t.Fatalf("%v: %s", j.title, text)
	}
}

// An answer given as a placeholder is hidden for that call, so a task that judges it or cuts it
// is for the user, before anything is read.
func TestAHiddenAnswerIsNotJudged(t *testing.T) {
	for name, step := range map[string]string{
		"if":      `{"key":"post","system":"site","action":"write_post","if":[{"ask":"who","is":"starts_with","value":"j"}],"input":{"title":{"always":"x"}}}`,
		"formula": post(`{"formula":"first(ask.who, 1)"}`),
	} {
		cfg, _, j, _ := jobConfig(t)
		task, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Judge","systems":{"site":{"integration":"site","name":"site"}},
		 "inputs":[{"key":"who","label":"Who","type":"text"}],"steps":[` + step + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		task.ID = "judge"
		if _, err := cfg.Tasks.Own().Save(task); err != nil {
			t.Fatal(err)
		}
		got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`), func() { j.calls = nil },
			call(3, "run_task", `{"task":"own:judge","inputs":{"who":"[name 1]"}}`), call(4, "run_task", `{"task":"own:judge","inputs":{"who":"[name 2]"},"dry_run":true}`),
			call(5, "run_task", `{"task":"own:judge","inputs":{"who":"plain"},"dry_run":true}`))
		if a, b := sameAnswer(t, got[3]), sameAnswer(t, got[4]); a != b || !strings.Contains(a, "only the user can run it") || len(j.calls) != 0 {
			t.Errorf("%s: %s\n%s\n%q", name, a, b, j.calls)
		}
		if c := sameAnswer(t, got[5]); strings.Contains(c, "only the user") {
			t.Errorf("%s: with an answer it knows: %s", name, c)
		}
	}
}

func TestASavedTasksListsComeWithPlaceholders(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	task, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Tell","systems":{"site":{"integration":"site","name":"site"}},"steps":[` + listUsers + `,
	 {"key":"names","list":{"step":"list","list":"users","do":"keep","fields":["username"]}},` + post(`{"formula":"'Hi ' + steps.names.items[0].username"}`) + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	task.ID = "tell"
	if _, err := cfg.Tasks.Own().Save(task); err != nil {
		t.Fatal(err)
	}
	got := stepSession(t, cfg, initialize, call(2, "run_task", `{"task":"own:tell","dry_run":true}`), call(3, "run_task", `{"task":"own:tell"}`), func() {
		for _, c := range mustList(t, st) {
			if c.State == approval.Pending {
				decide(t, st, true)()
			}
		}
	}, call(4, "run_task", `{"task":"own:tell"}`))
	for id, r := range got {
		if text := compactJSON(r["result"]); strings.Contains(text, "janedoe") || strings.Contains(text, "maria") {
			t.Errorf("answer %v: %s", id, text)
		}
	}
	if text := compactJSON(got[2]["result"]); !strings.Contains(text, `\"count\":3`) || !strings.Contains(text, "[name 3]") {
		t.Errorf("the check: %s", text)
	}
	if j.title != "Hi janedoe" {
		t.Errorf("the post is called %v", j.title)
	}
}

func TestPlaceholdersInTextsAndFormulas(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	job := `{"job":{"version":2,"steps":[` + post(`{"text":"For [name 1]"}`) + `]}}`
	got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`), call(3, "run_task", job), decide(t, st, true), call(4, "run_task", job),
		call(5, "run_task", `{"job":{"version":2,"steps":[`+post(`{"formula":"'For ' + '[name 1]'"}`)+`]}}`),
		call(6, "read_site__read_post", `{"input":{}}`))
	if j.title != "For janedoe" {
		t.Fatalf("the post is called %v: %s", j.title, compactJSON(got[4]["result"]))
	}
	if text := compactJSON(got[5]); !strings.Contains(text, "a formula cannot hold a placeholder") {
		t.Errorf("a formula: %s", text)
	}
	if text := compactJSON(got[6]); strings.Contains(text, "janedoe") {
		t.Errorf("read back: %s", text)
	}
}

func TestAJobCarriesWorkedOutValuesOnlyWhereAFlowAllows(t *testing.T) {
	for _, title := range []string{`{"text":"Hi {steps.list.users.username}"}`, `{"formula":"steps.list.users[0].username"}`,
		`{"formula":"capital(steps.keep.items[0].username)"}`} {
		cfg, _, j, _ := jobConfig(t)
		j.users = j.users[:1]
		job := job2(`{"key":"keep","list":{"step":"list","list":"users","do":"unique","by":"username"}},`+strings.Replace(post(title), `"system":"site"`, `"system":"shop"`, 1), "")
		got := stepSession(t, cfg, initialize, call(2, "run_task", job))
		if text := compactJSON(got[2]["result"]); !strings.Contains(text, "did not run") || strings.Contains(text, "janedoe") || len(j.calls) != 0 {
			t.Errorf("%s: %s, calls %q", title, text, j.calls)
		}
	}
}

func TestAJobsErrorsHoldNoWorkedOutValue(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	j.users, j.fail = j.users[:1], "write_post"
	job := job2(post(`{"text":"Hi {steps.list.users.username}"}`), "")
	got := stepSession(t, cfg, initialize, call(2, "run_task", job), decide(t, st, true), call(3, "run_task", job))
	if text := compactJSON(got[3]["result"]); strings.Contains(text, "janedoe") || !strings.Contains(text, "failed") {
		t.Errorf("%s", text)
	}
}

func TestAnLDAPFilterOverAHiddenValue(t *testing.T) {
	for text, want := range map[string]bool{
		"(&(objectClass=person)(uid={steps.list.users.username}))": false, "(uid={steps.list.users.username}*)": true,
		"(|(uid={steps.list.users.username})(cn=a))": true, "(!(uid={steps.list.users.username}))": true, "(uid>={steps.list.users.username})": true,
		"(uid:dn:={steps.list.users.username})": true,
	} {
		v := contract.OwnValue{Text: text}
		parts, err := vals.ParseText(v.Text)
		if err != nil || comparesPart(parts) != want {
			t.Errorf("%s: %v, %v", text, comparesPart(parts), err)
		}
	}
}

func mustList(t *testing.T, st *approval.Store) []approval.Change {
	t.Helper()
	list, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	return list
}
