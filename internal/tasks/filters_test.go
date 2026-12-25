// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"testing"

	"github.com/InCentru/incentru/contract"
)

// In a job, the filter of a system's own task is found by the input the job asks for.
func TestFiltersOfAJobGoByItsOwnInputs(t *testing.T) {
	part := Part{Task: contract.Task{Steps: []contract.Step{{Each: "steps.a.out.users.filter(u, u.name.contains(input.word) && u.city.contains(input.place))"}}},
		From: map[string]string{"word": "text", "place": ""}}
	d := Def{Inputs: []contract.TaskInput{{Key: "text", Type: "text"}, {Key: "word", Type: "text"}}, Parts: []Part{part}}
	found, err := d.Filters(false)
	if err != nil || len(found) != 1 || found[0].Input != "text" || found[0].Field != "name" {
		t.Fatalf("a job: %+v %v", found, err)
	}
	d.Parts[0].From = nil
	if found, err = d.Filters(false); err != nil || len(found) != 1 || found[0].Input != "word" {
		t.Fatalf("a task: %+v %v", found, err)
	}
}
