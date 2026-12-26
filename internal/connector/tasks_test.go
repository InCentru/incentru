// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func TestCheckTasksFindsBrokenSteps(t *testing.T) {
	m, err := contract.Parse([]byte(`{"key":"x","language":6,"actions":{
		"disable":{"input_schema":{"type":"object","properties":{"id":{"type":"string"},"owner":{"type":"string","x-kind":"person","x-field":"email"}},"required":["id"]}}},
		"tasks":[{"key":"a","title":"A","steps":[
			{"key":"s","title":"S","action":"disable","input":{"owner":"input.who.email +"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range CheckTasks(m) {
		got = append(got, p.String())
	}
	all := strings.Join(got, "\n")
	for _, want := range []string{"does not compile", `gives the action "disable" no "id"`} {
		if !strings.Contains(all, want) {
			t.Errorf("want %q in:\n%s", want, all)
		}
	}
	m, err = contract.Parse([]byte(`{"key":"x","language":9,"actions":{
		"create":{"undo":{"action":"delete","input":{"name":"out.name +"}}},
		"delete":{"input_schema":{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, p := range CheckTasks(m) {
		got = append(got, p.String())
	}
	all = strings.Join(got, "\n")
	for _, want := range []string{"actions.create.undo.input.name", `gives the action "delete" no "id"`} {
		if !strings.Contains(all, want) {
			t.Errorf("want %q in:\n%s", want, all)
		}
	}
	if v, err := EvalTask("steps.find.out.id + '-' + input.who.email", map[string]any{
		"steps": map[string]any{"find": map[string]any{"out": map[string]any{"id": "7"}}},
		"input": map[string]any{"who": map[string]any{"email": "jonas@example.org"}},
	}); err != nil || v != "7-jonas@example.org" {
		t.Fatalf("eval: %v %v", v, err)
	}
}

func TestCheckTasksFindsAnUndoWithoutItsInput(t *testing.T) {
	const remove = `"remove":{"require":["id"],"input_schema":{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}}`
	add := func(undo, props, more string) string {
		return `"add":{"undo":` + undo + `,"input_schema":{"type":"object","properties":{"name":{"type":"string"}` + props + `}` + more + `}}`
	}
	step := func(undo, input string) string {
		return `,"tasks":[{"key":"a","title":"A","steps":[{"key":"s","title":"S","action":"add","input":` + input + `,"undo":` + undo + `}]}]`
	}
	const id = `,"id":{"type":"string"}`
	for name, c := range map[string]struct {
		actions, tasks string
		severity       string // of the one problem expected, or none
		where          string
		says           []string
	}{
		"the action has no such input": {add(`"remove"`, "", ""), "", "error", "actions.add.undo",
			[]string{`has no "id"`, `{"action": "remove", "input": {"id": "out.<field>"}}`}},
		"the action can run without it": {add(`"remove"`, id, ""), "", "warning", "actions.add.undo",
			[]string{`can run without "id"`, `"id": "out.<field>"`}},
		"a default is not sent": {strings.Replace(add(`"remove"`, id, `,"required":["id"]`), `{"undo"`, `{"defaults":{"id":""},"undo"`, 1), "",
			"warning", "actions.add.undo", []string{`can run without "id"`}},
		"the action requires it":    {actions: add(`"remove"`, id, `,"required":["id"]`)},
		"the undo builds its input": {actions: add(`{"action":"remove","input":{"id":"out.id"}}`, "", "")},
		"nothing undoes it":         {actions: add(`false`, "", "")},
		"the step sends no such input": {add(`{"action":"remove","input":{"id":"out.id"}}`, id, ""), step(`{"action":"remove"}`, `{"name":"'x'"}`),
			"error", "tasks.a.steps.s.undo", []string{`input of the step, which has no "id"`, `"id": "out.<field>"`}},
		"the step sends it": {actions: add(`{"action":"remove","input":{"id":"out.id"}}`, id, ""), tasks: step(`{"action":"remove"}`, `{"id":"'7'"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			m, err := contract.Parse([]byte(`{"key":"x","language":9,"actions":{` + c.actions + `,` + remove + `}` + c.tasks + `}`))
			if err != nil {
				t.Fatal(err)
			}
			var got []Problem
			for _, p := range CheckTasks(m) {
				if !strings.Contains(p.Message, "have no title") {
					got = append(got, p)
				}
			}
			if c.severity == "" {
				if len(got) != 0 {
					t.Fatalf("want no problem, got %v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Severity != c.severity || got[0].Where != c.where || !got[0].UndoOnly {
				t.Fatalf("want one %s at %s, got %+v", c.severity, c.where, got)
			}
			for _, want := range c.says {
				if !strings.Contains(got[0].Message, want) {
					t.Errorf("want %q in: %s", want, got[0].Message)
				}
			}
			if Failed(Released(got)) {
				t.Error("it keeps a released module from being installed")
			}
		})
	}

	// An undo action with a default for the input needs nothing.
	m, err := contract.Parse([]byte(`{"key":"x","language":9,"actions":{` + add(`"remove"`, "", "") + `,` +
		strings.Replace(remove, `{"require"`, `{"defaults":{"id":"last"},"require"`, 1) + `}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := CheckTasks(m); Failed(got) {
		t.Errorf("want no error, got %v", got)
	}
}

func TestCheckTasksRejectsItemInTableColumn(t *testing.T) {
	m, err := contract.Parse([]byte(`{"key":"x","language":6,"actions":{"list":{"read_only":true}},
		"tasks":[{"key":"a","title":"A","steps":[
			{"key":"s","title":"S","action":"list","show":{"label":"L","rows":"out.rows","columns":[{"label":"Id","value":"item.id"},{"label":"Name","value":"row.name"}]}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range CheckTasks(m) {
		got = append(got, p.String())
	}
	all := strings.Join(got, "\n")
	if !strings.Contains(all, "columns[0]") || strings.Contains(all, "columns[1]") {
		t.Errorf("want only column 0 refused, got:\n%s", all)
	}
}

func TestCheckTasksFindsABrokenSignInAddress(t *testing.T) {
	for expr, want := range map[string]string{
		"conn.site":        "",
		"conn.site_url":    "it reads conn.site_url, which is not a field",
		"conn.site + '/in": "does not compile",
	} {
		m := &Module{
			Connection: contract.Connection{Fields: []contract.Field{{Key: "site", Label: "Address", Type: "url"}}},
			Actions:    map[string]*contract.Action{"create": {}},
			Tasks: []contract.Task{{Key: "joining", Recipe: contract.RecipeJoining, SignIn: expr,
				Steps: []contract.Step{{Key: "create", Action: "create"}}}},
		}
		text := ""
		for _, p := range CheckTasks(m) {
			text += p.Where + ": " + p.Message + "\n"
		}
		if (want == "") != (text == "") || !strings.Contains(text, want) {
			t.Errorf("%s: %q", expr, text)
		}
	}
}
