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

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
)

// waitRun waits until the run is no longer running.
func waitRun(t *testing.T, ops *nodeOps, id string) client.TaskRun {
	t.Helper()
	ctx := context.Background()
	for range 100 {
		r, err := ops.TaskRun(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if r.State != tasks.RunRunning {
			return r
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the run did not finish")
	return client.TaskRun{}
}

// lockedTime reads whether Jonas Berg's account is turned off, through the search action's form.
func lockedTime(t *testing.T, ops *nodeOps) bool {
	t.Helper()
	ctx := context.Background()
	plan, err := ops.PreviewTask(ctx, "action:staff-directory:search", client.TaskRequest{Inputs: map[string]any{
		"filter": "(uid=jonas.berg)", "attributes": "pwdAccountLockedTime"}})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Report || len(plan.Results) != 1 {
		t.Fatalf("search: %+v", plan)
	}
	b, _ := json.Marshal(plan.Results)
	return strings.Contains(string(b), "000001010000Z")
}

func TestClientRunsSomeoneIsLeavingOnTheDemoDirectory(t *testing.T) {
	env, directory := startIndexedDemo(t)
	getenv := func(name string) string { return env[name] }
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	ctx := context.Background()

	list, err := ops.Tasks(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list, func(s client.TaskSummary) bool {
		return s.ID == "recipe:someone_leaving" && s.Title == "Someone is leaving" && s.Changes
	}) {
		t.Fatalf("tasks: %+v", list)
	}
	form, err := ops.TaskForm(ctx, "recipe:someone_leaving")
	if err != nil || len(form.Inputs) == 0 || form.Inputs[0].Pick != "person" {
		t.Fatalf("form: %v %+v", err, form)
	}

	found, err := ops.Find(ctx, "jonas berg", []string{"person"}, nil, 0, client.FindFor{})
	if err != nil || len(found.Groups) == 0 {
		t.Fatalf("find: %v %+v", err, found)
	}
	jonas := found.Groups[0].Items[0].ID
	plan, err := ops.PreviewTask(ctx, "recipe:someone_leaving", client.TaskRequest{Inputs: map[string]any{
		"person": map[string]any{"person": jonas}}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Changes < 2 || len(plan.Blocked) > 0 {
		t.Fatalf("plan: %+v", plan)
	}
	n := slices.IndexFunc(plan.Systems, func(s client.TaskSystemView) bool { return s.System == "staff-directory" && s.LeftOut == "" })
	if n < 0 {
		t.Fatalf("the directory is not in the plan: %+v", plan.Systems)
	}
	off := plan.Systems[n].Steps[0]
	if off.ID != "staff-directory/off" || len(off.Items) != 1 || off.Items[0].Preview == nil || off.Items[0].Preview.Summary == "" {
		t.Fatalf("turn off: %+v", off)
	}
	if lockedTime(t, ops) {
		t.Fatal("the preview turned the account off")
	}

	run, err := ops.RunTask(ctx, plan.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if run = waitRun(t, ops, run.ID); run.State != tasks.RunDone || !run.CanUndo || run.ByKind != "you" {
		t.Fatalf("run: %+v", run)
	}
	if !lockedTime(t, ops) {
		t.Fatal("the account is still on")
	}
	entries, err := activity.Read(directory, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(entries, func(e activity.Entry) bool {
		return e.Run == run.ID && e.Action == "disable" && e.Change && e.OK && e.Tool == activity.ClientTool
	}) {
		t.Fatalf("activity: %+v", entries)
	}

	undo, err := ops.UndoTaskRun(ctx, run.ID, []string{"staff-directory/off"}, false)
	if err != nil || len(undo.Steps) != 1 || !undo.Steps[0].OK {
		t.Fatalf("undo: %v %+v", err, undo)
	}
	if lockedTime(t, ops) {
		t.Fatal("undo left the account off")
	}

	// Started by an AI session, the run and what was taken back of it are in the session's record.
	id := approval.NewID()
	w, _ := recordFor(t, ops, id)
	again, err := ops.PreviewTask(ctx, "recipe:someone_leaving", client.TaskRequest{Inputs: map[string]any{
		"person": map[string]any{"person": jonas}}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(ctx, again.ID, tasks.By{Tool: "example-ai", AITool: "example-ai", Session: id}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	step(t, w, sessions.Step{What: sessions.Task, Run: r.ID, Title: "Someone is leaving"})
	if v := waitRun(t, ops, r.ID); v.Session != id {
		t.Fatalf("the run names no session: %+v", v)
	}
	ended := func(over func(*sessions.RunEnd) bool) *sessions.RunEnd {
		t.Helper()
		for until := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			d, err := ops.Session(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if end := d.Steps[0].Ended; end != nil && over(end) {
				return end
			} else if time.Now().After(until) {
				t.Fatalf("the record says %+v", end)
			}
		}
	}
	if end := ended(func(e *sessions.RunEnd) bool { return true }); end.State != tasks.RunDone || end.Changes == 0 || end.By != nil {
		t.Fatalf("the run ended: %+v", end)
	}
	if _, err := ops.UndoTaskRun(ctx, r.ID, []string{"staff-directory/off"}, false); err != nil {
		t.Fatal(err)
	}
	if end := ended(func(e *sessions.RunEnd) bool { return e.Undone > 0 }); end.Undone != 1 || end.By == nil || end.By.Kind != sessions.ByYou {
		t.Fatalf("taken back: %+v", end)
	}
}

func TestTasksCommandRunsAStepOnTheDemoDirectory(t *testing.T) {
	env, _ := startIndexedDemo(t)
	if code, out, errOut := invoke(t, env, "tasks", "list"); code != 0 || !strings.Contains(out, "task:staff-directory:unlock") {
		t.Fatalf("list: %d %s%s", code, out, errOut)
	}
	code, out, errOut := invoke(t, env, "tasks", "run", "task:staff-directory:unlock", "--input", "person=priya.nair@example.org", "--yes")
	if code != 0 || !strings.Contains(out, "1 change in 1 system") || !strings.Contains(out, "Unlock Priya Nair’s account") || !strings.Contains(out, "staff-directory/unlock: done") {
		t.Fatalf("run: %d %s%s", code, out, errOut)
	}
	code, out, errOut = invoke(t, env, "tasks", "run", "task:staff-directory:unlock", "--input", "person=jonas.berg@example.org", "--yes")
	if code != 0 || !strings.Contains(out, "Nothing to change: it is already so.") || strings.Contains(out, "done") {
		t.Fatalf("nothing to unlock: %d %s%s", code, out, errOut)
	}
	if code, out, _ := invoke(t, env, "tasks", "runs"); code != 0 || !strings.Contains(out, "Unlock an account") {
		t.Fatalf("runs: %d %s", code, out)
	}
}

func TestARunSaysWhoAndWhatItWasGiven(t *testing.T) {
	p := &tasks.Plan{
		Kinds: map[string]string{"who": "person", "laptop": "device", "typed": "person"},
		Inputs: map[string]any{
			"who":    map[string]any{"person": "p1", "title": "Mei Chen"},
			"laptop": map[string]any{"id": "42", "system": "Assets", "title": "Laptop 42"},
			"typed":  "someone@example.org",
		},
	}
	got := about(p)
	want := []client.TaskAbout{{Kind: "device", ID: "42", System: "Assets", Title: "Laptop 42"}, {Kind: "person", ID: "p1", Title: "Mei Chen"}}
	if !slices.Equal(got, want) {
		t.Fatalf("about: %+v", got)
	}
}

func TestTasksCommandSaysWhyAReadFailed(t *testing.T) {
	env, _, d := startDesk(t)
	run := func(task string, more ...string) (int, string) {
		t.Helper()
		code, out, errOut := invoke(t, env, append([]string{"tasks", "run", "task:desk:" + task}, more...)...)
		return code, out + errOut
	}
	if _, out := run("note_people"); !strings.Contains(out, "  = Look up the people\n") || strings.Contains(out, "failed") {
		t.Fatalf("a read that works: %s", out)
	}
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	for _, c := range []struct {
		task string
		more []string
	}{{"note_people", nil}, {"note_people", []string{"--yes"}}, {"note_anyway", nil}, {"note_anyway", []string{"--yes"}}} {
		_, out := run(c.task, c.more...)
		_, why, found := strings.Cut(out, "  ! Look up the people (failed): ")
		why, _, _ = strings.Cut(why, "\n")
		if !found || !strings.Contains(why, "403") || strings.Contains(out, "= Look up the people") {
			t.Errorf("%s %v: %s", c.task, c.more, out)
		}
	}
}

func TestAReportOnSeveralSystemsSaysWhichReadFailed(t *testing.T) {
	system := func(name string, it *tasks.Item) *tasks.System {
		return &tasks.System{Conn: name, Steps: []*tasks.Step{{Title: "Is it up?", On: true, State: it.State, Items: []*tasks.Item{it}}}}
	}
	var b strings.Builder
	printPlan(&b, &tasks.Plan{Task: tasks.PrefixEvery + "website:up", Report: true, Systems: []*tasks.System{
		system("example-org", &tasks.Item{State: tasks.StateRead, Shown: &tasks.Shown{Label: "Up", Value: "yes"}}),
		system("example-com", &tasks.Item{State: tasks.StateFailed, Message: "no answer"}),
		system("example-net", &tasks.Item{State: tasks.StateFailed}),
	}})
	out := b.String()
	if !strings.Contains(out, "\nexample-com\n  ! Is it up? (failed): no answer\n") ||
		!strings.Contains(out, "\nexample-net\n  ! Is it up? (failed): The check did not pass.\n") ||
		strings.Contains(out, "\nexample-org\n") {
		t.Fatal(out)
	}
}
