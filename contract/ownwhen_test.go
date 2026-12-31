// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"strings"
	"testing"
)

const everyFile = `{"version":2,"name":"Book a room","inputs":[{"key":"room","label":"Room","type":"text","help":"As it is on the door"}],
"steps":[{"key":"book","every":"book_room","work":["rooms"],"input":{"room":{"ask":"room"}}}],
"when":[{"key":"monday_room","name":"Book the Monday room","on":{"schedule":{"every":"week","days":["mon"],"at":"08:00"}},
"asks":[{"key":"room","label":"Room","type":"text"}],"input":{"room":"input.room"},"then":[{"tell":{"here":true}}]}]}`

func TestAFileRunsAWordAndSuggestsWhen(t *testing.T) {
	task, err := ParseOwnTask([]byte(everyFile))
	if err != nil {
		t.Fatal(err)
	}
	r := task.When[0].Routine("recipe:book_room")
	if len(r.Do) != 2 || r.Do[0].Task.ID != "recipe:book_room" || r.Do[0].Task.Input["room"] != "input.room" || r.Name != "Book the Monday room" {
		t.Fatalf("%+v", r)
	}
	for want, change := range map[string][2]string{
		"every: \"Book\" is not a word":    {`"every":"book_room"`, `"every":"Book"`},
		"someone_joining cannot be a step": {`"every":"book_room"`, `"every":"someone_joining"`},
		"so name the systems":              {`"every":"book_room"`, `"every":"set_password"`},
		"give exactly one of action":       {`"every":"book_room",`, `"every":"book_room","recipe":"announcement",`},
		"has systems, not system":          {`"every":"book_room",`, `"every":"book_room","system":"a",`},
		"work belongs to a step":           {`"every":"book_room"`, `"recipe":"announcement"`},
		"is not a kind of work":            {`["rooms"]`, `["rooms","rooms"]`},
		"exactly one of schedule":          {`"on":{"schedule":{"every":"week","days":["mon"],"at":"08:00"}}`, `"on":{}`},
		"a weekly schedule names its days": {`"days":["mon"],`, ``},
		"every is one of":                  {`"schedule":{"every":"week",`, `"schedule":{`},
		`does not ask for "desk"`:          {`"input":{"room":"input.room"}`, `"input":{"desk":"input.room"}`},
		"nothing uses the answer":          {`"input":{"room":"input.room"}`, `"input":{"room":"'A1'"}`},
		"then: give exactly one":           {`{"tell":{"here":true}}`, `{"task":{"id":"recipe:report"}}`},
		"the type is number":               {`"label":"Room","type":"text"}],"input"`, `"label":"Room","type":"password"}],"input"`},
	} {
		raw := strings.Replace(everyFile, change[0], change[1], 1)
		if raw == everyFile {
			t.Fatalf("%s: nothing changed", want)
		}
		if _, err := ParseOwnTask([]byte(raw)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	for want, part := range map[string]string{
		`every needs "version": 2`:                  `"steps":[{"key":"a","every":"announcement"}]`,
		`the help of a question needs "version": 2`: `"inputs":[{"key":"room","label":"Room","type":"text","help":"As it is"}],"steps":[{"key":"a","recipe":"announcement"}]`,
		`when needs "version": 2`:                   `"steps":[{"key":"a","recipe":"announcement"}],"when":[{"key":"w","name":"W","on":{}}]`,
	} {
		if _, err := ParseOwnTask([]byte(`{"name":"A",` + part + `}`)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestWatchSteps(t *testing.T) {
	const file = `{"version":2,"name":"Check","steps":[{"key":"check","watch":["site_down","custom_topic"]},
		{"key":"sites","list":{"step":"check","list":"items","do":"keep","fields":["system"]}}],
		"result":{"of":["check"],"columns":[{"name":"System","value":{"item":"system"}}]}}`
	if _, err := ParseOwnTask([]byte(file)); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{`"version":2,`, ""},
		{`["site_down","custom_topic"]`, `[]`},
		{`"custom_topic"`, `"site_down"`},
		{`"custom_topic"`, `"system:watch"`},
		{`"watch":`, `"every":"announcement","watch":`},
		{`"watch":`, `"input":{"x":{"always":"x"}},"watch":`},
		{`"watch":`, `"each":{"step":"a"},"watch":`},
		{`"steps":[{`, `"messages":{"m":{"name":"Hello","texts":{"en":{"text":"Hello"}}}},"steps":[{"message":{"use":"m","text":"id"},`},
		{`"of":["check"]`, `"of":["sites"]`},
	} {
		if _, err := ParseOwnTask([]byte(strings.Replace(file, change[0], change[1], 1))); err == nil {
			t.Errorf("accepted %v", change)
		}
	}
}
