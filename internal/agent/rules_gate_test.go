// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"slices"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
)

// gated is a system whose module names the read that previews a change and the action that undoes it.
type gated struct {
	m   *contract.Module
	ran []string
}

func (g *gated) Manifest() connector.Manifest {
	return connector.Manifest{Key: "desk", Version: "1", Actions: []connector.Action{
		{Key: "get", ReadOnly: true}, {Key: "list", ReadOnly: true}, {Key: "close"}, {Key: "reopen"}, {Key: "delete"}}}
}

func (g *gated) Invoke(_ context.Context, c connector.Call) (map[string]any, error) {
	g.ran = append(g.ran, c.Action)
	return map[string]any{}, nil
}
func (g *gated) Module() *contract.Module { return g.m }

func TestTheLastGateKeepsToTheRules(t *testing.T) {
	m, err := contract.Parse([]byte(`{"contract":1,"language":3,"key":"desk","name":"Example Desk","kind":"builtin","version":"1","actions":{
		"get":{"title":"Get","read_only":true},"list":{"title":"List","read_only":true},
		"close":{"title":"Close","preview":{"read":"get"},"undo":{"action":"reopen","input":{}}},
		"reopen":{"title":"Reopen"},"delete":{"title":"Delete"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	desk := &gated{m: m}
	doc := &contract.RulesDocument{
		People: []contract.RulePerson{{ID: "priya", Name: "Priya Nair"}, {ID: "tomas", Name: "Tomas Berg"}, {ID: "mei", Name: "Mei Chen"}},
		Systems: []contract.RuleSystem{{ID: "c1", Name: "desk", Integration: "desk", Version: "1", Actions: map[string]contract.ActionDoes{
			"get": contract.DoesLook, "list": contract.DoesLook, "close": contract.DoesChange, "reopen": contract.DoesChange, "delete": contract.DoesChange}}},
		Rules: []contract.Rule{
			{Who: contract.RuleWho{Person: "priya"}, System: "c1", Level: contract.LevelAsk, Actions: []string{"close"}, OK: []contract.RuleWho{{Person: "tomas"}}},
			{Who: contract.RuleWho{Person: "mei"}, System: "c1", Level: contract.LevelLook}}}
	a := New(Config{Registry: connector.NewRegistry(desk), Rules: rules.Fixed(doc, "")})
	conn := &agentv2.Connection{Id: "c1"}
	invoke := func(action string) *agentv2.Task {
		return &agentv2.Task{TaskId: "t", Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{Connector: "desk", Action: action,
			InputJson: []byte(`{}`), Connection: conn}}}
	}
	dry := invoke("close")
	dry.DryRun = true
	ctx := t.Context()
	pr, mei := rules.As(ctx, "priya"), rules.As(ctx, "mei")
	for _, c := range []struct {
		name string
		ctx  context.Context
		task *agentv2.Task
		want string // the refusal, or "" when it runs
	}{
		{"nobody reads", ctx, invoke("get"), rules.Refusal},
		{"nobody tests", ctx, &agentv2.Task{Kind: &agentv2.Task_TestConnection{TestConnection: &agentv2.TestConnection{Connector: "desk", Connection: conn}}}, rules.Refusal},
		{"looking", mei, invoke("list"), ""},
		{"a change by somebody who may look", mei, invoke("close"), rules.Refusal},
		{"without an OK", pr, invoke("close"), needsOK},
		{"with her own", rules.WithOK(pr, "priya"), invoke("close"), needsOK},
		{"with somebody else's who may not", rules.WithOK(pr, "mei"), invoke("close"), needsOK},
		{"with the right one", rules.WithOK(pr, "tomas"), invoke("close"), ""},
		{"a dry run", pr, dry, ""},
		{"another change with that OK", rules.WithOK(pr, "tomas"), invoke("delete"), rules.Refusal},
		{"a read outside the rule", pr, invoke("get"), rules.Refusal},
		{"the read of its preview", rules.PreviewOf(pr, "close"), invoke("get"), ""},
		{"another read as its preview", rules.PreviewOf(pr, "close"), invoke("list"), rules.Refusal},
		{"a preview of an action that is not allowed", rules.PreviewOf(mei, "close"), invoke("reopen"), rules.Refusal},
		{"its undo", rules.UndoOf(pr, "close"), invoke("reopen"), ""},
		{"another action as its undo", rules.UndoOf(pr, "close"), invoke("delete"), rules.Refusal},
		{"the undo alone", pr, invoke("reopen"), rules.Refusal},
		{"the undo as a preview", rules.PreviewOf(pr, "close"), invoke("reopen"), rules.Refusal},
		{"incentru itself reads", rules.Itself(ctx), invoke("list"), ""},
		{"incentru itself changes", rules.Itself(ctx), invoke("close"), rules.Refusal},
		{"a command typed here", rules.OnMachine(ctx), invoke("delete"), ""},
	} {
		desk.ran = nil
		r := a.RunLocal(c.ctx, c.task)
		got := r.GetFailed().GetError().GetMessage()
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if c.want != "" && len(desk.ran) > 0 {
			t.Errorf("%s: refused, but it ran %v", c.name, desk.ran)
		}
	}
}

func TestTheNodeSaysItKeepsToRules(t *testing.T) {
	a, _ := newAgent(t, "agt_1", Config{StateDir: t.TempDir()})
	if !slices.Contains(a.hello().GetCapabilities(), "rules") {
		t.Errorf("capabilities %v", a.hello().GetCapabilities())
	}
}
