// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestPlaceholderNumberNeedsARepeatedReadAndNeverChangesAnAccount(t *testing.T) {
	ran := 0
	cfg, st, _ := holding(t, &people{}, &ran)
	cfg.Tools = ToolsShort
	cfg.Masking.Schemas = shopClasses{"user_id": {Kind: "id"}}
	cfg.Run = func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		ran++
		raw := `{"user_id":81,"name":"Mei Chen"}`
		if ran > 1 {
			raw = `{"user_id":1,"name":"Viktor Olsen"}`
		}
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(raw)}}}, ""
	}
	const read = `{"connection":"crm","action":"find","input":{"user_id":1}}`
	const change = `{"connection":"crm","action":"remove","input":{"user_id":1}}`
	got := stepSession(t, cfg, initialize,
		call(2, "read_action", `{"connection":"crm","action":"find"}`),
		call(3, "read_action", strings.Replace(read, "user_id", "id", 1)),
		call(4, "read_action", read), call(5, "read_action", read),
		call(6, "run_action", change), call(7, "run_action", change),
		call(8, "run_action", `{"connection":"crm","action":"remove","inputs":[{"id":85},{"user_id":"1"}]}`),
		call(9, "run_action", `{"connection":"crm","action":"remove","dry_run":true,"input":{"id":"1"}}`))
	for _, i := range []float64{3, 4, 6, 7, 8, 9} {
		text, bad := resultText(t, got[i])
		if !bad || !strings.Contains(text, `1 is the number in the placeholder [id 1], not an id. Send the placeholder whole, with its brackets: "[id 1]".`) || strings.Contains(text, "81") {
			t.Errorf("call %v: %s", i, text)
		}
	}
	if text, bad := resultText(t, got[5]); bad || !strings.Contains(text, "[id 2]") {
		t.Errorf("repeated read: %s", text)
	}
	if list, err := st.List(); err != nil || len(list) != 0 || ran != 2 {
		t.Fatalf("calls %d, approvals %v, error %v", ran, list, err)
	}
}

func TestPlainIDsAndOtherConnections(t *testing.T) {
	var ran []*agentv2.Task
	cfg := twoSystems(&people{}, nil, &ran)
	cfg.Tools = ToolsShort
	cfg.Masking.Exceptions = []masking.Exception{{Field: "comment_id", Rule: masking.Real}, {Field: "order_id", Rule: masking.Real}}
	cfg.Run = func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		ran = append(ran, task)
		raw := `{}`
		if len(ran) == 1 {
			raw = `{"items":[{"comment_id":7,"order_id":"1042","name":"Ann"},{"name":"Bo"},{"name":"Cam"},{"name":"Dee"},{"name":"Eve"},{"name":"Fay"},{"name":"Greg"}]}`
		}
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(raw)}}}, ""
	}
	got := stepSession(t, cfg, initialize, call(2, "read_action", `{"connection":"crm","action":"find"}`),
		call(3, "crm__remove", `{"input":{"comment_id":"7","order_id":1042,"count":1}}`),
		call(4, "hr__remove", `{"input":{"id":1}}`),
		call(5, "crm__remove", `{"input":{"id":1}}`))
	if text, _ := resultText(t, got[2]); !strings.Contains(text, "[name 7]") || !strings.Contains(text, "1042") {
		t.Fatal(text)
	}
	for _, i := range []float64{3, 4} {
		if text, bad := resultText(t, got[i]); bad {
			t.Fatal(text)
		}
	}
	if text, bad := resultText(t, got[5]); !bad || !strings.Contains(text, "[name 1]") || len(ran) != 3 {
		t.Fatalf("%d calls: %s", len(ran), text)
	}
}

func TestRoleApprovalNamesTheAccountReadByID(t *testing.T) {
	c, err := connector.NewDeclarative([]byte(`{"key":"people","kind":"declarative","language":20,"base_url":"conn.base","actions":{
 "find":{"read_only":true},"change_role":{"preview":{"read":"find","input":"{'user_id': input.user_id}",
 "target":"before == null ? string(input.user_id) : text(before.name)",
 "rows":"[{'field':'Role','before':before == null ? '' : before.roles,'after':text(input.role)}]"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	cfg, st, _ := holding(t, &people{}, &ran)
	cfg.Registry = connector.NewRegistry(c)
	cfg.Tools = ToolsShort
	cfg.Run = func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		inv := task.GetInvoke()
		if inv.GetAction() != "find" || string(inv.GetInputJson()) != `{"user_id":5}` {
			t.Errorf("unexpected preview read %v", inv)
		}
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(`{"name":"Viktor Olsen","roles":["editor"]}`)}}}, ""
	}
	stepSession(t, cfg, initialize, call(2, "run_action", `{"connection":"crm","action":"change_role","input":{"user_id":5,"role":"author"}}`))
	if p := pending(t, st).Preview; p == nil || p.Target != "Viktor Olsen" {
		t.Fatalf("preview: %+v", p)
	}
}

func TestTaskRefusesPlaceholderNumbersBeforePlanning(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	j.users = []any{map[string]any{"name": "Ann"}}
	const fixed = `{"job":{"steps":[{"system":"site","action":"remove_user","input":{"user_id":{"always":"1"}}}]}}`
	const given = `{"dry_run":true,"inputs":{"user_id":"1"},"job":{"inputs":[{"key":"user_id","type":"text","label":"Account"}],"steps":[{"system":"site","action":"remove_user","input":{"user_id":{"ask":"user_id"}}}]}}`
	got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{}`), call(3, "run_task", fixed), call(4, "run_task", fixed), call(5, "run_task", given),
		call(6, "run_task", `{"task":"action:site:remove_user","inputs":{"user_id":"1"}}`))
	for _, i := range []float64{3, 4, 5, 6} {
		if text, bad := resultText(t, got[i]); !bad || !strings.Contains(text, "user_id 1 is the number in the placeholder [name 1]") {
			t.Errorf("call %v: %s", i, text)
		}
	}
	if list, err := st.List(); err != nil || len(list) != 0 || len(j.calls) != 1 {
		t.Fatalf("calls %v, approvals %v, error %v", j.calls, list, err)
	}
}

func TestOnlyIDsInTheFieldsSentCountAsPlain(t *testing.T) {
	records := &shelf{items: []any{map[string]any{"comment_id": 1, "detail": "private"}}}
	cfg, _, _ := shelfConfig(t, records, locks.Locks{})
	cfg.Masking.Exceptions = []masking.Exception{{Field: "comment_id", Rule: masking.Real}}
	const change = `{"input":{"comment_id":1}}`
	got := stepSession(t, cfg, initialize,
		call(2, "read_docs__list", `{"fields":["detail"]}`),
		call(3, "docs__remove", change),
		call(4, "read_docs__list", `{"fields":["comment_id"]}`),
		call(5, "docs__remove", change))
	if text, bad := resultText(t, got[3]); !bad || !strings.Contains(text, "[value 1]") {
		t.Fatal(text)
	}
	if text, bad := resultText(t, got[5]); bad || len(records.removed) != 1 {
		t.Fatal(text)
	}
}
