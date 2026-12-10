// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/orgapi"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
)

// fakeApprovals is InCentru Cloud's side of changes waiting for an approver.
type fakeApprovals struct {
	mu       sync.Mutex
	required bool   // POST /ai-changes asks for an approver
	status   string // what GET /ai-changes/{id} answers
	comment  string
	claim409 bool // a claim is refused, the request being expired
	fail     int  // every request answers this status
	posts    []string
	claims   []map[string]any
	outcomes []map[string]any
	n        int
}

func (f *fakeApprovals) set(do func(f *fakeApprovals)) func() {
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		do(f)
	}
}

func (f *fakeApprovals) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != 0 {
		w.WriteHeader(f.fail)
		return
	}
	body, _ := io.ReadAll(r.Body)
	var m map[string]any
	_ = json.Unmarshal(body, &m)
	path := strings.TrimPrefix(r.URL.Path, "/api/ai-changes")
	switch {
	case r.Method == http.MethodPost && path == "":
		f.posts = append(f.posts, string(body))
		if !f.required {
			io.WriteString(w, `{"required":false}`)
			return
		}
		f.n++
		id := "req-" + string(rune('0'+f.n))
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"required":true,"id":"`+id+`","status":"pending","expires_at":"2026-12-04T00:00:00Z","link":"https://console.example/approvals/`+id+`"}`)
	case r.Method == http.MethodGet:
		out, _ := json.Marshal(map[string]any{"id": strings.TrimPrefix(path, "/"), "status": f.status, "comment": f.comment})
		w.Write(out)
	case strings.HasSuffix(path, "/claim"):
		f.claims = append(f.claims, m)
		if f.claim409 {
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"status":"expired"}`)
			return
		}
		io.WriteString(w, `{"status":"used"}`)
	case strings.HasSuffix(path, "/outcome"):
		f.outcomes = append(f.outcomes, m)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeApprovals) count() (posts, claims, outcomes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.posts), len(f.claims), len(f.outcomes)
}

// orgHolding is config with the organisation's rule on, a fake InCentru Cloud, and the running
// node sealing with key. It counts the tasks that run.
func orgHolding(t *testing.T, p *people, ran *int, l locks.Locks) (Config, *fakeApprovals, *httptest.Server, *rundata.Key, *[]activity.Entry) {
	t.Helper()
	cp := &fakeApprovals{required: true, status: orgPending}
	srv := httptest.NewServer(cp)
	t.Cleanup(srv.Close)
	client, err := orgapi.New(srv.URL+"/api", "inc_pat_t", nil)
	if err != nil {
		t.Fatal(err)
	}
	key, err := rundata.NewKey("example-org-key-material")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config(p, l)
	cfg.Org = func() (*orgapi.Client, error) { return client, nil }
	cfg.AIChanges = func() (*agentv2.AiChanges, error) { return &agentv2.AiChanges{RequireApproval: true}, nil }
	cfg.NodeID = "node-1"
	cfg.Seal = func(values map[string][]byte) (map[string]*agentv2.SealedData, error) {
		out := map[string]*agentv2.SealedData{}
		for id, v := range values {
			d, err := rundata.Seal(key, v)
			if err != nil {
				return nil, err
			}
			out[id] = d
		}
		return out, nil
	}
	var entries []activity.Entry
	cfg.Activity = func(e activity.Entry) { entries = append(entries, e) }
	run := cfg.Run
	cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		*ran++
		return run(ctx, task)
	}
	return cfg, cp, srv, key, &entries
}

const removeMixed = `{"input":{"email":"[email 1]","n":3,"tags":["vip"],"notify":true,"manager":null}}`

func TestOrgRuleNotRequiredRunsAtOnce(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, _ := orgHolding(t, p, &ran, locks.Locks{})
	cp.required = false
	got := session(t, cfg, initialize, call(2, "read_crm__find", find), call(3, "crm__remove", removeAnn))
	if text, isErr := resultText(t, got[3]); isErr {
		t.Fatalf("not run: %s", text)
	}
	if posts, claims, outcomes := cp.count(); posts != 1 || claims != 0 || outcomes != 0 || ran != 2 {
		t.Fatalf("posts %d claims %d outcomes %d ran %d", posts, claims, outcomes, ran)
	}
}

func TestOrgRuleHoldsAChangeWithItsValuesSealed(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, key, entries := orgHolding(t, p, &ran, locks.Locks{})
	got := session(t, cfg, initialize, call(2, "read_crm__find", find), call(3, "crm__remove", removeMixed))
	text, isErr := resultText(t, got[3])
	if !isErr || !strings.Contains(text, "https://console.example/approvals/req-1") || !strings.Contains(text, "call crm__remove again") ||
		!strings.Contains(text, "after the AI tool restarts") {
		t.Fatalf("held answer: %s", text)
	}
	if strings.Contains(text, "ann@example.com") || strings.Contains(text, "[email 1]") {
		t.Fatalf("the held answer carries a value or a placeholder: %s", text)
	}
	if ran != 1 || p.last["email"] != nil {
		t.Fatalf("the held change ran: %d %v", ran, p.last)
	}
	body := cp.posts[0]
	if strings.Contains(body, "ann@example.com") || strings.Contains(body, "[email 1]") || strings.Contains(body, "vip") {
		t.Fatalf("a value went out in clear: %s", body)
	}
	var req struct {
		AgentID      string            `json:"agent_id"`
		AITool       string            `json:"ai_tool"`
		Tool         string            `json:"tool"`
		Connection   map[string]string `json:"connection"`
		Action       map[string]string `json:"action"`
		CallHash     string            `json:"call_hash"`
		Change       map[string]any    `json:"change"`
		Sealed       map[string]map[string]string
		ValuesSealed bool `json:"values_sealed"`
	}
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatal(err)
	}
	if req.AgentID != "node-1" || req.AITool != "t" || req.Tool != "crm__remove" || req.Connection["local_id"] != "c1" ||
		req.Connection["name"] != "crm" || req.Connection["connector_key"] != "people" || req.Action["key"] != "remove" || !req.ValuesSealed ||
		!regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(req.CallHash) {
		t.Fatalf("request %+v", req)
	}
	if req.Change["notify"] != true || req.Change["manager"] != nil {
		t.Fatalf("booleans and nulls stay clear: %v", req.Change)
	}
	open := func(v any) string {
		t.Helper()
		m, ok := v.(map[string]any)
		id, _ := m[rundata.Marker].(string)
		if !ok || len(m) != 1 || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) {
			t.Fatalf("not a marker: %v", v)
		}
		b, ok := req.Sealed[id]
		if !ok {
			t.Fatalf("no blob for %s", id)
		}
		salt, _ := base64.StdEncoding.DecodeString(b["salt"])
		ct, _ := base64.StdEncoding.DecodeString(b["ciphertext"])
		plain, err := rundata.Open(key, &agentv2.SealedData{KeyId: b["key_id"], Salt: salt, Ciphertext: ct})
		if err != nil {
			t.Fatal(err)
		}
		return string(plain)
	}
	if open(req.Change["email"]) != `"ann@example.com"` || open(req.Change["n"]) != "3" ||
		open(req.Change["tags"].([]any)[0]) != `"vip"` || len(req.Sealed) != 3 {
		t.Fatalf("sealed values %v", req.Change)
	}
	last := (*entries)[len(*entries)-1]
	if last.Approval != activity.ApprovalRequested || last.ApprovalBy != activity.ApprovalByOrg || last.ApprovalID != "req-1" || last.OK {
		t.Fatalf("activity %+v", last)
	}
}

func TestOrgRuleRunsAnApprovedChangeOnce(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, entries := orgHolding(t, p, &ran, locks.Locks{})
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", removeAnn),
		call(4, "crm__remove", removeAnn),
		cp.set(func(f *fakeApprovals) { f.status = orgApproved }),
		call(5, "crm__remove", removeAnn),
		call(6, "crm__remove", removeAnn),
		call(7, "crm__remove", removeBob))
	if text, isErr := resultText(t, got[4]); !isErr || !strings.Contains(text, "Still not run") || !strings.Contains(text, "req-1") {
		t.Fatalf("waiting answer: %s", text)
	}
	if text, isErr := resultText(t, got[5]); isErr {
		t.Fatalf("approved run: %s", text)
	}
	if p.last["email"] != "ann@example.com" || ran != 2 {
		t.Fatalf("ran %d with %v", ran, p.last)
	}
	if text, isErr := resultText(t, got[6]); !isErr || !strings.Contains(text, "req-2") {
		t.Fatalf("the same change again needs a new approval: %s", text)
	}
	if text, isErr := resultText(t, got[7]); !isErr || !strings.Contains(text, "req-3") {
		t.Fatalf("a different input needs its own approval: %s", text)
	}
	var first struct {
		CallHash string `json:"call_hash"`
	}
	_ = json.Unmarshal([]byte(cp.posts[0]), &first)
	if len(cp.claims) != 1 || cp.claims[0]["call_hash"] != first.CallHash {
		t.Fatalf("claims %v", cp.claims)
	}
	if len(cp.outcomes) != 1 || cp.outcomes[0]["ok"] != true {
		t.Fatalf("outcomes %v", cp.outcomes)
	}
	var states []string
	for _, e := range *entries {
		if e.Action == "remove" {
			states = append(states, e.Approval)
			if e.ApprovalBy != activity.ApprovalByOrg {
				t.Fatalf("approval_by on %+v", e)
			}
		}
	}
	if strings.Join(states, ",") != "requested,requested,approved,requested,requested" {
		t.Fatalf("activity %v", states)
	}
}

func TestOrgRuleRejected(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, _ := orgHolding(t, p, &ran, locks.Locks{})
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", removeAnn),
		cp.set(func(f *fakeApprovals) { f.status, f.comment = orgRejected, "Not ann@example.com, she is on leave." }),
		call(4, "crm__remove", removeAnn),
		call(5, "crm__remove", removeAnn))
	text, isErr := resultText(t, got[4])
	if !isErr || !strings.Contains(text, "rejected") || !strings.Contains(text, "Do not try it again") ||
		!strings.Contains(text, "on leave") || strings.Contains(text, "ann@example.com") {
		t.Fatalf("rejected answer: %s", text)
	}
	if posts, claims, _ := cp.count(); ran != 1 || posts != 2 || claims != 0 {
		t.Fatalf("ran %d posts %d claims %d", ran, posts, claims)
	}
}

func TestOrgRuleExpiredAsksAnew(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, entries := orgHolding(t, p, &ran, locks.Locks{})
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", removeAnn),
		cp.set(func(f *fakeApprovals) { f.status = orgExpired }),
		call(4, "crm__remove", removeAnn))
	if text, isErr := resultText(t, got[4]); !isErr || !strings.Contains(text, "req-2") {
		t.Fatalf("asked anew: %s", text)
	}
	expired := false
	for _, e := range *entries {
		if e.Approval == activity.ApprovalExpired && e.ApprovalBy == activity.ApprovalByOrg && e.ApprovalID == "req-1" {
			expired = true
		}
	}
	if !expired || ran != 1 {
		t.Fatalf("expired entry %v, ran %d: %+v", expired, ran, *entries)
	}
}

func TestOrgRuleClaimRefused(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, _ := orgHolding(t, p, &ran, locks.Locks{})
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", removeAnn),
		cp.set(func(f *fakeApprovals) { f.status, f.claim409 = orgApproved, true }),
		call(4, "crm__remove", removeAnn))
	if text, isErr := resultText(t, got[4]); !isErr || !strings.Contains(text, "expired in InCentru Cloud") {
		t.Fatalf("claim refused: %s", text)
	}
	if ran != 1 || len(cp.outcomes) != 0 {
		t.Fatalf("ran %d outcomes %v", ran, cp.outcomes)
	}
}

func TestOrgRuleFailsClosed(t *testing.T) {
	p := &people{}
	ran := 0
	// InCentru Cloud cannot be reached when the change is first asked for.
	cfg, _, srv, _, _ := orgHolding(t, p, &ran, locks.Locks{})
	srv.Close()
	got := session(t, cfg, initialize, call(2, "crm__remove", removeBob))
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "could not be asked") {
		t.Fatalf("down on ask: %s", text)
	}
	// It goes away while the change waits.
	cfg, cp, srv, _, _ := orgHolding(t, p, &ran, locks.Locks{})
	got = stepSession(t, cfg, initialize,
		call(2, "crm__remove", removeBob),
		cp.set(func(f *fakeApprovals) { f.status = orgApproved }),
		srv.Close,
		call(3, "crm__remove", removeBob))
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "could not be asked") {
		t.Fatalf("down on check: %s", text)
	}
	// It answers with an error.
	cfg, cp, _, _, _ = orgHolding(t, p, &ran, locks.Locks{})
	cp.fail = http.StatusInternalServerError
	got = session(t, cfg, initialize, call(2, "crm__remove", removeBob))
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "Nothing was changed") {
		t.Fatalf("500: %s", text)
	}
	if ran != 0 {
		t.Fatalf("%d changes ran", ran)
	}
}

// toolNames is the names tools/list answers with.
func toolNames(t *testing.T, list map[string]any) []string {
	t.Helper()
	var out []string
	for name := range hints(t, list) {
		out = append(out, name)
	}
	return out
}

func TestOrgRuleWithoutATokenLeavesChangesOut(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, entries := orgHolding(t, p, &ran, locks.Locks{})
	cfg.Org = func() (*orgapi.Client, error) { return nil, nil }
	got := session(t, cfg, initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, call(3, "crm__remove", removeBob))
	names := strings.Join(toolNames(t, got[2]), ",")
	if strings.Contains(names, "crm__remove") || !strings.Contains(names, "read_crm__find") {
		t.Fatalf("tools %s", names)
	}
	text, isErr := resultText(t, got[3])
	if !isErr || !strings.Contains(text, "not signed in to InCentru Cloud") {
		t.Fatalf("call: %s", text)
	}
	last := (*entries)[len(*entries)-1]
	if posts, _, _ := cp.count(); ran != 0 || posts != 0 || !last.Refused || !last.Change {
		t.Fatalf("ran %d posts %d entry %+v", ran, posts, last)
	}
}

func TestOrgRuleThatCannotBeReadRefusesChanges(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, _ := orgHolding(t, p, &ran, locks.Locks{})
	cfg.AIChanges = func() (*agentv2.AiChanges, error) { return nil, errors.New("unreadable") }
	got := session(t, cfg, initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		call(3, "crm__remove", removeBob), call(4, "read_crm__find", find))
	if names := strings.Join(toolNames(t, got[2]), ","); strings.Contains(names, "crm__remove") {
		t.Fatalf("tools %s", names)
	}
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "cannot read the organisation's rule") {
		t.Fatalf("call: %s", text)
	}
	if posts, _, _ := cp.count(); ran != 1 || posts != 0 {
		t.Fatalf("ran %d posts %d", ran, posts)
	}
}

func TestOrgRuleLetsExemptConnectionsReadsAndDryRunsThrough(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, _ := orgHolding(t, p, &ran, locks.Locks{})
	session(t, cfg, initialize, call(2, "read_crm__find", find),
		call(3, "crm__remove", `{"input":{"email":"[email 1]"},"dry_run":true}`))
	if posts, _, _ := cp.count(); ran != 2 || posts != 0 {
		t.Fatalf("ran %d posts %d", ran, posts)
	}
	cfg.AIChanges = func() (*agentv2.AiChanges, error) {
		return &agentv2.AiChanges{RequireApproval: true, ExemptConnections: []string{"c1"}}, nil
	}
	got := session(t, cfg, initialize, call(2, "crm__remove", removeBob))
	if text, isErr := resultText(t, got[2]); isErr {
		t.Fatalf("exempt: %s", text)
	}
	if posts, _, _ := cp.count(); ran != 3 || posts != 0 {
		t.Fatalf("ran %d posts %d", ran, posts)
	}
}

func TestOrgRuleSendsPlaceholdersWhenItCannotSeal(t *testing.T) {
	for name, tc := range map[string]struct {
		seal  error
		locks locks.Locks
	}{
		"node not running": {seal: control.ErrNotRunning},
		"no org key":       {seal: control.ErrNoOrgKey},
		"no_reveal":        {locks: locks.Locks{NoReveal: true}},
	} {
		t.Run(name, func(t *testing.T) {
			p := &people{}
			ran := 0
			cfg, cp, _, _, _ := orgHolding(t, p, &ran, tc.locks)
			if tc.seal != nil {
				cfg.Seal = func(map[string][]byte) (map[string]*agentv2.SealedData, error) { return nil, tc.seal }
			}
			session(t, cfg, initialize, call(2, "read_crm__find", find), call(3, "crm__remove", removeAnn))
			if len(cp.posts) != 1 {
				t.Fatalf("posts %v", cp.posts)
			}
			var req map[string]any
			_ = json.Unmarshal([]byte(cp.posts[0]), &req)
			if strings.Contains(cp.posts[0], "ann@example.com") || req["values_sealed"] != false ||
				req["change"].(map[string]any)["email"] != "[email 1]" {
				t.Fatalf("body %s", cp.posts[0])
			}
		})
	}
	p := &people{}
	ran := 0
	cfg, cp, _, _, _ := orgHolding(t, p, &ran, locks.Locks{})
	cfg.Seal = func(map[string][]byte) (map[string]*agentv2.SealedData, error) { return nil, errors.New("broken") }
	got := session(t, cfg, initialize, call(2, "read_crm__find", find), call(3, "crm__remove", removeAnn))
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "could not be encrypted") {
		t.Fatalf("seal error: %s", text)
	}
	if len(cp.posts) != 0 || ran != 1 {
		t.Fatalf("posts %v ran %d", cp.posts, ran)
	}
	// What InCentru Cloud takes is bounded, sealed or not.
	for _, l := range []locks.Locks{{}, {NoReveal: true}} {
		cfg, cp, _, _, _ := orgHolding(t, p, &ran, l)
		big := strings.Repeat("x", 300<<10)
		if l.NoReveal {
			big = big[:40<<10]
		}
		got = session(t, cfg, initialize, call(2, "crm__remove", `{"input":{"note":"`+big+`"}}`))
		if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "too large") || len(cp.posts) != 0 {
			t.Fatalf("too large (%+v): %s", l, text)
		}
	}
}

func TestOrgRuleAfterTheUsersApproval(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, _ := orgHolding(t, p, &ran, locks.Locks{ApproveChanges: true})
	st := approvals(t)
	cfg.Approvals = st
	localState := func() string {
		list, err := st.List()
		if err != nil || len(list) != 1 {
			t.Fatalf("changes %+v %v", list, err)
		}
		return list[0].State
	}
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", removeAnn),
		decide(t, st, true),
		call(4, "crm__remove", removeAnn),
		func() {
			if s := localState(); s != approval.Approved {
				t.Errorf("the user's approval was used while the organisation held the change: %v", s)
			}
		},
		cp.set(func(f *fakeApprovals) { f.status = orgApproved }),
		call(5, "crm__remove", removeAnn))
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "incentru Client") || len(cp.posts) > 1 {
		t.Fatalf("held for the user first: %s", text)
	}
	if text, isErr := resultText(t, got[4]); !isErr || !strings.Contains(text, "https://console.example/approvals/req-1") {
		t.Fatalf("then for the organisation: %s", text)
	}
	if text, isErr := resultText(t, got[5]); isErr || ran != 2 {
		t.Fatalf("ran %d: %s", ran, text)
	}
	if s := localState(); s != approval.Used {
		t.Fatalf("the user's approval is %v", s)
	}
}

func TestOrgRuleWording(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, _, _, _, _ := orgHolding(t, p, &ran, locks.Locks{})
	got := session(t, cfg, initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if text := got[1]["result"].(map[string]any)["instructions"].(string); !strings.Contains(text, "approver in InCentru Cloud") {
		t.Fatalf("instructions: %s", text)
	}
	for _, x := range got[2]["result"].(map[string]any)["tools"].([]any) {
		tool := x.(map[string]any)
		if tool["name"] == "crm__remove" && !strings.Contains(tool["description"].(string), "approver approves it in InCentru Cloud") {
			t.Fatalf("description: %s", tool["description"])
		}
	}
}

// orgRequest is the part of a request to InCentru Cloud the preview tests read.
type orgRequest struct {
	Change        map[string]any               `json:"change"`
	Sealed        map[string]map[string]string `json:"sealed"`
	ValuesSealed  bool                         `json:"values_sealed"`
	Preview       map[string]any               `json:"preview"`
	PreviewSealed map[string]map[string]string `json:"preview_sealed"`
}

func lastRequest(t *testing.T, cp *fakeApprovals) orgRequest {
	t.Helper()
	if len(cp.posts) == 0 {
		t.Fatal("nothing was sent")
	}
	var req orgRequest
	if err := json.Unmarshal([]byte(cp.posts[len(cp.posts)-1]), &req); err != nil {
		t.Fatal(err)
	}
	return req
}

// openMarker returns the plaintext behind marker v, whose blob is in blobs.
func openMarker(t *testing.T, key *rundata.Key, blobs map[string]map[string]string, v any) string {
	t.Helper()
	m, ok := v.(map[string]any)
	id, _ := m[rundata.Marker].(string)
	if !ok || len(m) != 1 || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) {
		t.Fatalf("not a marker: %v", v)
	}
	b, ok := blobs[id]
	if !ok {
		t.Fatalf("no blob for %s", id)
	}
	salt, _ := base64.StdEncoding.DecodeString(b["salt"])
	ct, _ := base64.StdEncoding.DecodeString(b["ciphertext"])
	plain, err := rundata.Open(key, &agentv2.SealedData{KeyId: b["key_id"], Salt: salt, Ciphertext: ct})
	if err != nil {
		t.Fatal(err)
	}
	return string(plain)
}

func TestOrgRuleSendsTheChangesPreviewSealed(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, key, _ := orgHolding(t, p, &ran, locks.Locks{})
	cfg.Registry = connector.NewRegistry(previewing{p})
	session(t, cfg, initialize, call(2, "read_crm__find", find), call(3, "crm__remove", removeAnn))
	if ran != 2 {
		t.Fatalf("%d tasks ran; want the find and the preview's read", ran)
	}
	body := cp.posts[0]
	for _, clear := range []string{"ann@example.com", "laptop", `"Ann`, "Ann in", `"Note"`, `"removed"`, "[email 1]"} {
		if strings.Contains(body, clear) {
			t.Fatalf("%q went out in clear: %s", clear, body)
		}
	}
	req := lastRequest(t, cp)
	pv := req.Preview
	row := pv["rows"].([]any)[0].(map[string]any)
	if !req.ValuesSealed || pv["undo"] != "no" || pv["undo_how"] != "A removed person can't be brought back." ||
		pv["read_at"] == nil || pv["read_failed"] != false || row["has_before"] != true {
		t.Fatalf("preview %v", pv)
	}
	open := func(v any) string { return openMarker(t, key, req.PreviewSealed, v) }
	if open(pv["summary"]) != `"Remove: Ann in crm"` || open(pv["target"]) != `"Ann"` || open(row["field"]) != `"Note"` ||
		open(row["before"]) != `"Ann asked for a new laptop."` || open(row["after"]) != `"removed"` {
		t.Fatalf("sealed preview %v", pv)
	}
	if len(req.PreviewSealed) != 5 || len(req.Sealed) != 1 {
		t.Fatalf("blobs: %d preview, %d change", len(req.PreviewSealed), len(req.Sealed))
	}
	for id := range req.PreviewSealed {
		if _, ok := req.Sealed[id]; ok {
			t.Fatalf("blob %s is both the change's and the preview's", id)
		}
	}
}

func TestOrgRuleSendsThePreviewWithPlaceholdersWithoutARead(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, _ := orgHolding(t, p, &ran, locks.Locks{NoReveal: true})
	cfg.Registry = connector.NewRegistry(previewing{p})
	session(t, cfg, initialize, call(2, "read_crm__find", find), call(3, "crm__remove", removeAnn))
	if ran != 1 {
		t.Fatalf("%d tasks ran; the preview read", ran)
	}
	req := lastRequest(t, cp)
	pv := req.Preview
	row := pv["rows"].([]any)[0].(map[string]any)
	if req.ValuesSealed || len(req.PreviewSealed) != 0 || pv["summary"] != "Remove: Ann in crm" || pv["target"] != "Ann" ||
		row["field"] != "Note" || row["after"] != "removed" || row["before"] != nil || row["has_before"] != false ||
		pv["read_at"] != nil || pv["read_failed"] != false {
		t.Fatalf("preview %v", pv)
	}
	// A connector without a preview plan of its own lists what the change sends, as sent.
	cfg, cp, _, _, _ = orgHolding(t, p, &ran, locks.Locks{NoReveal: true})
	session(t, cfg, initialize, call(2, "read_crm__find", find), call(3, "crm__remove", removeAnn))
	row = lastRequest(t, cp).Preview["rows"].([]any)[0].(map[string]any)
	if row["field"] != "Email" || row["after"] != "[email 1]" || strings.Contains(cp.posts[0], "ann@example.com") {
		t.Fatalf("body %s", cp.posts[0])
	}
}

func TestOrgRuleAsksWithoutAPreviewThatCannotBeSealed(t *testing.T) {
	for name, broken := range map[string]func(map[string][]byte, map[string]*agentv2.SealedData) error{
		// The sealing fails once the preview's values are in it.
		"error": func(values map[string][]byte, _ map[string]*agentv2.SealedData) error {
			if len(values) > 1 {
				return errors.New("broken")
			}
			return nil
		},
		// A value of the preview comes back without its blob.
		"missing blob": func(values map[string][]byte, out map[string]*agentv2.SealedData) error {
			for id, v := range values {
				if string(v) == `"removed"` {
					delete(out, id)
				}
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := &people{}
			ran := 0
			cfg, cp, _, key, _ := orgHolding(t, p, &ran, locks.Locks{})
			cfg.Registry = connector.NewRegistry(previewing{p})
			seal := cfg.Seal
			cfg.Seal = func(values map[string][]byte) (map[string]*agentv2.SealedData, error) {
				out, err := seal(values)
				if err == nil {
					err = broken(values, out)
				}
				return out, err
			}
			got := session(t, cfg, initialize, call(2, "read_crm__find", find), call(3, "crm__remove", removeAnn))
			if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "needs an approver") {
				t.Fatalf("answer: %s", text)
			}
			req := lastRequest(t, cp)
			if req.Preview != nil || req.PreviewSealed != nil || !req.ValuesSealed || len(req.Sealed) != 1 ||
				openMarker(t, key, req.Sealed, req.Change["email"]) != `"ann@example.com"` {
				t.Fatalf("body %s", cp.posts[0])
			}
		})
	}
}

func TestOrgPreviewLimits(t *testing.T) {
	text := func(s string) any { return s }
	if orgPreview(&approval.Preview{Rows: make([]approval.PreviewRow, maxPreviewRows+1)}, text) != nil {
		t.Fatal("a preview with too many rows was kept")
	}
	p := orgPreview(&approval.Preview{UndoHow: strings.Repeat("x", 400)}, text)
	if p == nil || len([]rune(p.UndoHow)) > maxPreviewUndo || p.Rows == nil {
		t.Fatalf("preview %+v", p)
	}
	huge := map[string]*agentv2.SealedData{"a": {KeyId: "k", Ciphertext: make([]byte, maxPreviewSealed)}}
	if sealedPreview(map[string][]byte{"a": nil}, huge) != nil {
		t.Fatal("sealed preview values over the limit were kept")
	}
}
