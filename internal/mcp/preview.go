// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/preview"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// previewTimeout is how long the read for a change's preview may take. When it takes longer the
// change waits for approval with only what it sets.
const previewTimeout = 5 * time.Second

// preview describes the change tool t makes with input, the input with its placeholders filled
// in, for the person who approves it. When the change's plan reads the values it replaces, the
// read runs here, on the same connection; its output never goes to the AI tool. The preview
// keeps values the AI tool knows by a placeholder as that placeholder. When the owner keeps no
// values (no_reveal), nothing is read.
func (s *server) preview(ctx context.Context, t tool, input map[string]any) *approval.Preview {
	title := ""
	if m := connector.ModuleOf(t.c); m != nil {
		if a := m.Actions[t.action.Key]; a != nil {
			title = a.Title
		}
	}
	plan := preview.For(preview.Change{Connector: t.c, Connection: t.conn.Name, Action: t.action.Key,
		Title: title, Input: input})
	if s.cfg.Locks.NoReveal {
		plan.Read = ""
	}
	var before map[string]any
	failed := false
	if plan.Read != "" {
		before, failed = s.readBefore(ctx, t, plan.Read, plan.ReadInput)
	}
	return plan.Make(before, failed, time.Now(), s.table.HideKnown)
}

// readBefore runs the read-only action of t's connection with input and returns its output. It
// reports failed when the action is not a read, or the read fails or takes too long.
func (s *server) readBefore(ctx context.Context, t tool, action string, input map[string]any) (map[string]any, bool) {
	readOnly := false
	for _, a := range t.c.Manifest().Actions {
		if a.Key == action {
			readOnly = a.ReadOnly
		}
	}
	if !readOnly || s.cfg.Run == nil {
		return nil, true
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, true
	}
	pc, err := t.conn.Proto()
	if err != nil {
		return nil, true
	}
	ctx, cancel := context.WithTimeout(ctx, previewTimeout)
	defer cancel()
	s.tasks++
	task := &agentv2.Task{TaskId: fmt.Sprintf("mcp-%d", s.tasks), Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
		Connector: t.conn.Connector, Action: action, InputJson: raw, Connection: pc}}}
	r, _ := s.cfg.Run(ctx, task)
	ok := r.GetSucceeded()
	s.recordPreviewRead(t.conn, action, ok != nil)
	if ok == nil {
		return nil, true
	}
	var out map[string]any
	if err := json.Unmarshal(ok.GetOutputJson(), &out); err != nil || out == nil {
		return nil, true
	}
	return out, false
}

// recordPreviewRead logs a preview's read: names only, never a value.
func (s *server) recordPreviewRead(conn *local.Connection, action string, ok bool) {
	if s.cfg.Activity == nil {
		return
	}
	s.cfg.Activity(activity.Entry{Time: time.Now(), Tool: activity.PreviewTool, Connection: conn.Name, Action: action, OK: ok})
}
