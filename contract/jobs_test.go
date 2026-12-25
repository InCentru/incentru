// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

func taskOf(t *testing.T, raw string) Task {
	t.Helper()
	var x Task
	if err := json.Unmarshal([]byte(raw), &x); err != nil {
		t.Fatal(err)
	}
	return x
}

func TestJobOf(t *testing.T) {
	person := `"inputs":[{"key":"person","type":"person","label":"P","required":true}],"steps":[{"key":"a"}]`
	for raw, want := range map[string]string{
		`{"key":"x","job":"turn_off"}`:                        JobTurnOff,
		`{"key":"new_password",` + person + `}`:               JobSetPassword,
		`{"key":"unlock",` + person + `}`:                     JobUnlock,
		`{"key":"unlock","fits":["off"],` + person + `}`:      JobTurnOn,
		`{"key":"offboard",` + person + `}`:                   JobTurnOff,
		`{"key":"offboard","request":"Turn them off."}`:       "",
		`{"key":"suspend","steps":[{"key":"a"}]}`:             "",
		`{"key":"new_account","steps":[{"key":"a"}]}`:         JobAddPerson,
		`{"key":"offboard","recipe":"x",` + person + `}`:      "",
		`{"key":"something_else","title":"T",` + person + `}`: "",
	} {
		if got := JobOf(taskOf(t, raw)); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}

func TestJobInputs(t *testing.T) {
	groups := taskOf(t, `{"key":"change_groups","inputs":[{"key":"person","type":"person","required":true},
		{"key":"add","type":"group"},{"key":"remove","type":"group"}]}`)
	from, ok := JobInputs(groups, *JobByKey(JobChangeGroups))
	if want := map[string]string{"person": "person", "add": "add_to", "remove": "remove_from"}; !ok || !maps.Equal(from, want) {
		t.Fatalf("groups: %v %v", from, ok)
	}
	handsOver := taskOf(t, `{"key":"remove_person","inputs":[{"key":"person","type":"person","required":true},
		{"key":"successor","type":"person","required":true}]}`)
	if _, ok := JobInputs(handsOver, *JobByKey(JobTurnOff)); ok {
		t.Fatal("a task that needs more than the job asks for is not the same task")
	}
	if _, ok := JobInputs(Task{}, *JobByKey(JobAddPerson)); ok {
		t.Fatal("a job without inputs is never one task")
	}
}

func TestATaskNamesAJobItCanDo(t *testing.T) {
	module := func(task string) error {
		_, err := Parse([]byte(`{"key":"x","kind":"declarative","language":14,"base_url":"conn.base","actions":{"a":{}},"tasks":[` + task + `]}`))
		return err
	}
	const steps = `"steps":[{"key":"s","title":"S","action":"a"}]`
	const person = `{"key":"person","label":"Person","type":"person","required":true}`
	for task, want := range map[string]string{
		`{"key":"t","title":"T","job":"unlock","inputs":[` + person + `],` + steps + `}`:                                                           "",
		`{"key":"t","title":"T","job":"add_person",` + steps + `}`:                                                                                 "",
		`{"key":"t","title":"T","job":"dance",` + steps + `}`:                                                                                      `no job "dance"`,
		`{"key":"t","title":"T","job":"unlock","request":"Unlock."}`:                                                                               "no steps",
		`{"key":"t","title":"T","job":"unlock","recipe":"someone_leaving",` + steps + `}`:                                                          "joins a recipe",
		`{"key":"t","title":"T","job":"set_password","inputs":[` + person + `],` + steps + `}`:                                                     `needs an input "password"`,
		`{"key":"t","title":"T","job":"unlock","inputs":[` + person + `,{"key":"why","label":"Why","type":"text","required":true}],` + steps + `}`: `required input "why"`,
	} {
		err := module(task)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", task, err, want)
		}
	}
}
