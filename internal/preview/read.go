// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"context"
	"encoding/json"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// ReadTimeout is how long the read for a change's preview may take. When it takes longer the
// change is shown with only what it sets.
const ReadTimeout = 5 * time.Second

// RunFunc runs one call on this machine and returns, apart, the target's own text about a
// failure.
type RunFunc func(context.Context, *agentv2.Task) (*agentv2.Result, string)

// ReadBefore runs the read-only action of connection conn (connector c) with input, for a
// change's preview, and returns its output. It reports failed when the action is not a read, or
// the read fails or takes longer than ReadTimeout. id is the call's task id.
func ReadBefore(ctx context.Context, run RunFunc, c connector.Connector, conn *local.Connection, action string, input map[string]any, id string) (map[string]any, bool) {
	out, _, failed := ReadCode(ctx, run, c, conn, action, input, id)
	return out, failed
}

// ReadCode is ReadBefore that also gives the code of the error when the read ran and failed, which
// tells a thing that isn't there from a read that didn't work.
func ReadCode(ctx context.Context, run RunFunc, c connector.Connector, conn *local.Connection, action string, input map[string]any, id string) (map[string]any, agentv2.ErrorCode, bool) {
	const none = agentv2.ErrorCode_ERROR_CODE_UNSPECIFIED
	readOnly := false
	for _, a := range c.Manifest().Actions {
		if a.Key == action {
			readOnly = a.ReadOnly
		}
	}
	if !readOnly || run == nil {
		return nil, none, true
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, none, true
	}
	pc, err := conn.Proto()
	if err != nil {
		return nil, none, true
	}
	ctx, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()
	task := &agentv2.Task{TaskId: id, Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
		Connector: conn.Connector, Action: action, InputJson: raw, Connection: pc}}}
	r, _ := run(ctx, task)
	ok := r.GetSucceeded()
	if ok == nil {
		return nil, r.GetFailed().GetError().GetCode(), true
	}
	var out map[string]any
	if err := json.Unmarshal(ok.GetOutputJson(), &out); err != nil || out == nil {
		return nil, none, true
	}
	return out, none, false
}
