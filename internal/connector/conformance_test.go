// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/InCentru/incentru/contract"
)

// helpdesk is a small Example Helpdesk: one ticket, 101, which takes comments.
type helpdesk struct {
	mu       sync.Mutex
	comments []string
	leak     atomic.Bool
}

func (h *helpdesk) posted() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.comments)
}

func (h *helpdesk) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer live-token" {
		http.Error(w, `{"error":"bad token"}`, http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/api/me":
		_, _ = w.Write([]byte(`{"name":"incentru"}`))
	case r.URL.Path == "/api/tickets":
		subject := "Printer on floor 2"
		if h.leak.Load() {
			subject = "token live-token"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tickets": []any{
			map[string]any{"id": 101, "subject": subject, "status": "open"}}})
	case r.Method == http.MethodPost && r.URL.Path == "/api/tickets/101/comments":
		var body struct{ Body string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		h.mu.Lock()
		h.comments = append(h.comments, body.Body)
		n := len(h.comments)
		h.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 500 + n, "created_at": "2026-01-02T03:04:05Z"})
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"no such ticket"}`))
	}
}

func helpdeskModule(t *testing.T, scenarios map[string]string) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{}
	for _, name := range []string{"connector.json", "logo.svg"} {
		b, err := os.ReadFile("testdata/modules/example_helpdesk/" + name)
		if err != nil {
			t.Fatal(err)
		}
		fsys[name] = &fstest.MapFile{Data: b}
	}
	for name, raw := range scenarios {
		fsys[name] = &fstest.MapFile{Data: []byte(raw)}
	}
	return fsys
}

const helpdeskScenario = `{
  "description": "Comment on a ticket",
  "connection": {"base_url": "${HELPDESK_URL}"},
  "secrets": {"api_token": "${HELPDESK_TOKEN}"},
  "steps": [
    {"op": "test"},
    {"action": "list_tickets", "save": {"ticket": "/tickets/0/id"},
     "expect": {"output": {"count": 1, "/tickets/0/subject": "Printer on floor 2"}}},
    {"action": "add_comment", "input": {"ticket_id": "${ticket}", "body": "conf-${run}"}, "save": {"comment": "/comment_id"}},
    {"action": "add_comment", "input": {"ticket_id": "none", "body": "x"}, "expect": {"error_code": "not_found"}}
  ],
  "cleanup": [{"action": "list_tickets", "expect": {"output": {"/tickets/0/id": "${ticket}"}}}]
}`

func TestRunLive(t *testing.T) {
	h := &helpdesk{}
	srv := httptest.NewServer(h)
	defer srv.Close()
	env := map[string]string{"HELPDESK_URL": srv.URL, "HELPDESK_TOKEN": "live-token"}
	fsys := helpdeskModule(t, map[string]string{"tests/live/comment.json": helpdeskScenario})

	results, err := RunLive(t.Context(), fsys, env, nil)
	if err != nil || len(results) != 1 {
		t.Fatal(results, err)
	}
	r := results[0]
	if !r.OK || r.Error != "" {
		t.Fatalf("%+v", r)
	}
	// test, list, add_comment (dry run, then for real), add_comment on a missing ticket (dry run,
	// then for real): the dry runs send nothing, so the system holds the two real comments.
	var ops []string
	for _, s := range r.Steps {
		op := s.Op + ":" + s.Action
		if s.DryRun {
			op += ":dry"
		}
		ops = append(ops, op)
	}
	want := []string{"test:", "invoke:list_tickets", "invoke:add_comment:dry", "invoke:add_comment",
		"invoke:add_comment:dry", "invoke:add_comment"}
	if !slices.Equal(ops, want) {
		t.Fatalf("steps %v, want %v", ops, want)
	}
	if c := h.posted(); len(c) != 1 || !strings.HasPrefix(c[0], "conf-") || len(c[0]) != len("conf-")+6 {
		t.Fatalf("comments %q", c)
	}
	if len(r.Cleanup) != 1 || !r.Cleanup[0].OK {
		t.Fatalf("cleanup %+v", r.Cleanup)
	}
}

func TestRunLiveFailures(t *testing.T) {
	h := &helpdesk{}
	srv := httptest.NewServer(h)
	defer srv.Close()
	env := map[string]string{"HELPDESK_URL": srv.URL, "HELPDESK_TOKEN": "live-token"}
	run := func(t *testing.T, scenario string) LiveResult {
		t.Helper()
		results, err := RunLive(t.Context(), helpdeskModule(t, map[string]string{"tests/live/s.json": scenario}), env, nil)
		if err != nil || len(results) != 1 {
			t.Fatal(results, err)
		}
		return results[0]
	}

	t.Run("cleanup runs after a failure", func(t *testing.T) {
		r := run(t, `{"connection": {"base_url": "${HELPDESK_URL}"}, "secrets": {"api_token": "${HELPDESK_TOKEN}"},
		  "steps": [{"action": "list_tickets", "expect": {"output": {"count": 2}}}, {"op": "test"}],
		  "cleanup": [{"op": "test"}]}`)
		if r.OK || len(r.Steps) != 1 || !strings.Contains(r.Steps[0].Error, "output.count is 1, expected 2") {
			t.Fatalf("%+v", r)
		}
		if len(r.Cleanup) != 1 || !r.Cleanup[0].OK {
			t.Fatalf("cleanup %+v", r.Cleanup)
		}
	})
	t.Run("an answer holding a secret fails", func(t *testing.T) {
		h.leak.Store(true)
		defer h.leak.Store(false)
		r := run(t, `{"connection": {"base_url": "${HELPDESK_URL}"}, "secrets": {"api_token": "${HELPDESK_TOKEN}"},
		  "steps": [{"action": "list_tickets"}]}`)
		if r.OK || r.Steps[0].Error != "the answer holds a secret of the connection" {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("an unknown name fails the step", func(t *testing.T) {
		r := run(t, `{"connection": {"base_url": "${HELPDESK_URL}"}, "secrets": {"api_token": "${HELPDESK_TOKEN}"},
		  "steps": [{"action": "add_comment", "input": {"ticket_id": "${nothing}", "body": "x"}}]}`)
		if r.OK || r.Steps[0].Error != "input: ${nothing} has no value" || len(h.posted()) != 0 {
			t.Fatalf("%+v %q", r, h.posted())
		}
	})
}

func TestCoverage(t *testing.T) {
	fsys := helpdeskModule(t, map[string]string{
		"tests/list.json":      `{"action": "list_tickets", "responses": []}`,
		"tests/live/test.json": `{"steps": [{"op": "test"}]}`,
	})
	m, err := contract.Load(fsys, ".")
	if err != nil {
		t.Fatal(err)
	}
	covered, missing := Coverage(fsys, m)
	if !slices.Equal(covered, []string{"test", "list_tickets"}) || !slices.Equal(missing, []string{"add_comment"}) {
		t.Fatalf("covered %v, missing %v", covered, missing)
	}
}

func TestDeclarativeFixtures(t *testing.T) {
	fsys := helpdeskModule(t, map[string]string{
		"tests/list.json": `{"action": "list_tickets", "connection": {"base_url": "{{target}}"}, "secrets": {"api_token": "t"},
		  "responses": [{"path": "/api/tickets", "body": {"tickets": [{"id": 7, "subject": "Hello", "requester": {"email": "ada@example.org"}}]}}],
		  "expect": {"output": {"count": 1, "/tickets/0/id": "7", "/tickets/0/requester_email": "ada@example.org"}}}`,
		"tests/wrong.json": `{"action": "list_tickets", "connection": {"base_url": "{{target}}"}, "secrets": {"api_token": "t"},
		  "responses": [{"path": "/api/tickets", "body": {"tickets": []}}],
		  "expect": {"output": {"/tickets/0/id": "7"}}}`,
	})
	problems, ran := CheckModuleFixtures(fsys)
	if len(ran) != 2 || !ran[0].OK || ran[1].OK || ran[1].Error != "the output has no output/tickets/0/id" {
		t.Fatalf("%+v", ran)
	}
	if !Failed(problems) {
		t.Fatalf("%v", problems)
	}
}

func TestIndexFixtures(t *testing.T) {
	fsys := helpdeskModule(t, map[string]string{
		"tests/index.json": `{"index": "Tickets", "connection": {"base_url": "{{target}}"}, "secrets": {"api_token": "t"},
		  "responses": [
		    {"path": "/api/tickets", "query": {"status": "closed"}, "body": {"tickets": []}},
		    {"path": "/api/tickets", "query": {"status": "open"}, "body": {"tickets": [{"id": 7, "subject": "Hello", "requester": {"email": "ada@example.org"}}]}}],
		  "expect": {"rows": [{"id": "7", "title": "Hello", "facts": {"Requester": "ada@example.org"}}]}}`,
		"tests/wrong.json": `{"index": "Tickets", "connection": {"base_url": "{{target}}"}, "secrets": {"api_token": "t"},
		  "responses": [{"path": "/api/tickets", "body": {"tickets": [{"id": 7, "subject": "Hello"}]}}],
		  "expect": {"rows": [{"title": "Goodbye"}]}}`,
		"tests/find.json": `{"index": "Tickets", "query": "hello", "connection": {"base_url": "{{target}}"}, "secrets": {"api_token": "t"},
		  "responses": [{"path": "/api/tickets", "query": {"status": "hello"}, "body": {"tickets": [{"id": 8, "subject": "Hello again"}]}}],
		  "expect": {"rows": [{"id": "8", "title": "Hello again"}]}}`,
		"tests/nothing.json": `{"index": "Orders", "connection": {"base_url": "{{target}}"}, "expect": {"rows": []}}`,
	})
	var m map[string]any
	_ = json.Unmarshal(fsys["connector.json"].Data, &m)
	m["language"] = 29
	m["index"] = map[string]any{"kinds": []any{map[string]any{"kind": "ticket", "label": "Tickets", "action": "list_tickets",
		"find":  map[string]any{"input": map[string]any{"status": "q"}},
		"input": map[string]any{"status": "'open'"}, "rows": "out.tickets",
		"fields": map[string]any{"id": "row.id", "title": "row.subject"},
		"facts":  []any{map[string]any{"label": "Requester", "value": "row.requester_email"}}}}}
	fsys["connector.json"].Data, _ = json.Marshal(m)
	_, ran := CheckModuleFixtures(fsys)
	if len(ran) != 4 || !ran[0].OK || !ran[1].OK || ran[2].Error != `the module lists no index entry labelled "Orders"` ||
		ran[3].Error != `row 0 field title is "Hello", expected "Goodbye"` {
		t.Fatalf("%+v", ran)
	}
	loaded, err := contract.Load(fsys, ".")
	if err != nil {
		t.Fatal(err)
	}
	if covered, _ := Coverage(fsys, loaded); !slices.Contains(covered, "list_tickets") {
		t.Fatalf("covered %v", covered)
	}
}

func TestIndexFixturesExpectAValueLeftOut(t *testing.T) {
	kind := &contract.IndexKind{Kind: "person", Fields: map[string]string{"id": "row.id", "off": "row.off"},
		Facts: []contract.IndexFact{{Label: "Plan"}, {Label: "Site"}}, Links: []contract.IndexLink{{Label: "Owner"}, {Label: "Team"}}}
	rows := []IndexRow{{Fields: map[string]any{"id": "1", "off": false},
		Facts: []IndexValue{{Label: "Plan", Text: "Basic"}}, Links: []IndexValue{{Label: "Owner", Values: []string{"7"}}}}}
	for want, msg := range map[string]string{
		`{"id": "1", "admin": null, "facts": {"Plan": "Basic", "Site": null}, "links": {"Team": null}}`: "",
		`{"off": null}`:               `row 0 field off is false, expected none`,
		`{"facts": {"Plan": null}}`:   `row 0 fact "Plan" is "Basic", expected none`,
		`{"links": {"Owner": null}}`:  `row 0 link "Owner" is ["7"], expected none`,
		`{"facts": null}`:             `row 0 has the fact "Plan", expected none`,
		`{"of": null}`:                `row 0: this index entry cannot have the field of`,
		`{"facts": {"Planet": null}}`: `row 0: this index entry cannot have the fact "Planet"`,
		`{"admin": true}`:             `row 0 has no field admin`,
		`{"facts": {"Site": "a"}}`:    `row 0 has no fact "Site"`,
	} {
		var w map[string]any
		if err := json.Unmarshal([]byte(want), &w); err != nil {
			t.Fatal(err)
		}
		if got := expectRows(kind, rows, []map[string]any{w}); got != msg {
			t.Errorf("%s: %q, want %q", want, got, msg)
		}
	}
}

func TestCheckStepFindsEscapedSecrets(t *testing.T) {
	for _, secret := range []string{`p&ss<word>`, `say "hi"`, `back\slash`} {
		out := map[string]any{"note": "the key is " + secret}
		if got := checkStep(out, nil, "", nil, []string{secret}); got != "the answer holds a secret of the connection" {
			t.Errorf("secret %q: %q", secret, got)
		}
	}
}
