// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/tasks"
)

func TestTheAppGivesATableItsRowsAndLeavesSomeOut(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog(), now: time.Now}
	ctx := context.Background()
	doc := strings.Replace(staffTask, `"tables":`, `"stop_if":[{"more_than":1}],"result":{"columns":[{"name":"Login","value":{"item":"login"}}]},"tables":`, 1)

	look, err := ops.OpenOwnTask(ctx, doc, nil)
	if err != nil || look.Problem != "" || len(look.Tables) != 2 {
		t.Fatalf("%v %+v", err, look)
	}
	if a, b := look.Tables[0], look.Tables[1]; a.From != "" || !slices.Equal(a.Columns, []string{"Login"}) || !strings.HasSuffix(b.From, " in "+look.Steps[0].Systems[0]) ||
		!slices.ContainsFunc(b.Details, func(d client.TaskDetail) bool { return d.Says == "(objectClass=inetOrgPerson)" }) {
		t.Errorf("tables: %+v", look.Tables)
	}
	if !slices.Equal(look.Stops, []string{"Stops when more than 1 would be made, changed or taken away"}) || !slices.Equal(look.Result, []string{"Login"}) {
		t.Errorf("%v %v", look.Stops, look.Result)
	}
	saved, err := ops.SaveOwnTask(ctx, "", "", look.Task, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tasks.PrefixOwn + saved.ID
	form, err := ops.TaskForm(ctx, id)
	if err != nil || len(form.Tables) != 2 || !form.Tables[0].Given || form.Tables[1].Given || form.Tables[1].From == "" || !form.Through || !form.PickOne || !form.Tables[0].Columns[0].Required {
		t.Fatalf("%v %+v", err, form.Tables)
	}
	draft, err := ops.ReadTable(ctx, client.TableFile{Task: id, Table: "staff", Name: "staff.csv",
		Data: base64.StdEncoding.EncodeToString([]byte("Person,Room\npriya.nair,1\namara.okafor,3\n"))})
	if err != nil || draft.Count != 2 || draft.Match["Person"] != "" {
		t.Fatalf("%v %+v", err, draft)
	}
	preview := func(req client.TaskRequest) client.TaskPlan {
		t.Helper()
		plan, err := ops.PreviewTask(ctx, id, req)
		for ; err == nil && plan.Checking != nil; plan, err = ops.TaskCheck(ctx, plan.Checking.Key) {
		}
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	given := map[string]client.TaskTableGiven{"staff": {Draft: draft.Draft, Match: map[string]string{"Person": "login"}}}
	if plan := preview(client.TaskRequest{Tables: given, Pick: &client.TaskPick{First: 1}}); plan.Changes != 1 || plan.Brake != "" {
		t.Errorf("only the first: %+v", plan)
	}
	if plan := preview(client.TaskRequest{Tables: given, Pick: &client.TaskPick{IDs: []string{"amara.okafor"}}}); plan.Changes != 1 || plan.Brake != "" {
		t.Errorf("only one by name: %+v", plan)
	}
	plan := preview(client.TaskRequest{Tables: given})
	if plan.Changes != 2 || !strings.Contains(plan.Brake, "At most 1") {
		t.Fatalf("all: %d %q", plan.Changes, plan.Brake)
	}
	if _, err := ops.RunTask(ctx, plan.ID, time.Time{}, false); statusOf(err) != http.StatusConflict || !strings.Contains(err.Error(), "At most 1") {
		t.Errorf("it starts over its rules: %v", err)
	}
	list := plan.Systems[len(plan.Systems)-1].Things.ID
	less, err := ops.LeaveOut(ctx, client.TaskLeaveOut{Plan: plan.ID, List: list, Things: []int{1}, Out: true})
	if err != nil || less.ID != plan.ID || less.Changes != 1 || less.Brake != "" || less.Systems[len(less.Systems)-1].Things.LeftOut != 1 {
		t.Fatalf("one left out: %v %+v", err, less)
	}
	if some, err := ops.ListThings(ctx, "", list, client.ThingQuery{}); err != nil || !slices.ContainsFunc(some.Things, func(x client.Thing) bool { return x.N == 1 && x.Out }) {
		t.Errorf("%v %+v", err, some)
	}
	run, err := ops.RunTask(ctx, plan.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	waitRun(t, ops, run.ID)
	brake, err := ops.TaskBrake(ctx, id)
	if err != nil || len(brake.Rules) != 1 || brake.Rules[0].Words == "" || len(brake.Runs) != 1 || brake.TakesAway == nil {
		t.Errorf("%v %+v", err, brake)
	}
}

func TestAStoppedChangeSaysSo(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog(), now: time.Now}
	ctx := context.Background()
	st, _, err := ops.approvals()
	if err != nil {
		t.Fatal(err)
	}
	short, long := i18n.F("%s would be removed.", i18n.V("9")), i18n.F("%s of %s in %s would be removed.", i18n.V("9"), i18n.V("18"), i18n.V("Staff"))
	c, err := st.Add(approval.Change{Session: approval.NewID(), Tool: "run_task", Routine: "Every night", Stopped: &short,
		Steps: []approval.Preview{{Summary: long.English(), SummaryMsg: &long}, {Summary: "Remove one"}}})
	if err != nil {
		t.Fatal(err)
	}
	all, err := ops.Approvals(ctx)
	if err != nil || len(all.Changes) != 1 || all.Changes[0].Stopped != "9 would be removed." {
		t.Errorf("%v %+v", err, all)
	}
	d, err := ops.Approval(ctx, c.ID)
	if err != nil || d.Stopped != "9 would be removed." || len(d.Steps) != 1 || d.Steps[0].Summary != "Remove one" {
		t.Errorf("%v %+v", err, d)
	}
}

func TestABrakeRuleIsWrittenAsTheTaskHasIt(t *testing.T) {
	n := 3
	raw, err := json.Marshal(client.BrakeRule{OwnStop: contract.OwnStop{MoreThan: &n, Of: "removed"}, Words: "x"})
	if err != nil || string(raw) != `{"more_than":3,"of":"removed","words":"x"}` {
		t.Errorf("%s %v", raw, err)
	}
}

func TestTheAppComparesTwoListsForOneAddress(t *testing.T) {
	r := exampleOrg(t)
	ctx := context.Background()
	spec := readScriptExampleFile(t, filepath.Join("..", "..", "examples", "scripts", "11-compare-people", "task.json"))
	writeState(t, filepath.Join(r.ops.directory, tasks.FilesDir), "people.json", string(spec))
	const id = "own:people"
	form, err := r.ops.TaskForm(ctx, id)
	if err != nil || !form.PickOne || form.Through {
		t.Fatalf("want a choice by address only: %v %+v", err, form)
	}
	const address = "viktor.olsen@example.org"
	plan, err := r.ops.PreviewTask(ctx, id, client.TaskRequest{Pick: &client.TaskPick{IDs: []string{address}}})
	if err != nil || !plan.Report || len(plan.Results) != 1 {
		t.Fatalf("the comparison: %v %+v", err, plan)
	}
	diff := plan.Results[0]
	if len(diff.Rows) != 1 || !slices.Equal(diff.Rows[0], []string{"0", "1", "0", "0", "0"}) || len(diff.Parts) != 1 ||
		diff.Parts[0].Label != "Only in the second" || len(diff.Parts[0].Rows) != 1 || !slices.Equal(diff.Parts[0].Rows[0], []string{address}) {
		t.Errorf("only one on the website: %+v", diff)
	}
}

func TestTheEditorComparesPastedRowsWithASystem(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog(), now: time.Now}
	ctx := context.Background()
	look, err := ops.OpenOwnTask(ctx, compareTask, nil)
	if err != nil || look.Problem != "" {
		t.Fatalf("%v %s", err, look.Problem)
	}
	of := client.OwnTaskExampleOf{Compare: "diff", Tables: map[string]string{
		"staff": "Login\nomar.haddad\nnobody.here",
		// The second table always comes from the directory.
		"accounts": "Login\nnobody.here",
	}}
	got, err := ops.OwnTaskExamples(ctx, look.Task, of)
	if err != nil || got.Comparison == nil || len(got.Comparison.Parts) == 0 {
		t.Fatalf("%v %+v", err, got)
	}
	if got.Counts["diff"]["same"] != 1 || got.Counts["diff"]["only_second"] != 11 ||
		got.Comparison.Parts[0].Label != "Only in the first" || got.Comparison.Parts[0].Rows[0][0] != "nobody.here" {
		t.Errorf("counts %v, comparison %+v", got.Counts, got.Comparison)
	}
}
