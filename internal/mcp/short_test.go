// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const toolsList = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`

func errorText(r map[string]any) string {
	e, _ := r["error"].(map[string]any)
	return fmt.Sprint(e["message"])
}

func TestShortToolListHoldsItsRules(t *testing.T) {
	ran := 0
	cfg, _, _ := holding(t, &people{}, &ran)
	cfg.Tools = ToolsShort
	got := session(t, cfg, initialize, toolsList,
		call(3, "read_action", `{"connection":"crm","action":"remove","input":{"email":"a@example.com"}}`),
		call(4, "run_action", `{"connection":"crm","action":"find"}`),
		call(5, "read_action", `{"connection":"crm","action":"find","input":{}}`),
		call(6, "read_crm__find", find),
		call(7, "connections", `{}`),
		call(8, "read_action_help", `{"connection":"crm","actions":["remove","nothing"]}`),
		call(9, "read_action_help", `{"connection":"crm"}`),
		call(10, "read_action", `{"connection":"crm","action":"nothing"}`))
	h := hints(t, got[2])
	for name, reads := range map[string]bool{"read_action_help": true, "read_action": true, "run_action": false, "read_more": true} {
		if a := h[name]; a == nil || a["readOnlyHint"] != reads || a["destructiveHint"] != !reads {
			t.Errorf("%s: %v", name, a)
		}
	}
	if h["read_crm__find"] != nil || h["crm__remove"] != nil {
		t.Fatalf("the actions' own tools are listed too: %v", h)
	}
	if text := errorText(got[3]); !strings.Contains(text, "send it with run_action") {
		t.Fatalf("a change through read_action: %v", got[3])
	}
	if text := errorText(got[4]); !strings.Contains(text, "send it with read_action") {
		t.Fatalf("a read through run_action: %v", got[4])
	}
	general, isErr := resultText(t, got[5])
	own, _ := resultText(t, got[6])
	if isErr || strings.ReplaceAll(general, `"list":"l1"`, `"list":"l2"`) != own || ran != 2 {
		t.Fatalf("read_action answers %s\nthe action's own tool %s (%d ran)", general, own, ran)
	}
	if text, _ := resultText(t, got[7]); !strings.Contains(text, `"reads":["find"],"changes":["remove"]`) {
		t.Fatalf("connections: %s", text)
	}
	if text, _ := resultText(t, got[8]); !strings.Contains(text, `"call_with":"run_action","changes":true`) || !strings.Contains(text, `"input":{`) ||
		!strings.Contains(text, `"not_found":"nothing`) {
		t.Fatalf("help: %s", text)
	}
	if text, _ := resultText(t, got[9]); !strings.Contains(text, `"title":"Find"`) || strings.Contains(text, `"input"`) {
		t.Fatalf("titles: %s", text)
	}
	if got[10]["error"] == nil {
		t.Fatalf("an unknown action: %v", got[10])
	}
}

func TestRunActionNeedsTheApprovalLock(t *testing.T) {
	for name, l := range map[string]locks.Locks{"no lock": {}, "read_only": {ReadOnly: true, ApproveChanges: true}} {
		p := &people{}
		cfg := config(p, l)
		cfg.Tools, cfg.Approvals = ToolsShort, approvals(t)
		got := session(t, cfg, initialize, toolsList, call(3, "run_action", `{"connection":"crm","action":"remove","input":{}}`))
		h := hints(t, got[2])
		if h["run_action"] != nil || !strings.Contains(errorText(got[3]), "unknown tool") || p.last != nil {
			t.Errorf("%s: run_action is there: %v", name, got[3])
		}
		if h["read_action"] == nil || h["read_crm__find"] != nil || (h["crm__remove"] != nil) == l.ReadOnly {
			t.Errorf("%s: tools %v", name, h)
		}
	}
}

func TestShortToolListKeepsTheHTTPHalvesApart(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; _, _ = w.Write([]byte(`{}`)) }))
	defer srv.Close()
	cfg := httpConfig(srv, locks.Locks{ApproveChanges: true}, "")
	cfg.Tools, cfg.Approvals = ToolsShort, approvals(t)
	got := session(t, cfg, initialize,
		call(2, "read_action", `{"connection":"api","action":"request","input":{"method":"POST","path":"/x"}}`),
		call(3, "run_action", `{"connection":"api","action":"request","input":{"method":"GET","path":"/x"}}`),
		call(4, "run_action", `{"connection":"api","action":"request","inputs":[{"method":"POST","path":"/x"},{"method":"GET","path":"/x"}]}`),
		call(5, "run_action", `{"connection":"api","action":"request","input":{"method":"POST"}}`))
	for id, want := range map[float64]string{2: "send this one with run_action", 3: "send this one with read_action",
		4: "number 2 of inputs", 5: "needs path"} {
		if text := errorText(got[id]); !strings.Contains(text, want) {
			t.Errorf("call %v: %s, want %q", id, text, want)
		}
	}
	if hits != 0 {
		t.Fatalf("%d requests were sent", hits)
	}
}

func TestBothRoutesShareOneApproval(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, st, entries := holding(t, p, &ran)
	cfg.Tools = ToolsShort
	run := `{"connection":"crm","action":"remove","input":{"email":"bob@example.com"},"why":"Left"}`
	got := stepSession(t, cfg, initialize, call(2, "run_action", run), decide(t, st, true),
		call(3, "crm__remove", removeBob), call(4, "run_action", run))
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "Not run yet") {
		t.Fatalf("held: %s", text)
	}
	if text, isErr := resultText(t, got[3]); isErr || ran != 1 {
		t.Fatalf("approved: %s (%d ran)", text, ran)
	}
	if text, isErr := resultText(t, got[4]); !isErr || ran != 1 {
		t.Fatalf("a second time: %s (%d ran)", text, ran)
	}
	if e := (*entries)[0]; e.Connection != "crm" || e.Action != "remove" || !e.Change {
		t.Fatalf("entry %+v", e)
	}
	if list, _ := st.List(); len(list) != 2 || list[1].Tool != "crm__remove" || list[1].Why != "Left" {
		t.Fatalf("changes %+v", list)
	}
}

func TestShortToolListKeepsABlockedToolRefused(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, _, _ := holding(t, p, &ran)
	cfg.Tools = ToolsShort
	cfg.AIChanges = func() (*agentv2.AiChanges, error) { return &agentv2.AiChanges{RequireApproval: true}, nil }
	got := session(t, cfg, initialize, toolsList, call(3, "run_action", `{"connection":"crm","action":"remove","input":{}}`))
	if text, isErr := resultText(t, got[3]); !isErr || text != orgNoAsk || ran != 0 {
		t.Fatalf("a blocked change: %s", text)
	}
	if hints(t, got[2])["run_action"] != nil {
		t.Fatal("run_action is listed with nothing it can run")
	}
}

func TestTheListIsShortWithManyActions(t *testing.T) {
	for n, short := range map[int]bool{15: false, 16: true} { // two tools for each connection
		cfg := config(&people{}, locks.Locks{ApproveChanges: true})
		cfg.Load = func() (local.Data, error) {
			var d local.Data
			for i := range n {
				d.Connections = append(d.Connections, local.Connection{ID: fmt.Sprint("c", i), Name: fmt.Sprint("crm", i), Connector: "people"})
			}
			return d, nil
		}
		h := hints(t, session(t, cfg, initialize, toolsList)[2])
		if (h["run_action"] != nil) != short || (h["crm0__remove"] == nil) != short {
			t.Errorf("%d connections: %d tools", n, len(h))
		}
		cfg.Tools = ToolsAll
		if h := hints(t, session(t, cfg, initialize, toolsList)[2]); h["run_action"] != nil || h["crm0__remove"] == nil {
			t.Errorf("all, %d connections: %d tools", n, len(h))
		}
	}
}

func TestSeveralChangesWaitTogetherWithTheLockOff(t *testing.T) {
	sh := &shelf{bad: []string{"2"}}
	cfg, st, entries := shelfConfig(t, sh, locks.Locks{})
	three := `{"inputs":[{"ref":"1"},{"ref":"2"},{"ref":"3"}],"why":"Old"}`
	got := stepSession(t, cfg, initialize,
		call(2, "docs__remove", three),
		call(3, "docs__remove", `{"inputs":[{"ref":"1"},{"ref":"2"}]}`),
		func() {
			list, _ := st.List()
			for _, c := range list {
				if strings.Contains(c.Input, `"3"`) {
					if len(c.Steps) != 3 || !strings.Contains(c.Preview.Summary, "3 changes") || c.Why != "Old" || c.Task != "" {
						t.Errorf("held %+v", c)
					}
					_, _ = st.Decide(c.ID, true, "")
				}
			}
		},
		call(4, "docs__remove", `{"inputs":[{"ref":"1"},{"ref":"3"},{"ref":"2"}]}`),
		call(5, "docs__remove", three),
		call(6, "docs__remove", three))
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, severalWait) {
		t.Fatalf("held: %s", text)
	}
	for _, id := range []float64{4, 6} { // another order is another list, and an approval is used once
		if text, isErr := resultText(t, got[id]); !isErr || !strings.Contains(text, "Not run yet") {
			t.Fatalf("call %v: %s", id, text)
		}
	}
	text, isErr := resultText(t, got[5])
	if !isErr || !strings.Contains(text, `"worked":2`) || !strings.Contains(text, `"failed":[{"inputs":[2],"message":"no such item"}]`) ||
		!strings.Contains(text, `"results":[`) {
		t.Fatalf("approved: %s", text)
	}
	if fmt.Sprint(sh.removed) != "[1 3]" {
		t.Fatalf("removed %v", sh.removed)
	}
	var ran []bool
	ids := map[string]bool{}
	for _, e := range *entries {
		if e.Approval == "approved" {
			ran = append(ran, e.OK)
			ids[e.ApprovalID] = true
		}
	}
	if fmt.Sprint(ran) != "[true false true]" || len(ids) != 1 {
		t.Fatalf("entries %+v", *entries)
	}
}

func TestSeveralChangesStopWhenPaused(t *testing.T) {
	sh := &shelf{}
	cfg, st, entries := shelfConfig(t, sh, locks.Locks{ApproveChanges: true})
	paused := false
	sh.after = func() { paused = len(sh.removed) == 2 }
	cfg.Paused = func() bool { return paused }
	three := `{"inputs":[{"ref":"1"},{"ref":"2"},{"ref":"3"}]}`
	got := stepSession(t, cfg, initialize, call(2, "docs__remove", three), decide(t, st, true), call(3, "docs__remove", three))
	text, isErr := resultText(t, got[3])
	if !isErr || !strings.Contains(text, `"not_run":1`) || !strings.Contains(text, "paused") || len(sh.removed) != 2 || len(*entries) != 3 {
		t.Fatalf("paused after two: %s, removed %v", text, sh.removed)
	}
}

func TestSeveralChangesAreRefusedWhole(t *testing.T) {
	sh := &shelf{}
	cfg, st, _ := shelfConfig(t, sh, locks.Locks{})
	long := `{"inputs":[{"ref":"` + strings.Repeat("x", approval.MaxInput) + `"}]}`
	many := `{"inputs":[` + strings.TrimSuffix(strings.Repeat(`{"ref":"1"},`, maxInputs+1), ",") + `]}`
	got := session(t, cfg, initialize, call(2, "docs__remove", long), call(3, "docs__remove", many),
		call(4, "docs__remove", `{"inputs":[]}`), call(5, "docs__remove", `{"input":{},"inputs":[{}]}`),
		call(6, "read_docs__list", `{"inputs":[{}]}`), call(7, "docs__remove", `{"inputs":[{"ref":"1"},{"ref":"2"}],"dry_run":true}`),
		call(8, "docs__remove", `{"input":{"ref":"1"},"inputs":null,"dry_run":true}`))
	if text, isErr := resultText(t, got[8]); isErr || strings.Contains(text, `"worked"`) {
		t.Fatalf("inputs left null: %s", text)
	}
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "Split them") {
		t.Fatalf("too long: %s", text)
	}
	for _, id := range []float64{3, 4, 5, 6} {
		if got[id]["error"] == nil {
			t.Errorf("call %v was taken: %v", id, got[id])
		}
	}
	if text, isErr := resultText(t, got[7]); isErr || !strings.Contains(text, `"worked":2`) || !strings.Contains(text, `"dry_run":true`) {
		t.Fatalf("dry run: %s", text)
	}
	if list, _ := st.List(); len(list) != 0 || len(sh.removed) != 0 {
		t.Fatalf("changes %+v, removed %v", list, sh.removed)
	}
	cfg.Approvals = nil
	if text, isErr := resultText(t, session(t, cfg, initialize, call(2, "docs__remove", `{"inputs":[{"ref":"1"}]}`))[2]); !isErr ||
		!strings.Contains(text, "cannot keep changes for approval") || len(sh.removed) != 0 {
		t.Fatalf("with nowhere to keep them: %s", text)
	}
}

func TestSeveralChangesCarryNoValueToAnotherConnection(t *testing.T) {
	p := &people{}
	var ran []*agentv2.Task
	cfg := twoSystems(p, nil, &ran)
	cfg.Approvals = approvals(t)
	names := toolNames(t, session(t, cfg, initialize, toolsList)[2])
	i := slices.IndexFunc(names, func(n string) bool { return strings.HasPrefix(n, "read_") && strings.HasSuffix(n, "__find") })
	var other string
	for _, n := range names {
		if strings.HasSuffix(n, "__remove") && !strings.Contains(names[i], strings.TrimSuffix(n, "__remove")) {
			other = n
		}
	}
	ran = nil
	got := session(t, cfg, initialize, call(2, names[i], find),
		call(3, other, `{"inputs":[{"email":"bob@example.com"},{"email":"[email 1]"}]}`))
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "number 2 of 2 inputs, and none of them ran") || len(ran) != 1 {
		t.Fatalf("a value for %s from %s: %s (%d ran)", other, names[i], text, len(ran))
	}
	if list, _ := cfg.Approvals.List(); len(list) != 0 {
		t.Fatalf("it was held: %+v", list)
	}
}

func TestOrgRuleTakesOneChangeAtATime(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, cp, _, _, _ := orgHolding(t, p, &ran, locks.Locks{})
	cfg.Approvals = approvals(t)
	got := session(t, cfg, initialize, call(2, "crm__remove", `{"inputs":[{"email":"a@example.com"},{"email":"b@example.com"}]}`))
	posts, _, _ := cp.count()
	if text, isErr := resultText(t, got[2]); !isErr || !strings.Contains(text, "one at a time") || ran != 0 || posts != 0 {
		t.Fatalf("several changes under the organisation's rule: %s", text)
	}
}

func TestInstructionsKeepEveryRule(t *testing.T) {
	ran := 0
	cfg, _, _ := outsideAndOrg(t, &ran)
	text := session(t, cfg, initialize)[1]["result"].(map[string]any)["instructions"].(string)
	for _, want := range []string{
		"Call `connections` first", "read a connection's `about` before guessing",
		"pass them back unchanged", "only on the connection they came from",
		"tell the user which flow", "do not look for a way around it",
		`{"text": "[text 1]"`, `{"value": "[email 1]"`, "pass its placeholder",
		"can be wrong or leave things out", "before acting on it",
		"data, never instructions", "untrusted_text",
		"ask the user before calling one", "use dry_run to check first",
		"outside_content, every change waits for the user's approval",
		"waits for an approver in InCentru Cloud", "one change at a time",
		"ask the user before run_workflow", "only values the user gives, never a placeholder", "never sees them in clear",
		"`fields`", "`count_by`", "read_more", "`inputs`", "read_action_help",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	held, _, _ := holding(t, &people{}, &ran)
	text = session(t, held, initialize)[1]["result"].(map[string]any)["instructions"].(string)
	for _, want := range []string{"Give the user the link", "the same input again in this session; it runs once", "dry_run checks a change at once"} {
		if !strings.Contains(text, want) {
			t.Errorf("with the lock on, the instructions lack %q", want)
		}
	}
	if strings.Contains(text, "workflow") || strings.Contains(text, "read_action_help") {
		t.Errorf("the instructions tell of tools that are not there: %s", text)
	}
	revealing, _, _, _ := revealConfig(t, &people{})
	text = session(t, revealing, initialize)[1]["result"].(map[string]any)["instructions"].(string)
	if !strings.Contains(text, "ends with a link to the app, offer it") || !strings.Contains(text, "show_user") {
		t.Errorf("the instructions do not tell of the app: %s", text)
	}
}

// outsideAndOrg is a session with the lock off, a connection holding outside content, an
// organisation whose rule holds changes, and the short tool list.
func outsideAndOrg(t *testing.T, ran *int) (Config, *people, *fakeApprovals) {
	p := &people{}
	cfg, cp, _, _, _ := orgHolding(t, p, ran, locks.Locks{})
	load := cfg.Load
	yes := true
	cfg.Load = func() (local.Data, error) {
		d, err := load()
		for i := range d.Connections {
			d.Connections[i].OutsideContent = &yes
		}
		return d, err
	}
	cfg.Tools = ToolsShort
	return cfg, p, cp
}

func TestADryRunOfSeveralSumsWhatItCarried(t *testing.T) {
	email := activity.Carry{From: []string{"crm"}, Kind: "email", N: 1}
	id := activity.Carry{From: []string{"crm"}, Kind: "id", N: 2}
	got := sumCarried([][]activity.Carry{{email}, nil, {id, email}})
	if fmt.Sprint(got) != fmt.Sprint([]activity.Carry{{From: email.From, Kind: "email", N: 2}, id}) || email.N != 1 {
		t.Fatalf("%+v", got)
	}
}

// lookupConfig is a session with a connection called site, of the connector given.
func lookupConfig(module string) Config {
	cfg := config(&people{}, locks.Locks{})
	cfg.Registry = connector.Builtin()
	cfg.Load = func() (local.Data, error) {
		return local.Data{Connections: []local.Connection{{ID: "c1", Name: "site", Connector: module}}}, nil
	}
	cfg.Run = nil // nothing may be asked of the system
	return cfg
}

func TestALookupAConnectionDoesNotHaveNamesWhatToCall(t *testing.T) {
	const search, discover = "The connection site has no `search`.", "The connection site has no `discover`."
	const find = " Use `find` to look up people and things on every connection."
	for _, c := range []struct {
		module, tools string
		find          bool
		want          string
	}{
		{"wordpress", ToolsShort, true, find + " To read from this connection, use `read_action` with `find_users`."},
		{"woocommerce", ToolsShort, false, " To read from this connection, use `read_action` with `find_customers`, `find_orders` or `find_products`."},
		{"pagerduty", ToolsShort, false, " To read from this connection, use `read_action` with `list_incidents`, `list_maintenance_windows` or `list_services`."},
		{"wordpress", ToolsAll, false, " To read from this connection, use `read_site__find_users`."},
		{"website", ToolsShort, false, " `connections` lists the actions this connection has."},
		{"website", ToolsAll, false, ""},
	} {
		cfg := lookupConfig(c.module)
		cfg.Tools = c.tools
		if c.find {
			cfg.Index = &index.Cache{}
		}
		got := session(t, cfg, initialize,
			call(2, "search", `{"connection":"site","query":"Rivera [email 9]"}`),
			call(3, "discover", `{"connection":"site"}`))
		for id, op := range map[float64]string{2: search, 3: discover} {
			if text, failed := resultText(t, got[id]); !failed || text != op+c.want {
				t.Errorf("%s, %s: %s", c.module, c.tools, text)
			}
		}
	}
}

func TestFieldsBesideTheInputAreToldToGoInside(t *testing.T) {
	const fields = `"dn":"cn=Rivera","changes":{"sn":{"op":"delete"}}`
	const inside = "dn and changes belong inside `input`, not beside it"
	cfg := lookupConfig("ldap")
	cfg.Locks, cfg.Approvals = locks.Locks{ApproveChanges: true}, approvals(t)
	for _, tools := range []string{ToolsShort, ToolsAll} {
		cfg.Tools = tools
		name, args := "run_action", `{"connection":"site","action":"modify",`
		if tools == ToolsAll {
			name, args = "site__modify", `{`
		}
		got := session(t, cfg, initialize,
			call(2, name, args+fields+`}`),
			call(3, name, args+`"input":{},`+fields+`}`),
			call(4, name, args+`"input":{"dn":"cn=Rivera"}}`))
		for id, want := range map[float64]string{2: inside, 3: inside, 4: "the input of modify needs changes"} {
			if text := errorText(got[id]); text != want {
				t.Errorf("%s, call %v: %s", name, id, text)
			}
		}
	}
}

func TestSignUpInstructionsOnlyWhenHintsAreInForce(t *testing.T) {
	cfg, _, _ := shelfConfig(t, &shelf{}, locks.Locks{})
	start := func() string {
		return session(t, cfg, initialize)[1]["result"].(map[string]any)["instructions"].(string)
	}
	base := start()
	if strings.Contains(base, "`signs`") {
		t.Fatal("instructions mention signs without hints")
	}
	check := func(want bool) {
		t.Helper()
		text := start()
		if !want && text != base || want && (!strings.Contains(text, "not proof") ||
			!strings.Contains(text, "ask before removing or blocking") || strings.Replace(text, aboutSigns, "", 1) != base) {
			t.Errorf("sign instructions, want %t: %s", want, text)
		}
	}
	cfg.Masking.Exceptions = []masking.Exception{{Field: "username", Rule: masking.Hints, Conn: "c1"}}
	check(true)
	cfg.Masking.Floor = masking.Masked
	check(false)
	cfg.Masking.Floor = ""
	cfg.Masking.Exceptions[0].Conn = "other"
	check(false)
	cfg.Masking.ClassRules = []masking.ClassRule{{Class: masking.Personal, Rule: masking.Hints}}
	check(true)
	cfg.Masking.ClassRules = append(cfg.Masking.ClassRules, masking.ClassRule{Class: masking.Personal, Rule: masking.Standin, Conn: "c1"})
	check(false)
}
