// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// clearChat runs one turn of a clear chat whose model gives answer, and returns the output.
func clearChat(t *testing.T, answer string, c *agentv2.Chat, messages []any) map[string]any {
	t.Helper()
	srv, _ := fakeModel(t, 200, answer)
	a, _ := newAgent(t, "agt_1", Config{})
	raw, _ := json.Marshal(map[string]any{"model": "m", "messages": messages})
	conn, _ := json.Marshal(map[string]any{"base_url": srv.URL})
	c.Model = &agentv2.Invoke{Connector: "llm", Action: "chat", InputJson: raw, Connection: &agentv2.Connection{Id: "1", ConfigJson: conn}}
	task := &agentv2.Task{TaskId: "c", Kind: &agentv2.Task_Chat{Chat: c}}
	out, err := a.runChat(context.Background(), task, c, &filled{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	var back map[string]any
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	return back
}

func toolCalls(t *testing.T, out map[string]any, key string) []map[string]any {
	t.Helper()
	var calls []map[string]any
	src := out[key]
	if key == "shown" {
		src = out["shown"].(map[string]any)["tool_calls"]
	}
	for _, c := range src.([]any) {
		calls = append(calls, c.(map[string]any))
	}
	return calls
}

func argsOf(c map[string]any) string {
	return c["function"].(map[string]any)["arguments"].(string)
}

const twoCalls = `{"model":"m","choices":[{"finish_reason":"tool_calls","message":{"content":"Sending [email 1] and [email 2].",
	"tool_calls":[
	{"id":"c1","type":"function","function":{"name":"run_workflow_12","arguments":"{\"to\":\"[email 1]\",\"cc\":\"[email 2]\"}"}},
	{"id":"c2","type":"function","function":{"name":"run_workflow_13","arguments":"{\"to\":\"[email 1]\"}"}}]}}]}`

// Two results come from two connections; a call that reaches only the first may take the first
// one's value but not the second's.
func TestChatFillsInOnlyWhereTheValueMayGo(t *testing.T) {
	messages := []any{
		map[string]any{"role": "tool", "tool_call_id": "t0", "from": map[string]any{"/data": []any{"3"}},
			"data": map[string]any{"mail": "ada@example.org"}},
		map[string]any{"role": "tool", "tool_call_id": "t1", "from": map[string]any{"": []any{json.Number("7")}},
			"data": map[string]any{"mail": "bo@example.org"}},
	}
	reach := []byte(`{"tools":{"run_workflow_12":{"connections":{"":["3"]}},"run_workflow_13":{"connections":{"":["3"]}}},
		"connections":{"3":"Example Helpdesk","7":"Example Directory"}}`)
	out := clearChat(t, twoCalls, &agentv2.Chat{ReachJson: reach}, messages)
	calls := toolCalls(t, out, "shown")
	if out["shown"].(map[string]any)["content"] != "Sending ada@example.org and bo@example.org." {
		t.Fatalf("the text is not shown in full: %v", out["shown"])
	}
	refused, _ := calls[0]["refused"].(map[string]any)
	if refused == nil || argsOf(calls[0]) != `{"to":"[email 1]","cc":"[email 2]"}` {
		t.Fatalf("the call carrying a value from another connection ran: %v", calls[0])
	}
	msg := refused["message"].(string)
	if !strings.Contains(msg, "[email 2] came from Example Directory, and this call would carry it to Example Helpdesk") ||
		!strings.Contains(msg, "To let email values go from Example Directory to Example Helpdesk, allow that flow.") {
		t.Fatalf("message %q", msg)
	}
	if b, _ := json.Marshal(calls[0]); strings.Contains(string(b), "@example.org") {
		t.Fatalf("a refused call holds a value: %s", b)
	}
	stopped, _ := json.Marshal(refused["stopped"])
	if string(stopped) != `[{"from":["7"],"kind":"email","to":["3"],"tokens":["[email 2]"]}]` {
		t.Fatalf("stopped %s", stopped)
	}
	if calls[1]["refused"] != nil || argsOf(calls[1]) != `{"to":"ada@example.org"}` {
		t.Fatalf("the allowed call %v", calls[1])
	}
	origins, _ := json.Marshal(out["origins"])
	if string(origins) != `{"[email 1]":["3"],"[email 2]":["7"]}` {
		t.Fatalf("origins %s", origins)
	}

	// The next turn sends the table and the origins back; the second value is still held back,
	// unless a flow lets it go.
	placeholders, _ := json.Marshal(out["placeholders"])
	again := []any{map[string]any{"role": "user", "content": "again"}}
	next := &agentv2.Chat{PlaceholdersJson: placeholders, OriginsJson: origins, ReachJson: reach}
	if calls = toolCalls(t, clearChat(t, twoCalls, next, again), "shown"); calls[0]["refused"] == nil {
		t.Fatalf("the origins did not carry over: %v", calls[0])
	}
	flow := []byte(`{"tools":{"run_workflow_12":{"connections":{"":["3"]}}},"flows":[{"from":7,"to":"3","kinds":["email"]}]}`)
	next = &agentv2.Chat{PlaceholdersJson: placeholders, OriginsJson: origins, ReachJson: flow}
	if calls = toolCalls(t, clearChat(t, twoCalls, next, again), "shown"); calls[0]["refused"] != nil ||
		argsOf(calls[0]) != `{"cc":"bo@example.org","to":"ada@example.org"}` {
		t.Fatalf("a flow did not let the value go: %v", calls[0])
	}
}

// Without reach_json the node does not know where any call goes, so it fills nothing in.
func TestChatWithoutReachFillsInNothing(t *testing.T) {
	answer := `{"model":"m","choices":[{"finish_reason":"tool_calls","message":{"content":null,"tool_calls":[
		{"id":"c1","type":"function","function":{"name":"run_workflow_12","arguments":"{\"to\":\"[email 1]\"}"}},
		{"id":"c2","type":"function","function":{"name":"read_run","arguments":"{\"run_id\":\"r1\"}"}}]}}]}`
	messages := []any{map[string]any{"role": "tool", "tool_call_id": "t0", "connection_id": "3",
		"data": map[string]any{"mail": "ada@example.org"}}}
	calls := toolCalls(t, clearChat(t, answer, &agentv2.Chat{}, messages), "shown")
	refused, _ := calls[0]["refused"].(map[string]any)
	if refused == nil || argsOf(calls[0]) != `{"to":"[email 1]"}` ||
		refused["message"] != "incentru stopped this call: it does not know which connections run_workflow_12 reaches, so it fills in no placeholder in it." {
		t.Fatalf("call %v", calls[0])
	}
	if stopped, _ := json.Marshal(refused["stopped"]); string(stopped) != `[{"from":["3"],"kind":"email","to":null,"tokens":["[email 1]"]}]` {
		t.Fatalf("stopped %s", stopped)
	}
	if calls[1]["refused"] != nil || argsOf(calls[1]) != `{"run_id":"r1"}` {
		t.Fatalf("a call with no placeholder was held back: %v", calls[1])
	}
}

// try_workflow's reach depends on which workflow it tries.
func TestChatReachByArgument(t *testing.T) {
	answer := `{"model":"m","choices":[{"finish_reason":"tool_calls","message":{"content":null,"tool_calls":[
		{"id":"c1","type":"function","function":{"name":"try_workflow","arguments":"{\"workflow_id\":\"12\",\"inputs\":{\"to\":\"[email 1]\"}}"}},
		{"id":"c2","type":"function","function":{"name":"try_workflow","arguments":"{\"workflow_id\":13,\"inputs\":{\"to\":\"[email 1]\"}}"}}]}}]}`
	messages := []any{map[string]any{"role": "tool", "tool_call_id": "t0", "connection_id": 3,
		"data": map[string]any{"mail": "ada@example.org"}}}
	reach := []byte(`{"tools":{"try_workflow":{"by":"/workflow_id","of":{"12":{"/inputs":["3"],"/workflow_id":[]}}}}}`)
	calls := toolCalls(t, clearChat(t, answer, &agentv2.Chat{ReachJson: reach}, messages), "shown")
	if calls[0]["refused"] != nil || argsOf(calls[0]) != `{"inputs":{"to":"ada@example.org"},"workflow_id":"12"}` {
		t.Fatalf("workflow 12 %v", calls[0])
	}
	if calls[1]["refused"] == nil {
		t.Fatalf("workflow 13 is not listed, yet the call ran: %v", calls[1])
	}
}

// A sealed chat keeps where its values came from in its state, from turn to turn.
func TestASealedChatKeepsOriginsAcrossTurns(t *testing.T) {
	a, k := chatNode(t)
	srv, _ := fakeModel(t, 200, `{"model":"m","choices":[{"finish_reason":"tool_calls","message":{"content":null,"tool_calls":[
		{"id":"c1","type":"function","function":{"name":"run_workflow_10","arguments":"{\"to\":\"[email 1]\"}"}}]}}]}`)
	parts := smallParts(t)
	reach := []byte(`{"tools":{"run_workflow_10":{"connections":{"":["8"]}}}}`)
	run := sealed(t, k, `{"mail":"ada@example.org"}`)
	a.onAssign(chatTask("t1", srv.URL, &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: parts, ReachJson: reach,
		Blobs:      map[string]*agentv2.SealedData{"r1": run},
		AppendJson: []byte(`[{"role":"tool","tool_call_id":"c0","connection_id":"3","data":{"$sealed":"r1"}}]`)}))
	out := outputOf(t, result(t, a, "t1"))
	state := openChat(t, k, chatState, "c1", "u1", out["state"]).(map[string]any)
	if got, _ := json.Marshal(state["origins"]); string(got) != `{"[email 1]":["3"]}` {
		t.Fatalf("origins in the state %s", got)
	}

	a.onAssign(chatTask("t2", srv.URL, &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: parts, ReachJson: reach,
		State: blobOf(t, out["state"]), AppendJson: []byte(`[{"role":"user","content":"send it"}]`)}))
	out = outputOf(t, result(t, a, "t2"))
	call := out["calls"].([]any)[0].(map[string]any)
	if call["refused"] == nil {
		t.Fatalf("a value from connection 3 went to connection 8: %v", call)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(argsOf(call)), &args); err != nil {
		t.Fatal(err)
	}
	id, _ := args["$sealed"].(string)
	blob := out["blobs"].(map[string]any)[id]
	if blob == nil {
		t.Fatalf("a refused call's arguments are not sealed: %v", args)
	}
	if got, _ := json.Marshal(openChat(t, k, chatCall, "c1", "u1", blob)); string(got) != `{"to":"[email 1]"}` {
		t.Fatalf("a refused call's sealed arguments hold %s", got)
	}
	if strings.Contains(string(result(t, a, "t2").GetSucceeded().GetOutputJson()), "ada@example.org") {
		t.Fatal("the output carries a value in clear")
	}
}

// A sealed chat keeps its origins itself, so the control plane sends none.
func TestASealedChatRefusesOrigins(t *testing.T) {
	a, _ := chatNode(t)
	a.onAssign(chatTask("t1", "http://127.0.0.1:1", &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: smallParts(t),
		OriginsJson: []byte(`{"[email 1]":["3"]}`)}))
	f := result(t, a, "t1").GetFailed()
	if f == nil || f.GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || !strings.Contains(f.GetError().GetMessage(), "no origins") {
		t.Fatalf("result %v", f)
	}
}

func TestHelloDeclaresChatReach(t *testing.T) {
	a, _ := newAgent(t, "agt_1", Config{})
	if !slices.Contains(a.hello().GetCapabilities(), "chat-reach") {
		t.Fatalf("capabilities %v", a.hello().GetCapabilities())
	}
}
