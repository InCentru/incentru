// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/tasks"
)

const joiningTask = "recipe:someone_joining"

// demoBind signs in to the demo directory, with nothing when dn is empty.
func demoBind(t *testing.T, directory, dn, password string) (*ldap.Conn, error) {
	t.Helper()
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	data, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(data.Connections, func(c local.Connection) bool { return c.Name == demoDirectoryName })
	uri, _ := data.Connections[i].Config["uri"].(string)
	c, err := ldap.DialURL(uri)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c, c.Bind(dn, password)
}

// takenIn are the systems in which the suggested login is taken, sorted.
func takenIn(s client.TaskSuggestion) []string {
	var out []string
	for _, t := range s.Taken {
		if t.Input == "login" {
			out = append(out, t.System)
		}
	}
	slices.Sort(out)
	return out
}

func TestSomeoneJoinsOnTheDemoDirectory(t *testing.T) {
	env, directory := startIndexedDemo(t)
	getenv := func(name string) string { return env[name] }
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	ctx := context.Background()

	form, err := ops.TaskForm(ctx, joiningTask)
	if err != nil {
		t.Fatal(err)
	}
	if !form.Suggests || form.Starts != "start" || slices.Contains(form.Picks, "person") ||
		slices.ContainsFunc(form.Inputs, func(in client.TaskInput) bool { return strings.Contains(in.Type, "password") }) {
		t.Fatalf("form: %+v", form)
	}
	in := map[string]any{"first_name": "Mei", "last_name": "Chen", "colleague": "omar.haddad@example.org"}
	s, err := ops.SuggestTask(ctx, joiningTask, in)
	if err != nil || s.Login != "mei.chen2" || s.Email != "mei.chen2@example.org" {
		t.Fatalf("suggested: %v %+v", err, s)
	}
	in["login"] = "mei.chen"
	if s, err = ops.SuggestTask(ctx, joiningTask, in); err != nil || !slices.Equal(takenIn(s), []string{"chat", "devices", demoSuiteName, demoDirectoryName}) {
		t.Fatalf("taken: %v %+v", err, s)
	}
	only := []string{demoDirectoryName}
	if p, err := ops.PreviewTask(ctx, joiningTask, client.TaskRequest{Inputs: in, Only: only}); err != nil || len(p.Blocked) == 0 {
		t.Fatalf("a taken login: %v %+v", err, p.Blocked)
	}

	in["first_name"], in["last_name"], in["login"] = "Zoë", "Müller", ""
	plan, err := ops.PreviewTask(ctx, joiningTask, client.TaskRequest{Inputs: in, Only: only})
	if err != nil || len(plan.Blocked) > 0 {
		t.Fatalf("plan: %v %+v", err, plan.Blocked)
	}
	steps := map[string]client.TaskStepView{}
	for _, st := range plan.Systems[0].Steps {
		steps[strings.TrimPrefix(st.ID, demoDirectoryName+"/")] = st
	}
	if n := steps["groups"].Names; !slices.Equal(n, []string{"engineering"}) {
		t.Fatalf("groups: %v", n)
	}
	if a := steps["admin"]; a.On || !slices.Equal(a.Left, []string{"administrators"}) {
		t.Fatalf("administrator rights: %+v", a)
	}

	run, err := ops.RunTask(ctx, plan.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if run = waitRun(t, ops, run.ID); run.State != tasks.RunDone || run.Passwords != tasks.MadeReady || run.Welcome == nil {
		b, _ := json.Marshal(run)
		t.Fatalf("run: %s", b)
	}
	made, err := ops.TaskPasswords(ctx, run.ID)
	if err != nil || len(made) != 1 || made[0].Login != "zoe.muller" || made[0].System != demoDirectoryName {
		t.Fatalf("passwords: %v %d", err, len(made))
	}
	password := made[0].Password
	if !strings.Contains(run.Welcome.Text, "zoe.muller") || strings.Contains(run.Welcome.Text, password) {
		t.Fatalf("welcome: %s", run.Welcome.Text)
	}
	if again, err := ops.TaskPasswords(ctx, run.ID); err != nil || len(again) != 0 {
		t.Fatalf("shown twice: %v %d", err, len(again))
	}
	dn := "uid=zoe.muller," + demo.PeopleDN
	if _, err := demoBind(t, directory, dn, password); err != nil {
		t.Fatalf("the new person cannot sign in: %v", err)
	}
	// No file incentru keeps holds the password.
	_ = filepath.WalkDir(directory, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if raw, _ := os.ReadFile(p); strings.Contains(string(raw), password) {
			t.Errorf("%s holds the made password", filepath.Base(p))
		}
		return nil
	})

	undo, err := ops.UndoTaskRun(ctx, run.ID, nil, false)
	if err != nil || slices.ContainsFunc(undo.Steps, func(u client.TaskUndoStep) bool { return !u.OK }) {
		t.Fatalf("undo: %v %+v", err, undo.Steps)
	}
	if undo.Run.Welcome != nil {
		t.Fatal("an undone run still welcomes the person")
	}
	if _, err := demoBind(t, directory, dn, password); err == nil {
		t.Fatal("the account is still there")
	}
	found, err := ops.PreviewTask(ctx, "action:staff-directory:search", client.TaskRequest{Inputs: map[string]any{
		"filter": "(member=" + dn + ")", "attributes": "cn"}})
	if b, _ := json.Marshal(found.Results); err != nil || strings.Contains(string(b), "engineering") {
		t.Fatalf("still in a group: %v %s", err, b)
	}
}

func TestTasksCommandShowsMadePasswordsOnATerminalOnly(t *testing.T) {
	env, directory := startIndexedDemo(t)
	run := func(login string) string {
		t.Helper()
		code, out, errOut := invoke(t, env, "tasks", "run", joiningTask, "--input", "first_name=Ana", "--input", "last_name=Pop",
			"--input", "login="+login, "--input", "email="+login+"@example.org", "--input", "colleague=omar.haddad@example.org", "--yes")
		if code != 0 || !strings.Contains(out, "Add Ana Pop to engineering") ||
			!strings.Contains(out, "Left out: administrator rights (administrators)") {
			t.Fatalf("run: %d %s%s", code, out, errOut)
		}
		return out
	}
	// Into a pipe: the app runs it, and nothing is printed.
	if out := run("ana.one"); !strings.Contains(out, "shown once in the app") || strings.Contains(out, "First passwords, shown only now") {
		t.Fatalf("into a pipe: %s", out)
	}
	oldIn, oldOut := stdinIsTerminal, stdoutIsTerminal
	stdinIsTerminal, stdoutIsTerminal = func() bool { return true }, func(io.Writer) bool { return true }
	t.Cleanup(func() { stdinIsTerminal, stdoutIsTerminal = oldIn, oldOut })
	out := run("ana.two")
	m := regexp.MustCompile(`staff-directory\s+ana\.two\s+(\S+)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("on a terminal: %s", out)
	}
	if _, err := demoBind(t, directory, "uid=ana.two,"+demo.PeopleDN, m[1]); err != nil {
		t.Fatalf("the printed password does not work: %v", err)
	}
}

func TestTheWelcomeLeavesOutASystemThePersonCannotSignInTo(t *testing.T) {
	part := func(conn string, out map[string]any) *tasks.System {
		return &tasks.System{Conn: conn, SignIn: "https://" + conn + ".example.org", Bound: map[string]any{"login": "zoe"},
			Steps: []*tasks.Step{{Changes: true, Items: []*tasks.Item{{State: tasks.StateDone, Out: out}}}}}
	}
	devices := part("devices", map[string]any{"can_sign_in": false})
	run := func(systems ...*tasks.System) *tasks.Run {
		return &tasks.Run{State: tasks.RunDone, Plan: &tasks.Plan{Systems: systems,
			Person: &tasks.NewPerson{FirstName: "Zoë", Login: "zoe", Email: "zoe@example.org"}}}
	}
	e := tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return nil, nil }})
	o := &nodeOps{}
	w := o.welcome(context.Background(), e, run(part("chat", map[string]any{"id": "1"}), devices))
	if w == nil || !strings.Contains(w.Text, "https://chat.example.org") || strings.Contains(w.Text, "devices") {
		t.Fatalf("welcome: %+v", w)
	}
	if w = o.welcome(context.Background(), e, run(devices)); w != nil {
		t.Fatalf("a welcome with no account to sign in to: %+v", w)
	}
}
