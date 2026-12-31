// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"fmt"
	"sync"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// The owner's locks, enforced where the control plane could loosen one: an assignment is
// checked before it is held, a call's resolved input before it runs, and every connection
// against the egress allowlist (connector.GuardedDial). Each refusal is recorded (locks.Recorder)
// and the task fails with ERROR_CODE_LOCAL_POLICY and no side effects.

// taskConnectors lists the connectors t names.
func taskConnectors(t *agentv2.Task) []string {
	switch k := t.GetKind().(type) {
	case *agentv2.Task_TaskFile:
		var out []string
		for _, sys := range k.TaskFile.GetSystems() {
			out = append(out, sys.GetConnector())
		}
		return out
	case *agentv2.Task_Invoke:
		return []string{k.Invoke.GetConnector()}
	case *agentv2.Task_Chat:
		return []string{k.Chat.GetModel().GetConnector()}
	case *agentv2.Task_ForEach:
		var out []string
		for _, inv := range forEachCalls(k.ForEach) {
			out = append(out, inv.GetConnector())
		}
		return out
	case *agentv2.Task_TestConnection:
		return []string{k.TestConnection.GetConnector()}
	case *agentv2.Task_Discover:
		return []string{k.Discover.GetConnector()}
	case *agentv2.Task_Search:
		return []string{k.Search.GetConnector()}
	case *agentv2.Task_Poll:
		return []string{k.Poll.GetConnector()}
	}
	return nil
}

// forEachCalls is the Invokes a ForEach runs: its items, or in the unresolved form the one
// action every item runs.
func forEachCalls(fe *agentv2.ForEach) []*agentv2.Invoke {
	if inv := fe.GetInvoke(); inv != nil {
		return append([]*agentv2.Invoke{inv}, fe.GetItems()...)
	}
	return fe.GetItems()
}

// lockRefusal returns the lock t breaks and what it would do, or "" when the locks allow it.
// Under read_only it refuses the calls whose action always writes; a call that writes depending
// on its input (an HTTP POST) is refused once its input is resolved (runInvoke).
func (a *Agent) lockRefusal(t *agentv2.Task) (lock, what string) {
	l := a.cfg.Locks
	for _, c := range taskConnectors(t) {
		if !l.AllowsConnector(c) {
			return locks.Connectors, "the connector " + c
		}
	}
	if _, ok := t.GetKind().(*agentv2.Task_Fingerprint); ok && l.OrgKeyAtLeast(locks.OrgKeyNever) {
		return locks.OrgKey, "computing fingerprints under the org key"
	}
	if _, ok := t.GetKind().(*agentv2.Task_View); ok && l.OrgKeyAtLeast(locks.OrgKeyNever) {
		return locks.OrgKey, "opening the run's data to show it on a device"
	}
	if _, ok := t.GetKind().(*agentv2.Task_OpenSession); ok && l.OrgKeyAtLeast(locks.OrgKeyNever) {
		return locks.OrgKey, "opening the names of an AI session for the organisation"
	}
	if _, ok := t.GetKind().(*agentv2.Task_Reseal); ok && l.OrgKeyAtLeast(locks.OrgKeyNever) {
		return locks.OrgKey, "moving encrypted data to the current org key"
	}
	if t.GetChat().GetChatId() != "" && l.OrgKeyAtLeast(locks.OrgKeyNever) {
		return locks.OrgKey, "opening an encrypted chat under the org key"
	}
	if !l.ReadOnly || t.GetDryRun() { // a dry run skips every write already
		return "", ""
	}
	if f := t.GetTaskFile(); f != nil {
		if f.Op == agentv2.TaskFile_OP_UNDO {
			return locks.ReadOnly, "undoing a task that changes a system"
		}
		if f.Op == agentv2.TaskFile_OP_START {
			if in, err := a.fileInput(context.Background(), f); err == nil && in.def.Changes() {
				return locks.ReadOnly, "running a task that changes a system"
			}
		}
	}
	var calls []*agentv2.Invoke
	switch k := t.GetKind().(type) {
	case *agentv2.Task_Invoke:
		calls = []*agentv2.Invoke{k.Invoke}
	case *agentv2.Task_ForEach:
		calls = forEachCalls(k.ForEach)
	}
	for _, inv := range calls {
		c, action, ok := a.cfg.Registry.Action(inv.GetConnector(), inv.GetAction())
		if !ok {
			continue // check releases it as unsupported
		}
		if !action.ReadOnly && !connector.EitherWay(c, action) {
			return locks.ReadOnly, "the action " + inv.GetConnector() + " " + inv.GetAction()
		}
	}
	return "", ""
}

// clearRefusal returns the run_data lock and what it would do when the lock is sealed_only and t
// would report its run data in clear. It applies to stream tasks only: a local run's result never
// leaves the machine. It does not rely on Task.run_id, which the control plane sets.
func (a *Agent) clearRefusal(t *agentv2.Task) (lock, what string) {
	if !a.cfg.Locks.SealedOnly() || t.GetSealRunData() || len(t.GetScope().GetSealed()) > 0 {
		return "", ""
	}
	switch t.GetKind().(type) {
	case *agentv2.Task_TaskFile:
		if t.GetTaskFile().GetOp() != agentv2.TaskFile_OP_DESCRIBE {
			return locks.RunData, "reporting a task file's data in clear"
		}
	case *agentv2.Task_Poll:
		return locks.RunData, "reporting polled events in clear"
	case *agentv2.Task_Invoke, *agentv2.Task_ForEach, *agentv2.Task_Surface, *agentv2.Task_Branch, *agentv2.Task_Compute:
		return locks.RunData, "reporting a run step's data in clear"
	}
	return "", ""
}

// refuse records a refused assignment and fails it. It holds it until the Result is acked.
func (a *Agent) refuse(k key, lock, what string) {
	a.cfg.Recorder.Record(locks.Refusal{Lock: lock, What: what, TaskID: k.id, Attempt: k.attempt})
	a.mu.Lock()
	if _, held := a.tasks[k]; held {
		a.mu.Unlock()
		return
	}
	r := refusedResult(lock, what)
	r.TaskId, r.Attempt = k.id, k.attempt
	a.tasks[k] = &task{result: r, done: closedChan()}
	a.mu.Unlock()
	a.sendResult(k)
}

func refusedResult(lock, what string) *agentv2.Result {
	return failed(agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY, refusedMessage(lock, what), 0, true)
}

func refusedMessage(lock, what string) string {
	return fmt.Sprintf("this node's owner locked %s: %s", lock, what)
}

// refusedError is the error a running task returns when a lock stops it.
func refusedError(lock, what string) *connector.Error {
	return &connector.Error{Code: agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY, Message: refusedMessage(lock, what), NoSideEffects: true}
}

// running ties a refusal made deep in a connector to the task it stopped.
type running struct {
	k key
	// recorder is that of the agent the task runs in.
	recorder *locks.Recorder
	mu       sync.Mutex
	refused  map[locks.Refusal]bool
}

type runningKey struct{}

func withRunning(ctx context.Context, k key, rec *locks.Recorder) (context.Context, *running) {
	r := &running{k: k, recorder: rec, refused: map[locks.Refusal]bool{}}
	return context.WithValue(ctx, runningKey{}, r), r
}

func (r *running) wasRefused() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.refused) > 0
}

// RecordRefusal records a refusal made while ctx's task ran, once per task, lock and what. The
// connector package calls it (connector.SetRefusalHook) when the egress allowlist refuses. Several
// agents can run in one process, which has one hook: the refusal goes to the agent of the task.
func (a *Agent) RecordRefusal(ctx context.Context, lock, what string) {
	f, recorder := locks.Refusal{Lock: lock, What: what}, a.cfg.Recorder
	if r, ok := ctx.Value(runningKey{}).(*running); ok {
		recorder = r.recorder
		f.TaskID, f.Attempt = r.k.id, r.k.attempt
		r.mu.Lock()
		seen := r.refused[f]
		r.refused[f] = true
		r.mu.Unlock()
		if seen {
			return
		}
	}
	recorder.Record(f)
}
