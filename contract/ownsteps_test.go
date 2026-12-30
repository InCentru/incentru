// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"fmt"
	"strings"
	"testing"
)

const ownStepsFile = `{"version":2,"name":"Groups from a list",
 "systems":{"files":{"integration":"spreadsheet"},"dir":{"integration":"ldap"}},
 "inputs":[{"key":"base","label":"Where?","type":"text"},{"key":"who","label":"Who?","type":"person"},{"key":"pw","label":"Password","type":"password"}],
 "steps":[
  {"key":"rows","system":"files","action":"rows","input":{"file":{"always":"groups.csv"},"note":{"ask":"who"},"key":{"ask":"pw"}}},
  {"key":"named","list":{"step":"rows","list":"rows","do":"filter","where":[{"field":"name","is":"not_empty"}]}},
  {"key":"groups","each":{"step":"named","list":"items","steps":[
    {"key":"find","system":"dir","action":"search","input":{"filter":{"text":"(cn={item.name})"}}},
    {"key":"make","system":"dir","action":"add","if":[{"from":{"step":"find","value":"rows.dn"},"is":"empty"}],
     "input":{"dn":{"text":"cn={item.name},{ask.base}"}}},
    {"key":"people","each":{"step":"groups","list":"item.members","steps":[
      {"key":"join","system":"dir","action":"group_add_member","input":{"group":{"from":{"step":"find","value":"rows.dn"}},"member":{"item":"value"}}}]}},
    {"key":"change","system":"dir","action":"modify",
     "input":{"dn":{"from":{"step":"find","value":"rows.dn"}},"changes":{"formula":"{'description': {'op': 'replace', 'values': [item.about]}}"}}}]}},
  {"key":"failed","list":{"step":"groups","do":"filter","where":[{"field":"ended","is":"is","value":"failed"}]}}]}`

func TestParseOwnTaskVersion2(t *testing.T) {
	got, err := ParseOwnTask([]byte(ownStepsFile))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	got.Walk(func(s OwnStep, depth int) { keys = append(keys, fmt.Sprint(s.Key, depth)) })
	if want := "rows0 named0 groups0 find1 make1 people1 join2 change1 failed0"; strings.Join(keys, " ") != want {
		t.Errorf("walked %v", keys)
	}
	one := `{"version":2,"name":"x","systems":{"a":{"integration":"b"}},"steps":[
	 {"key":"list","system":"a","action":"list"},
	 {"key":"each","system":"a","action":"do","each":{"step":"list","list":"x"},"input":{"id":{"item":"id"}}},
	 {"key":"after","system":"a","action":"do","input":{"id":{"from":{"step":"each","value":"steps.each.id","take":"all"}}}}]}`
	if got, err = ParseOwnTask([]byte(one)); err != nil {
		t.Fatal(err)
	}
	if b := got.Steps[1].Block(); len(b) != 1 || b[0].Key != "each" || b[0].Each != nil {
		t.Errorf("a step with an action of its own is the block %+v", b)
	}
}

func TestParseOwnTaskVersion2Refuses(t *testing.T) {
	steps := strings.Repeat(`{"key":"x%d","system":"files","action":"rows"},`, MaxOwnSteps2)
	n := make([]any, MaxOwnSteps2)
	for i := range n {
		n[i] = i
	}
	for _, c := range []struct{ name, old, new, want string }{
		{"a newer version", `"version":2`, `"version":3,"loops":true`, "newer incentru"},
		{"a version that is not one", `"version":2`, `"version":"2"`, "is 2, or is left out"},
		{"version 1 with new words", `"version":2,`, ``, `needs "version": 2`},
		{"two targets", `"action":"add"`, `"action":"add","list":{"step":"find","do":"group","by":"a"}`, "exactly one of action, task"},
		{"a text that is not one", `(cn={item.name})`, `(cn={item name})`, "is not a value"},
		{"a formula that is not one", `[item.about]`, `[item.about`, "the formula"},
		{"a formula of a system", `[item.about]`, `[conn.host]`, "there is no 'conn'"},
		{"an item without a list", `"file":{"always":"groups.csv"}`, `"file":{"text":"{item.a}"}`, "item is only for"},
		{"a step inside another block", `{"step":"groups","do":"filter"`, `{"step":"find","do":"filter"`, "not an earlier step"},
		{"a later step in a text", `(cn={item.name})`, `(cn={steps.change.x})`, "not an earlier step"},
		{"a question that is not there", `{ask.base}`, `{ask.bases}`, "does not ask"},
		{"a person in a text", `{ask.base}`, `{ask.base}{ask.who}`, "can only be a detail as it is"},
		{"a password in a text", `{ask.base}`, `{ask.base}{ask.pw}`, "can only be a detail as it is"},
		{"a password in a block", `"member":{"item":"value"}`, `"member":{"item":"value"},"p":{"ask":"pw"}`, "cannot use a password"},
		{"an if without a value", `"is":"empty"}],`, `"is":"is"}],`, "needs a value"},
		{"an if on two things", `"is":"empty"}],`, `"item":"a","is":"empty"}],`, "exactly one of ask, from and item"},
		{"a choice in a block", `"key":"make"`, `"key":"make","optional":true`, "condition with if"},
		{"a task in a block", `"action":"add"`, `"task":"add"`, "runs a single action"},
		{"the same key inside", `"key":"find"`, `"key":"rows"`, "there twice"},
		{"blocks too deep", `{"key":"join"`, `{"key":"deep","each":{"step":"people","list":"item.x","steps":[{"key":"in","system":"dir","action":"x","input":{"a":{"item":"value"}}}]}},{"key":"join"`, "at most 2 deep"},
		{"a block that ignores the item", `"list":"item.members","steps":[`, `"list":"item.members","steps":[{"key":"y","each":{"step":"find","list":"rows","steps":[{"key":"z","system":"dir","action":"x"}]}},`, "at most 2 deep"},
		{"a word the list has not", `"do":"filter","where":[{"field":"name"`, `"do":"filter","by":"x","where":[{"field":"name"`, "filter has no by"},
		{"a word the list needs", `"do":"filter","where":[{"field":"name","is":"not_empty"}]`, `"do":"sort"`, "sort needs by"},
		{"something else to do", `"do":"filter"`, `"do":"shuffle"`, "not something to do"},
		{"a block with a system", `"key":"groups",`, `"key":"groups","system":"dir",`, "no system or input of its own"},
		{"too many steps", `{"key":"rows"`, fmt.Sprintf(steps, n...) + `{"key":"rows"`, "at most 40 steps"},
	} {
		s := strings.Replace(ownStepsFile, c.old, c.new, 1)
		if s == ownStepsFile {
			t.Fatalf("%s: nothing replaced", c.name)
		}
		if _, err := ParseOwnTask([]byte(s)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	idle := strings.Replace(ownStepsFile, `"member":{"item":"value"}`, `"member":{"always":"x"}`, 1)
	if _, err := ParseOwnTask([]byte(idle)); err == nil || !strings.Contains(err.Error(), "has to use the item") {
		t.Errorf("a block that does the same each time: %v", err)
	}
}
