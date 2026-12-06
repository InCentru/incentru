// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
)

const chatOrg = "7"

// smallParts is the vectors' small parts object, as the control plane sends it.
func smallParts(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../assistant/testdata/assistant-chat.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Parts map[string]json.RawMessage `json:"parts"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v.Parts["small"]
}

func chatNode(t *testing.T) (*Agent, *rundata.Key) {
	t.Helper()
	a, _ := keyHolder(t, "agt_1", Config{})
	if err := a.setOrgKey("test-org-key-material"); err != nil {
		t.Fatal(err)
	}
	a.state.OrgID = chatOrg
	return a, a.runDataKey()
}

// fakeModel answers every request with answer and records what it was sent.
func fakeModel(t *testing.T, status int, answer string) (*httptest.Server, *[]string) {
	seen := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*seen = append(*seen, string(b))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return srv, seen
}

func chatTask(id, url string, c *agentv2.Chat) *agentv2.Assign {
	conn, _ := json.Marshal(map[string]any{"base_url": url, "model": "m"})
	c.Model = &agentv2.Invoke{Connector: "llm", Action: "chat", Connection: &agentv2.Connection{Id: "1", ConfigJson: conn}}
	return &agentv2.Assign{Attempt: 1, LeaseTtlMs: 60000,
		Task: &agentv2.Task{TaskId: id, SlotClass: "default", Kind: &agentv2.Task_Chat{Chat: c}}}
}

// blobOf reads a B from a sealed chat's output.
func blobOf(t *testing.T, v any) *agentv2.SealedData {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not a blob: %v", v)
	}
	salt, err1 := base64.StdEncoding.DecodeString(m["salt"].(string))
	ct, err2 := base64.StdEncoding.DecodeString(m["ciphertext"].(string))
	if err1 != nil || err2 != nil {
		t.Fatalf("blob %v", m)
	}
	return &agentv2.SealedData{KeyId: m["key_id"].(string), Salt: salt, Ciphertext: ct}
}

func openChat(t *testing.T, k *rundata.Key, kind, chat, user string, v any) any {
	t.Helper()
	plain, err := rundata.OpenAs(k, chatContext(kind, k.ID(), chatOrg, chat, user), blobOf(t, v))
	if err != nil {
		t.Fatalf("a %s blob does not open: %v", kind, err)
	}
	var out any
	if err := json.Unmarshal(plain, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func outputOf(t *testing.T, r *agentv2.Result) map[string]any {
	t.Helper()
	ok := r.GetSucceeded()
	if ok == nil {
		t.Fatalf("result %v", r)
	}
	var out map[string]any
	if err := json.Unmarshal(ok.GetOutputJson(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSealedChatTakesTurnsAndKeepsTheTranscriptSealed(t *testing.T) {
	a, k := chatNode(t)
	srv, seen := fakeModel(t, 200, `{"model":"m","choices":[{"finish_reason":"tool_calls","message":{"content":"Looking up [email 1].",
		"tool_calls":[{"id":"c1","type":"function","function":{"name":"find","arguments":"{\"mail\":\"[email 1]\"}"}}]}}]}`)
	parts := smallParts(t)

	// Turn 1: a new chat, so the table knows nothing and the model sees the person's text as written.
	a.onAssign(chatTask("t1", srv.URL, &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: parts,
		AppendJson: []byte(`[{"role":"user","content":"who is ada@example.org"}]`)}))
	out := outputOf(t, result(t, a, "t1"))
	if len(*seen) != 1 || !strings.Contains((*seen)[0], `"content":"SYSTEM TEXT\n`) {
		t.Fatalf("the model saw %v", *seen)
	}
	if said := out["said"].([]any); len(said) != 1 || openChat(t, k, chatMessage, "c1", "u1", said[0]) != "who is ada@example.org" {
		t.Fatalf("said %v", out["said"])
	}
	if openChat(t, k, chatMessage, "c1", "u1", out["shown"]) != "Looking up [email 1]." {
		t.Fatal("shown") // no table entry yet: nothing to take back
	}
	turn := openChat(t, k, chatTurn, "c1", "u1", out["turn"]).(map[string]any)
	if turn["sent"] == nil || turn["answer"] == nil {
		t.Fatalf("turn %v", turn)
	}
	if calls := out["calls"].([]any); len(calls) != 1 {
		t.Fatalf("calls %v", calls)
	}
	state := openChat(t, k, chatState, "c1", "u1", out["state"]).(map[string]any)
	if n := len(state["transcript"].([]any)); n != 2 {
		t.Fatalf("transcript after turn 1 has %d entries", n)
	}

	// Turn 2: the tool's result comes from a sealed run, as a marker and its blob.
	run := sealed(t, k, `{"mail":"ada@example.org","displayName":"Ada Example"}`)
	a.onAssign(chatTask("t2", srv.URL, &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: parts,
		State: blobOf(t, out["state"]), Blobs: map[string]*agentv2.SealedData{"r1": run},
		AppendJson: []byte(`[{"role":"tool","tool_call_id":"c1","connection_id":"1","words":{"status":"ok"},"data":{"$sealed":"r1"}}]`)}))
	out = outputOf(t, result(t, a, "t2"))
	// The person's own words go as written (the table did not know the address yet when they
	// were masked, as in a clear chat); the run's values reach the model masked.
	sent := (*seen)[1]
	if strings.Contains(sent, "Ada Example") || strings.Contains(sent, "$sealed") || strings.Count(sent, "ada@example.org") != 1 {
		t.Fatalf("the model saw a run value or a marker: %s", sent)
	}
	if !strings.Contains(sent, `\"mail\":\"[email 1]\"`) || !strings.Contains(sent, `\"displayName\":\"[name 1]\"`) {
		t.Fatalf("the model did not see the opened value masked: %s", sent)
	}
	if said := out["said"].([]any); len(said) != 0 {
		t.Fatalf("said %v", said)
	}
	if openChat(t, k, chatMessage, "c1", "u1", out["shown"]) != "Looking up ada@example.org." {
		t.Fatal("shown is not revealed")
	}
	// find matches its words against the catalogue, so no value from the chat is revealed into it.
	args := out["calls"].([]any)[0].(map[string]any)["function"].(map[string]any)["arguments"]
	if args != `{"mail":"[email 1]"}` {
		t.Fatalf("a find call does not keep its stand-ins: %v", args)
	}
	state = openChat(t, k, chatState, "c1", "u1", out["state"]).(map[string]any)
	if n := len(state["transcript"].([]any)); n != 4 {
		t.Fatalf("transcript after turn 2 has %d entries", n)
	}
	if state["placeholders"].(map[string]any)["[email 1]"] != "ada@example.org" {
		t.Fatalf("placeholders %v", state["placeholders"])
	}
	if strings.Contains(string(result(t, a, "t2").GetSucceeded().GetOutputJson()), "Ada Example") {
		t.Fatal("the output carries a value in clear")
	}
}

func TestASealedChatBlobOpensOnlyAsItsOwnChatPersonAndKind(t *testing.T) {
	a, k := chatNode(t)
	srv, seen := fakeModel(t, 200, `{"choices":[{"message":{"content":"hi"}}]}`)
	plain := []byte(`{"transcript":[{"role":"user","content":"the secret plan"}],"placeholders":{}}`)
	seal := func(kind, chat, user string) *agentv2.SealedData {
		d, err := rundata.SealAs(k, chatContext(kind, k.ID(), chatOrg, chat, user), plain)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for name, state := range map[string]*agentv2.SealedData{
		"chat": seal(chatState, "other", "u1"), "user": seal(chatState, "c1", "u2"), "kind": seal(chatTurn, "c1", "u1"),
	} {
		a.onAssign(chatTask("t_"+name, srv.URL, &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: smallParts(t), State: state}))
		f := result(t, a, "t_"+name).GetFailed()
		if f.GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_PERMANENT || strings.Contains(f.GetError().GetMessage(), "secret plan") {
			t.Fatalf("%s: %v", name, f)
		}
	}
	if len(*seen) != 0 {
		t.Fatal("the model was asked")
	}
}

func TestASealedChatNeedsTheOrgKey(t *testing.T) {
	a, _ := keyHolder(t, "agt_1", Config{})
	a.state.OrgID = chatOrg
	task := chatTask("t", "http://127.0.0.1:1", &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: smallParts(t)})
	if r := a.check(task.GetTask()); r != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
		t.Fatalf("released %v", r)
	}
	n, k := chatNode(t)
	task.Task.SealRunData = true
	if r := n.check(task.GetTask()); r != agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED {
		t.Fatalf("with seal_run_data: %v", r)
	}
	task.Task.SealRunData = false
	other, _ := rundata.NewKey("another-org-key")
	d, _ := rundata.SealAs(other, "x", []byte("{}"))
	task.GetTask().GetChat().State = d
	if r := n.check(task.GetTask()); r != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
		t.Fatalf("state under another key: %v", r)
	}
	task.GetTask().GetChat().State = sealed(t, k, "{}")
	if r := n.check(task.GetTask()); r != agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED {
		t.Fatalf("own key: %v", r)
	}
}

func TestAFailedModelCallKeepsTheProviderWordsSealed(t *testing.T) {
	a, k := chatNode(t)
	srv, _ := fakeModel(t, 400, `{"error":{"message":"bad request near PROVIDER-MARKER-42"}}`)
	a.onAssign(chatTask("t", srv.URL, &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: smallParts(t),
		AppendJson: []byte(`[{"role":"user","content":"hello"}]`)}))
	f := result(t, a, "t").GetFailed()
	if f == nil || strings.Contains(f.GetError().GetMessage(), "PROVIDER-MARKER-42") ||
		!strings.HasPrefix(f.GetError().GetMessage(), "the model's provider") {
		t.Fatalf("failed %v", f)
	}
	var out map[string]any
	if err := json.Unmarshal(f.GetOutputJson(), &out); err != nil {
		t.Fatalf("output %s", f.GetOutputJson())
	}
	turn := openChat(t, k, chatTurn, "c1", "u1", out["turn"]).(map[string]any)
	if msg, _ := turn["error"].(string); !strings.Contains(msg, "PROVIDER-MARKER-42") || turn["sent"] == nil {
		t.Fatalf("turn %v", turn)
	}
}

func TestHelloDeclaresSealedChat(t *testing.T) {
	a, _ := keyHolder(t, "agt_1", Config{})
	if !slices.Contains(a.hello().GetCapabilities(), "sealed-chat") {
		t.Fatalf("capabilities %v", a.hello().GetCapabilities())
	}
	n, _ := newAgent(t, "agt_2", Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}})
	if slices.Contains(n.hello().GetCapabilities(), "sealed-chat") {
		t.Fatalf("org_key never declares sealed-chat: %v", n.hello().GetCapabilities())
	}
	l, _ := newAgent(t, "agt_3", Config{})
	l.tags = []string{localTag}
	if slices.Contains(l.hello().GetCapabilities(), "sealed-chat") {
		t.Fatalf("a local node declares sealed-chat: %v", l.hello().GetCapabilities())
	}
	if lock, _ := n.lockRefusal(chatTask("t", "", &agentv2.Chat{ChatId: "c1"}).GetTask()); lock != locks.OrgKey {
		t.Fatalf("org_key never allows a sealed chat: %q", lock)
	}
}

func TestASealedChatKeepsStandInsInDefinitionsAndSealsRunInputs(t *testing.T) {
	a, k := chatNode(t)
	srv, _ := fakeModel(t, 200, `{"model":"m","choices":[{"finish_reason":"tool_calls","message":{"content":null,"tool_calls":[
		{"id":"c1","type":"function","function":{"name":"build_workflow","arguments":"{\"to\":\"[name 1]\"}"}},
		{"id":"c2","type":"function","function":{"name":"run_workflow_10","arguments":"{\"to\":\"[name 1]\"}"}},
		{"id":"c3","type":"function","function":{"name":"try_workflow","arguments":"{\"workflow_id\":\"10\",\"inputs\":{\"to\":\"[name 1]\"}}"}},
		{"id":"c4","type":"function","function":{"name":"read_run","arguments":"{\"run_id\":\"[id 1]\"}"}}]}}]}`)
	raw, _ := json.Marshal(map[string]any{"transcript": []any{},
		"placeholders": map[string]any{"[name 1]": "Ada Example", "[id 1]": "run_42"},
		"origins":      map[string]any{"[name 1]": []string{"3"}}})
	state, err := rundata.SealAs(k, chatContext(chatState, k.ID(), chatOrg, "c1", "u1"), raw)
	if err != nil {
		t.Fatal(err)
	}
	reach := `{"tools":{"run_workflow_10":{"connections":{"":["3"]}},"try_workflow":{"by":"/workflow_id","of":{"10":{"":["3"]}}},
		"read_run":{"connections":{"":[]}}}}`
	a.onAssign(chatTask("t1", srv.URL, &agentv2.Chat{ChatId: "c1", UserId: "u1", PartsJson: smallParts(t), State: state,
		AppendJson: []byte(`[{"role":"user","content":"send it to Ada Example"}]`), ReachJson: []byte(reach)}))
	out := outputOf(t, result(t, a, "t1"))
	calls := out["calls"].([]any)
	if len(calls) != 4 {
		t.Fatalf("calls %v", calls)
	}
	args := func(i int) map[string]any {
		var v map[string]any
		if err := json.Unmarshal([]byte(calls[i].(map[string]any)["function"].(map[string]any)["arguments"].(string)), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	blobs := out["blobs"].(map[string]any)
	opened := func(marker any) any {
		id, _ := marker.(map[string]any)["$sealed"].(string)
		if blobs[id] == nil {
			t.Fatalf("no call blob for %v in %v", marker, blobs)
		}
		return openChat(t, k, chatCall, "c1", "u1", blobs[id])
	}
	if to := args(0)["to"]; to != "[name 1]" {
		t.Fatalf("a definition took a revealed value: %v", to)
	}
	if got, _ := json.Marshal(opened(args(1))); string(got) != `{"to":"Ada Example"}` {
		t.Fatalf("run_workflow_10 inputs %s", got)
	}
	try := args(2)
	if got, _ := json.Marshal(opened(try["inputs"])); try["workflow_id"] != "10" || string(got) != `{"to":"Ada Example"}` {
		t.Fatalf("try_workflow %v, inputs %s", try, got)
	}
	if id := args(3)["run_id"]; id != "run_42" {
		t.Fatalf("read_run is not revealed: %v", id)
	}
	if len(blobs) != 2 || strings.Contains(string(result(t, a, "t1").GetSucceeded().GetOutputJson()), "Ada Example") {
		t.Fatalf("run inputs left the node in clear, or stray blobs: %v", blobs)
	}
}
