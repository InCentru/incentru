// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
)

const cutModule = `{"contract":1,"key":"dir","name":"Example Directory","kind":"builtin","version":"1","language":9,
"actions":{"find":{"read_only":true},"disable":{"undo":"enable"},"enable":{},"remove_member":{"undo":"add_member"},"add_member":{}},
"tasks":[
  {"key":"now","title":"Leave groups","inputs":[{"key":"groups","label":"Groups","type":"list"}],"steps":[
    {"key":"leave","title":"Remove from groups","action":"remove_member","each":"input.groups","input":{"group":"item"}}]},
  {"key":"named","title":"Turn off and leave groups","inputs":[{"key":"groups","label":"Groups","type":"list"}],"steps":[
    {"key":"off","title":"Turn off the account","action":"disable","input":{"id":"'u1'"}},
    {"key":"leave","title":"Remove from groups","action":"remove_member","each":"input.groups",
     "input":{"group":"item","by":"steps.off.out.id"}}]},
  {"key":"found","title":"Leave what turning off finds","steps":[
    {"key":"off","title":"Turn off the account","action":"disable","input":{"id":"'u1'"}},
    {"key":"leave","title":"Remove from groups","action":"remove_member","each":"steps.off.out.groups","input":{"group":"item"}}]},
  {"key":"look","title":"Look at groups","recipe":"report","steps":[
    {"key":"all","title":"List groups","action":"find"},
    {"key":"look","title":"Look at each group","action":"find","each":"steps.all.out.groups","input":{"q":"item"},
     "show":{"label":"Group","value":"item"}}]}
]}`

func cutEngine(t *testing.T, n int) (*Engine, *fake, []any) {
	t.Helper()
	m, err := contract.Parse([]byte(cutModule))
	if err != nil {
		t.Fatal(err)
	}
	e, f := newEngine(t, nil)
	conns, _ := e.cfg.Conns()
	conns[0].C = fakeConn{m}
	e.cfg.Conns = func() ([]Conn, error) { return conns, nil }
	groups := make([]any, n)
	for i := range groups {
		groups[i] = fmt.Sprintf("g%d", i)
	}
	f.outs["disable"] = map[string]any{"id": "u1", "groups": groups}
	f.outs["find"] = map[string]any{"groups": groups}
	return e, f, groups
}

func cutsOf(p *Plan) string {
	var out []string
	for _, m := range p.Cuts() {
		out = append(out, m.English())
	}
	return strings.Join(out, "\n")
}

func TestAPlanAndItsRunSayThatAListWasCut(t *testing.T) {
	const said = "Remove from groups in directory: only the first 200 of 250 are included."
	for _, c := range []struct {
		task          string
		n             int
		planned, done string
	}{
		{"now", 250, said, said},
		{"now", contract.MaxStepItems, "", ""},
		{"named", 250, said, said},
		{"named", contract.MaxStepItems, "", ""},
		{"found", 250, "", said}, // the list is not known before the run
	} {
		t.Run(fmt.Sprint(c.task, c.n), func(t *testing.T) {
			e, f, groups := cutEngine(t, c.n)
			req := Request{}
			if c.task != "found" {
				req.Inputs = map[string]any{"groups": groups}
			}
			p, err := e.Plan(context.Background(), "task:directory:"+c.task, req, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := cutsOf(p); got != c.planned {
				t.Fatalf("the plan says %q", got)
			}
			if st := p.Systems[0].Steps[len(p.Systems[0].Steps)-1]; c.task == "named" && len(st.Names) != contract.MaxStepItems {
				t.Fatalf("the plan names %d groups", len(st.Names))
			}
			r, err := e.Start(context.Background(), p.ID, By{}, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			r = wait(t, e, r.ID)
			left := slices.DeleteFunc(f.changes(), func(s string) bool { return !strings.HasPrefix(s, "remove_member") })
			if got := cutsOf(r.Plan); r.State != RunDone || got != c.done || len(left) != contract.MaxStepItems {
				t.Fatalf("%s: left %d groups and says %q", r.State, len(left), got)
			}
		})
	}
}

func TestAReportSaysThatAListWasCut(t *testing.T) {
	e, _, _ := cutEngine(t, 250)
	p, err := e.Plan(context.Background(), "recipe:report", Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	const want = "Look at each group in directory: only the first 200 of 250 are included."
	if got := cutsOf(p); !p.Report || len(p.Results()) != contract.MaxStepItems || got != want {
		t.Fatalf("report: %v, %d results, says %q", p.Report, len(p.Results()), got)
	}
	if s := sections(p); len(s) != 1 || s[0].Problem == nil || s[0].Problem.English() != want {
		t.Fatalf("sections: %+v", s)
	}
}

func TestARowSaysThatAListWasCut(t *testing.T) {
	e, _, groups := cutEngine(t, 250)
	p, err := e.Plan(context.Background(), "task:directory:now", Request{Inputs: map[string]any{"groups": groups}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := judge(p, nil, rowInputs{}); r.State != RowReady || r.Why == nil || !strings.Contains(r.Why.English(), "200 of 250") {
		t.Fatalf("row: %+v", r)
	}
}
