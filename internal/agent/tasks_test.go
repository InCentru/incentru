// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func assign(id string, inv *agentv2.Invoke) *agentv2.Assign {
	return &agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: &agentv2.Task{
		TaskId: id, SlotClass: "default", Kind: &agentv2.Task_Invoke{Invoke: inv}}}
}

// result waits for the Result the agent holds for (id, 1).
func result(t *testing.T, a *Agent, id string) *agentv2.Result {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		var r *agentv2.Result
		if held := a.tasks[key{id, 1}]; held != nil {
			r = held.result
		}
		a.mu.Unlock()
		if r != nil {
			return r
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no Result for %s", id)
	return nil
}

func TestAnAssignedInvokeRunsAndSucceeds(t *testing.T) {
	a := New(Config{Registry: connector.Builtin(), Slots: 2})
	a.onAssign(assign("t1", &agentv2.Invoke{Connector: "echo", Action: "echo", InputJson: []byte(`{"message":"hi"}`)}))
	r := result(t, a, "t1")
	if string(r.GetSucceeded().GetOutputJson()) != `{"message":"hi"}` || r.GetTaskId() != "t1" || r.GetAttempt() != 1 {
		t.Fatalf("got %v", r)
	}
}

func TestATaskWithAnUnknownSecretIsReleased(t *testing.T) {
	a := New(Config{Registry: connector.Builtin(), Slots: 2})
	a.onAssign(assign("t2", &agentv2.Invoke{Connector: "echo", Action: "echo", InputJson: []byte(`{"message":null}`),
		Secrets: []*agentv2.SecretSlot{{Pointer: "/message", Parts: []*agentv2.SecretPart{{Kind: &agentv2.SecretPart_SecretName{SecretName: "x"}}}}}}))
	if got := result(t, a, "t2").GetReleased().GetReason(); got != agentv2.ReleaseReason_RELEASE_REASON_SECRET_UNAVAILABLE {
		t.Fatalf("released with %v", got)
	}
}
