// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"strings"
	"testing"
)

func TestATaskWithTablesIsChecked(t *testing.T) {
	const (
		staff = `{"key":"staff","label":"Staff","id":"login","columns":[{"key":"login","label":"Login","required":true},{"key":"start","label":"Start","type":"date"}],
		  "from":{"system":"hr","action":"people","list":"people","input":{"since":{"text":"{ask.since}"}}}}`
		each = `{"key":"each","each":{"table":"staff","steps":[{"key":"make","system":"hr","action":"make","input":{"login":{"item":"login"}}}]}}`
		asks = `{"key":"since","label":"Since","type":"text"}`
	)
	task := func(tables, steps string) string {
		return `{"version":2,"name":"People","systems":{"hr":{"integration":"hr"}},"inputs":[` + asks + `],"tables":[` + tables + `],"steps":[` + steps + `]}`
	}
	good, err := ParseOwnTask([]byte(task(staff, each)))
	if err != nil {
		t.Fatal(err)
	}
	if tb, ok := good.Table("staff"); !ok || tb.Columns[0].Kind() != "text" || strings.Join(tb.Asks(), " ") != "since" {
		t.Errorf("read as %+v", good.Tables)
	}
	in := func(old, new string) string {
		if !strings.Contains(staff, old) {
			t.Fatalf("the table has no %s", old)
		}
		return task(strings.Replace(staff, old, new, 1), each)
	}
	from := staff[strings.Index(staff, `"from"`) : len(staff)-1]
	for name, c := range map[string][2]string{
		"version 1":           {strings.Replace(task(staff, each), `"version":2,`, "", 1), `"version": 2`},
		"no columns":          {in(`[{"key":"login","label":"Login","required":true},{"key":"start","label":"Start","type":"date"}]`, `[]`), "name its columns"},
		"a column twice":      {in(`"key":"start"`, `"key":"login"`), "is there twice"},
		"a type":              {in(`"date"`, `"money"`), "the type is one of text, number, yes_no, date, list"},
		"the id":              {in(`"id":"login"`, `"id":"mail"`), `no column "mail"`},
		"the system":          {in(`"system":"hr"`, `"system":"crm"`), `no system "crm"`},
		"a step in the input": {in(`{ask.since}`, `{steps.make.id}`), "is not an earlier step"},
		"an item":             {in(`{ask.since}`, `{item.login}`), "item"},
		"a key twice":         {task(staff+","+staff, each), "is there twice"},
		"nobody uses it":      {task(staff+`,{"key":"old","label":"Old","columns":[{"key":"a","label":"A"}]}`, each), `no step uses the table "Old"`},
		"another table":       {task(staff, strings.Replace(each, `"table":"staff"`, `"table":"people"`, 1)), "people"},
		"a table and a step":  {task(staff, strings.Replace(each, `"table":"staff"`, `"table":"staff","step":"x"`, 1)), "each"},
		"a list in a table":   {task(staff, strings.Replace(each, `"table":"staff"`, `"table":"staff","list":"people"`, 1)), "list"},
		"a table in a block": {task(staff, strings.Replace(each, `"steps":[`, `"steps":[{"key":"all","list":{"table":"staff","do":"unique","by":"login"}},`, 1)),
			"do it before the block"},
		"looked up in one that may be empty": {task(staff+`,{"key":"old","label":"Old","may_be_empty":true,"columns":[{"key":"login","label":"Login"}]}`,
			`{"key":"with","list":{"table":"staff","do":"lookup","by":"login","in":{"table":"old","by":"login"}}},`+each), "may be empty"},
		"a result and an action": {in(from, strings.Replace(from, `"system"`, `"result":{"task":"own:x"},"system"`, 1)), "a result has no system"},
		"how a result ended":     {in(from, `"from":{"result":{"task":"own:x","ended":["well"]}}`), "ended is one of"},
	} {
		if _, err := ParseOwnTask([]byte(c[0])); err == nil || !strings.Contains(err.Error(), c[1]) {
			t.Errorf("%s: %v, not %q", name, err, c[1])
		}
	}
}
