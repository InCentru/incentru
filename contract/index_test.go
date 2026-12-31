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
