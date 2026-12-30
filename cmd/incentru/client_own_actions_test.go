// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
)

func articlesForm() extras.Form {
	return extras.Form{Title: "Find help articles", Description: "Finds help articles by words.", Address: "/articles?search={words}",
		Asks: []extras.FormAsk{{Name: "words", Help: "What to look for.", Type: "text", Optional: true}}, List: true, ListAt: "articles",
		Gives: []extras.FormGive{{Name: "article_id", Type: "number", Holds: "identifier"}, {Name: "article_title", Type: "text", Holds: "text"}}}
}

// ticketForm gives a ticket another state, undone by undo.
func ticketForm(title, status, undo string) extras.Form {
	f := extras.Form{Title: title, Description: "Gives a ticket the state " + status + ".", Changes: true, Method: "PATCH", Address: "/tickets/{ticket}",
		Asks:  []extras.FormAsk{{Name: "ticket", Help: "The ticket's number.", Type: "number"}},
		Sends: []extras.FormSend{{Field: "status", Type: "text", Value: status}}, Undo: undo}
	return f
}

// ask sends a request to the Client's API and reads the answer into out.
func (r *approvalRig) ask(method, path string, in, out any) (int, string) {
	r.t.Helper()
	status, body := r.send(method, path, r.session, in, nil)
	if status == http.StatusOK && out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			r.t.Fatalf("%s %s: %v: %s", method, path, err, body)
		}
	}
	return status, string(body)
}

func (r *approvalRig) must(method, path string, in, out any) {
	r.t.Helper()
	if status, body := r.ask(method, path, in, out); status != http.StatusOK {
		r.t.Fatalf("%s %s: %d %s", method, path, status, body)
	}
}

func (r *approvalRig) own() client.OwnActions {
	r.t.Helper()
	var out client.OwnActions
	r.must("GET", "/api/own-actions?system="+url.QueryEscape(demoAPIName), nil, &out)
	return out
}

func (r *approvalRig) keep(f extras.Form, missing string) client.OwnActionKept {
	r.t.Helper()
	var out client.OwnActionKept
	r.must("POST", "/api/own-actions", map[string]any{"system": demoAPIName, "form": f, "missing": missing}, &out)
	return out
}

// over waits until the run is over and gives it.
func (r *approvalRig) over(id string) client.TaskRun {
	r.t.Helper()
	for range 200 {
		var run client.TaskRun
		r.must("GET", "/api/runs/"+id, nil, &run)
		if run.State != "running" && run.State != "undoing" {
			return run
		}
		time.Sleep(50 * time.Millisecond)
	}
	r.t.Fatal("the run does not end")
	return client.TaskRun{}
}

// try previews the action to be tried with inputs, and runs it when it changes something.
func (r *approvalRig) try(what, inputs map[string]any) (client.TaskPlan, client.TaskRun) {
	r.t.Helper()
	var trial client.OwnActionTrial
	r.must("POST", "/api/own-actions/try", what, &trial)
	if trial.ID == "" || len(trial.Form.Inputs) == 0 {
		r.t.Fatalf("the trial: %+v", trial)
	}
	var plan client.TaskPlan
	r.must("POST", "/api/own-actions/try/"+trial.ID+"/preview", map[string]any{"inputs": inputs}, &plan)
	if plan.Changes == 0 {
		return plan, client.TaskRun{}
	}
	before := len(r.writes())
	var run client.TaskRun
	r.must("POST", "/api/own-actions/try/"+trial.ID+"/run", map[string]any{"plan": plan.ID}, &run)
	if run = r.over(run.ID); run.Failed || len(r.writes()) != before+1 {
		r.t.Fatalf("the try: %+v, %d writes", run, len(r.writes())-before)
	}
	return plan, run
}

// systems are the systems of the computer.
func (r *approvalRig) systems() []local.Connection {
	r.t.Helper()
	store, err := local.Open(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	data, err := store.Load()
	if err != nil {
		r.t.Fatal(err)
	}
	return data.Connections
}

func (r *approvalRig) kept() []string {
	list, _ := (extras.Store{Dir: r.dir}).List()
	var out []string
	for _, e := range list {
		out = append(out, e.Key)
	}
	return out
}

// A person adds actions by form: each is tried before it is kept, and a change that was tried is
// undone though no other engine knows its action.
func TestOwnActionByForm(t *testing.T) {
	r, systems := ownRig(t)
	form := func(f extras.Form) map[string]any { return map[string]any{"system": demoAPIName, "form": f} }
	if own := r.own(); !own.Can || own.Integration != "http" || !strings.HasPrefix(own.Base, "http://127.0.0.1") || len(own.Actions) != 0 {
		t.Fatalf("before: %+v", own)
	}
	var check client.OwnActionCheck
	bad := articlesForm()
	bad.Address = "https://example.org/articles?search={words}"
	r.must("POST", "/api/own-actions/check", form(bad), &check)
	if len(check.Problems) == 0 || check.Problems[0].Field != "address" || check.Plain != nil {
		t.Fatalf("check: %+v", check)
	}
	check = client.OwnActionCheck{}
	r.must("POST", "/api/own-actions/check", form(articlesForm()), &check)
	if check.Key != "find_help_articles" || check.Plain == nil || check.Plain.Calls[0] != "GET /articles" {
		t.Fatalf("check: %+v", check)
	}

	plan, _ := r.try(form(articlesForm()), map[string]any{"words": "password"})
	if shown := string(mustJSON(t, plan.Results)); !strings.Contains(shown, "Reset your password") {
		t.Fatalf("what the reading action found: %s", mustJSON(t, plan))
	}
	r.keep(articlesForm(), "")
	r.keep(ticketForm("Reopen ticket", "open", ""), "")

	closing := ticketForm("Close ticket", "closed", "own_reopen_ticket")
	was := systems.ticketStatus(t, 8)
	if was != "open" {
		t.Fatalf("ticket 8 is %s", was)
	}
	_, run := r.try(form(closing), map[string]any{"ticket": 8})
	if s := systems.ticketStatus(t, 8); s != "closed" || !run.CanUndo {
		t.Fatalf("after the try: %s, %+v", s, run)
	}
	if len(r.kept()) != 2 {
		t.Fatalf("kept by trying: %v", r.kept())
	}
	var actions []client.ActionSummary
	r.must("GET", "/api/actions?system="+url.QueryEscape(demoAPIName), nil, &actions)
	for _, a := range actions {
		if a.Key == "own_close_ticket" {
			t.Fatal("an action that is only tried is among the actions")
		}
	}
	r.must("POST", "/api/runs/"+run.ID+"/undo", map[string]any{}, nil)
	r.over(run.ID)
	if s := systems.ticketStatus(t, 8); s != "open" {
		t.Fatalf("after the undo of the try: %s", s)
	}

	kept := r.keep(closing, "")
	if kept.Key != "own_close_ticket" {
		t.Fatalf("%+v", kept)
	}
	task := contract.OwnTask{Name: "Close and tell", Systems: map[string]contract.OwnSystem{"t": {Integration: "http", Name: demoAPIName}},
		Steps: []contract.OwnStep{
			{Key: "look", System: "t", Action: "own_find_help_articles", Input: map[string]contract.OwnValue{}},
			{Key: "close", System: "t", Action: kept.Key, Input: map[string]contract.OwnValue{"ticket": {Always: 8}}}}}
	var saved client.OwnTask
	r.must("POST", "/api/own-tasks", map[string]any{"task": task}, &saved)
	id := "own:" + strings.TrimPrefix(saved.ID, "own:")
	r.must("POST", "/api/tasks/"+url.PathEscape(id)+"/preview", map[string]any{"inputs": map[string]any{}}, &plan)
	r.must("POST", "/api/tasks/run", map[string]any{"plan": plan.ID}, &run)
	if run = r.over(run.ID); systems.ticketStatus(t, 8) != "closed" {
		t.Fatalf("the task: %+v", run)
	}
	r.must("POST", "/api/runs/"+run.ID+"/undo", map[string]any{}, nil)
	if r.over(run.ID); systems.ticketStatus(t, 8) != "open" {
		t.Fatal("the task was not undone")
	}

	r.must("POST", "/api/routines", map[string]any{"routine": map[string]any{"name": "Reopen each day",
		"when": map[string]any{"schedule": map[string]any{"every": "day", "at": "08:00"}},
		"do":   []any{map[string]any{"task": map[string]any{"id": "action:" + demoAPIName + ":own_reopen_ticket", "input": map[string]any{"ticket": "8"}}}}}}, nil)

	uses := map[string]string{}
	for _, a := range r.own().Actions {
		uses[a.Key] = strings.Join(a.UsedBy, ", ")
	}
	if len(uses) != 3 || uses["close_ticket"] != "Close and tell" || uses["reopen_ticket"] != "Reopen each day, Close ticket" || uses["find_help_articles"] != "Close and tell" {
		t.Fatalf("used by: %v", uses)
	}
	r.must("DELETE", "/api/own-actions/http/close_ticket", map[string]any{}, nil)
	if status, _ := r.ask("DELETE", "/api/own-actions/http/close_ticket", map[string]any{}, nil); status != http.StatusNotFound || len(r.kept()) != 2 {
		t.Fatalf("removed again: %d, %v", status, r.kept())
	}
	log, _ := os.ReadFile(filepath.Join(r.dir, activity.File))
	if !strings.Contains(string(log), `"add_action"`) || !strings.Contains(string(log), removeAction) {
		t.Fatalf("activity: %s", log)
	}
}

// What an AI tool was missing and what it proposes stand on the page, and are gone once it is kept.
func TestOwnActionFromAITool(t *testing.T) {
	r, systems := ownRig(t)
	p := startMCP(t, r.env)
	p.call("add_action", map[string]any{"connection": demoAPIName, "need": "read a ticket's state"})
	p.call("add_action", map[string]any{"connection": demoAPIName, "need": "reopen a ticket"})
	own := r.own()
	if len(own.Missing) != 2 || len(own.Drafts) != 0 {
		t.Fatalf("missing: %+v", own)
	}
	for _, n := range own.Missing {
		if n.Need == "read a ticket's state" {
			r.must("DELETE", "/api/own-actions/missing/"+n.ID, map[string]any{}, nil)
		}
	}

	raw := strings.Replace(ownChange("Reopen a ticket", "open", "false"), `"preview":{"read":"own_ticket_state","input":"{'id': input.id}","rows":"[{'field': 'Status', 'before': before.status, 'after': 'open'}]"},`, "", 1)
	args := draft("reopen_ticket", raw)
	args["need"] = "Reopen a ticket."
	p.call("add_action", args)
	own = r.own()
	if len(own.Drafts) != 1 || len(own.Missing) != 1 || own.Drafts[0].Plain.Title != "Reopen a ticket" || own.Drafts[0].Need == "" {
		t.Fatalf("the draft: %+v", own)
	}
	id := own.Drafts[0].Approval
	systems.setTicket(t, 8, "closed")
	if _, run := r.try(map[string]any{"approval": id}, map[string]any{"id": 8}); run.CanUndo || systems.ticketStatus(t, 8) != "open" {
		t.Fatalf("the try: %s, %+v", systems.ticketStatus(t, 8), run)
	}
	if r.state(id) != "pending" || len(r.kept()) != 0 {
		t.Fatalf("trying decided: %s, %v", r.state(id), r.kept())
	}
	r.approve(id)
	if own = r.own(); len(own.Drafts) != 0 || len(own.Missing) != 0 || len(own.Actions) != 1 || r.state(id) == "approved" {
		t.Fatalf("after the yes: %+v, %s", own, r.state(id))
	}
	if status, _ := r.ask("POST", "/api/own-actions/try", map[string]any{"approval": id}, nil); status != http.StatusConflict {
		t.Errorf("trying a decided change: %d", status)
	}
	p.close()
}

// Trying and keeping are refused alike, and a trial is held to the locks at each step.
func TestOwnActionRefused(t *testing.T) {
	r, _ := ownRig(t)
	closing := map[string]any{"system": demoAPIName, "form": ticketForm("Close ticket", "closed", "")}
	both := func(want int, body map[string]any, says string) {
		t.Helper()
		for _, path := range []string{"/api/own-actions", "/api/own-actions/try"} {
			if status, got := r.ask("POST", path, body, nil); status != want || !strings.Contains(got, says) {
				t.Errorf("%s: %d %s, want %d %q", path, status, got, want, says)
			}
		}
	}
	bad := ticketForm("", "closed", "")
	both(http.StatusBadRequest, map[string]any{"system": demoAPIName, "form": bad}, "Give the action a name.")
	both(http.StatusNotFound, map[string]any{"system": "nowhere", "form": bad}, "")
	for _, c := range r.systems() {
		if c.Connector == "ldap" {
			both(http.StatusConflict, map[string]any{"system": c.Name, "form": ticketForm("Close ticket", "closed", "")}, "No actions can be added")
		}
	}

	var trial client.OwnActionTrial
	r.must("POST", "/api/own-actions/try", closing, &trial)
	preview := func(id string) int {
		status, _ := r.ask("POST", "/api/own-actions/try/"+id+"/preview", map[string]any{"inputs": map[string]any{"ticket": 8}}, nil)
		return status
	}
	if s := preview(trial.ID); s != http.StatusOK {
		t.Fatalf("preview: %d", s)
	}
	file := filepath.Join(t.TempDir(), "locks.json")
	for lock, value := range map[string]string{"read_only": `true`, "connectors": `["ldap"]`} {
		if err := os.WriteFile(file, []byte(`{"`+lock+`": `+value+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
		r.env["INCENTRU_LOCKS_FILE"] = file
		both(http.StatusForbidden, closing, "The owner of this computer")
		if s := preview(trial.ID); s != http.StatusForbidden {
			t.Errorf("%s: the trial goes on: %d", lock, s)
		}
		raw, _ := os.ReadFile(filepath.Join(r.dir, locks.RefusalsFile))
		if !strings.Contains(string(raw), `"`+lock+`"`) {
			t.Errorf("%s was not recorded", lock)
		}
		delete(r.env, "INCENTRU_LOCKS_FILE")
	}
	old := trial.ID
	r.must("POST", "/api/own-actions/try", closing, &trial)
	if s := preview(old); s != http.StatusGone {
		t.Errorf("a trial another took the place of: %d", s)
	}
	if len(r.kept()) != 0 || len(r.writes()) != 0 {
		t.Errorf("kept %v, writes %v", r.kept(), r.writes())
	}
}

// A file that cannot be used is listed with why, and one the integration now does itself says so.
func TestOwnActionBrokenAndSame(t *testing.T) {
	r, _ := ownRig(t)
	store := extras.Store{Dir: r.dir}
	if err := store.Save("http", "request", []byte(strings.Replace(ownArticles, "List help articles", "Ask anything", 1))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, extras.Dir, "http", "torn.json"), []byte(`{"title":`), 0o600); err != nil {
		t.Fatal(err)
	}
	own := r.own()
	if len(own.Broken) != 1 || own.Broken[0].Key != "torn" || own.Broken[0].Why == "" {
		t.Errorf("broken: %+v", own.Broken)
	}
	if len(own.Actions) != 1 || own.Actions[0].Same == "" {
		t.Errorf("the same action: %+v", own.Actions)
	}
	// The form never takes the place of a file that is there, also of one that can't be read.
	f := articlesForm()
	f.Title = "Torn"
	if kept := r.keep(f, ""); kept.Key != "own_torn_2" {
		t.Errorf("kept as %s", kept.Key)
	}
}

// TestOwnActionTriedWithoutAKey: a computer whose systems have no sign-in has no local key. What is
// tried there is still followed and undone.
func TestOwnActionTriedWithoutAKey(t *testing.T) {
	status := "closed"
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			status = in["status"]
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer api.Close()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	r := approvalRigFor(t, map[string]string{"INCENTRU_STATE_DIR": dir}, func() string { return "" })
	r.must("POST", "/api/connections", map[string]any{"name": demoAPIName, "connector": "http",
		"set": map[string]any{"base_url": api.URL, "auth_type": "none"}, "secrets": map[string]string{}}, nil)
	if hasLocalKey(r.dir) {
		t.Fatal("the computer has a key already")
	}
	r.must("POST", "/api/own-actions", map[string]any{"system": demoAPIName, "form": ticketForm("Close a ticket", "closed", "")}, nil)
	var trial client.OwnActionTrial
	r.must("POST", "/api/own-actions/try", map[string]any{"system": demoAPIName, "form": ticketForm("Open a ticket", "open", "own_close_a_ticket")}, &trial)
	var plan client.TaskPlan
	r.must("POST", "/api/own-actions/try/"+trial.ID+"/preview", map[string]any{"inputs": map[string]any{"ticket": 8}}, &plan)
	var run client.TaskRun
	r.must("POST", "/api/own-actions/try/"+trial.ID+"/run", map[string]any{"plan": plan.ID}, &run)
	if run = r.over(run.ID); run.Failed || !run.CanUndo || status != "open" {
		t.Fatalf("the try: %+v, %s", run, status)
	}
	r.must("POST", "/api/runs/"+run.ID+"/undo", map[string]any{}, nil)
	if status != "closed" {
		t.Errorf("after the undo: %s", status)
	}
}

// TestOwnActionsAreAManagers: somebody who does not manage the computer can't read, try or add
// actions, and nobody can on a computer its organisation manages.
func TestOwnActionsAreAManagers(t *testing.T) {
	r, systems := ownRig(t)
	getenv := func(name string) string { return r.env[name] }
	body := map[string]any{"system": demoAPIName, "form": ticketForm("Close a ticket", "closed", "")}
	var trial client.OwnActionTrial
	r.must("POST", "/api/own-actions/try", body, &trial)
	var plan client.TaskPlan
	r.must("POST", "/api/own-actions/try/"+trial.ID+"/preview", map[string]any{"inputs": map[string]any{"ticket": 8}}, &plan)

	ask := appFor(t, &asSomebody{nodeOps: &nodeOps{directory: r.dir, explicitDir: true, getenv: getenv, log: quietLog()}, person: "priya"})
	for _, x := range []struct{ method, path string }{{"GET", "/api/own-actions?system=" + demoAPIName}, {"POST", "/api/own-actions/check"}, {"POST", "/api/own-actions/save"}, {"POST", "/api/own-actions"},
		{"POST", "/api/own-actions/try"}, {"POST", "/api/own-actions/try/x/preview"}, {"POST", "/api/own-actions/try/x/run"},
		{"DELETE", "/api/own-actions/http/x"}, {"DELETE", "/api/own-actions/missing/x"}} {
		if status, out := ask(x.method, x.path, body); status != http.StatusForbidden {
			t.Errorf("%s %s without the right: %d %s", x.method, x.path, status, out)
		}
	}

	store, err := identity.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	state, err := identity.New("https://cp.test", "agt_1")
	if err != nil {
		t.Fatal(err)
	}
	state.AgentID, state.Current.Chain = "agt_1", [][]byte{{1}}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	if own := r.own(); own.Can {
		t.Error("an enrolled computer offers to add an action")
	}
	before := systems.ticketStatus(t, 8)
	for path, in := range map[string]any{"/api/own-actions": body, "/api/own-actions/try": body, "/api/own-actions/try/" + trial.ID + "/run": map[string]any{"plan": plan.ID}} {
		if status, out := r.ask("POST", path, in, nil); status != http.StatusForbidden {
			t.Errorf("%s on an enrolled computer: %d %s", path, status, out)
		}
	}
	if s := systems.ticketStatus(t, 8); s != before || len(r.kept()) != 0 {
		t.Errorf("the ticket is %s, kept %v", s, r.kept())
	}
}
