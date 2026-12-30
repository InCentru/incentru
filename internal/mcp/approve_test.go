// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// steps is a reader of JSON-RPC requests, one per line, that runs each func between them once
// the request before it has been answered.
type steps struct {
	items []any
	buf   []byte
}

func (s *steps) Read(p []byte) (int, error) {
	for len(s.buf) == 0 {
		if len(s.items) == 0 {
			return 0, io.EOF
		}
		item := s.items[0]
		s.items = s.items[1:]
		switch v := item.(type) {
		case string:
			s.buf = []byte(v + "\n")
		case func() string:
			s.buf = []byte(v() + "\n")
		case func():
			v()
		}
	}
	n := copy(p, s.buf)
	s.buf = s.buf[n:]
	return n, nil
}

// stepSession is session with funcs run between the requests.
func stepSession(t *testing.T, cfg Config, items ...any) map[float64]map[string]any {
	t.Helper()
	var out strings.Builder
	if err := Serve(context.Background(), &steps{items: items}, &out, cfg); err != nil {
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

func approvals(t *testing.T) *approval.Store {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	st, err := approval.New(t.TempDir(), env, nil)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// holding is config with approve_changes on; it counts the tasks that run.
func holding(t *testing.T, p *people, ran *int) (Config, *approval.Store, *[]activity.Entry) {
	cfg := config(p, locks.Locks{ApproveChanges: true})
	st := approvals(t)
	cfg.Approvals = st
	cfg.ApprovalLink = func(id string) string { return "http://127.0.0.1:7/#approvals/" + id }
	var entries []activity.Entry
	cfg.Activity = func(e activity.Entry) { entries = append(entries, e) }
	run := cfg.Run
	cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		p.mu.Lock()
		*ran++
		p.mu.Unlock()
		return run(ctx, task)
	}
	return cfg, st, &entries
}

// decide approves or rejects the one pending change in st.
func decide(t *testing.T, st *approval.Store, approve bool) func() {
	return func() {
		list, err := st.List()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.State == approval.Pending {
				if _, err := st.Decide(c.ID, approve, ""); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("no pending change in %+v", list)
	}
}

func call(id int, name, args string) string {
	return `{"jsonrpc":"2.0","id":` + strconv.Itoa(id) +
		`,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
}

const (
	find      = `{"input":{}}`
	removeAnn = `{"input":{"email":"[email 1]"}}`
	removeBob = `{"input":{"email":"bob@example.com"}}`
)

func TestApproveChangesHoldsAChangeUntilApprovedThenRunsItOnce(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, st, entries := holding(t, p, &ran)
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", removeAnn),
		call(4, "crm__remove", removeAnn),
		decide(t, st, true),
		call(5, "crm__remove", removeAnn),
		call(6, "crm__remove", removeAnn))
	text, isErr := resultText(t, got[3])
	if !isErr || !strings.Contains(text, "http://127.0.0.1:7/#approvals/") || !strings.Contains(text, "make the same call again in this session") {
		t.Fatalf("held answer: %s", text)
	}
	if strings.Contains(text, "ann@example.com") || strings.Contains(text, "[email 1]") {
		t.Fatalf("the held answer carries a value or a placeholder: %s", text)
	}
	if text, isErr := resultText(t, got[4]); !isErr || !strings.Contains(text, "Still not run") {
		t.Fatalf("waiting answer: %s", text)
	}
	if text, isErr := resultText(t, got[5]); isErr || strings.Contains(text, "approval") {
		t.Fatalf("approved run: %s", text)
	}
	if p.last["email"] != "ann@example.com" {
		t.Fatalf("the approved change ran with %v", p.last)
	}
	// One run for the find, one for the approved change; the call after it needs a new approval.
	if ran != 2 {
		t.Fatalf("%d tasks ran", ran)
	}
	if text, isErr := resultText(t, got[6]); !isErr || !strings.Contains(text, "Not run yet") {
		t.Fatalf("second run of the same change: %s", text)
	}

	list, _ := st.List()
	if len(list) != 2 {
		t.Fatalf("changes %+v", list)
	}
	used := list[1]
	if used.State != approval.Used || used.Tool != "crm__remove" || used.Connection != "crm" || used.Action != "remove" ||
		used.Input != `{"email":"[email 1]"}` || used.Values["[email 1]"] != "ann@example.com" || used.AITool != "t" {
		t.Fatalf("kept change %+v", used)
	}

	var states []string
	for _, e := range *entries {
		if e.Action == "remove" {
			states = append(states, e.Approval)
			if e.ApprovalID == "" {
				t.Fatalf("no approval id on %+v", e)
			}
		}
	}
	if strings.Join(states, ",") != "requested,requested,approved,requested" {
		t.Fatalf("activity %v", states)
	}
}

func TestApproveChangesBindsTheApprovalToTheInput(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", removeAnn),
		decide(t, st, true),
		call(4, "crm__remove", removeBob))
	if text, isErr := resultText(t, got[4]); !isErr || !strings.Contains(text, "Not run yet") {
		t.Fatalf("another input ran on the approval: %s", text)
	}
	if ran != 1 {
		t.Fatalf("%d tasks ran", ran)
	}
}

func TestApproveChangesRejected(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, st, entries := holding(t, p, &ran)
	got := stepSession(t, cfg, initialize,
		call(2, "crm__remove", removeBob),
		decide(t, st, false),
		call(3, "crm__remove", removeBob))
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "rejected") {
		t.Fatalf("rejected answer: %s", text)
	}
	if ran != 0 {
		t.Fatalf("%d tasks ran", ran)
	}
	if e := (*entries)[1]; e.Approval != activity.ApprovalRejected || e.OK {
		t.Fatalf("activity %+v", e)
	}
}

func TestApproveChangesAnsweredWithWords(t *testing.T) {
	ran := 0
	cfg, st, _ := holding(t, &people{}, &ran)
	tell := func() {
		list, err := st.List()
		if err != nil || len(list) != 1 {
			t.Fatalf("changes: %+v %v", list, err)
		}
		if _, err := st.DecideAs(list[0].ID, false, "Write to ann@example.com first.", approval.Decider{Tell: true}); err != nil {
			t.Fatal(err)
		}
	}
	got := stepSession(t, cfg, initialize, call(2, "read_crm__find", find), call(3, "crm__remove", removeAnn), tell, call(4, "crm__remove", removeAnn))
	text, isErr := resultText(t, got[4])
	if !isErr || !strings.Contains(text, "Their answer: Write to [email 1] first. You may ask again") || strings.Contains(text, "Do not try it again") || ran != 1 {
		t.Fatalf("answer: %s", text)
	}
}

func TestUnknownPlaceholdersStopChangesBeforeApproval(t *testing.T) {
	ran := 0
	cfg, st, _ := holding(t, &people{}, &ran)
	cfg.Tools = ToolsShort
	got := stepSession(t, cfg, initialize,
		call(2, "read_action", `{"connection":"crm","action":"find","input":{}}`),
		call(3, "run_action", `{"connection":"crm","action":"remove","input":{"email":"[email 99]"}}`),
		call(4, "run_action", `{"connection":"crm","action":"remove","inputs":[{"email":"[email 1]"},{"note":["private [email 99]"]}]}`),
		call(5, "run_action", `{"connection":"crm","action":"remove","dry_run":true,"input":{"note":"[email 1] and [email 99]"}}`))
	for _, id := range []float64{3, 4, 5} {
		text, isErr := resultText(t, got[id])
		if !isErr || !strings.Contains(text, "[email 99]") || strings.Contains(text, "private") || strings.Contains(text, "ann@") || strings.Contains(text, "[email 1]") {
			t.Fatalf("call %v: %s", id, text)
		}
	}
	if list, err := st.List(); err != nil || len(list) != 0 || ran != 1 {
		t.Fatalf("%d calls ran, %d changes held: %v", ran, len(list), err)
	}
}

func TestChangeKeepsBracketsInText(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	const input = `{"input":{"note":"[draft] [chapter 3] [order_number 1]"}}`
	got := stepSession(t, cfg, initialize,
		call(2, "crm__remove", input), decide(t, st, true), call(3, "crm__remove", input))
	if text, isErr := resultText(t, got[3]); isErr || ran != 1 || p.last["note"] != "[draft] [chapter 3] [order_number 1]" {
		t.Fatalf("change: %s %v", text, p.last)
	}
}

func TestApproveChangesLetsReadsAndDryRunsThrough(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", `{"input":{"email":"bob@example.com"},"dry_run":true}`))
	for _, id := range []float64{2, 3} {
		if text, isErr := resultText(t, got[id]); isErr {
			t.Fatalf("call %v: %s", id, text)
		}
	}
	if list, _ := st.List(); ran != 2 || len(list) != 0 {
		t.Fatalf("%d tasks ran, %d changes held", ran, len(list))
	}
}

func TestApproveChangesWithoutAStoreRefusesChanges(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, _, _ := holding(t, p, &ran)
	cfg.Approvals = nil
	got := stepSession(t, cfg, initialize, call(2, "crm__remove", removeBob))
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "nothing was changed") || ran != 0 {
		t.Fatalf("answer %s, %d tasks ran", text, ran)
	}
}

func TestApproveChangesNoRevealKeepsNoValues(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	cfg.Locks.NoReveal = true
	stepSession(t, cfg, initialize, call(2, "read_crm__find", find), call(3, "crm__remove", removeAnn))
	list, _ := st.List()
	if len(list) != 1 || list[0].Values != nil || list[0].Input != `{"email":"[email 1]"}` {
		t.Fatalf("changes %+v", list)
	}
}

func TestApproveChangesWording(t *testing.T) {
	ran := 0
	cfg, _, _ := holding(t, &people{}, &ran)
	got := stepSession(t, cfg, initialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	instr := got[1]["result"].(map[string]any)["instructions"].(string)
	if !strings.Contains(instr, holdChanges) || strings.Contains(instr, askChanges) {
		t.Fatalf("instructions %s", instr)
	}
	for _, raw := range got[2]["result"].(map[string]any)["tools"].([]any) {
		tl := raw.(map[string]any)
		if tl["name"] == "crm__remove" && !strings.Contains(tl["description"].(string), "approves it in the app") {
			t.Fatalf("description %s", tl["description"])
		}
	}
	off := session(t, config(&people{}, locks.Locks{}), initialize)
	if instr := off[1]["result"].(map[string]any)["instructions"].(string); !strings.Contains(instr, askChanges) {
		t.Fatalf("instructions without the lock %s", instr)
	}
}

func TestApproveChangesHoldsOnlyTheHTTPChangeHalf(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	cfg := httpConfig(srv, locks.Locks{ApproveChanges: true}, "")
	st := approvals(t)
	cfg.Approvals = st
	got := stepSession(t, cfg, initialize,
		call(2, "read_api__request", `{"input":{"path":"/tickets"}}`),
		call(3, "api__request", `{"input":{"method":"PATCH","path":"/tickets/1","json":{"note":"x"}}}`),
		decide(t, st, true),
		call(4, "api__request", `{"input":{"path":"/tickets/1","json":{"note":"x"},"method":"PATCH"}}`))
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "running incentru") {
		t.Fatalf("held answer without a link: %s", text)
	}
	if text, isErr := resultText(t, got[4]); isErr {
		t.Fatalf("approved change: %s", text)
	}
	if strings.Join(hits, ",") != "GET /tickets,PATCH /tickets/1" {
		t.Fatalf("hits %v", hits)
	}
}

func TestApproveChangesHoldsAWorkflowRun(t *testing.T) {
	f, srv := newFakeCP(t)
	cfg := orgConfig(t, &people{}, locks.Locks{ApproveChanges: true}, f, srv)
	st := approvals(t)
	cfg.Approvals = st
	run := `{"workflow_id":1,"inputs":{"email":"bob@example.com"},"wait_seconds":5}`
	got := stepSession(t, cfg, initialize,
		call(2, "run_workflow", run),
		decide(t, st, true),
		call(3, "run_workflow", run),
		call(4, "run_workflow", run))
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "Not run yet") {
		t.Fatalf("held run: %s", text)
	}
	if text, isErr := resultText(t, got[3]); isErr || !strings.Contains(text, `"run_id":"r1"`) {
		t.Fatalf("approved run: %s", text)
	}
	if text, isErr := resultText(t, got[4]); !isErr || !strings.Contains(text, "Not run yet") {
		t.Fatalf("the same run again was not held: %s", text)
	}
	if f.posts != 1 {
		t.Fatalf("%d runs started", f.posts)
	}
}

func TestAlwaysApproveHoldsAChangeWithTheLockOff(t *testing.T) {
	p := &people{always: true}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	cfg.Locks = locks.Locks{}
	got := stepSession(t, cfg, initialize,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		call(3, "connections", `{}`),
		call(4, "read_crm__find", find),
		call(5, "crm__remove", `{"input":{"email":"bob@example.com"},"dry_run":true}`),
		call(6, "crm__remove", removeBob),
		decide(t, st, true),
		call(7, "crm__remove", removeBob))

	for _, tl := range got[2]["result"].(map[string]any)["tools"].([]any) {
		if tl := tl.(map[string]any); tl["name"] == "crm__remove" &&
			!strings.Contains(tl["description"].(string), "it runs only once the user approves it in the app") {
			t.Fatalf("description %s", tl["description"])
		}
	}
	if text, _ := resultText(t, got[3]); !strings.Contains(text, `"always_approve":["remove"]`) {
		t.Fatalf("connections: %s", text)
	}
	for _, id := range []float64{4, 5} {
		if text, isErr := resultText(t, got[id]); isErr {
			t.Fatalf("call %v: %s", id, text)
		}
	}
	if text, isErr := resultText(t, got[6]); !isErr || !strings.Contains(text, "Not run yet: the user must approve it in the app") ||
		!strings.Contains(text, alwaysWaits) {
		t.Fatalf("held answer: %s", text)
	}
	if text, isErr := resultText(t, got[7]); isErr {
		t.Fatalf("approved run: %s", text)
	}
	if p.last["email"] != "bob@example.com" || ran != 3 {
		t.Fatalf("%d tasks ran, the last with %v", ran, p.last)
	}
	if list, _ := st.List(); len(list) != 1 || list[0].State != approval.Used || len(list[0].Read) != 0 {
		t.Fatalf("kept changes %+v", list)
	}
}

func TestAlwaysApproveWithTheLockOnGivesNoOtherReason(t *testing.T) {
	p := &people{always: true}
	ran := 0
	cfg, _, _ := holding(t, p, &ran)
	got := stepSession(t, cfg, initialize, call(2, "crm__remove", removeBob))
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "Not run yet") || strings.Contains(text, "It waits because") || ran != 0 {
		t.Fatalf("held answer: %s (%d ran)", text, ran)
	}
}

func TestApproveChangesKeepsTheAIToolsReasonAndDoesNotSendIt(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	why := `"why":"Removes [email 1] as asked."`
	long := `"why":"` + strings.Repeat("é", 400) + `"`
	stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", `{"input":{"email":"[email 1]"},`+why+`}`),
		call(4, "crm__remove", `{"input":{"email":"[email 1]"},`+long+`}`),
		decide(t, st, true),
		call(5, "crm__remove", `{"input":{"email":"[email 1]"},`+why+`}`))
	list, _ := st.List()
	if len(list) == 0 || list[0].Why != "Removes [email 1] as asked." {
		t.Fatalf("kept change %+v", list)
	}
	if _, ok := p.last["why"]; ok {
		t.Fatalf("the action got the reason: %v", p.last)
	}
}
