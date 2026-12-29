// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func rulesSchema(t *testing.T) map[string]any {
	t.Helper()
	var s map[string]any
	if err := json.Unmarshal(RulesSchema, &s); err != nil {
		t.Fatalf("the schema is not JSON: %v", err)
	}
	return s
}

func TestRulesExamples(t *testing.T) {
	s := rulesSchema(t)
	files, _ := filepath.Glob("testdata/rules/*.json")
	if len(files) < 5 {
		t.Fatalf("found %d examples", len(files))
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		r, err := ParseRules(raw)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		var doc, again any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		for _, e := range validate(s, s, doc, "$") {
			t.Errorf("%s: %s", f, e)
		}
		// Nothing is lost on the way through the types.
		out, _ := json.Marshal(r)
		if err := json.Unmarshal(out, &again); err != nil || !reflect.DeepEqual(doc, again) {
			t.Errorf("%s: read as %s", f, out)
		}
	}
}

func TestRulesSchemaMatchesTypes(t *testing.T) {
	s := rulesSchema(t)
	for typ, node := range map[reflect.Type]any{
		reflect.TypeFor[RulesDocument](): s,
		reflect.TypeFor[RuleGroup]():     s["$defs"].(map[string]any)["RuleGroup"],
		reflect.TypeFor[RulePerson]():    s["$defs"].(map[string]any)["RulePerson"],
		reflect.TypeFor[RuleSystem]():    s["$defs"].(map[string]any)["RuleSystem"],
		reflect.TypeFor[Rule]():          s["$defs"].(map[string]any)["Rule"],
		reflect.TypeFor[RuleWho]():       s["$defs"].(map[string]any)["RuleWho"],
	} {
		n := node.(map[string]any)
		props := n["properties"].(map[string]any)
		if n["additionalProperties"] != false || len(props) != typ.NumField() {
			t.Errorf("%s: the schema has %d properties, the type %d", typ.Name(), len(props), typ.NumField())
		}
		for f := range typ.Fields() {
			if _, ok := props[jsonName(f)]; !ok {
				t.Errorf("%s: the schema lacks %q", typ.Name(), jsonName(f))
			}
		}
	}
}

func TestRulesRefused(t *testing.T) {
	const good = `{"v":1,"org":"o","number":1,"created_at":"2026-12-29T09:00:00Z",` +
		`"groups":[{"id":"g","name":"G"}],"people":[{"id":"p","name":"P","groups":["g"],"nodes":["n"]}],` +
		`"systems":[{"id":"s","name":"S","integration":"ldap","version":"1.0.0","actions":{"search":"look","add":"change"}}],` +
		`"rules":[{"id":"r","who":{"group":"g"},"system":"s","level":"ask","actions":["add"],"ok":[{"person":"p"}]}]}`
	if _, err := ParseRules([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"an unknown field":            {`"org":"o"`, `"org":"o","note":"x"`},
		"an unknown field in a rule":  {`"level":"ask"`, `"level":"ask","unless":"x"`},
		"a field in another case":     {`"level":"ask"`, `"Level":"ask"`},
		"a repeated field":            {`"level":"ask"`, `"level":"look","level":"ask"`},
		"a repeated action":           {`"add":"change"`, `"add":"look","add":"change"`},
		"a wrong type":                {`"actions":["add"]`, `"actions":"add"`},
		"a null":                      {`"actions":["add"]`, `"actions":null`},
		"another version":             {`"v":1`, `"v":2`},
		"no organisation":             {`"org":"o"`, `"org":""`},
		"number 0":                    {`"number":1`, `"number":0`},
		"no date":                     {`"created_at":"2026-12-29T09:00:00Z",`, ``},
		"an unknown level":            {`"level":"ask"`, `"level":"admin"`},
		"an unknown group":            {`"who":{"group":"g"}`, `"who":{"group":"x"}`},
		"a person and a group":        {`"who":{"group":"g"}`, `"who":{"group":"g","person":"p"}`},
		"nobody":                      {`"who":{"group":"g"}`, `"who":{}`},
		"a person in no known group":  {`"groups":["g"]`, `"groups":["x"]`},
		"an unknown system":           {`"system":"s"`, `"system":"x"`},
		"an action nobody has seen":   {`"actions":["add"]`, `"actions":["remove"]`},
		"an empty list of actions":    {`"actions":["add"]`, `"actions":[]`},
		"an empty list of approvers":  {`"ok":[{"person":"p"}]`, `"ok":[]`},
		"an unknown approver":         {`"ok":[{"person":"p"}]`, `"ok":[{"person":"x"}]`},
		"an OK that nothing needs":    {`"level":"ask"`, `"level":"change"`},
		"an unknown kind of action":   {`"add":"change"`, `"add":"write"`},
		"a bad app":                   {`"nodes":["n"]`, `"apps":["abcd"]`},
		"a computer listed twice":     {`"nodes":["n"]`, `"nodes":["n","n"]`},
		"a group listed twice":        {`{"id":"g","name":"G"}`, `{"id":"g","name":"G"},{"id":"g","name":"H"}`},
		"a bad end":                   {`"level":"ask"`, `"level":"ask","until":"Friday"`},
		"open with rules":             {`"org":"o"`, `"org":"o","open":true`},
		"something after the end":     {`"person":"p"}]}]}`, `"person":"p"}]}]} {}`},
		"more than the largest size":  {`"name":"G"`, `"name":"` + strings.Repeat("G", MaxRules) + `"`},
		"a system without its action": {`,"actions":{"search":"look","add":"change"}`, ``},
	} {
		bad := strings.Replace(good, change[0], change[1], 1)
		if bad == good {
			t.Errorf("%s: the example has no %s", name, change[0])
		}
		if _, err := ParseRules([]byte(bad)); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}
