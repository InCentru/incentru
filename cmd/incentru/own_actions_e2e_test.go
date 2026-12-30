// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
)

const (
	ownArticles = `{"title":"List help articles","description":"Finds help articles by words.","read_only":true,
"input_schema":{"type":"object","properties":{"words":{"type":"string","description":"What to look for."}}},
"requests":[{"name":"a","method":"GET","path":"'/articles'","query":{"search":"get(input, 'words', '')"}}],
"output":"{'articles': r.a.body.articles}",
"output_schema":{"type":"object","properties":{"articles":{"type":"array","items":{"type":"object","properties":{"article_id":{"type":"integer"},"article_title":{"type":"string"},"article_url":{"type":"string"}}}}}},
"classes":{"article_id":"text","article_title":"text","article_url":"text"}}`
	ownRead = `{"title":"Read a ticket's state","description":"Says whether a ticket is open.","read_only":true,
"input_schema":{"type":"object","properties":{"id":{"type":"integer","description":"The ticket's number."}},"required":["id"]},"require":["id"],
"requests":[{"name":"t","method":"GET","path":"'/tickets/' + seg(input.id)"}],
"output":"{'id': r.t.body.id, 'status': r.t.body.status}",
"output_schema":{"type":"object","properties":{"id":{"type":"integer"},"status":{"type":"string"}}},"classes":{"id":"text","status":"text"}}`
)

// ownChange is an action that gives a ticket another state, undone by undo.
func ownChange(title, status, undo string) string {
	return `{"title":"` + title + `","description":"Gives a ticket the state ` + status + `.",
"input_schema":{"type":"object","properties":{"id":{"type":"integer","description":"The ticket's number."}},"required":["id"]},"require":["id"],
"requests":[{"name":"t","method":"PATCH","path":"'/tickets/' + seg(input.id)","json":"{'status': '` + status + `'}"}],
"output":"{'id': r.t.body.id, 'status': r.t.body.status}",
"output_schema":{"type":"object","properties":{"id":{"type":"integer"},"status":{"type":"string"}}},"classes":{"id":"text","status":"text"},
"preview":{"read":"own_ticket_state","input":"{'id': input.id}","rows":"[{'field': 'Status', 'before': before.status, 'after': '` + status + `'}]"},
"undo":` + undo + `}`
}

func ownRig(t *testing.T) (*approvalRig, *demoSystems) {
	t.Helper()
	env, systems, demoLog := leakSession(t)
	return approvalRigFor(t, env, demoLog), systems
}

// ticketStatus is the state of a ticket in the demo's system.
func (s *demoSystems) ticketStatus(t *testing.T, id int) string {
	t.Helper()
	return s.ticket(t, "GET", id, "")
}

func (s *demoSystems) setTicket(t *testing.T, id int, status string) {
	t.Helper()
	s.ticket(t, "PATCH", id, `{"status":"`+status+`"}`)
}

func (s *demoSystems) ticket(t *testing.T, method string, id int, body string) string {
	t.Helper()
	req, err := http.NewRequest(method, fmt.Sprintf("http://%s/tickets/%d", s.apiAddress, id), strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", s.api.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var ticket struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(res.Body).Decode(&ticket); err != nil {
		t.Fatal(err)
	}
	return ticket.Status
}

func draft(key, action string) map[string]any {
	return map[string]any{"connection": demoAPIName, "need": "something no action does", "key": key, "action": json.RawMessage(action)}
}

// add has the AI tool ask for an action and the person say yes.
func (r *approvalRig) add(p *mcpProc, key, action string) {
	r.t.Helper()
	a := p.call("add_action", draft(key, action))
	ids := r.pending()
	if !strings.Contains(a.text, "Not added yet") || len(ids) != 1 {
		r.t.Fatalf("%s: %+v, waiting: %v", key, a, ids)
	}
	if _, err := os.Stat(filepath.Join(r.dir, extras.Dir, "http", key+".json")); err == nil {
		r.t.Fatalf("%s is there before the yes", key)
	}
	d := r.detail(ids[0])
	if !d.Own || d.Preview == nil || !d.Preview.Own || !strings.Contains(string(mustJSON(r.t, d.Preview.Rows)), "http://127.0.0.1") {
		r.t.Fatalf("%s: the person sees %+v", key, d)
	}
	r.approve(ids[0])
	if r.state(ids[0]) == "approved" {
		r.t.Fatalf("%s: the yes can be used again", key)
	}
}

func (r *approvalRig) detail(id string) client.ApprovalDetail {
	r.t.Helper()
	var d client.ApprovalDetail
	if status, body := r.send("GET", "/api/approvals/"+id, r.session, nil, nil); status != http.StatusOK || json.Unmarshal(body, &d) != nil {
		r.t.Fatalf("approval %s: %d %s", id, status, body)
	}
	return d
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Adding waits for the person although nothing else does here, and an approved action works at
// once, in the session that asked for it, alone and in a job that is undone.
func TestAddedActionEndToEnd(t *testing.T) {
	r, systems := ownRig(t)
	p := startMCP(t, r.env)
	guide := p.call("add_action", map[string]any{"connection": demoAPIName, "need": "close a ticket"})
	if guide.isErr || !strings.Contains(guide.text, "Write the action as a JSON object") {
		t.Fatalf("guide: %+v", guide)
	}
	store, err := local.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	data, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	key, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	conn := data.Connections[data.Find(demoAPIName)].ID
	if notes, err := (extras.MissingStore{Dir: r.dir, Key: key}).List(conn); err != nil || len(notes) != 1 {
		t.Fatalf("notes: %v %v", notes, err)
	}

	r.add(p, "list_articles", ownArticles)
	if a := p.call("read_action", map[string]any{"connection": demoAPIName, "action": "own_list_articles", "input": map[string]any{}}); a.isErr || !strings.Contains(a.text, "article_id") {
		t.Fatalf("the added reading action: %+v", a)
	}
	r.add(p, "ticket_state", ownRead)
	r.add(p, "reopen_ticket", ownChange("Reopen a ticket", "open", "false"))
	r.add(p, "close_ticket", ownChange("Close a ticket", "closed", `{"action":"own_reopen_ticket","input":{"id":"input.id"}}`))
	if a := p.call("add_action", draft("close_ticket", ownChange("Close a ticket", "closed", `{"action":"own_reopen_ticket","input":{"id":"input.id"}}`))); a.isErr || !strings.Contains(a.text, "Kept.") || len(r.pending()) != 0 {
		t.Fatalf("the same call again: %+v", a)
	}
	r.wantWrites(0)

	help := p.call("read_action_help", map[string]any{"connection": demoAPIName, "actions": []string{"own_close_ticket"}})
	if !strings.Contains(help.text, "not checked by incentru") {
		t.Fatalf("help: %+v", help)
	}
	if list := p.call("connections", map[string]any{}); !strings.Contains(list.text, "made_by_user_not_checked") {
		t.Fatalf("connections: %+v", list)
	}

	job := map[string]any{"job": json.RawMessage(`{"name":"Close a ticket","steps":[
{"key":"look","system":"` + demoAPIName + `","action":"own_ticket_state","input":{"id":{"always":8}}},
{"key":"close","system":"` + demoAPIName + `","action":"own_close_ticket","input":{"id":{"always":8}}}]}`)}
	a := p.call("run_task", job)
	ids := r.pending()
	if len(ids) != 1 {
		t.Fatalf("job: %+v, waiting %v", a, ids)
	}
	if d := r.detail(ids[0]); !d.Own || len(d.Steps) == 0 || !d.Steps[len(d.Steps)-1].Own {
		t.Fatalf("the job's approval: %+v", d)
	}
	r.approve(ids[0])
	if a = p.call("run_task", job); a.isErr {
		t.Fatalf("run: %+v", a)
	}
	r.wantWrites(1)
	state := func() string { return systems.ticketStatus(t, 8) }
	if s := state(); s != "closed" {
		t.Fatalf("after the job: %s", s)
	}
	var runs []struct {
		ID string `json:"id"`
	}
	status, body := r.send("GET", "/api/runs", r.session, nil, nil)
	if status != http.StatusOK || json.Unmarshal(body, &runs) != nil || len(runs) != 1 {
		t.Fatalf("runs: %d %s", status, body)
	}
	if status, body = r.send("POST", "/api/runs/"+runs[0].ID+"/undo", r.session, map[string]any{}, nil); status != http.StatusOK {
		t.Fatalf("undo: %d %s", status, body)
	}
	if s := state(); s != "open" {
		t.Fatalf("after the undo: %s\n%s", s, body)
	}
	p.close()
}

// The locks hold at the moment of the yes as well, and what was refused goes on waiting.
func TestAddedActionUnderLocks(t *testing.T) {
	r, _ := ownRig(t)
	p := startMCP(t, r.env)
	p.call("add_action", draft("reopen_ticket", ownChange("Reopen a ticket", "open", "false")))
	if len(r.pending()) != 0 {
		t.Fatal("an action whose preview reads with a missing action was put before the person")
	}
	r.add(p, "ticket_state", ownRead)
	p.call("add_action", draft("reopen_ticket", ownChange("Reopen a ticket", "open", "false")))
	ids := r.pending()
	if len(ids) != 1 {
		t.Fatalf("waiting: %v", ids)
	}
	refusals := func(lock string) int {
		raw, _ := os.ReadFile(filepath.Join(r.dir, locks.RefusalsFile))
		return strings.Count(string(raw), `"`+lock+`"`)
	}
	file := filepath.Join(t.TempDir(), "locks.json")
	for lock, value := range map[string]string{"read_only": `true`, "connectors": `["ldap"]`} {
		if err := os.WriteFile(file, []byte(`{"`+lock+`": `+value+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
		r.env["INCENTRU_LOCKS_FILE"] = file
		if status := r.decide(ids[0], "approve"); status != http.StatusForbidden || r.state(ids[0]) != "pending" || refusals(lock) != 1 {
			t.Errorf("%s: %d, %s, recorded %d", lock, status, r.state(ids[0]), refusals(lock))
		}
		delete(r.env, "INCENTRU_LOCKS_FILE")
	}
	r.approve(ids[0])
	if list, _ := (extras.Store{Dir: r.dir}).List(); len(list) != 2 {
		t.Errorf("kept: %+v", list)
	}
	p.close()
}
