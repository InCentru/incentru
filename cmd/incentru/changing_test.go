// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/tasks"
)

const changingTask = "recipe:changing_team"

func TestSomeoneChangesTeamOnTheDemoDirectory(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog()}
	ctx := context.Background()

	form, err := ops.TaskForm(ctx, changingTask)
	if err != nil || !slices.Equal(form.Picks, []string{"person"}) || len(form.Inputs) != 2 || form.Alone {
		t.Fatalf("form: %v %+v", err, form)
	}
	groups := func(uid string) []string {
		t.Helper()
		found, err := ops.PreviewTask(ctx, "action:"+demoDirectoryName+":search", client.TaskRequest{Inputs: map[string]any{
			"filter": "(member=uid=" + uid + "," + demo.PeopleDN + ")", "attributes": "cn"}})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(found.Results)
		var out []string
		for _, g := range []string{"administrators", "engineering", "sales"} {
			if strings.Contains(string(b), "cn="+g+",") {
				out = append(out, g)
			}
		}
		slices.Sort(out)
		return out
	}
	plan := func(person, colleague string) (client.TaskPlan, map[string]client.TaskStepView) {
		t.Helper()
		p, err := ops.PreviewTask(ctx, changingTask, client.TaskRequest{Inputs: map[string]any{
			"person": demo.Email(person), "colleague": demo.Email(colleague)}, Only: []string{demoDirectoryName}})
		if err != nil || len(p.Blocked) > 0 {
			t.Fatalf("plan: %v %+v", err, p.Blocked)
		}
		steps := map[string]client.TaskStepView{}
		for _, st := range p.Systems[0].Steps {
			steps[strings.TrimPrefix(st.ID, demoDirectoryName+"/")] = st
		}
		return p, steps
	}

	p, steps := plan("amara.okafor", "omar.haddad")
	if leave := steps["leave"].Items; len(leave) != 1 || !strings.Contains(leave[0].Preview.Summary, "sales") || leave[0].Preview.Rows[0].Before != "yes" {
		b, _ := json.Marshal(steps["leave"])
		t.Fatalf("leave: %s", b)
	}
	if join := steps["join"].Items; len(join) != 1 || !strings.Contains(join[0].Preview.Summary, "engineering") {
		b, _ := json.Marshal(steps["join"])
		t.Fatalf("join: %s", b)
	}
	if a := steps["join_admin"]; a.On || !slices.Equal(a.Left, []string{"administrators"}) {
		t.Fatalf("administrator rights: %+v", a)
	}
	run, err := ops.RunTask(ctx, p.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if run = waitRun(t, ops, run.ID); run.State != tasks.RunDone {
		b, _ := json.Marshal(run)
		t.Fatalf("run: %s", b)
	}
	if got := groups("amara.okafor"); !slices.Equal(got, []string{"engineering"}) {
		t.Fatalf("after the run: %v", got)
	}
	undo, err := ops.UndoTaskRun(ctx, run.ID, nil, false)
	if err != nil || slices.ContainsFunc(undo.Steps, func(u client.TaskUndoStep) bool { return !u.OK }) {
		t.Fatalf("undo: %v %+v", err, undo.Steps)
	}
	if got := groups("amara.okafor"); !slices.Equal(got, []string{"sales"}) {
		t.Fatalf("after the undo: %v", got)
	}

	_, steps = plan("omar.haddad", "priya.nair")
	admin := steps["leave_admin"]
	if !admin.On || !admin.Optional || len(admin.Items) != 1 || !strings.Contains(admin.Items[0].Preview.Summary, "administrators") ||
		len(admin.Items[0].Problems) != 1 || !strings.Contains(admin.Items[0].Problems[0], "only member") {
		b, _ := json.Marshal(admin)
		t.Fatalf("leaving the administrators: %s", b)
	}
}
