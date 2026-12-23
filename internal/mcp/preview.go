// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/preview"
)

// preview describes the change tool t makes with input for the person who approves it. When read
// is set and the change's plan reads the values it replaces, the read runs here, on the same
// connection; its output never goes to the AI tool. The preview shows each value as hide makes
// it; hide may be nil.
func (s *server) preview(ctx context.Context, t tool, input map[string]any, read bool, hide func(string) string) *approval.Preview {
	plan := s.plan(t, input, read)
	var before map[string]any
	failed := false
	if plan.Read != "" {
		before, failed = s.readBefore(ctx, t, plan.Read, plan.ReadInput)
	}
	return plan.Make(before, failed, time.Now(), hide)
}

// plan is how to preview the change tool t makes with input, without a read unless read is set.
func (s *server) plan(t tool, input map[string]any, read bool) *preview.Plan {
	title := ""
	if m := connector.ModuleOf(t.c); m != nil {
		if a := m.Actions[t.action.Key]; a != nil {
			title = a.Title
		}
	}
	plan := preview.For(preview.Change{Connector: t.c, Connection: t.conn.Name, Action: t.action.Key,
		Title: title, Input: input})
	if !read {
		plan.Read = ""
	}
	return plan
}

// readBefore runs the read-only action of t's connection with input and returns its output. It
// reports failed when the action is not a read, or the read fails or takes too long.
func (s *server) readBefore(ctx context.Context, t tool, action string, input map[string]any) (map[string]any, bool) {
	readOnly := slices.ContainsFunc(t.c.Manifest().Actions, func(a connector.Action) bool { return a.Key == action && a.ReadOnly })
	if !readOnly || s.cfg.Run == nil {
		return nil, true
	}
	s.tasks++
	out, failed := preview.ReadBefore(ctx, s.cfg.Run, t.c, t.conn, action, input, fmt.Sprintf("mcp-%d", s.tasks))
	s.recordPreviewRead(t.conn, action, !failed)
	return out, failed
}

// recordPreviewRead logs a preview's read: names only, never a value.
func (s *server) recordPreviewRead(conn *local.Connection, action string, ok bool) {
	if s.cfg.Activity == nil {
		return
	}
	s.cfg.Activity(activity.Entry{Time: time.Now(), Tool: activity.PreviewTool, Connection: conn.Name, Action: action, OK: ok})
}
