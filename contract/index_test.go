// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"strings"
	"testing"
)

func TestIndexNeedsLanguage5AndAReadAction(t *testing.T) {
	const head = `{"key":"x","kind":"declarative","base_url":"conn.base","actions":{"list":{"read_only":true},"add":{}},`
	for raw, want := range map[string]string{
		head + `"language":4,"index":{"kinds":[{"kind":"person","label":"People","action":"list","rows":"out","fields":{"id":"row.id","email":"row.mail"}}]}}`:             `index needs "language": 5`,
		head + `"language":5,"index":{"kinds":[{"kind":"person","label":"People","action":"add","rows":"out","fields":{"id":"row.id","email":"row.mail"}}]}}`:              "changes things",
		head + `"language":5,"index":{"kinds":[{"kind":"person","label":"People","action":"gone","rows":"out","fields":{"id":"row.id","email":"row.mail"}}]}}`:             "no action",
		head + `"language":5,"index":{"kinds":[{"kind":"order","label":"Orders","action":"list","rows":"out","fields":{"id":"row.id","title":"row.t","email":"row.c"}}]}}`: "unknown field",
		head + `"language":5,"index":{"kinds":[{"kind":"car","label":"Cars","action":"list","rows":"out","fields":{"id":"row.id","title":"row.t"}}]}}`:                     "unknown kind",
	} {
		_, err := Parse([]byte(raw))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want %q", raw, err, want)
		}
	}
}

func TestIndexListsARecordKindMoreThanOnce(t *testing.T) {
	const head = `{"key":"x","kind":"declarative","base_url":"conn.base","language":5,"actions":{"list":{"read_only":true}},"index":{"kinds":[`
	entry := func(kind, label string) string {
		return `{"kind":"` + kind + `","label":"` + label + `","action":"list","rows":"out","fields":{"id":"row.id","title":"row.t"}}`
	}
	if _, err := Parse([]byte(head + entry("issue", "Issues") + "," + entry("issue", "Merge requests") + `]}}`)); err != nil {
		t.Errorf("issues and merge requests: %v", err)
	}
	for raw, want := range map[string]string{
		head + entry("issue", "Issues") + "," + entry("issue", "Issues") + `]}}`:  "listed twice",
		head + entry("person", "People") + "," + entry("person", "Staff") + `]}}`: "people once",
		head + entry("group", "Teams") + "," + entry("group", "Lists") + `]}}`:    "groups once",
	} {
		if _, err := Parse([]byte(raw)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want %q", raw, err, want)
		}
	}
}

func TestAFindLooksForAName(t *testing.T) {
	const actions = `"actions":{"list":{"read_only":true,"input_schema":{"type":"object","properties":{"search":{"type":"string"}}}},"add":{}}`
	module := func(language, find string) string {
		return `{"key":"x","kind":"declarative","base_url":"conn.base","language":` + language + `,` + actions +
			`,"index":{"kinds":[{"kind":"person","label":"People","action":"list","rows":"out","fields":{"id":"row.id","email":"row.mail"},"find":` + find + `}]}}`
	}
	if _, err := Parse([]byte(module("29", `{"input":{"search":"'*' + q + '*'"}}`))); err != nil {
		t.Fatal(err)
	}
	for find, want := range map[string]string{
		`{"input":{"search":"'q'"}}`:                "no input reads q",
		`{"input":{"search":"conn.q"}}`:             "no input reads q",
		`{"input":{"name":"q"}}`:                    `has no input "name"`,
		`{"action":"add","input":{"search":"q"}}`:   "changes things",
		`{"action":"other","input":{"search":"q"}}`: `no action "other"`,
	} {
		if _, err := Parse([]byte(module("29", find))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", find, err, want)
		}
	}
	if _, err := Parse([]byte(module("28", `{"input":{"search":"q"}}`))); err == nil || !strings.Contains(err.Error(), `an index entry's find needs "language": 29`) {
		t.Errorf("in language 28: %v", err)
	}
}

func TestASetChangesOneDetailAndCanBeUndone(t *testing.T) {
	const actions = `"actions":{"list":{"read_only":true},"put_back":{},"wipe":{"input_schema":{"type":"object","properties":{"id":{},"to":{}}}},` +
		`"change":{"undo":"put_back","input_schema":{"type":"object","properties":{"id":{"type":"string"},"to":{"type":"string"}}}}}`
	module := func(language, entry, fact string) string {
		return `{"key":"x","kind":"declarative","base_url":"conn.base","language":` + language + `,` + actions +
			`,"index":{"kinds":[{"kind":"person","label":"People","action":"list","rows":"out","fields":{"id":"row.id","email":"row.mail"}` + entry +
			`,"facts":[{"label":"Department","value":"row.d"` + fact + `}]}]}}`
	}
	const good = `{"action":"change","input":{"id":"id","to":"value"}}`
	for _, raw := range []string{
		module("30", `,"set":{"title":`+good+`}`, `,"detail":"department","set":`+good),
		module("30", ``, `,"detail":"none"`),
	} {
		if _, err := Parse([]byte(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for raw, want := range map[string]string{
		module("29", ``, `,"set":`+good):                                                     `an index entry's set needs "language": 30`,
		module("29", ``, `,"detail":"department"`):                                           `a fact's detail needs "language": 30`,
		module("30", ``, `,"detail":"Job title"`):                                            "is not a word",
		module("30", `,"set":{"groups":`+good+`}`, ``):                                       `set has no field "groups"`,
		module("30", ``, `,"set":{"action":"list","input":{"id":"id","to":"value"}}`):        "only reads",
		module("30", ``, `,"set":{"action":"gone","input":{"id":"id","to":"value"}}`):        `no action "gone"`,
		module("30", ``, `,"set":{"action":"wipe","input":{"id":"id","to":"value"}}`):        "has no undo",
		module("30", ``, `,"set":{"action":"change","input":{"who":"id","to":"value"}}`):     `has no input "who"`,
		module("30", ``, `,"set":{"action":"change","input":{"id":"id","to":"'value'"}}`):    "has to read id",
		module("30", ``, `,"set":{"action":"change","input":{"id":"conn.id","to":"value"}}`): "has to read id",
	} {
		if _, err := Parse([]byte(raw)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want %q", raw, err, want)
		}
	}
}

func TestOnlyThingsHaveAKey(t *testing.T) {
	module := func(kind, field string) string {
		return `{"key":"x","kind":"declarative","base_url":"conn.base","language":30,"actions":{"list":{"read_only":true}},` +
			`"index":{"kinds":[{"kind":"` + kind + `","label":"Things","action":"list","rows":"out","fields":{"id":"row.id","title":"row.t","` + field + `":"row.x"}}]}}`
	}
	for _, raw := range []string{module("device", "key"), module("device", "synced_from"), module("person", "synced_from"), module("group", "synced_from")} {
		if _, err := Parse([]byte(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for _, kind := range []string{"person", "group"} {
		if _, err := Parse([]byte(module(kind, "key"))); err == nil || !strings.Contains(err.Error(), `unknown field "key"`) {
			t.Errorf("%s: %v", kind, err)
		}
	}
}
