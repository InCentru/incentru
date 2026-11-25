// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"slices"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/values"
)

func scoped(id string, scope *agentv2.Scope, set func(*agentv2.Task)) *agentv2.Assign {
	task := &agentv2.Task{TaskId: id, SlotClass: "default", Scope: scope}
	set(task)
	return &agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: task}
}

var testScope = &agentv2.Scope{
	InputsJson: []byte(`{"user":"ana","rows":[{"n":1},{"n":2}],"dept":"finance","price":2.0}`),
	VarsJson:   map[string][]byte{"count": []byte(`3`)},
	StepsJson:  map[string][]byte{"search": []byte(`{"entries":[{"mail":"a@x"}]}`)},
}

// A config with a secret in a concat resolves on the node; the secret reaches the connector and
// is scrubbed from what the node reports.
func TestAnUnresolvedInvokeResolvesOnTheNode(t *testing.T) {
	lookup := LocalSecrets(func(k string) string {
		if k == "INCENTRU_SECRET_SMTP_PASSWORD" {
			return "from-env-secret"
		}
		return ""
	}, "")
	a, _ := newAgent(t, "agt_1", Config{Secrets: lookup})
	config := `{"message":{"ref":"concat","parts":[{"ref":"input","name":"user"},{"ref":"literal","value":"/"},
		{"ref":"step","node":"search","path":"output.entries[0].mail"},{"ref":"literal","value":":"},{"ref":"secret","name":"smtp.password"}]}}`
	a.onAssign(scoped("inv", testScope, func(t *agentv2.Task) {
		t.Kind = &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{Connector: "echo", Action: "echo", ConfigJson: []byte(config)}}
	}))
	got := string(result(t, a, "inv").GetSucceeded().GetOutputJson())
	if got != `{"message":"ana/a@x:***"}` {
		t.Fatalf("output %s", got)
	}
}

func TestAnUnresolvedForEachExpandsAndCounts(t *testing.T) {
	a, _ := newAgent(t, "agt_1", Config{})
	a.onAssign(scoped("fe", testScope, func(t *agentv2.Task) {
		t.Kind = &agentv2.Task_ForEach{ForEach: &agentv2.ForEach{
			ItemsJson: []byte(`{"ref":"input","name":"rows"}`),
			Invoke: &agentv2.Invoke{Connector: "echo", Action: "echo",
				ConfigJson: []byte(`{"message":{"ref":"template","template":"{{ index }}={{ item.n }}"}}`)},
		}}
	}))
	s := result(t, a, "fe").GetSucceeded()
	if s.GetCount() != 2 || string(s.GetOutputJson()) != `{"count":2,"results":[{"message":"0=1"},{"message":"1=2"}]}` {
		t.Fatalf("got %v", s)
	}
}

func TestABranchReportsOnlyItsLabel(t *testing.T) {
	a, _ := newAgent(t, "agt_1", Config{})
	branch := func(id string, b *agentv2.Branch) *agentv2.Succeeded {
		a.onAssign(scoped(id, testScope, func(t *agentv2.Task) { t.Kind = &agentv2.Task_Branch{Branch: b} }))
		return result(t, a, id).GetSucceeded()
	}
	if s := branch("if", &agentv2.Branch{ValueJson: []byte(`{"ref":"expr","expr":"vars.count > 2"}`)}); s.GetBranch() != "true" || len(s.GetOutputJson()) != 0 {
		t.Fatalf("if: %v", s)
	}
	unmatched := branch("switch", &agentv2.Branch{Switch: true, ValueJson: []byte(`{"ref":"input","name":"dept"}`), Cases: []string{"it", "hr"}})
	if unmatched == nil || unmatched.GetBranch() != "" {
		t.Fatalf("an unmatched switch reported %v", unmatched)
	}
}

func TestComputeRunsOnTheNode(t *testing.T) {
	a, _ := newAgent(t, "agt_1", Config{})
	compute := func(id string, c *agentv2.Compute) string {
		a.onAssign(scoped(id, testScope, func(t *agentv2.Task) { t.Kind = &agentv2.Task_Compute{Compute: c} }))
		return string(result(t, a, id).GetSucceeded().GetOutputJson())
	}
	if got := compute("set", &agentv2.Compute{Kind: &agentv2.Compute_OutputRefJson{OutputRefJson: []byte(`{"ref":"input","name":"price"}`)}}); got != `{"value":2.0}` {
		t.Fatalf("set_var: %s", got)
	}
	outputs := `[{"name":"who","value":{"ref":"input","name":"user"}},{"name":"gone","value":{"ref":"step","node":"nope","path":"output"}}]`
	if got := compute("outs", &agentv2.Compute{Kind: &agentv2.Compute_RunOutputsJson{RunOutputsJson: []byte(outputs)}}); got != `{"outputs":{"gone":null,"who":"ana"}}` {
		t.Fatalf("run outputs: %s", got)
	}
	filter := `{"items":{"ref":"input","name":"rows"},"field":{"ref":"literal","value":"n"},"value":{"ref":"literal","value":2}}`
	got := compute("filter", &agentv2.Compute{Kind: &agentv2.Compute_DataOp{DataOp: &agentv2.DataOp{Op: "filter", ConfigJson: []byte(filter)}}})
	if got != `{"count":1,"items":[{"n":2}]}` {
		t.Fatalf("filter: %s", got)
	}
}

func TestAPreviewMasksSecrets(t *testing.T) {
	a, _ := newAgent(t, "agt_1", Config{})
	a.onAssign(scoped("pv", nil, func(t *agentv2.Task) {
		t.Kind = &agentv2.Task_Preview{Preview: &agentv2.Preview{
			ValueJson:  []byte(`{"ref":"concat","parts":[{"ref":"input","name":"u"},{"ref":"secret","name":"pw"}]}`),
			SampleJson: []byte(`{"input":{"u":"ana-"}}`),
		}}
	}))
	if got := string(result(t, a, "pv").GetSucceeded().GetOutputJson()); got != `{"masked":true,"value":"ana-•••"}` {
		t.Fatalf("preview: %s", got)
	}
}

func TestAValueThatDoesNotResolveFailsWithNoSideEffects(t *testing.T) {
	a, _ := newAgent(t, "agt_1", Config{})
	a.onAssign(scoped("miss", testScope, func(t *agentv2.Task) {
		t.Kind = &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{Connector: "echo", Action: "echo",
			ConfigJson: []byte(`{"message":{"ref":"input","name":"nope"}}`)}}
	}))
	f := result(t, a, "miss").GetFailed()
	if f.GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_RESOLUTION || !f.GetNoSideEffects() {
		t.Fatalf("got %v", f)
	}
}

func TestAnInvokeInBothFormsIsReleased(t *testing.T) {
	a := New(Config{Registry: connector.Builtin(), Slots: 2})
	a.onAssign(assign("both", &agentv2.Invoke{Connector: "echo", Action: "echo", InputJson: []byte(`{}`), ConfigJson: []byte(`{}`)}))
	if got := result(t, a, "both").GetReleased().GetReason(); got != agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED {
		t.Fatalf("released with %v", got)
	}
}

func TestHelloDeclaresValues(t *testing.T) {
	a, _ := newAgent(t, "agt_1", Config{})
	h := a.hello()
	if !slices.Contains(h.GetCapabilities(), "values") || !slices.Equal(h.GetTransforms(), values.TransformNames()) {
		t.Fatalf("hello %v", h)
	}
}
