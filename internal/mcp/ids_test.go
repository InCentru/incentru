// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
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
		if !bad || !strings.Contains(text, "1 is the number in the placeholders [id 1] and [name 1], not an id. Send the one that stands for what you mean whole, with its brackets.") || strings.Contains(text, "81") {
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

const deskModule = `{"key":"people","kind":"declarative","language":20,"base_url":"conn.base","actions":{
 "find":{"read_only":true,"input_schema":{"type":"object","properties":{"id":{"type":"integer"}}}},
 "remove":{"input_schema":{"type":"object","properties":{
  "ticket_ids":{"title":"Tickets","type":"array","items":{"type":"integer"},"x-kind":"ticket"},
  "reassign_to":{"title":"Give to","type":"integer","x-kind":"person"},
  "days":{"title":"Days","type":"integer"}}}}}}`

// desk is a session on a system whose first answer is first and every later one {}.
func desk(t *testing.T, key, module, first string, ran *int, calls ...string) map[float64]map[string]any {
	t.Helper()
	cfg := config(&people{}, locks.Locks{})
	cfg.Tools = ToolsShort
	cfg.Masking.Schemas = shopClasses{"person_id": {Kind: "id"}}
	cfg.Masking.Exceptions = []masking.Exception{{Field: "number", Rule: masking.Real}, {Field: "ticket_ids", Rule: masking.Real}, {Field: "total", Rule: masking.Real}, {Field: "url", Rule: masking.Real}}
	if module != "" {
		c, err := connector.NewDeclarative([]byte(module))
		if err != nil {
			t.Fatal(err)
		}
		cfg.Registry = connector.NewRegistry(c)
	} else {
		cfg.Registry = connector.NewRegistry(connector.NewHTTP())
	}
	cfg.Load = func() (local.Data, error) {
		return local.Data{Connections: []local.Connection{{ID: "c1", Name: "crm", Connector: key, Config: map[string]any{"base_url": "https://desk.example.com"}}}}, nil
	}
	cfg.Run = func(context.Context, *agentv2.Task) (*agentv2.Result, string) {
		raw := `{}`
		if *ran++; *ran == 1 {
			raw = first
		}
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(raw)}}}, ""
	}
	items := []any{initialize}
	for _, c := range calls {
		items = append(items, c)
	}
	return stepSession(t, cfg, items...)
}

const fivePeople = `{"people":[{"person_id":81},{"person_id":82},{"person_id":83},{"person_id":84},{"person_id":85}],"total":5`

func TestAPlaceholderNumberIsRefusedInAnyInputThatPicksAThing(t *testing.T) {
	remove := func(id int, input string) string {
		return call(id, "crm__remove", `{"input":`+input+`}`)
	}
	for _, c := range []struct {
		first   string
		refused bool
	}{{fivePeople + `}`, true}, {fivePeople + `,"ticket_ids":[5]}`, false}, {fivePeople + `,"number":5}`, false}} {
		ran := 0
		got := desk(t, "people", deskModule, c.first, &ran, call(2, "read_action", `{"connection":"crm","action":"find"}`),
			remove(3, `{"ticket_ids":[5]}`), remove(4, `{"ticket_ids":["900","5"]}`), remove(5, `{"reassign_to":5}`),
			call(6, "crm__remove", `{"inputs":[{"reassign_to":900},{"reassign_to":"5"}]}`), remove(7, `{"days":5}`))
		if text, _ := resultText(t, got[2]); !strings.Contains(text, "[id 5]") {
			t.Fatal(text)
		}
		for _, i := range []float64{3, 4, 5, 6} {
			text, bad := resultText(t, got[i])
			if i == 6 && !c.refused { // several changes in one call wait for an approval, which this machine cannot keep
				bad = !strings.Contains(text, "several changes in one call always wait")
			}
			if bad != c.refused || bad && !strings.Contains(text, `5 is the number in the placeholder [id 5], not an id. Send the placeholder whole, with its brackets: "[id 5]".`) {
				t.Errorf("%s, call %v: %s", c.first, i, text)
			}
		}
		if text, bad := resultText(t, got[7]); bad {
			t.Error(text)
		}
	}
}

func TestReadsSentTogetherGoThroughWhenRepeated(t *testing.T) {
	ran := 0
	read := func(id int, n string) string {
		return call(id, "read_action", `{"connection":"crm","action":"find","input":{"id":`+n+`}}`)
	}
	got := desk(t, "people", deskModule, fivePeople+`}`, &ran, call(2, "read_action", `{"connection":"crm","action":"find"}`),
		read(3, "4"), read(4, "5"), read(5, "4"), read(6, "5"), read(7, "5"))
	for i, refused := range map[float64]bool{3: true, 4: true, 5: false, 6: false, 7: false} {
		if text, bad := resultText(t, got[i]); bad != refused {
			t.Errorf("call %v: %s", i, text)
		}
	}
}

func TestAnIDNumberOfSeveralPlaceholdersNamesThemAll(t *testing.T) {
	ran := 0
	got := desk(t, "people", deskModule, `{"person_id":81,"name":"Mei Chen","group_id":"g-9"}`, &ran,
		call(2, "read_action", `{"connection":"crm","action":"find"}`),
		call(3, "crm__remove", `{"input":{"reassign_to":1}}`))
	if text, bad := resultText(t, got[3]); !bad || !strings.Contains(text, "the placeholders [id 1] and [name 1] and [group 1], not an id.") {
		t.Fatal(text)
	}
}

func TestAPlaceholderNumberIsRefusedInAPlainRequest(t *testing.T) {
	ran := 0
	write := func(id int, input string) string {
		return call(id, "crm__request", `{"input":`+input+`}`)
	}
	got := desk(t, "http", "", fivePeople+`}`, &ran, call(2, "read_action", `{"connection":"crm","action":"request","input":{"path":"/people"}}`),
		write(3, `{"method":"DELETE","path":"/users/5"}`), write(4, `{"method":"DELETE","path":"/users?user_id=5&page=2"}`),
		write(5, `{"method":"POST","path":"/roles","json":{"userId":5}}`), write(6, `{"method":"POST","path":"/roles","body":"{\"user_ids\":[5]}"}`),
		write(7, `{"method":"DELETE","path":"/users","query":{"id":"5"}}`),
		write(8, `{"method":"DELETE","path":"/rest/api/3/users/[id 5]?days=5"}`), write(9, `{"method":"DELETE","path":"/users/900"}`))
	for i := float64(3); i <= 9; i++ {
		text, bad := resultText(t, got[i])
		if bad != (i < 8) || bad && !strings.Contains(text, "5 is the number in the placeholder [id 5]") {
			t.Errorf("call %v: %s", i, text)
		}
	}
}

func TestAJobCannotChooseThingsByAPlaceholderNumber(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	j.users = []any{map[string]any{"name": "Ann"}}
	got := stepSession(t, cfg, initialize, call(2, "read_site__list_users", `{}`),
		call(3, "run_task", removeWhere(`{"field":"user_id","is":"is","value":1}`)))
	if text, bad := resultText(t, got[3]); !bad || !strings.Contains(text, "user_id 1 is the number in the placeholder [name 1]") {
		t.Fatal(text)
	}
	if list, err := st.List(); err != nil || len(list) != 0 || len(j.calls) != 1 {
		t.Fatalf("calls %v, approvals %v, error %v", j.calls, list, err)
	}
}

func TestARequestMayGoWhereAShownLinkGoes(t *testing.T) {
	ran := 0
	write := func(id int, path string) string {
		return call(id, "crm__request", `{"input":{"method":"DELETE","path":"`+path+`"}}`)
	}
	got := desk(t, "http", "", fivePeople+`,"email":"mei.chen@example.org","url":"https://desk.example.com/articles/5"}`, &ran,
		call(2, "read_action", `{"connection":"crm","action":"request","input":{"path":"/people"}}`),
		write(3, "/articles/5"), write(4, "/users/5"), write(5, "/users/6"))
	if text, _ := resultText(t, got[2]); !strings.Contains(text, "/articles/5") {
		t.Fatal(text)
	}
	for i, refused := range map[float64]bool{3: false, 4: true, 5: false} {
		if text, bad := resultText(t, got[i]); bad != refused {
			t.Errorf("call %v: %s", i, text)
		}
	}
}

func TestAPathTakesOnlyTheKindsOfItsPlace(t *testing.T) {
	ran := 0
	write := func(id int, path string) string {
		return call(id, "crm__request", `{"input":{"method":"DELETE","path":"`+path+`"}}`)
	}
	got := desk(t, "http", "", `{"team_id":"t-9","user_id":81}`, &ran,
		call(2, "read_action", `{"connection":"crm","action":"request","input":{"path":"/tickets"}}`),
		write(3, "/tickets/1"), write(4, "/teams/1"), write(5, "/users/1"))
	for i, want := range map[float64]string{3: "", 4: "[group 1]", 5: "[name 1]"} {
		text, bad := resultText(t, got[i])
		if bad != (want != "") || !strings.Contains(text, want) {
			t.Errorf("call %v: %s", i, text)
		}
	}
}
