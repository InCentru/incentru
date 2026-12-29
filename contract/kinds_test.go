// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"strings"
	"testing"
)

func TestTheKindOfChange(t *testing.T) {
	raw := map[string]any{"properties": map[string]any{"method": map[string]any{"enum": []any{"GET", "POST", "DELETE"}}}}
	sql := map[string]any{"properties": map[string]any{"statement": map[string]any{"type": "string"}}}
	in := func(k, v string) map[string]any { return map[string]any{k: v} }
	for _, c := range []struct {
		key   string
		a     Action
		input map[string]any
		want  string
		sure  bool
	}{
		{"create_user", Action{}, nil, KindMade, true},
		{"update_user", Action{}, nil, KindChanged, true},
		{"disable_user", Action{}, nil, KindTurnedOff, true},
		{"turn_off_wifi", Action{}, nil, KindTurnedOff, true},
		{"unlock_user", Action{}, nil, KindChanged, true},
		{"remove_members", Action{}, nil, KindRemoved, true},
		{"put_away", Action{Removes: true}, nil, KindRemoved, true},
		{"set_state", Action{TurnsOff: true}, nil, KindTurnedOff, true},
		{"list_users", Action{ReadOnly: true}, nil, "", true},
		{"request", Action{InputSchema: raw}, in("method", "delete"), KindRemoved, true},
		{"request", Action{InputSchema: raw}, in("method", "POST"), KindChanged, true},
		{"request", Action{InputSchema: raw}, nil, KindChanged, false},
		{"execute", Action{InputSchema: sql}, in("statement", " insert into a values (1)"), KindMade, true},
		{"execute", Action{InputSchema: sql}, in("statement", "DELETE FROM a"), KindRemoved, true},
		{"execute", Action{InputSchema: sql}, in("statement", "update a set b=1"), KindChanged, true},
		{"execute", Action{InputSchema: sql}, in("statement", "WITH x AS (SELECT 1) DELETE FROM a"), KindChanged, false},
		{"execute", Action{InputSchema: sql}, in("statement", "DELETE FROM a;"), KindRemoved, true},
		{"execute", Action{InputSchema: sql}, in("statement", "INSERT INTO a VALUES (1); DELETE FROM b"), KindChanged, false},
		{"execute", Action{InputSchema: sql}, nil, KindChanged, false},
	} {
		if k, sure := c.a.Kind(c.key, c.input); k != c.want || sure != c.sure {
			t.Errorf("%s with %v is %s (%v), not %s (%v)", c.key, c.input, k, sure, c.want, c.sure)
		}
	}
}

func TestStopRulesAndResultsAreChecked(t *testing.T) {
	task := func(more, each string) string {
		return `{"version":2,"name":"People","systems":{"hr":{"integration":"hr"}},
		 "tables":[{"key":"staff","label":"Staff","id":"login","columns":[{"key":"login","label":"Login"}]},{"key":"old","label":"Old","columns":[{"key":"login","label":"Login"}]}],
		 "steps":[{"key":"known","list":{"table":"staff","do":"lookup","by":"login","in":{"table":"old","by":"login"}}},
		  {"key":"each","each":{"table":"staff"` + each + `,"steps":[{"key":"make","system":"hr","action":"make","input":{"login":{"item":"login"}}}]}}]` + more + `}`
	}
	good := `,"stop_if":[{"more_than":20,"of":"turned_off"},{"more_than_percent":10}],
	 "result":{"of":["each"],"columns":[{"name":"Login","value":{"item":"login"}},{"name":"Id","value":{"from":{"step":"make","value":"id"}}}]}`
	if _, err := ParseOwnTask([]byte(task(good, `,"only":"changed"`))); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string][3]string{
		"two numbers":      {`,"stop_if":[{"more_than":1,"more_than_percent":2}]`, "", "exactly one"},
		"no number":        {`,"stop_if":[{"of":"made"}]`, "", "exactly one"},
		"less than none":   {`,"stop_if":[{"more_than":-1}]`, "", "0 or more"},
		"a share of 0":     {`,"stop_if":[{"more_than_percent":0}]`, "", "from 1 to 100"},
		"another kind":     {`,"stop_if":[{"more_than":1,"of":"read"}]`, "", "of is one of"},
		"too many rules":   {`,"stop_if":[` + strings.Repeat(`{"more_than":1},`, 8) + `{"more_than":1}]`, "", "at most 8"},
		"another only":     {"", `,"only":"new"`, `only is "changed"`},
		"no block of that": {`,"result":{"of":["known"],"columns":[{"name":"A","value":{"item":"login"}}]}`, "", "goes through a list"},
		"no columns":       {`,"result":{"columns":[]}`, "", "name its columns"},
		"a column twice":   {`,"result":{"columns":[{"name":"A","value":{"item":"login"}},{"name":"a","value":{"item":"login"}}]}`, "", "is there twice"},
		"a step outside":   {`,"result":{"columns":[{"name":"A","value":{"from":{"step":"known","value":"count"}}}]}`, "", "not an earlier step"},
	} {
		if _, err := ParseOwnTask([]byte(task(c[0], c[1]))); err == nil || !strings.Contains(err.Error(), c[2]) {
			t.Errorf("%s: %v, not %q", name, err, c[2])
		}
	}
	noID := strings.Replace(task("", `,"only":"changed"`), `"id":"login",`, "", 1)
	if _, err := ParseOwnTask([]byte(noID)); err == nil || !strings.Contains(err.Error(), "has an id") {
		t.Errorf("changed rows of a table without an id: %v", err)
	}
	one := 1
	if CheckOwnStops([]OwnStop{{MoreThanPercent: &one}}, false) == nil {
		t.Error("a share without a list is fine")
	}
}
