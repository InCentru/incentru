// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/tasks"
)

const echoTask = `{"name":"Say it twice","systems":{"a":{"integration":"echo"}},
 "inputs":[{"key":"what","label":"What to say?","type":"text","required":true}],
 "steps":[{"key":"one","system":"a","action":"echo","input":{"message":{"ask":"what"}}},
  {"key":"two","system":"a","action":"echo","optional":true,"input":{"message":{"always":"hello"}}}]}`

func addEcho(t *testing.T, ops *nodeOps, name string) {
	t.Helper()
	if _, err := ops.SaveConnection(context.Background(), client.ConnectionEdit{New: true, Name: name, Connector: "echo",
		Set: map[string]any{"note": "kept"}, Secrets: map[string]string{"prefix": "s3cret-value:"}}); err != nil {
		t.Fatal(err)
	}
}

func TestTasksCheckAndRunAFile(t *testing.T) {
	ops := testOps(t, nil)
	env := map[string]string{}
	for _, k := range []string{"INCENTRU_STATE_DIR", "HOME", "XDG_CONFIG_HOME"} {
		if v := ops.getenv(k); v != "" {
			env[k] = v
		}
	}
	files := filepath.Join(ops.directory, tasks.FilesDir)
	if err := os.MkdirAll(files, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) string {
		path := filepath.Join(files, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	in := func(args ...string) []string { return append(args, "--state-dir", ops.directory) }
	good := write("twice.json", echoTask)
	if code, out, errOut := invoke(t, env, in("tasks", "check", good)...); code != 0 || !strings.Contains(out, "was not checked") {
		t.Fatalf("without systems: %d %s%s", code, out, errOut)
	}
	addEcho(t, ops, "demo")
	if code, out, errOut := invoke(t, env, in("tasks", "check", good)...); code != 0 || !strings.Contains(out, "2 steps on demo") {
		t.Fatalf("check: %d %s%s", code, out, errOut)
	}
	bad := write("bad.json", strings.Replace(echoTask, `"action":"echo"`, `"action":"shout"`, 1))
	if code, _, errOut := invoke(t, env, in("tasks", "check", bad)...); code != 1 || !strings.Contains(errOut, "Step 1: demo has no shout.") {
		t.Fatalf("a wrong action: %d %s", code, errOut)
	}
	if code, out, _ := invoke(t, env, in("tasks", "list")...); code != 0 || !strings.Contains(out, "own:twice") {
		t.Fatalf("list: %d %s", code, out)
	}
	if code, out, _ := invoke(t, env, in("tasks", "show", "own:twice")...); code != 0 || !strings.Contains(out, "asks for what") || !strings.Contains(out, `always "hello"`) {
		t.Fatalf("show: %d %s", code, out)
	}
	if code, out, errOut := invoke(t, env, in("tasks", "run", "own:twice", "--input", "what=good morning", "--step", "@two=off")...); code != 0 ||
		!strings.Contains(out, "good morning") || strings.Contains(out, "hello") {
		t.Fatalf("run: %d %s%s", code, out, errOut)
	}
}

func TestSetupFileBringsTheTasksPeopleMade(t *testing.T) {
	ctx := context.Background()
	a, b := testOps(t, nil), testOps(t, nil)
	addEcho(t, a, "demo")
	task, err := contract.ParseOwnTask([]byte(echoTask))
	if err != nil {
		t.Fatal(err)
	}
	if task, err = tasks.NewOwnStore(a.directory, nil).Save(task); err != nil {
		t.Fatal(err)
	}
	p, err := collectSetup(a.directory)
	if err != nil || len(p.Tasks) != 1 {
		t.Fatalf("collected: %v %+v", err, p.Tasks)
	}
	for _, step := range []struct {
		preview     bool
		added, kept []string
	}{{true, []string{"Say it twice"}, []string{}}, {false, []string{"Say it twice"}, []string{}}, {false, []string{}, []string{"Say it twice"}}} {
		res, err := applySetup(ctx, b.directory, p, step.preview, nil)
		if err != nil || !slices.Equal(res.TasksAdded, step.added) || !slices.Equal(res.TasksKept, step.kept) {
			t.Fatalf("%+v: %v %+v", step, err, res)
		}
	}
	e, err := b.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	if d, err := e.Def(ctx, tasks.PrefixOwn+task.ID); err != nil || d.Problem != nil {
		t.Fatalf("the task does not run on the other computer: %v %+v", err, d.Problem)
	}
}

func TestATaskIsMadeSharedAndOpenedInTheApp(t *testing.T) {
	ctx := context.Background()
	ops, other := testOps(t, nil), testOps(t, nil)
	addEcho(t, ops, "mei-echo")
	made := contract.OwnTask{Name: "Tell the team", Systems: map[string]contract.OwnSystem{"s1": {Name: "mei-echo"}},
		Steps: []contract.OwnStep{
			{Key: "a", System: "s1", Action: "echo", Input: map[string]contract.OwnValue{"message": {Always: "Write to mei.chen@example.org"}}},
			{Key: "b", System: "s1", Action: "echo", Input: map[string]contract.OwnValue{"message": {Always: "Done"}}}}}
	saved, err := ops.SaveOwnTask(ctx, "", made)
	if err != nil || saved.Task.Systems["s1"].ID == "" || saved.Task.Systems["s1"].Integration != "echo" {
		t.Fatalf("saved: %v %+v", err, saved)
	}
	if got, err := ops.OwnTask(ctx, saved.ID); err != nil || got.Problem != "" || got.Forms[0] != "action:mei-echo:echo" {
		t.Fatalf("read again: %v %+v", err, got)
	}
	file, err := ops.ShareOwnTask(ctx, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(file.Text), "mei") || len(file.Asked) != 1 || file.Name != "tell-the-team.json" ||
		len(file.Look.Questions) != 1 || slices.Contains(file.Look.Steps[0].Systems, "mei-echo") {
		t.Fatalf("the file: %+v", file)
	}

	if _, err := other.OpenOwnTask(ctx, `{"name":"x","run":"now"}`, nil); err == nil {
		t.Fatal("a file with something unknown in it opened")
	}
	look, err := other.OpenOwnTask(ctx, file.Text, nil)
	if err != nil || look.Problem == "" || len(look.Systems) != 1 || len(look.Systems[0].Choices) != 0 {
		t.Fatalf("without the system: %v %+v", err, look)
	}
	addEcho(t, other, "one")
	addEcho(t, other, "two")
	if look, err = other.OpenOwnTask(ctx, file.Text, nil); err != nil || look.Problem == "" || look.Systems[0].Chosen != "" {
		t.Fatalf("with two to choose from: %v %+v", err, look)
	}
	look, err = other.OpenOwnTask(ctx, file.Text, map[string]string{look.Systems[0].Key: "two"})
	if err != nil || look.Problem != "" || look.Steps[1].Details[0].Says != "Done" {
		t.Fatalf("chosen: %v %+v", err, look)
	}
	if list, _ := other.Tasks(ctx, ""); slices.ContainsFunc(list, func(k client.TaskSummary) bool { return k.Own }) {
		t.Fatal("opening a file added it")
	}
	added, err := other.SaveOwnTask(ctx, "", look.Task)
	if err != nil || added.Task.Systems[look.Systems[0].Key].Name != "two" {
		t.Fatalf("added: %v %+v", err, added)
	}
	if err := other.DeleteOwnTask(ctx, added.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := other.OwnTask(ctx, added.ID); err == nil {
		t.Fatal("a deleted task is still there")
	}
}
