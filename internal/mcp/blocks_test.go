// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	vals "github.com/InCentru/incentru/internal/values"
)

func each2(steps, more string) string {
	return `{"key":"each","each":{"step":"list","list":"users"` + more + `,"steps":[` + steps + `]}}`
}

func inPost(title, more string) string {
	return `{"key":"post","system":"site","action":"write_post"` + more + `,"input":{"title":` + title + `}}`
}

// What the steps for each thing do with a hidden value would tell the AI tool about it thing by
// thing. Two jobs that differ only in what they would find out get the same answer, and nothing is
// read for either.
func TestStepsInAListCannotWorkOnAHiddenValue(t *testing.T) {
	id := `{"text":"{item.user_id}"}`
	cond := func(is string) string { return each2(inPost(id, `,"if":[{"item":"username",`+is+`}]`), "") }
	formula := func(f string) string { return each2(inPost(`{"formula":"`+f+`"}`, ""), "") }
	for name, pair := range map[string][2]string{
		"condition":        {cond(`"is":"is","value":"janedoe"`), cond(`"is":"is","value":"nobody"`)},
		"condition starts": {cond(`"is":"starts_with","value":"j"`), cond(`"is":"starts_with","value":"q"`)},
		"condition empty":  {cond(`"is":"empty"`), cond(`"is":"not_empty"`)},
		"length":           {formula(`string(size(item.username))`), formula(`string(size(item.username) + 1)`)},
		"first letter":     {formula(`first(item.username, 1)`), formula(`first(item.username, 2)`)},
		"compare":          {formula(`item.username == 'janedoe' ? 'a' : 'b'`), formula(`item.username == 'nobody' ? 'a' : 'b'`)},
		"where":            {each2(inPost(id, ""), `,"where":[{"field":"username","is":"starts_with","value":"j"}]`), each2(inPost(id, ""), `,"where":[{"field":"username","is":"starts_with","value":"q"}]`)},
		"through the thing in hand": {
			each2(`{"key":"again","list":{"step":"list","list":"users","do":"filter","where":[{"field":"username","is":"contains","value":"j"}]}},`+inPost(id, ""), ""),
			each2(`{"key":"again","list":{"step":"list","list":"users","do":"filter","where":[{"field":"username","is":"contains","value":"q"}]}},`+inPost(id, ""), "")},
		"after the list": {
			each2(inPost(id, ""), "") + `,{"key":"some","list":{"step":"each","do":"filter","where":[{"field":"item.username","is":"contains","value":"j"}]}}`,
			each2(inPost(id, ""), "") + `,{"key":"some","list":{"step":"each","do":"filter","where":[{"field":"item.username","is":"contains","value":"q"}]}}`},
		"one action": {
			`{"key":"post","system":"site","action":"write_post","each":{"step":"list","list":"users"},"input":{"title":{"formula":"first(item.username, 1)"}}}`,
			`{"key":"post","system":"site","action":"write_post","each":{"step":"list","list":"users"},"input":{"title":{"formula":"first(item.username, 2)"}}}`},
	} {
		cfg, _, j, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{"input":{}}`), func() { j.calls = nil },
			call(3, "run_task", job2(pair[0], "")), call(4, "run_task", job2(pair[1], "")),
			call(5, "run_task", strings.Replace(job2(pair[0], ""), `{"job"`, `{"dry_run":true,"job"`, 1)))
		a, b, c := sameAnswer(t, got[3]), sameAnswer(t, got[4]), sameAnswer(t, got[5])
		if a != b || a != c || !strings.Contains(a, "only the user can run it") {
			t.Errorf("%s: the answers differ:\n%s\n%s\n%s", name, a, b, c)
		}
		if len(j.calls) != 0 {
			t.Errorf("%s: it read %q", name, j.calls)
		}
	}
}

func TestAFieldThatIsNeverGivenIsNotUsedInAList(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	got := stepSession(t, cfg, initialize, call(2, "run_task", job2(each2(inPost(`{"item":"api_token"}`, ""), ""), "")),
		call(3, "run_task", job2(each2(inPost(`{"text":"x {item.api_token}"}`, ""), ""), "")))
	for _, n := range []float64{2, 3} {
		if a := sameAnswer(t, got[n]); !strings.Contains(a, "never given to an AI tool") || len(j.calls) != 0 {
			t.Errorf("%s, read %q", a, j.calls)
		}
	}
}

// A hidden value can be passed on whole for each thing. The approval holds counts, the AI tool gets
// placeholders, and a thing is checked once for both calls.
func TestAJobGoesThroughAList(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	job := job2(each2(`{"key":"see","system":"site","action":"read_post"},`+inPost(`{"text":"Hello {item.username}"}`, ""), "")+`,
	 {"key":"made","list":{"step":"each","do":"total","by":"ended"}}`, `,"results":{"each":["item.user_id","item.username","ended"],"made":[]}`)
	got := stepSession(t, cfg, initialize, call(2, "run_task", job), func() {
		list := mustList(t, st)
		if len(list) != 1 || len(list[0].Things) != 1 || list[0].Things[0].Of != 3 || list[0].Things[0].Digest == "" || len(list[0].Things[0].Counts) == 0 {
			t.Fatalf("the approval: %+v", list)
		}
		if raw := compactJSON(list[0]); strings.Contains(raw, "janedoe") || strings.Contains(raw, "Hello") {
			t.Errorf("the approval holds the things: %s", raw)
		}
	}, decide(t, st, true), call(3, "run_task", job), call(4, "read_site__read_post", `{"input":{}}`))
	reads := 0
	for _, c := range j.calls {
		if strings.Contains(c, "list_users") {
			reads++
		}
	}
	if reads != 1 {
		t.Errorf("the list was read %d times: %q", reads, j.calls)
	}
	if n := len(j.changes()); n != 3 {
		t.Fatalf("%d changes: %q\n%s", n, j.changes(), compactJSON(got[3]["result"]))
	}
	for id := range got {
		if text := compactJSON(got[id]["result"]); strings.Contains(text, "janedoe") || strings.Contains(text, "maria.pop") {
			t.Errorf("answer %v holds a hidden value: %s", id, text)
		}
	}
	text, isErr := resultText(t, got[3])
	if isErr || !strings.Contains(text, `"things":3`) || !strings.Contains(text, `"item.user_id":"1"`) && !strings.Contains(text, `"item.user_id":1`) || !strings.Contains(text, "[name 1]") {
		t.Errorf("the result: %s", text)
	}
}

func TestALongCheckGoesOnInTheNextCall(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	cfg.TaskWait = time.Nanosecond
	job := strings.Replace(job2(each2(inPost(`{"text":"{item.user_id}"}`, ""), ""), ""), `{"job"`, `{"dry_run":true,"job"`, 1)
	got := stepSession(t, cfg, initialize, call(2, "run_task", job), func() { time.Sleep(300 * time.Millisecond) }, call(3, "run_task", job))
	if text, isErr := resultText(t, got[2]); isErr || !strings.Contains(text, `"state":"checking"`) || !strings.Contains(text, "Nothing was changed") {
		t.Fatalf("while it checks: %s", text)
	}
	if text, isErr := resultText(t, got[3]); isErr || !strings.Contains(text, `"things":3`) {
		t.Fatalf("after: %s", text)
	}
	if len(j.changes()) != 0 {
		t.Errorf("a dry run changed %q", j.changes())
	}
}

// A thing that can't be done is told with a reason that holds no value.
func TestWhyAThingFailedHoldsNoValue(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	j.users[1].(map[string]any)["username"] = ""
	job := strings.Replace(job2(each2(inPost(`{"item":"username"}`, ""), ""), ""), `{"job"`, `{"dry_run":true,"job"`, 1)
	got := stepSession(t, cfg, initialize, call(2, "run_task", job))
	text, isErr := resultText(t, got[2])
	if isErr || strings.Contains(text, "janedoe") || !strings.Contains(text, `"wrong":1`) || !strings.Contains(text, "There is nothing for") {
		t.Errorf("%s", text)
	}
}

// The example an AI tool is given is a job that can be read.
func TestTheExampleOfVersion2IsAJob(t *testing.T) {
	var job map[string]any
	if err := json.Unmarshal([]byte(writeExample), &job); err != nil {
		t.Fatal(err)
	}
	delete(job, "results")
	task, err := contract.ReadOwnTask([]byte(compactJSON(job)))
	if err != nil {
		t.Fatal(err)
	}
	if task.Version != 2 {
		t.Errorf("version %d", task.Version)
	}
	for _, name := range []string{"lower", "upper", "capital", "plain", "trim", "first", "last", "part", "split", "join", "replace", "number", "day"} {
		if !strings.Contains(writeFormat, name) {
			t.Errorf("the format does not name %s", name)
		}
	}
	for _, do := range contract.OwnListWords {
		if !strings.Contains(writeFormat, do+" (") {
			t.Errorf("the format does not explain %s", do)
		}
	}
}

func TestTheFormatOfAJobNamesFormulasFunctions(t *testing.T) {
	_, list, _ := strings.Cut(writeFormat, "is CEL over item, steps, ask and today, with ")
	list, _, _ = strings.Cut(list, ".\n")
	named := regexp.MustCompile(`\([^)]*\)`).ReplaceAllString(list, "")
	for _, name := range strings.FieldsFunc(named, func(r rune) bool { return r == ',' || r == ' ' }) {
		if name == "and" {
			continue
		}
		var err error
		for _, args := range []string{"item.a", "item.a, 1", "item.a, 1, 2"} {
			if _, err = vals.ParseFormula(name + "(" + args + ")"); err == nil {
				break
			}
		}
		if err != nil {
			t.Errorf("the format names %s: %v", name, err)
		}
	}
}
