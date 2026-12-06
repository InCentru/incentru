// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// The node masks the transcript before the model sees it and takes placeholders back in the
// answer.
func TestChatMasksBeforeTheModelAndRevealsAfter(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"m","choices":[{"finish_reason":"tool_calls","message":{"content":"Disabling [name 1].",
			"tool_calls":[{"id":"c1","type":"function","function":{"name":"disable","arguments":"{\"mail\":\"[email 1]\"}"}}]}}]}`)
	}))
	defer srv.Close()

	a, _ := newAgent(t, "agt_1", Config{})
	input := map[string]any{"model": "m", "messages": []any{
		map[string]any{"role": "system", "content": "You help."},
		map[string]any{"role": "tool", "tool_call_id": "t0", "connection_id": 7,
			"words": map[string]any{"connector": "ldap"},
			"data":  map[string]any{"mail": "ada@example.org", "displayName": "Ada Example", "status": "active"}},
		map[string]any{"role": "user", "content": "Disable ada example please"},
	}}
	raw, _ := json.Marshal(input)
	conn, _ := json.Marshal(map[string]any{"base_url": srv.URL})
	task := &agentv2.Task{TaskId: "c", Kind: &agentv2.Task_Chat{Chat: &agentv2.Chat{
		Model:     &agentv2.Invoke{Connector: "llm", Action: "chat", InputJson: raw, Connection: &agentv2.Connection{Id: "1", ConfigJson: conn}},
		ReachJson: []byte(`{"tools":{"disable":{"connections":{"":["7"]}}}}`),
	}}}
	if r := a.check(task); r != agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED {
		t.Fatalf("released: %v", r)
	}
	out, err := a.runChat(context.Background(), task, task.GetChat(), &filled{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(seen, "ada@example.org") || strings.Contains(strings.ToLower(seen), "ada example") {
		t.Fatalf("the model saw a real value: %s", seen)
	}
	if !strings.Contains(seen, `[email 1]`) || !strings.Contains(seen, "Disable [name 1] please") || !strings.Contains(seen, `\"connector\":\"ldap\"`) {
		t.Fatalf("the model saw: %s", seen)
	}
	var sentByNode, sentToModel map[string]any
	b, _ := json.Marshal(out["sent"])
	_ = json.Unmarshal(b, &sentByNode)
	_ = json.Unmarshal([]byte(seen), &sentToModel)
	if !jsonEqual(sentByNode["messages"], sentToModel["messages"]) {
		t.Fatalf("sent %v, model saw %v", sentByNode["messages"], sentToModel["messages"])
	}
	answer := out["answer"].(map[string]any)
	if answer["content"] != "Disabling [name 1]." {
		t.Fatalf("answer %v", answer)
	}
	shown := out["shown"].(map[string]any)
	args := shown["tool_calls"].([]any)[0].(map[string]any)["function"].(map[string]any)["arguments"]
	if shown["content"] != "Disabling Ada Example." || args != `{"mail":"ada@example.org"}` {
		t.Fatalf("shown %v", shown)
	}
	if out["placeholders"].(map[string]any)["[email 1]"] != "ada@example.org" {
		t.Fatalf("placeholders %v", out["placeholders"])
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// Masking is on before the control plane says anything, and the floor holds against its settings.
func TestMaskingIsOnByDefaultAndTheFloorHolds(t *testing.T) {
	a, _ := newAgent(t, "agt_1", Config{Locks: locks.Locks{MaskingFloor: masking.Masked}})
	if s := a.maskingSettings(); s.Level != masking.Masked || s.Rule("mail", "") != masking.Standin {
		t.Fatalf("default %+v", s)
	}
	a.applyConfig(&agentv2.AgentConfig{Masking: &agentv2.Masking{Level: "real"}})
	if s := a.maskingSettings(); s.Level != masking.Real || s.Rule("mail", "") != masking.Standin || s.Rule("status", "") != masking.Real {
		t.Fatalf("after config %+v", s)
	}
}
