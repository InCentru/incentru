// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// people has one action that reads and one that writes; it remembers the last input.
type people struct{ last map[string]any }

func (*people) Manifest() connector.Manifest {
	return connector.Manifest{Key: "people", Version: "1.0.0", Actions: []connector.Action{
		{Key: "find", ReadOnly: true}, {Key: "remove"}}}
}

func (p *people) Invoke(_ context.Context, call connector.Call) (map[string]any, error) {
	p.last = call.Input
	items := make([]any, 25)
	for i := range items {
		items[i] = map[string]any{"name": "person", "id": i}
	}
	return map[string]any{"email": "ann@example.com", "items": items}, nil
}

func fakeRun(p *people) func(context.Context, *agentv2.Task) *agentv2.Result {
	return func(ctx context.Context, t *agentv2.Task) *agentv2.Result {
		inv := t.GetInvoke()
		var input map[string]any
		_ = json.Unmarshal(inv.GetInputJson(), &input)
		out, _ := p.Invoke(ctx, connector.Call{Action: inv.GetAction(), Input: input})
		raw, _ := json.Marshal(out)
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}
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
	if a := h["crm__find"]; a["readOnlyHint"] != true || a["destructiveHint"] != false {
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
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"crm__find","arguments":{"input":{}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"crm__find","arguments":{"input":{"email":"[email 1]"}}}}`)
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

func TestReadOnlyLockLeavesWritesOut(t *testing.T) {
	got := session(t, config(&people{}, locks.Locks{ReadOnly: true}), initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	h := hints(t, got[2])
	if h["crm__find"] == nil || h["crm__remove"] != nil {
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
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"crm__find","arguments":{"input":{}}}}`,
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
	cfg.Load = func() (local.Data, error) {
		return local.Data{Connections: []local.Connection{
			{ID: "c1", Name: "crm", Connector: "people", Flows: flows},
			{ID: "c2", Name: "hr", Connector: "people"}}}, nil
	}
	run := cfg.Run
	cfg.Run = func(ctx context.Context, t *agentv2.Task) *agentv2.Result {
		*ran = append(*ran, t)
		if t.GetSearch() != nil {
			return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(`{}`)}}}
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
	return res["content"].([]any)[0].(map[string]any)["text"].(string), res["isError"] == true
}

func TestPlaceholdersFillInOnlyWhereTheyCameFrom(t *testing.T) {
	p := &people{}
	var ran []*agentv2.Task
	var entries []activity.Entry
	cfg := twoSystems(p, nil, &ran)
	cfg.Activity = func(e activity.Entry) { entries = append(entries, e) }
	got := session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"crm__find","arguments":{"input":{}}}}`,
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
	if e := entries[1]; e.OK || !e.Refused || e.Connection != "hr" {
		t.Fatalf("activity %+v", e)
	}
	if e := entries[3]; !e.OK || e.Refused {
		t.Fatalf("activity %+v", e)
	}
}

func TestAFlowLetsItsKindsThrough(t *testing.T) {
	p := &people{}
	var ran []*agentv2.Task
	cfg := twoSystems(p, []local.Flow{{To: "c2", Kinds: []string{"email"}}}, &ran)
	got := session(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"crm__find","arguments":{"input":{}}}}`,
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
	if q := ran[2].GetSearch().GetQuery(); q != "(mail=ann@example.com)" {
		t.Fatalf("search query %q", q)
	}
	if text, _ := resultText(t, got[6]); !strings.Contains(text, `"flows":[{"to":"hr","kinds":["email"]}]`) {
		t.Fatalf("connections %s", text)
	}
}
