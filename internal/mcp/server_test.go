// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// people has one action that reads and one that writes; it remembers the last input. note, when
// set, replaces the note it returns.
type people struct {
	// mu guards last and the count holding keeps: a task previews its items at the same time.
	mu   sync.Mutex
	last map[string]any
	note string
	// always marks remove as a change that always waits for approval.
	always bool
}

func (p *people) Manifest() connector.Manifest {
	return connector.Manifest{Key: "people", Version: "1.0.0", Actions: []connector.Action{
		{Key: "find", ReadOnly: true}, {Key: "remove", AlwaysApprove: p.always}}}
}

func (p *people) Invoke(_ context.Context, call connector.Call) (map[string]any, error) {
	p.mu.Lock()
	p.last = call.Input
	p.mu.Unlock()
	items := make([]any, 25)
	for i := range items {
		items[i] = map[string]any{"name": "person", "id": i}
	}
	note := "Ann asked for a new laptop."
	if p.note != "" {
		note = p.note
	}
	return map[string]any{"email": "ann@example.com", "items": items, "note": note}, nil
}

func fakeRun(p *people) func(context.Context, *agentv2.Task) (*agentv2.Result, string) {
	return func(ctx context.Context, t *agentv2.Task) (*agentv2.Result, string) {
		inv := t.GetInvoke()
		var input map[string]any
		_ = json.Unmarshal(inv.GetInputJson(), &input)
		out, _ := p.Invoke(ctx, connector.Call{Action: inv.GetAction(), Input: input})
		raw, _ := json.Marshal(out)
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
	}
}

// session sends the requests, one per line, and returns the responses by id.
func session(t *testing.T, cfg Config, requests ...string) map[float64]map[string]any {
	t.Helper()
	var out strings.Builder
	if err := Serve(context.Background(), strings.NewReader(strings.Join(requests, "\n")), &out, cfg); err != nil {
		t.Fatal(err)
	}
	got := map[float64]map[string]any{}
	sc := bufio.NewScanner(strings.NewReader(out.String()))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("not JSON on stdout: %q", sc.Text())
		}
		id, _ := m["id"].(float64)
		got[id] = m
	}
	return got
}

func config(p *people, l locks.Locks) Config {
	return Config{
		Load: func() (local.Data, error) {
			return local.Data{Connections: []local.Connection{{ID: "c1", Name: "crm", Connector: "people"}}}, nil
		},
		Registry: connector.NewRegistry(p), Locks: l, Run: fakeRun(p), Masking: masking.Default(""),
	}
}

const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}`

func hints(t *testing.T, list map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	tools, _ := list["result"].(map[string]any)["tools"].([]any)
	for _, x := range tools {
		tool := x.(map[string]any)
		out[tool["name"].(string)] = tool["annotations"].(map[string]any)
	}
	return out
}

func TestToolsCarryReadOnlyAndDestructiveHints(t *testing.T) {
	got := session(t, config(&people{}, locks.Locks{}), initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if v := got[1]["result"].(map[string]any)["protocolVersion"]; v != "2025-06-18" {
		t.Fatalf("protocol %v", v)
	}
	h := hints(t, got[2])
	if a := h["read_crm__find"]; a["readOnlyHint"] != true || a["destructiveHint"] != false {
		t.Fatalf("find %v", a)
	}
	if a := h["crm__remove"]; a["readOnlyHint"] != false || a["destructiveHint"] != true {
		t.Fatalf("remove %v", a)
	}
	if h["connections"] == nil || h["search"] == nil {
		t.Fatalf("tools %v", h)
	}
}

func TestResultsAreMaskedAndTokensComeBack(t *testing.T) {
	p := &people{}
	got := session(t, config(p, locks.Locks{}), initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{"email":"[email 1]"}}}}`)
	res := got[2]["result"].(map[string]any)
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"] != false || strings.Contains(text, "ann@example.com") || strings.Contains(text, "\n") {
		t.Fatalf("result %s", text)
	}
	var v struct {
		Email string `json:"email"`
		Items struct {
			Count int   `json:"count"`
			Rows  []any `json:"rows"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil || v.Items.Count != 25 || len(v.Items.Rows) != DefaultRows {
		t.Fatalf("compact %s", text)
	}
	if v.Email != "[email 1]" {
		t.Fatalf("email %q", v.Email)
	}
	// The token the client was shown reaches the connector as the value it stands for.
	if got[3]["result"].(map[string]any)["isError"] != false || p.last["email"] != "ann@example.com" {
		t.Fatalf("revealed %v", p.last)
	}
}

func TestADryRunNamesItsConnectorAndAction(t *testing.T) {
	cfg := config(&people{}, locks.Locks{})
	cfg.Run = func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		inv := task.GetInvoke()
		raw, _ := json.Marshal(map[string]any{"dry_run": true, "skipped": true, "would_invoke": map[string]any{
			"connector": inv.GetConnector(), "action": inv.GetAction(), "input": map[string]any{"email": "ann@example.com"}}})
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
	}
	got := session(t, cfg, initialize, call(2, "crm__remove", `{"input":{"email":"x"},"dry_run":true}`))
	text, isErr := resultText(t, got[2])
	want := `{"dry_run":true,"skipped":true,"would_invoke":{"action":"remove","connector":"people","input":{"email":"[email 1]"}}}`
	if isErr || text != want {
		t.Fatalf("got %s", text)
	}
}

func TestReadOnlyLockLeavesWritesOut(t *testing.T) {
	got := session(t, config(&people{}, locks.Locks{ReadOnly: true}), initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	h := hints(t, got[2])
	if h["read_crm__find"] == nil || h["crm__remove"] != nil {
		t.Fatalf("tools %v", h)
	}
}

func TestToolNamesFitClients(t *testing.T) {
	long := strings.Repeat("a", 63)
	n := toolName(long, "do.it", map[string]bool{})
	if len(n) > maxToolName || !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(n) {
		t.Fatalf("name %q", n)
	}
	if toolName("crm", "do.it", map[string]bool{}) != "crm__do_it" {
		t.Fatal("sanitised")
	}
}

func TestCallsAreRecordedAsActivity(t *testing.T) {
	var got []activity.Entry
	cfg := config(&people{}, locks.Locks{})
	cfg.Activity = func(e activity.Entry) { got = append(got, e) }
	session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"crm__remove","arguments":{"input":{},"dry_run":true}}}`)
	if len(got) != 2 {
		t.Fatalf("entries %+v", got)
	}
	if e := got[0]; e.Tool != "t" || e.Connection != "crm" || e.Action != "find" || e.Change || !e.OK || e.Hidden < 1 {
		t.Fatalf("find %+v", e)
	}
	if e := got[1]; e.Action != "remove" || !e.Change || !e.DryRun {
		t.Fatalf("remove %+v", e)
	}
}

// twoSystems is config with two connections of the same connector, crm (c1) and hr (c2), and the
// flows given; it counts the tasks that run and keeps the last search.
func twoSystems(p *people, flows []local.Flow, ran *[]*agentv2.Task) Config {
	cfg := config(p, locks.Locks{})
	// The session supplies search results through Run.
	type searchable struct {
		*people
		connector.Searcher
	}
	cfg.Registry = connector.NewRegistry(searchable{people: p})
	cfg.Load = func() (local.Data, error) {
		return local.Data{Connections: []local.Connection{
			{ID: "c1", Name: "crm", Connector: "people", Flows: flows},
			{ID: "c2", Name: "hr", Connector: "people"}}}, nil
	}
	run := cfg.Run
	cfg.Run = func(ctx context.Context, t *agentv2.Task) (*agentv2.Result, string) {
		*ran = append(*ran, t)
		if t.GetSearch() != nil {
			return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(`{}`)}}}, ""
		}
		return run(ctx, t)
	}
	return cfg
}

func resultText(t *testing.T, r map[string]any) (string, bool) {
	t.Helper()
	res, ok := r["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", r)
	}
	if _, leaked := res[refusedKey]; leaked {
		t.Fatalf("the refusal mark reached the client: %v", res)
	}
	if _, leaked := res[carriedKey]; leaked {
		t.Fatalf("the carried values reached the client: %v", res)
	}
	if _, leaked := res[detailKey]; leaked {
		t.Fatalf("the held-back detail reached the client: %v", res)
	}
	for _, key := range []string{readKey, outsideKey} {
		if _, leaked := res[key]; leaked {
			t.Fatalf("%s reached the client: %v", key, res)
		}
	}
	return res["content"].([]any)[0].(map[string]any)["text"].(string), res["isError"] == true
}

func TestPlaceholdersFillInOnlyWhereTheyCameFrom(t *testing.T) {
	p := &people{}
	var ran []*agentv2.Task
	var entries []activity.Entry
	cfg := twoSystems(p, nil, &ran)
	cfg.Activity = func(e activity.Entry) { entries = append(entries, e) }
	got := session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"hr__remove","arguments":{"input":{"to":"Hello [email 1]"},"dry_run":true}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"search","arguments":{"connection":"hr","query":"(mail=[email 1])"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"crm__remove","arguments":{"input":{"to":"[email 1]"}}}}`)
	if len(ran) != 2 {
		t.Fatalf("%d tasks ran, want the first read and the call to crm", len(ran))
	}
	for _, id := range []float64{3, 4} {
		text, isErr := resultText(t, got[id])
		if !isErr || strings.Contains(text, "ann@example.com") ||
			!strings.Contains(text, "[email 1] came from crm") || !strings.Contains(text, "--allow-flow hr:email") {
			t.Fatalf("call %v: %s", id, text)
		}
	}
	if _, isErr := resultText(t, got[5]); isErr || p.last["to"] != "ann@example.com" {
		t.Fatalf("own connection: %v", p.last)
	}
	stopped := []activity.Carry{{From: []string{"crm"}, Kind: "email", N: 1, Stopped: true}}
	if e := entries[1]; e.OK || !e.Refused || e.Connection != "hr" || !e.Reach || !reflect.DeepEqual(e.Carried, stopped) {
		t.Fatalf("activity %+v", e)
	}
	if e := entries[3]; !e.OK || e.Refused || !e.Reach || !e.HostsUnknown || e.Carried != nil {
		t.Fatalf("activity %+v", e)
	}
}

func TestAFlowLetsItsKindsThrough(t *testing.T) {
	p := &people{}
	var ran []*agentv2.Task
	var entries []activity.Entry
	cfg := twoSystems(p, []local.Flow{{To: "c2", Kinds: []string{"email"}}}, &ran)
	cfg.Activity = func(e activity.Entry) { entries = append(entries, e) }
	got := session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"hr__remove","arguments":{"input":{"who":"[name 1]"}}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"hr__remove","arguments":{"input":{"to":"[email 1]"}}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"search","arguments":{"connection":"hr","query":"(mail=[email 1])"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"connections","arguments":{}}}`)
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "--allow-flow hr:name") {
		t.Fatalf("another kind: %s", text)
	}
	if _, isErr := resultText(t, got[4]); isErr || p.last["to"] != "ann@example.com" {
		t.Fatalf("allowed kind: %v", p.last)
	}
	if c := entries[2].Carried; !reflect.DeepEqual(c, []activity.Carry{{From: []string{"crm"}, Kind: "email", N: 1}}) {
		t.Fatalf("carried %+v", c)
	}
	if q := ran[2].GetSearch().GetQuery(); q != "(mail=ann@example.com)" {
		t.Fatalf("search query %q", q)
	}
	if text, _ := resultText(t, got[6]); !strings.Contains(text, `"flows":[{"to":"hr","kinds":["email"]}]`) {
		t.Fatalf("connections %s", text)
	}
}

// httpConfig serves one HTTP connection, api, against srv; hits counts the requests that reach it.
func httpConfig(srv *httptest.Server, l locks.Locks, about string) Config {
	h := connector.NewHTTP()
	return Config{
		Load: func() (local.Data, error) {
			return local.Data{Connections: []local.Connection{{ID: "c1", Name: "api", Connector: "http",
				Config: map[string]any{"base_url": srv.URL}, Description: about}}}, nil
		},
		Registry: connector.NewRegistry(h), Locks: l, Masking: masking.Default(""),
		Run: func(ctx context.Context, t *agentv2.Task) (*agentv2.Result, string) {
			inv := t.GetInvoke()
			var input map[string]any
			_ = json.Unmarshal(inv.GetInputJson(), &input)
			out, err := h.Invoke(ctx, connector.Call{Action: inv.GetAction(), Input: input,
				Connection: map[string]any{"base_url": srv.URL}})
			if err != nil {
				return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{
					Error: &agentv2.TaskError{Message: err.Error()}}}}, ""
			}
			raw, _ := json.Marshal(out)
			return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
		},
	}
}

func TestHTTPReadsAndChangesAreSeparateTools(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	got := session(t, httpConfig(srv, locks.Locks{}, "GET /tickets lists the tickets."), initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_api__request","arguments":{"input":{"path":"/tickets"}}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"read_api__request","arguments":{"input":{"method":"POST","path":"/tickets"}}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"api__request","arguments":{"input":{"method":"GET","path":"/tickets"}}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"api__request","arguments":{"input":{"method":"PATCH","path":"/tickets/1","json":{"note":"x"}}}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"connections","arguments":{}}}`)
	h := hints(t, got[2])
	if a := h["read_api__request"]; a["readOnlyHint"] != true || a["destructiveHint"] != false {
		t.Fatalf("read half %v", a)
	}
	if a := h["api__request"]; a["readOnlyHint"] != false || a["destructiveHint"] != true {
		t.Fatalf("change half %v", a)
	}
	for _, raw := range got[2]["result"].(map[string]any)["tools"].([]any) {
		tl := raw.(map[string]any)
		props := tl["inputSchema"].(map[string]any)["properties"].(map[string]any)
		desc := tl["description"].(string)
		switch tl["name"] {
		case "read_api__request":
			enum := props["input"].(map[string]any)["properties"].(map[string]any)["method"].(map[string]any)["enum"]
			if _, dry := props["dry_run"]; dry || fmt.Sprint(enum) != "[GET HEAD]" {
				t.Fatalf("read schema %v", props)
			}
			if !strings.Contains(desc, "api__request") || !strings.Contains(desc, "Read `about` in `connections` first.") {
				t.Fatalf("read description %q", desc)
			}
		case "api__request":
			if _, dry := props["dry_run"]; !dry || !strings.Contains(desc, "read_api__request") || !strings.Contains(desc, "Read `about` in `connections` first.") {
				t.Fatalf("change tool %v %q", props, desc)
			}
		}
	}
	if _, isErr := resultText(t, got[3]); isErr {
		t.Fatal("GET through the read tool failed")
	}
	for _, id := range []float64{4, 5} {
		if e, _ := got[id]["error"].(map[string]any); e == nil {
			t.Fatalf("call %v was not refused: %v", id, got[id])
		}
	}
	if _, isErr := resultText(t, got[6]); isErr {
		t.Fatal("PATCH through the change tool failed")
	}
	if fmt.Sprint(hits) != "[GET /tickets PATCH /tickets/1]" {
		t.Fatalf("requests %v", hits)
	}
	text, _ := resultText(t, got[7])
	if !strings.Contains(text, `"about":"GET /tickets lists the tickets."`) || strings.Contains(text, "request\"") {
		t.Fatalf("connections %s", text)
	}
}

func TestReadOnlyLockKeepsTheHTTPReadHalf(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	got := session(t, httpConfig(srv, locks.Locks{ReadOnly: true}, ""), initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_api__request","arguments":{"input":{"method":"DELETE","path":"/x"}}}}`)
	h := hints(t, got[2])
	if h["read_api__request"] == nil || h["api__request"] != nil {
		t.Fatalf("tools %v", h)
	}
	if e, _ := got[3]["error"].(map[string]any); e == nil || !strings.Contains(fmt.Sprint(e["message"]), "only reads") {
		t.Fatalf("DELETE under the lock: %v", got[3])
	}
}

func TestLongTextsAreCut(t *testing.T) {
	s := strings.Repeat("é", 10)
	if got := cut(s, 5, "…"); got != "éé…" {
		t.Fatalf("cut %q", got)
	}
	if cut("short", 10, "…") != "short" {
		t.Fatal("cut a short text")
	}
}

func TestReadToolsAreTheOnesSetupAllows(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	f, cp := newFakeCP(t)
	short := config(&people{}, locks.Locks{ApproveChanges: true})
	short.Tools = ToolsShort
	for _, cfg := range []Config{config(&people{}, locks.Locks{}), short, httpConfig(srv, locks.Locks{}, ""),
		orgConfig(t, &people{}, locks.Locks{}, f, cp)} {
		for name, a := range hints(t, session(t, cfg, initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)[2]) {
			allowed := slices.Contains(aitools.ReadTools, name) || strings.HasPrefix(name, aitools.ReadPrefix)
			if (a["readOnlyHint"] == true) != allowed {
				t.Errorf("%s: read only %v, allowed by setup %v", name, a["readOnlyHint"], allowed)
			}
		}
	}
}

func TestFreeTextIsHeldBackAndCounted(t *testing.T) {
	var got []activity.Entry
	cfg := config(&people{}, locks.Locks{})
	cfg.Masking.Text = map[string]bool{"note": true}
	cfg.Activity = func(e activity.Entry) { got = append(got, e) }
	res := session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`)
	text := res[2]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var v struct {
		Note map[string]any `json:"note"`
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil || v.Note["text"] != "[text 1]" || v.Note["characters"] != float64(27) {
		t.Fatalf("note in %s", text)
	}
	if len(got) != 1 || got[0].Texts != 1 {
		t.Fatalf("entries %+v", got)
	}
}

func TestInitializedIsCalledOnce(t *testing.T) {
	cfg := config(&people{}, locks.Locks{})
	n := 0
	cfg.Initialized = func() { n++ }
	session(t, cfg, initialize, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	if n != 1 {
		t.Fatalf("Initialized called %d times", n)
	}
}

func TestAPausedMachineRunsNoCall(t *testing.T) {
	p := &people{}
	cfg := config(p, locks.Locks{})
	cfg.Paused = func() bool { return true }
	got := session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_crm__find","arguments":{"input":{}}}}`)
	res := got[2]["result"].(map[string]any)
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"] != true || text != PausedMessage || p.last != nil {
		t.Fatalf("result %v, connector called with %v", res, p.last)
	}
}
