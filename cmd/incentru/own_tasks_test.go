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
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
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
	odd := filepath.Join(t.TempDir(), "odd.json")
	if err := os.WriteFile(odd, []byte(`{"version":2,"name":"Odd","steps":[{"key":"a","every":"announcement"}],"when":[{"key":"w","name":"W","if":"1 +","on":{"schedule":{"every":"day","at":"08:00"}}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := invoke(t, env, in("tasks", "check", odd)...); code != 1 || !strings.Contains(errOut, "when 1: if") {
		t.Fatalf("a start that cannot be worked out: %d %s", code, errOut)
	}
	if code, _, errOut := invoke(t, env, in("tasks", "check", bad)...); code != 1 || !strings.Contains(errOut, "Step 1: demo has no shout.") {
		t.Fatalf("a wrong action: %d %s", code, errOut)
	}
	if code, out, _ := invoke(t, env, in("tasks", "list")...); code != 0 || !strings.Contains(out, "own:twice") {
		t.Fatalf("list: %d %s", code, out)
	}
	for id, want := range map[string]string{"own:twice": `"action": "echo"`, "recipe:announcement": `"every": "announcement"`, "announcement": `"every": "announcement"`} {
		code, out, errOut := invoke(t, env, in("tasks", "file", id)...)
		if _, err := contract.ParseOwnTask([]byte(out)); code != 0 || err != nil || !strings.Contains(out, want) {
			t.Fatalf("the file of %s: %d %v %s%s", id, code, err, out, errOut)
		}
	}
	for _, id := range []string{"recipe:administrators", "task:demo:x", "own:none"} {
		if code, out, errOut := invoke(t, env, in("tasks", "file", id)...); code != 1 || out != "" || errOut == "" {
			t.Fatalf("%s has no file: %d %s%s", id, code, out, errOut)
		}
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
		res, err := applySetup(ctx, b.directory, p, step.preview, false, nil)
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
	saved, err := ops.SaveOwnTask(ctx, "", "", made, nil)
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
	added, err := other.SaveOwnTask(ctx, "", "", look.Task, nil)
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

func TestOpenTaskFileNamesFieldsFromEachComparisonList(t *testing.T) {
	r := exampleOrg(t)
	look, err := r.ops.OpenOwnTask(context.Background(), `{"version":2,"name":"Update matching accounts",
	 "systems":{"dir":{"integration":"ldap"}},
	 "steps":[
	  {"key":"people","system":"dir","action":"search","input":{"filter":{"always":"(objectClass=inetOrgPerson)"}}},
	  {"key":"accounts","system":"dir","action":"search","input":{"filter":{"always":"(objectClass=inetOrgPerson)"}}},
	  {"key":"diff","list":{"do":"compare","first":{"step":"people","list":"rows","by":"dn"},
	   "second":{"step":"accounts","list":"rows","by":"dn"}}},
	  {"key":"loop","each":{"step":"diff","list":"same","steps":[
	   {"key":"first","system":"dir","action":"modify","input":{"dn":{"item":"first.dn"},
	    "changes":{"always":{"title":{"op":"replace","values":["Engineer"]}}}}},
	   {"key":"second","system":"dir","action":"modify","input":{"dn":{"item":"second.dn"},
	    "changes":{"always":{"title":{"op":"replace","values":["Engineer"]}}}}}
	  ]}},
	  {"key":"kept","list":{"do":"keep","step":"diff","list":"same","fields":["second.dn"]}},
	  {"key":"one","system":"dir","action":"modify","each":{"step":"kept","list":"items"},"input":{"dn":{"item":"second.dn"},
	   "changes":{"always":{"title":{"op":"replace","values":["Engineer"]}}}}},
	  {"key":"alone","each":{"step":"people","list":"rows","steps":[
	   {"key":"change","system":"dir","action":"modify","input":{"dn":{"item":"dn"},
	    "changes":{"always":{"title":{"op":"replace","values":["Engineer"]}}}}}
	  ]}}
	 ]}`, nil)
	if err != nil || look.Problem != "" || len(look.Steps) != 7 || len(look.Steps[3].Steps) != 2 {
		t.Fatalf("opening the task: %v %+v", err, look)
	}
	for _, x := range []struct {
		step client.OwnTaskStep
		want string
	}{
		{look.Steps[3].Steps[0], "“Dn” from the first list of the comparison"},
		{look.Steps[3].Steps[1], "“Dn” from the second list of the comparison"},
		{look.Steps[5], "“Dn” from the second list of the comparison"},
		{look.Steps[6].Steps[0], "“Dn” of each one"},
	} {
		detail := client.TaskDetail{Label: "Full name (DN)", Kind: "from", Says: x.want}
		if !slices.Contains(x.step.Details, detail) {
			t.Errorf("want %+v among %+v", detail, x.step.Details)
		}
	}
}

func TestAJobAnAIToolWroteIsSavedAndRunsWithoutIt(t *testing.T) {
	ctx := context.Background()
	vars := standaloneEnv(t)
	installChanged(t, vars, "example_helpdesk", func(map[string]any) {})
	ops := testOps(t, vars)
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "demo", Connector: "example_helpdesk",
		Set: map[string]any{"base_url": "https://helpdesk.example.org"}, Secrets: map[string]string{"api_token": "not-a-real-token"}}); err != nil {
		t.Fatal(err)
	}
	e, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	task, err := contract.ParseOwnTask([]byte(`{"name":"Remind","systems":{"a":{"integration":"example_helpdesk"}},
	 "steps":[{"key":"one","system":"a","action":"list_tickets"},
	  {"key":"two","system":"a","action":"add_comment",
	   "each":{"step":"one","list":"tickets","where":[{"field":"assignee","is":"is_not","value":["Mei","Priya"]},{"field":"status","is":"empty"}]},
	   "input":{"ticket_id":{"item":"id"},"body":{"always":"Any news?"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	conns, err := e.Conns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	task.Systems["a"] = contract.OwnSystem{Integration: "example_helpdesk", ID: conns[0].ID, Name: "demo"}
	w, err := e.Written().Save(tasks.Written{Task: task, AITool: "Example AI", Time: time.Now(), Filled: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := tasks.PrefixWritten + w.ID

	list, err := ops.WrittenTasks(ctx)
	if err != nil || len(list) != 1 || !list[0].Written || list[0].AITool != "Example AI" || list[0].ID != id {
		t.Fatalf("listed: %v %+v", err, list)
	}
	if all, _ := ops.Tasks(ctx, ""); slices.ContainsFunc(all, func(k client.TaskSummary) bool { return k.Written }) {
		t.Error("it is among the tasks before anyone saved it")
	}
	if f, err := ops.TaskForm(ctx, "action:demo:list_tickets"); err != nil || !slices.Contains(f.Outputs, client.TaskOutput{Path: "tickets.id", Label: "Tickets · Id", Many: true, List: "tickets", ListLabel: "Tickets", Field: "id"}) {
		t.Fatalf("what the list gives: %v %+v", err, f.Outputs)
	}
	if f, err := ops.TaskForm(ctx, id); err != nil || !f.Written || f.Problem != "" || f.Look == nil || len(f.Look.Steps[1].Each) != 3 {
		t.Fatalf("its form: %v %+v", err, f)
	}
	change := approval.Change{Input: `{"task":"` + id + `"}`}
	written := func(c approval.Change) *client.ApprovalWritten {
		if w := ops.writtenOf(c); w != nil {
			return ops.approvalWritten(ctx, w)
		}
		return nil
	}
	v := written(change)
	if v == nil || v.ID != w.ID || v.Look.Problem != "" || len(v.Look.Steps) != 2 {
		t.Fatalf("its approval: %+v", v)
	}
	want := []string{"For each one from “List tickets” in demo", "Only when Assignee is not “Mei” or “Priya”", "Only when Status is empty"}
	if s := v.Look.Steps[1]; !slices.Equal(s.Each, want) || s.Details[1].Says != "“Id” of each one" {
		t.Fatalf("its steps in words: %q %+v", s.Each, s.Details)
	}
	if written(approval.Change{Input: `{"task":"own:x"}`}) != nil {
		t.Error("another task is taken for one an AI tool wrote")
	}

	draft, err := ops.WrittenTask(ctx, w.ID)
	if err != nil || draft.ID != "" || len(draft.Forms) != 2 {
		t.Fatalf("for the editor: %v %+v", err, draft)
	}
	// Its form and its draft show the values behind two placeholders, which is recorded.
	entries, err := activity.Read(ops.directory, time.Time{})
	entries = slices.DeleteFunc(entries, func(a activity.Entry) bool { return a.Reveal != "job" })
	if err != nil || len(entries) != 2 || entries[0].Revealed != 2 {
		t.Fatalf("activity: %+v %v", entries, err)
	}
	saved, err := ops.SaveOwnTask(ctx, "", w.ID, draft.Task, nil)
	if err != nil || saved.ID == "" {
		t.Fatalf("saved: %v", err)
	}
	if list, _ := ops.WrittenTasks(ctx); len(list) != 0 {
		t.Error("a saved one is still offered")
	}
	if v := written(change); v == nil || v.Saved != saved.ID {
		t.Errorf("the approval of a saved one: %+v", v)
	}

	// The same from a terminal, and one nobody wants.
	env := map[string]string{}
	for _, k := range []string{"INCENTRU_STATE_DIR", "HOME", "XDG_CONFIG_HOME"} {
		if v := ops.getenv(k); v != "" {
			env[k] = v
		}
	}
	w.ID = ""
	if w, err = e.Written().Save(w); err != nil {
		t.Fatal(err)
	}
	id = tasks.PrefixWritten + w.ID
	in := func(args ...string) []string { return append(args, "--state-dir", ops.directory) }
	if code, out, _ := invoke(t, env, in("tasks", "written")...); code != 0 || !strings.Contains(out, id) || !strings.Contains(out, "own:"+saved.ID) {
		t.Fatalf("tasks written: %d %s", code, out)
	}
	if code, out, errOut := invoke(t, env, in("tasks", "save", id, "--name", "Say more")...); code != 0 || !strings.Contains(out, "Saved as own:") {
		t.Fatalf("tasks save: %d %s%s", code, out, errOut)
	}
	if code, _, errOut := invoke(t, env, in("tasks", "save", id)...); code != 1 || !strings.Contains(errOut, "saved already") {
		t.Fatalf("saved twice: %d %s", code, errOut)
	}
	w.ID = ""
	if w, err = e.Written().Save(w); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := invoke(t, env, in("tasks", "save", tasks.PrefixWritten+w.ID, "--over", "own:none")...); code != 1 {
		t.Fatalf("saved over a task that isn't there: %d", code)
	}
	if code, out, errOut := invoke(t, env, in("tasks", "save", tasks.PrefixWritten+w.ID, "--over", "own:"+saved.ID)...); code != 0 || !strings.Contains(out, "Saved as own:"+saved.ID+".") {
		t.Fatalf("saved over: %d %s%s", code, out, errOut)
	}
	if f, err := e.Own().Get(saved.ID); err != nil || f.Task.Name != saved.Task.Name {
		t.Fatalf("saved over: %v %q", err, f.Task.Name)
	}
	if code, out, _ := invoke(t, env, in("tasks", "show", "own:"+saved.ID)...); code != 0 || !strings.Contains(out, "For each one from") || !strings.Contains(out, "id of each one") {
		t.Fatalf("tasks show: %d %s", code, out)
	}
	w.ID = ""
	if w, err = e.Written().Save(w); err != nil {
		t.Fatal(err)
	}
	if err := ops.DismissWrittenTask(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := ops.WrittenTasks(ctx); len(list) != 0 {
		t.Error("one turned down is still offered")
	}
}

const sampleTask = `{"version":2,"name":"Greet","systems":{"s":{"integration":"echo"}},"inputs":[{"key":"who","label":"Who?","type":"text","default":"Ann"}],"steps":[
 {"key":"a","system":"s","action":"echo","input":{"message":{"text":"Hello {ask.who}"}}},
 {"key":"b","system":"s","action":"echo","if":[{"from":{"step":"a","value":"message"},"is":"contains","value":"ann"}],"input":{"message":{"formula":"upper(steps.a.message)"}}},
 {"key":"c","system":"s","action":"echo","if":[{"ask":"who","is":"is","value":"Bo"}],"input":{"message":{"text":"{steps.b.message} on {today}"}}}]}`

func TestATaskThatWorksThingsOutIsShownAndTried(t *testing.T) {
	ctx := context.Background()
	ops := testOps(t, nil)
	addEcho(t, ops, "one")
	look, err := ops.OpenOwnTask(ctx, sampleTask, nil)
	if err != nil || look.Problem != "" {
		t.Fatalf("%v %+v", err, look)
	}
	if d := look.Steps[0].Details[0]; d.Kind != "text" || d.Says != "Hello «Who?»" {
		t.Errorf("a text: %+v", d)
	}
	b, c := look.Steps[1], look.Steps[2]
	if b.Details[0].Kind != "formula" || b.Details[0].Says != "upper(steps.a.message)" || len(b.If) != 1 || !strings.Contains(b.If[0], "Message") || !strings.Contains(b.If[0], "ann") {
		t.Errorf("a formula under a condition: %+v", b)
	}
	if !strings.Contains(c.Details[0].Says, "» on «The day it runs»") {
		t.Errorf("a text: %+v", c.Details)
	}
	got, err := ops.SampleOwnTask(ctx, look.Task)
	if err != nil || len(got.Steps) != 3 || got.Steps[0].Values[0].Value != "Hello Ann" || !strings.Contains(got.Steps[1].Values[0].Value, "HELLO ANN") ||
		got.Steps[2].Note == "" || len(got.Steps[2].Values) != 0 {
		t.Fatalf("tried: %v %+v", err, got)
	}
	saved, err := ops.SaveOwnTask(ctx, "", "", look.Task, nil)
	if err != nil {
		t.Fatal(err)
	}
	if own, err := ops.OwnTask(ctx, saved.ID); err != nil || own.Look == nil || len(own.Look.Steps) != 3 || own.Look.Problem != "" {
		t.Fatalf("read again: %v %+v", err, own)
	}
	if file, err := ops.ShareOwnTask(ctx, saved.ID); err != nil || !strings.Contains(file.Text, `"version": 2`) {
		t.Fatalf("shared: %v %s", err, file.Text)
	}
}

func TestAFormulaOverAHiddenValueIsSaidToBeHidden(t *testing.T) {
	r := exampleOrg(t)
	task, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Sort the staff","systems":{"dir":{"integration":"ldap"}},
	 "steps":[{"key":"find","system":"dir","action":"search","input":{"filter":{"always":"(objectClass=inetOrgPerson)"}}},
	  {"key":"loop","each":{"step":"find","list":"rows","steps":[
	   {"key":"set","system":"dir","action":"modify","input":{"dn":{"formula":"lower(item.dn)"},"changes":{"formula":"{'title': {'op':'replace','values':['x']}}"}}}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	draft, err := r.ops.DraftOwnTask(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	// A search filter and a name in the directory take a text, which escapes what is put into it.
	if len(draft.Problems) != 1 || draft.Problems[0].Step != "set" || draft.Problems[0].Part != "input.dn" {
		t.Errorf("problems: %+v", draft.Problems)
	}
	if got := draft.Steps["set"].Hidden; !slices.Equal(got, []string{"input.dn"}) {
		t.Errorf("hidden: %v", got)
	}
	fields := map[string]client.OwnTaskField{}
	for _, f := range draft.Steps["loop"].Item.Fields {
		fields[f.Path] = f
	}
	if f := fields["dn"]; !f.Hidden || f.YesNo {
		t.Errorf("a name in the directory: %+v", f)
	}
	if f := fields["turned_off"]; !f.YesNo {
		t.Errorf("a yes or no: %+v", f)
	}
}
