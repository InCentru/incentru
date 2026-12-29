// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

const ownCompareFile = `{"version":2,"name":"Accounts","systems":{"dir":{"integration":"ldap"}},
 "inputs":[{"key":"base","label":"Base","type":"text"}],
 "tables":[{"key":"staff","label":"Staff","columns":[{"key":"login","label":"Login"},{"key":"title","label":"Title"}]}],
 "steps":[{"key":"found","system":"dir","action":"search"},
  {"key":"diff","list":{"do":"compare","first":{"table":"staff","formula":"'uid=' + item.login + ',' + ask.base"},"second":{"step":"found","list":"rows","by":"dn"},
   "fields":["title",{"first":"login","second":"uid"}]}},
  {"key":"gone","each":{"step":"diff","list":"only_second","steps":[{"key":"off","system":"dir","action":"disable","input":{"dn":{"item":"dn"}}}]}}]}`

func TestATaskThatComparesTwoListsIsReadAndWritten(t *testing.T) {
	own, err := ParseOwnTask([]byte(ownCompareFile))
	if err != nil {
		t.Fatal(err)
	}
	l := own.Steps[1].List
	if len(l.Fields) != 2 || l.Fields[0] != OneField("title") || l.Fields[1] != (OwnField{"login", "uid"}) {
		t.Errorf("the fields: %+v", l.Fields)
	}
	raw, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"fields":["title",{"first":"login","second":"uid"}]`) {
		t.Errorf("written as %s", raw)
	}
	for path, from := range map[string]string{ListOnlyFirst: "staff", ListDifferent: "staff", ListSame: "staff", ListOnlySecond: "found"} {
		if x, ok := l.From(path); !ok || x.Table+x.Step != from {
			t.Errorf("%s comes from %+v", path, x)
		}
	}
	if _, ok := l.From(ListApart); ok {
		t.Error("a step can go through the rows set apart")
	}
}

func TestATaskThatComparesTwoListsIsChecked(t *testing.T) {
	const first, second, fields = `"first":{"table":"staff","formula":"'uid=' + item.login + ',' + ask.base"}`, `"second":{"step":"found","list":"rows","by":"dn"}`, `["title",{"first":"login","second":"uid"}]`
	for name, c := range map[string][3]string{
		"a list of its own":         {`"do":"compare",`, `"do":"compare","table":"staff",`, "takes its two lists as first and second"},
		"one list":                  {second + ",", ``, "needs second"},
		"a list that is not there":  {`"step":"found","list":"rows"`, `"step":"nobody","list":"rows"`, "not an earlier step"},
		"nothing to compare by":     {`"list":"rows","by":"dn"`, `"list":"rows"`, "either by for the two of them"},
		"by twice":                  {`"list":"rows","by":"dn"`, `"list":"rows","by":"dn","formula":"item.dn"`, "either by for the two of them"},
		"a formula of another step": {`item.login + `, `item.login + steps.found.x + `, "only item, ask and today"},
		"a formula without the row": {`item.login`, `'x'`, "has to read a field of the row"},
		"a question not asked":      {`ask.base`, `ask.unit`, "does not ask"},
		"a word it has not":         {`"do":"compare",`, `"do":"compare","down":true,`, "compare has no down"},
		"a side with other words":   {`"by":"dn"}`, `"by":"dn","as":"x"}`, "as"},
		"a field with other words":  {`{"first":"login","second":"uid"}`, `{"first":"login","last":"uid"}`, "unknown field \"last\": it can have first, second"},
		"a fault after it":          {`"action":"disable"`, `"action":5`, "step 3: each: step 1: action: this is a number"},
		"half a field":              {`{"first":"login","second":"uid"}`, `{"first":"login"}`, "needs its name in both lists"},
		"two names to keep": {`"do":"compare",` + first + `,` + second + `,
   "fields":` + fields, `"do":"keep","table":"staff","fields":[{"first":"login","second":"uid"}]`, "only compare can compare two"},
		"a table that may be empty": {`"label":"Staff",`, `"label":"Staff","may_be_empty":true,`, "may be empty"},
	} {
		s := strings.Replace(ownCompareFile, c[0], c[1], 1)
		if s == ownCompareFile {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := ParseOwnTask([]byte(s)); err == nil || !strings.Contains(err.Error(), c[2]) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheFieldsToKeepStayAsTheyWereWritten(t *testing.T) {
	var l OwnList
	const written = `{"step":"a","list":"rows","do":"keep","fields":["b","c"]}`
	if err := json.Unmarshal([]byte(written), &l); err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(l); string(raw) != written {
		t.Errorf("written as %s", raw)
	}
}
