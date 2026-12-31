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
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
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
	out := plan.Make(before, failed, time.Now(), hide)
	out.Warnings = writtenToo(s.writers(ctx, t), t, input, hide)
	return out
}

// writers are the scheduled tasks that may write what a call of t changes, or nil.
func (s *server) writers(ctx context.Context, t tool) *tasks.Writers {
	if s.cfg.Tasks == nil || t.readOnly {
		return nil
	}
	return s.cfg.Tasks.Writers(ctx, "")
}

// writtenToo says which of the tasks write what the call of t with input changes, for the person who
// approves it.
func writtenToo(w *tasks.Writers, t tool, input map[string]any, hide func(string) string) []i18n.Msg {
	if w == nil {
		return nil
	}
	out := w.Of(t.conn.ID, t.action.Key, input)
	for i := range out {
		if hide != nil {
			out[i] = preview.MapValues(out[i], hide)
		}
	}
	return out
}

// plan is how to preview the change tool t makes with input, without a read unless read is set.
func (s *server) plan(t tool, input map[string]any, read bool) *preview.Plan {
	title := ""
	if m := connector.ModuleOf(t.c); m != nil {
		if a := m.Actions[t.action.Key]; a != nil {
			title = a.Title
		}
	}
	c := preview.Change{Connector: t.c, Connection: t.conn.Name, Action: t.action.Key, Title: title, Input: input}
	if read {
		// A name is something the systems hold, like a value read from them.
		c.Names = s.namesOf(t, input)
	}
	plan := preview.For(c)
	if !read {
		plan.Read = ""
	}
	return plan
}

// namesOf are the names in the index of what the inputs of a call of t hold by an id.
func (s *server) namesOf(t tool, input map[string]any) map[string]string {
	if s.cfg.Index == nil || s.cfg.Index.Store == nil {
		return nil
	}
	searcher, err := s.cfg.Index.SearcherOf(s.kinds([]local.Connection{*t.conn}, func(id string) bool { return id == t.conn.ID }))
	if err != nil {
		return nil
	}
	return tasks.NamesOf(searcher, tasks.Conn{Connection: *t.conn, C: t.c}, t.action.Key, input)
}

// readBefore runs the read-only action of t's connection with input and returns its output. It
// reports failed when the action is not a read, or the read fails or takes too long.
func (s *server) readBefore(ctx context.Context, t tool, action string, input map[string]any) (map[string]any, bool) {
	readOnly := slices.ContainsFunc(t.c.Manifest().Actions, func(a connector.Action) bool { return a.Key == action && a.ReadOnly })
	if !readOnly || s.cfg.Run == nil {
		return nil, true
	}
	s.tasks++
	out, failed := preview.ReadBefore(rules.PreviewOf(ctx, t.action.Key), s.cfg.Run, t.c, t.conn, action, input, fmt.Sprintf("mcp-%d", s.tasks))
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
