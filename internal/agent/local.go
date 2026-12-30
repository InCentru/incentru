// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// standaloneBeat is how often a standalone node writes its heartbeat.
const standaloneBeat = 20 * time.Second

// StandalonePrefix starts the heartbeat of a node that runs without a control plane.
const StandalonePrefix = "standalone "

// RunLocal runs t on this node without a control plane: for the CLI, and for local clients such
// as MCP. Connection secrets open with the local key (Config.Local) only, the owner's locks apply
// as they do to a stream task, and nothing is sent anywhere. It runs Invoke, TestConnection,
// Discover and Search; any other kind fails.
func (a *Agent) RunLocal(ctx context.Context, t *agentv2.Task) *agentv2.Result {
	r, detail := a.RunLocalDetail(ctx, t)
	if f := r.GetFailed(); f != nil && f.GetError() != nil {
		if d := connector.ShortDetail(detail); d != "" {
			f.Error.Message += ": " + d
		}
	}
	return r
}

// RunLocalDetail is RunLocal with the target's own text about a failure, such as an error body or
// a server's diagnostic, returned apart from the failure message rather than in it. It is empty
// when the run did not fail or the target said nothing.
func (a *Agent) RunLocalDetail(ctx context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	r, detail, _ := a.RunLocalParts(ctx, t, nil)
	return r, detail
}

// RunLocalParts is RunLocalDetail for an action that only reads a list. When its connector can give
// the list in parts, each gets them in order, each one the JSON of an output of the action, and
// streamed is true: the list was then given whole or the run failed, and the result holds nothing
// of it. An error of each ends the run. Otherwise each is not called and the result is as always.
func (a *Agent) RunLocalParts(ctx context.Context, t *agentv2.Task, each func(part []byte) error) (r *agentv2.Result, detail string, streamed bool) {
	switch t.GetKind().(type) {
	case *agentv2.Task_Invoke, *agentv2.Task_TestConnection, *agentv2.Task_Discover, *agentv2.Task_Search:
	default:
		return failed(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "this kind of task is not supported on a local run", 0, true), "", false
	}
	if lock, what := a.lockRefusal(t); lock != "" {
		a.cfg.Recorder.Record(locks.Refusal{Lock: lock, What: what, TaskID: t.GetTaskId()})
		return refusedResult(lock, what), "", false
	}
	if text, why := a.rulesRefusal(ctx, t); text != "" {
		a.log.Warn("the rules don't allow a call", "task", t.GetTaskId(), "why", why)
		return failed(agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY, text, 0, true), "", false
	}
	if a.check(t) != agentv2.ReleaseReason_RELEASE_REASON_UNSPECIFIED {
		return failed(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "this node cannot run the task: its connector "+
			"or action is unknown, or the owner's locks leave it out", 0, true), "", false
	}
	timeout := DefaultTimeout
	if ms := t.GetTimeoutMs(); ms > 0 {
		timeout = time.Duration(ms) * time.Millisecond
	}
	ctx, cancel := context.WithTimeoutCause(ctx, timeout, errTimeout)
	defer cancel()
	lt := &task{assign: &agentv2.Assign{Task: t, Attempt: 1}, local: true, parts: each}
	r = a.run(a.keepRotated(ctx, taskConnection(t)), lt)
	if r.GetReleased().GetReason() == agentv2.ReleaseReason_RELEASE_REASON_SECRET_UNAVAILABLE {
		return failed(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "a secret the task needs cannot be opened "+
			"with this node's local key", 0, true), "", lt.streamed
	}
	if r.GetCancelled() != nil || r.GetReleased() != nil {
		return failed(agentv2.ErrorCode_ERROR_CODE_TRANSIENT, "the task was stopped", 0, false), "", lt.streamed
	}
	if inv := t.GetInvoke(); inv != nil && a.cfg.Changed != nil && r.GetSucceeded() != nil && !t.GetDryRun() &&
		!a.readOnly(inv) {
		a.cfg.Changed(inv.GetConnection(), inv.GetAction(), inv.GetInputJson())
	}
	return r, lt.detail, lt.streamed
}

// readOnly reports whether the invoke only reads, as its connector says.
func (a *Agent) readOnly(inv *agentv2.Invoke) bool {
	c, ok := a.cfg.Registry.Get(inv.GetConnector())
	if !ok {
		return false
	}
	var in map[string]any
	_ = json.Unmarshal(inv.GetInputJson(), &in)
	for _, act := range c.Manifest().Actions {
		if act.Key == inv.GetAction() {
			return connector.IsReadOnly(c, act, in)
		}
	}
	return false
}

// RunStandalone keeps a node that has no control plane alive until ctx ends: it writes the
// heartbeat, with StandalonePrefix, so that `health` passes.
func (a *Agent) RunStandalone(ctx context.Context) error {
	KeepStandaloneBeat(ctx, a.cfg.StateDir)
	a.StopFieldClassification()
	return nil
}

// KeepStandaloneBeat writes the heartbeat of a machine without a control plane to dir, with
// StandalonePrefix, until ctx ends.
func KeepStandaloneBeat(ctx context.Context, dir string) {
	tick := time.NewTicker(standaloneBeat)
	defer tick.Stop()
	for {
		writeHeartbeat(dir, StandalonePrefix)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// taskConnection returns the connection a local run uses, or nil.
func taskConnection(t *agentv2.Task) *agentv2.Connection {
	switch k := t.GetKind().(type) {
	case *agentv2.Task_Invoke:
		return k.Invoke.GetConnection()
	case *agentv2.Task_TestConnection:
		return k.TestConnection.GetConnection()
	case *agentv2.Task_Discover:
		return k.Discover.GetConnection()
	case *agentv2.Task_Search:
		return k.Search.GetConnection()
	}
	return nil
}

// keepRotated returns ctx with the way to save a credential the target of c replaced, such as a
// rotated refresh token, into c as the local store keeps it. Without a store, the connector keeps
// the new credential in memory only.
func (a *Agent) keepRotated(ctx context.Context, c *agentv2.Connection) context.Context {
	store, env, id := a.cfg.LocalStore, a.cfg.Local, c.GetId()
	if store == nil || env == nil || id == "" {
		return ctx
	}
	return connector.WithRotation(ctx, func(replaced []string, next string) {
		fields, err := store.ReplaceSecret(env, id, replaced, next)
		switch {
		case err != nil:
			a.log.Warn("the credential the target replaced cannot be saved in the connection; "+
				"the new one is used while incentru runs", "connection_id", id, "error", err)
		case len(fields) == 0:
			a.log.Warn("the connection no longer holds the credential the target replaced; "+
				"the new one is used while incentru runs", "connection_id", id)
		default:
			a.log.Info("saved the credential the target replaced in the connection",
				"connection_id", id, "fields", fields)
		}
	})
}
