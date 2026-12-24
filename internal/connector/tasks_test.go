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
