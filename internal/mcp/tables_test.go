// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/tasks"
)

// overTable is a job over a table of the users, whose hidden username goes by the name row.
func overTable(steps, more string) string {
	return `{"job":{"version":2,"name":"Work","tables":[{"key":"people","label":"People","id":"row","columns":[
	  {"key":"row","label":"Row","name":"username"},{"key":"number","label":"Number","name":"user_id","type":"number"},{"key":"token","label":"Other","name":"about"}],
	  "from":{"system":"site","action":"list_users","list":"users"}}],"steps":[` + steps + `]` + more + `}}`
}

func eachPerson(where, title, cond string) string {
	return `{"key":"each","each":{"table":"people","where":[` + where + `],"steps":[{"key":"greet","system":"site","action":"write_post",` + cond + `"input":{"title":` + title + `}}]}}`
}

// Another name for a column does not make a hidden field one the AI tool may find out about.
func TestAHiddenColumnIsHiddenUnderAnotherName(t *testing.T) {
	const plain = `{"text":"Hello {item.number}"}`
	list := func(do string, then ...string) string {
		return `{"key":"work","list":{"table":"people",` + do + `}},` + strings.Join(append(then, eachPerson("", plain, "")), ",")
	}
	for name, pair := range map[string][2]string{
		"where": {eachPerson(`{"field":"row","is":"starts_with","value":"j"}`, plain, ""), eachPerson(`{"field":"row","is":"starts_with","value":"q"}`, plain, "")},
		"if": {eachPerson("", plain, `"if":[{"item":"row","is":"is","value":"janedoe"}],`),
			eachPerson("", plain, `"if":[{"item":"row","is":"is","value":"nobody"}],`)},
		"formula":      {eachPerson("", `{"formula":"first(item.row, 1)"}`, ""), eachPerson("", `{"formula":"string(size(item.row))"}`, "")},
		"sort":         {list(`"do":"sort","by":"row"`), list(`"do":"sort","by":"row","down":true`)},
		"filter":       {list(`"do":"filter","where":[{"field":"row","is":"contains","value":"j"}]`), list(`"do":"filter","where":[{"field":"row","is":"contains","value":"q"}]`)},
		"after a list": {list(`"do":"keep","fields":["row"]`, post(`{"formula":"first(steps.work.items[0].row, 1)"}`)), list(`"do":"keep","fields":["row"]`, post(`{"formula":"first(steps.work.items[1].row, 1)"}`))},
	} {
		cfg, _, j, _ := jobConfig(t)
		got := stepSession(t, cfg, initialize, call(2, "run_task", overTable(pair[0], "")), call(3, "run_task", overTable(pair[1], "")))
		a, b := sameAnswer(t, got[2]), sameAnswer(t, got[3])
		if a != b || !strings.Contains(a, "only the user can run it") {
			t.Errorf("%s: the answers differ:\n%s\n%s", name, a, b)
		}
		if len(j.calls) != 0 {
			t.Errorf("%s: it read %q", name, j.calls)
		}
	}
	// A field that is never given to an AI tool cannot be used under another name either.
	cfg, _, j, _ := jobConfig(t)
	job := strings.Replace(overTable(eachPerson("", `{"text":"{item.token}"}`, ""), ""), `"name":"about"`, `"name":"api_token"`, 1)
	got := stepSession(t, cfg, initialize, call(2, "run_task", job))
	if text := sameAnswer(t, got[2]); !strings.Contains(text, "is never given to an AI tool") || len(j.calls) != 0 {
		t.Errorf("a secret under another name: %s", text)
	}
}

func TestAJobGoesThroughATable(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	job := overTable(`{"key":"some","list":{"table":"people","do":"filter","where":[{"field":"number","is":"less_than","value":3}]}},`+
		strings.Replace(eachPerson("", `{"text":"Hello {item.row}"}`, ""), `"table":"people"`, `"step":"some","list":"items"`, 1),
		`,"results":{"some":["items.row","items.number"],"each":["item.row","item.number","ended"]}`)
	got := stepSession(t, cfg, initialize, call(2, "run_task", job), decide(t, st, true), call(3, "run_task", job), call(4, "read_site__read_post", `{"input":{}}`))
	if n := len(j.changes()); n != 2 {
		t.Fatalf("%d changes: %q\n%s", n, j.changes(), compactJSON(got[3]["result"]))
	}
	for id := range got {
		if text := compactJSON(got[id]["result"]); strings.Contains(text, "janedoe") || strings.Contains(text, "xk7qzp92") {
			t.Errorf("answer %v holds a hidden value: %s", id, text)
		}
	}
	text, isErr := resultText(t, got[3])
	if isErr || !strings.Contains(text, `"things":2`) || strings.Count(text, "[name 1]") != 2 {
		t.Errorf("the result: %s", text)
	}
}

func TestOnlyTheUserGivesTheRowsOfATable(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	own, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Greet the staff","systems":{"site":{"integration":"site","name":"site"}},
	 "tables":[{"key":"staff","label":"Staff","columns":[{"key":"login","label":"Login"}]}],
	 "steps":[{"key":"each","each":{"table":"staff","steps":[{"key":"post","system":"site","action":"write_post","input":{"title":{"text":"{item.login}"}}}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := cfg.Tasks.Own().Save(own)
	if err != nil {
		t.Fatal(err)
	}
	got := stepSession(t, cfg, initialize, call(2, "tasks", `{"search":"greet"}`), call(3, "run_task", `{"task":"`+tasks.PrefixOwn+saved.ID+`"}`))
	if text, _ := resultText(t, got[2]); !strings.Contains(text, `"run_by":"the user only: they give the rows of Staff"`) || !strings.Contains(text, `"columns":["Login"]`) {
		t.Errorf("the list says %s", text)
	}
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "they give the rows of Staff") || len(j.calls) != 0 {
		t.Errorf("the run says %s", text)
	}
}

// An AI tool tries rows it writes itself, which only ever checks.
func TestAnAIToolTriesSomeRows(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	save := func(doc string) string {
		own, err := contract.ParseOwnTask([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		if own, err = cfg.Tasks.Own().Save(own); err != nil {
			t.Fatal(err)
		}
		return tasks.PrefixOwn + own.ID
	}
	const head = `{"version":2,"systems":{"site":{"integration":"site","name":"site"}},`
	table := save(head + `"name":"Greet the staff","tables":[{"key":"staff","label":"Staff","columns":[{"key":"login","label":"Login","required":true},{"key":"teams","label":"Teams","type":"list"}]}],
	 "steps":[{"key":"each","each":{"table":"staff","where":[{"field":"login","is":"is_not","value":"skip"}],"steps":[
	  {"key":"sub","each":{"step":"each","list":"item.teams","steps":[{"key":"post","system":"site","action":"write_post","input":{"title":{"item":"value"}}}]}}]}}]}`)
	single := save(head + `"name":"Greet one","inputs":[{"key":"who","label":"Who","type":"text"},{"key":"teams","label":"Teams","type":"list"},{"key":"day","label":"Day","type":"date"}],
	 "steps":[{"key":"post","system":"site","action":"write_post","input":{"title":{"formula":"ask.who + ask.day + join(ask.teams, '+')"}}}]}`)
	try := func(id, rows string) string { return `{"task":"` + id + `","dry_run":true,"rows":` + rows + `}` }
	got := stepSession(t, cfg, initialize,
		call(2, "run_task", try(table, `[{"Login":"skip"},{"Login":"ana","teams":"a;b;c"},{"Login":"bo","teams":["x","y"]},{"teams":"z"}]`)),
		call(3, "run_task", strings.Replace(try(table, `[{"login":"ana","teams":""}]`), `"dry_run":true,`, "", 1)),
		call(4, "run_task", try(table, `[{"login":"[name 1]"}]`)),
		call(5, "run_task", try(single, `[{"who":"Nobody Atall","day":"2026-03-04","teams":"a;b","colour":"red"},{"who":"ana","day":"soon"}]`)),
		call(6, "run_task", try(table, `[`+strings.Repeat(`{"login":"a"},`, 20)+`{"login":"a"}]`)))
	text, isErr := resultText(t, got[2])
	if isErr || !strings.Contains(text, `"row":2,"step":"each","what":"Will`) || !strings.Contains(text, `"row":4`) || strings.Contains(text, `"row":1,`) {
		t.Errorf("rows of a table: %s", text)
	}
	if !strings.Contains(compactJSON(got[3]), "rows only tries a task") {
		t.Errorf("rows without dry_run: %s", compactJSON(got[3]))
	}
	if text, isErr = resultText(t, got[4]); !isErr || !strings.Contains(text, "a placeholder can't stand in rows") {
		t.Errorf("a placeholder: %s", text)
	}
	if text, _ = resultText(t, got[5]); !strings.Contains(text, `"columns_not_used":["colour"]`) || strings.Count(text, `"row":`) != 2 || !strings.Contains(text, `"check":`) || !strings.Contains(text, `"not_run":"day: `) {
		t.Errorf("rows of a task that asks: %s", text)
	}
	if !strings.Contains(compactJSON(got[6]), "at most 20 rows") {
		t.Errorf("too many rows: %s", compactJSON(got[6]))
	}
	if n := len(j.changes()); n != 0 {
		t.Errorf("%d changes", n)
	}
}

func TestTheFormatOfAJobSaysHowToWriteATable(t *testing.T) {
	_, rest, _ := strings.Cut(writeFormat, `"tables":[`)
	table, _, ok := strings.Cut(rest, `]. name is`)
	if !ok {
		t.Fatal("the format has no example of a table")
	}
	task := `{"version":2,"name":"Work","systems":{"site":{"integration":"site"}},"tables":[` + table + `],
	 "steps":[{"key":"some","list":{"table":"staff","do":"unique","by":"login"}}]}`
	if _, err := contract.ParseOwnTask([]byte(task)); err != nil {
		t.Errorf("%v: %s", err, task)
	}
}
