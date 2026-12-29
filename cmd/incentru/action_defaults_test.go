// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/tasks"
)

// deskModule has a list with a default limit, and a change with a yes or no that is on by default.
const deskModule = `{"contract":1,"kind":"declarative","language":6,"key":"example_desk","name":"Example Desk","version":"1.0.0",
"publisher":"Example Org","category":"helpdesk","description":"People and notes in Example Desk.","logo":"logo.svg",
"capabilities":["test"],"privacy":{"classes":{"name":"personal","people":"personal","more":"organisational"}},
"connection":{"fields":[{"key":"base_url","label":"Address","type":"url","required":true,"group":"simple","help":"The address you open Example Desk at."}],"setup":["Create an account."]},
"base_url":"conn.base_url",
"test":{"requests":[{"name":"me","method":"GET","path":"'/people'"}],"output":"{'ok': true}"},
"actions":{
  "list_people":{"title":"List people","description":"Lists people.","read_only":true,
    "input_schema":{"type":"object","properties":{"max":{"type":"integer","description":"the most to list"}}},
    "output_schema":{"type":"object","properties":{"people":{"type":"array"},"more":{"type":"boolean"}}},
    "defaults":{"max":3},
    "requests":[{"name":"list","method":"GET","path":"'/people'","query":{"max":"string(int(input.max))"}}],
    "output":"{'people': r.list.body.people, 'more': r.list.body.more}"},
  "add_note":{"title":"Add a note","description":"Adds a note.","require":["text"],"output_schema":{"type":"object","properties":{"ok":{"type":"boolean"}}},"undo":false,
    "input_schema":{"type":"object","properties":{"text":{"type":"string"},"private":{"type":"boolean"},
      "hours":{"type":"integer"},"pinned":{"type":"boolean"}},"required":["text"]},
    "defaults":{"private":true,"hours":2,"pinned":null},
    "requests":[{"name":"add","method":"POST","path":"'/notes'",
      "json":"{'text': input.text, 'private': input.private, 'hours': int(input.hours), 'pinned': input.pinned}"}],
    "output":"{'ok': true}"}
},
"tasks":[{"key":"note_twice","title":"Note now and later","family":"helpdesk","steps":[
  {"key":"now","title":"Add a note","action":"add_note","input":{"text":"'Hi'"}},
  {"key":"later","title":"Add another","action":"add_note","input":{"text":"'Again'"},"wait_days":2}]},
 {"key":"note_people","title":"Note everyone","family":"helpdesk","steps":[
  {"key":"people","title":"Look up the people","action":"list_people"},
  {"key":"note","title":"Add their notes","action":"add_note","each":"steps.people.out.people","input":{"text":"item.name"}}]},
 {"key":"note_anyway","title":"Note after looking","family":"helpdesk","steps":[
  {"key":"people","title":"Look up the people","action":"list_people"},
  {"key":"note","title":"Add a note","action":"add_note","input":{"text":"'Hi'"}}]}]}`

// desk is a system that keeps what it was asked. It takes slow to add a note, and refuses it
// when broken. When closed it refuses to list people.
type desk struct {
	mu     sync.Mutex
	notes  []string
	slow   time.Duration
	broken bool
	closed bool
}

func (d *desk) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPost {
		b, _ := io.ReadAll(r.Body)
		var v any
		_ = json.Unmarshal(b, &v)
		b, _ = json.Marshal(v)
		d.mu.Lock()
		slow, broken := d.slow, d.broken
		d.mu.Unlock()
		time.Sleep(slow)
		if broken {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		d.mu.Lock()
		d.notes = append(d.notes, string(b))
		d.mu.Unlock()
		_, _ = w.Write([]byte(`{}`))
		return
	}
	d.mu.Lock()
	closed := d.closed
	d.mu.Unlock()
	if closed {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	people := []string{"Mei Chen", "Jonas Berg", "Ana Pop", "Omar Haddad", "Lena Vogel"}
	n := len(people)
	switch m := r.URL.Query().Get("max"); m {
	case "0", "1":
		n = 1 // what this system makes of a limit of 0
	case "3":
		n = 3
	}
	var list []map[string]string
	for _, p := range people[:n] {
		list = append(list, map[string]string{"name": p})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"people": list, "more": n < len(people)})
}

// last is the note added last.
func (d *desk) last(t *testing.T) string {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.notes) == 0 {
		t.Fatal("no note was added")
	}
	n := d.notes[len(d.notes)-1]
	d.notes = nil
	return n
}

func startDesk(t *testing.T) (map[string]string, *nodeOps, *desk) {
	t.Helper()
	env := standaloneEnv(t)
	d := &desk{}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "connector.json"), []byte(deskModule), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "logo.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M4 4h16v16H4z"/></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := invoke(t, env, "integrations", "install", "--dev", dir); code != 0 {
		t.Fatalf("install: %d %s%s", code, out, errOut)
	}
	if code, out, errOut := invoke(t, env, "connection", "add", "example_desk", "--name", "desk", "--set", "base_url="+srv.URL); code != 0 {
		t.Fatalf("add: %d %s%s", code, out, errOut)
	}
	getenv := func(k string) string { return env[k] }
	store, err := local.Open(stateDir("", getenv))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Key(); err != nil {
		t.Fatal(err)
	}
	return env, &nodeOps{directory: stateDir("", getenv), explicitDir: true, getenv: getenv, log: quietLog()}, d
}

// The notes the three ways of running an action send, for what was given.
const (
	noteAsDefault = `{"hours":2,"pinned":null,"private":true,"text":"Hi"}`
	noteAsGiven   = `{"hours":0,"pinned":false,"private":false,"text":"Hi"}`
)

func TestAnActionsDefaultsApplyInTheApp(t *testing.T) {
	_, ops, d := startDesk(t)
	ctx := context.Background()
	form, err := ops.TaskForm(ctx, "action:desk:add_note")
	if err != nil {
		t.Fatal(err)
	}
	shown := map[string]any{}
	for _, in := range form.Inputs {
		shown[in.Key] = in.Default
	}
	if shown["private"] != true || shown["hours"] != 2.0 || shown["pinned"] != nil {
		t.Fatalf("the form shows %v", shown)
	}
	plan := func(id, body string) client.TaskPlan {
		t.Helper()
		var req client.TaskRequest
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			t.Fatal(err)
		}
		p, err := ops.PreviewTask(ctx, id, req)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for body, want := range map[string]string{
		`{"inputs":{"text":"Hi"}}`:                                                   noteAsDefault,
		`{"inputs":{"text":"Hi","private":null,"hours":""}}`:                         noteAsDefault,
		`{"inputs":{"text":"Hi","private":false,"hours":0,"pinned":false}}`:          noteAsGiven,
		`{"inputs":{"text":"Hi","private":"false","hours":"0","pinned":"no"}}`:       noteAsGiven,
		`{"inputs":{"text":"Hi","private":true,"hours":2,"pinned":null},"steps":{}}`: noteAsDefault,
	} {
		r, err := ops.RunTask(ctx, plan("action:desk:add_note", body).ID, time.Time{}, false)
		if err != nil {
			t.Fatal(err)
		}
		if r = waitRun(t, ops, r.ID); r.State != tasks.RunDone {
			t.Fatalf("%s: %+v", body, r)
		}
		if got := d.last(t); got != want {
			t.Errorf("%s sent %s, want %s", body, got, want)
		}
	}
	for body, want := range map[string]struct {
		rows int
		cut  bool
	}{`{}`: {3, true}, `{"inputs":{"max":0}}`: {1, true}, `{"inputs":{"max":50}}`: {5, false}} {
		p := plan("action:desk:list_people", body)
		if len(p.Results) != 1 || len(p.Results[0].Rows) != want.rows || p.Results[0].Cut != want.cut {
			t.Errorf("%s: %+v", body, p.Results)
		}
	}
}

func TestAnActionsDefaultsApplyOnTheCommandLine(t *testing.T) {
	env, _, d := startDesk(t)
	run := func(args ...string) string {
		t.Helper()
		code, out, errOut := invoke(t, env, append([]string{"tasks", "run"}, args...)...)
		if code != 0 {
			t.Fatalf("%v: %d %s%s", args, code, out, errOut)
		}
		return out
	}
	if out := run("action:desk:list_people"); !strings.Contains(out, "Ana Pop") || !strings.Contains(out, "Showing the first 3.") {
		t.Fatalf("list: %s", out)
	}
	if out := run("action:desk:list_people", "--input", "max=50"); !strings.Contains(out, "Lena Vogel") || strings.Contains(out, "Showing") {
		t.Fatalf("whole list: %s", out)
	}
	run("action:desk:add_note", "--yes", "--input", "text=Hi")
	if got := d.last(t); got != noteAsDefault {
		t.Errorf("sent %s", got)
	}
	run("action:desk:add_note", "--yes", "--input", "text=Hi", "--input", "private=no", "--input", "hours=0", "--input", "pinned=false")
	if got := d.last(t); got != noteAsGiven {
		t.Errorf("sent %s", got)
	}
	if code, _, _ := invoke(t, env, "tasks", "run", "action:desk:add_note", "--yes", "--input", "text=Hi", "--input", "private=maybe"); code == 0 {
		t.Error("a yes or no took maybe")
	}
}

func TestAnActionsDefaultsApplyInARoutine(t *testing.T) {
	env, ops, d := startDesk(t)
	dir := filepath.Join(ops.directory, "routines.d")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ input, want string }{
		"empty": {`{"text":"'Hi'"}`, noteAsDefault},
		"given": {`{"text":"'Hi'","private":"false","hours":"0","pinned":"false"}`, noteAsGiven},
	} {
		if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(`{"name":"Note","ask_first":false,
			"when":{"schedule":{"every":"day","at":"02:00"}},
			"do":[{"task":{"id":"action:desk:add_note","input":`+c.input+`}}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := invoke(t, env, "routines", "run", name, "--json")
		var run client.RoutineRun
		if err := json.Unmarshal([]byte(out), &run); code != 0 || err != nil || run.TaskRun == "" {
			t.Fatalf("%s: %d %v %s%s", name, code, err, out, errOut)
		}
		if got := d.last(t); got != c.want {
			t.Errorf("%s sent %s, want %s", name, got, c.want)
		}
	}
}

func TestActionsAreListedInTheAppAndTheTerminal(t *testing.T) {
	env, ops, _ := startDesk(t)
	list, err := ops.Actions(context.Background(), "desk")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Title != "Add a note" || !list[0].Changes || list[1].ID != "action:desk:list_people" || list[1].Changes {
		t.Fatalf("actions: %+v", list)
	}
	if list[0].About.Label != "Other" {
		t.Errorf("about: %+v", list[0].About)
	}
	form, err := ops.TaskForm(context.Background(), "action:desk:list_people")
	if err != nil {
		t.Fatal(err)
	}
	if in := form.Inputs[0]; in.Label != "Max" || in.Help != "The most to list" || !in.More {
		t.Errorf("the form: %+v", in)
	}
	code, out, errOut := invoke(t, env, "tasks", "list", "--actions", "--system", "desk")
	if code != 0 || !strings.Contains(out, "action:desk:add_note") || !strings.Contains(out, "changes") {
		t.Errorf("list --actions: %d %s%s", code, out, errOut)
	}
	if _, out, _ = invoke(t, env, "tasks", "list", "--actions", "--system", "other"); !strings.Contains(out, "No actions yet") {
		t.Errorf("another system: %s", out)
	}
}
