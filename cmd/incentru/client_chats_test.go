// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/reveal"
)

// claudeChat writes a Claude Code chat in which the AI searched the directory, under dir.
func claudeChat(t *testing.T, dir, session string, at time.Time) string {
	t.Helper()
	ts := func(d time.Duration) string { return at.Add(d).Format(time.RFC3339Nano) }
	recs := []map[string]any{
		{"type": "user", "uuid": "u1", "timestamp": ts(-3 * time.Second), "message": map[string]any{"content": "Who has no manager?"}},
		{"type": "assistant", "uuid": "a1", "timestamp": ts(-2 * time.Second), "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "id": "t1", "name": "mcp__incentru__directory__search", "input": map[string]any{"input": map[string]any{"filter": "(cn=*)"}}}}}},
		{"type": "user", "uuid": "u2", "timestamp": ts(0), "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": "[name 1]\nhttp://127.0.0.1:1/#sessions/" + session + "/1"}}}},
		{"type": "assistant", "uuid": "a2", "timestamp": ts(time.Second), "message": map[string]any{"content": []any{
			map[string]any{"type": "text", "text": "[name 1] has no manager."}}}},
	}
	var b strings.Builder
	for _, r := range recs {
		raw, _ := json.Marshal(r)
		b.Write(raw)
		b.WriteByte('\n')
	}
	path := filepath.Join(dir, "projects", "-work-example", "chat.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClientShowsASessionAsItsClaudeCodeChat(t *testing.T) {
	claudeDir := t.TempDir()
	ops, ctx := testOps(t, map[string]string{"CLAUDE_CONFIG_DIR": claudeDir}), context.Background()
	store, err := local.Open(ops.directory)
	if err != nil {
		t.Fatal(err)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	w, err := reveal.New(ops.directory, env, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Add(reveal.Line{Kind: reveal.KindCall, AITool: "claude-code", Tool: "directory__search", Connection: "directory",
		Input: `{"filter":"(cn=*)"}`, Output: "[name 1]", OK: true, Values: map[string]any{"[name 1]": "Ada Example"}}); err != nil {
		t.Fatal(err)
	}
	path := claudeChat(t, claudeDir, w.ID(), time.Now())

	c, err := ops.SessionChat(ctx, w.ID())
	if err != nil || c.Status != "off" || c.Source.Name != "Claude Code" || len(c.Messages) != 0 || ops.chats.Len() != 0 {
		t.Fatalf("off: %+v, %v", c, err)
	}
	v, err := ops.SetChats(ctx, "claude-code", true)
	if err != nil || len(v.Chats) != 5 || !v.Chats[0].On || v.Chats[0].Where != filepath.Join(claudeDir, "projects") {
		t.Fatalf("set: %+v, %v", v, err)
	}
	c, err = ops.SessionChat(ctx, w.ID())
	if err != nil || c.Status != "matched" || len(c.Files) != 1 || c.Files[0] != path || len(c.Messages) != 3 || c.Values != 1 {
		t.Fatalf("matched: %+v, %v", c, err)
	}
	if m := c.Messages[1]; m.Kind != "call" || m.N != 1 {
		t.Fatalf("call: %+v", m)
	}
	if m := c.Messages[2]; m.Kind != "assistant" || m.Values["[name 1]"] != "Ada Example" || m.Text != "[name 1] has no manager." {
		t.Fatalf("reply: %+v", m)
	}
	raw, _ := os.ReadFile(filepath.Join(ops.directory, activity.File))
	if !strings.Contains(string(raw), `"reveal":"chat"`) || strings.Contains(string(raw), "Ada") {
		t.Fatalf("activity: %s", raw)
	}
	if _, err := ops.SetChats(ctx, "example-ai", true); err == nil {
		t.Fatal("an unknown AI tool was accepted")
	} else {
		wantProblem(t, err, http.StatusBadRequest)
	}
}

func TestClientChatOfAnotherToolOrAnUnmatchedSession(t *testing.T) {
	claudeDir := t.TempDir()
	ops, ctx := testOps(t, map[string]string{"CLAUDE_CONFIG_DIR": claudeDir}), context.Background()
	store, _ := local.Open(ops.directory)
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ops.SetChats(ctx, "claude-code", true); err != nil {
		t.Fatal(err)
	}
	other, _ := reveal.New(ops.directory, env, time.Hour, nil)
	if _, err := other.Add(reveal.Line{Kind: reveal.KindCall, AITool: "example-ai", Tool: "connections", Input: "{}", Output: "[name 1]",
		Values: map[string]any{"[name 1]": "Ada Example"}}); err != nil {
		t.Fatal(err)
	}
	if c, err := ops.SessionChat(ctx, other.ID()); err != nil || c.Status != "unsupported" {
		t.Fatalf("other tool: %+v, %v", c, err)
	}
	w, _ := reveal.New(ops.directory, env, time.Hour, nil)
	if _, err := w.Add(reveal.Line{Kind: reveal.KindCall, AITool: "claude-code", Tool: "directory__search", Input: `{"filter":"(sn=*)"}`,
		Output: "[name 1]", Values: map[string]any{"[name 1]": "Ada Example"}}); err != nil {
		t.Fatal(err)
	}
	claudeChat(t, claudeDir, "", time.Now())
	if c, err := ops.SessionChat(ctx, w.ID()); err != nil || c.Status != "none" || len(c.Messages) != 0 {
		t.Fatalf("unmatched: %+v, %v", c, err)
	}
}

func TestRevealChatsSetting(t *testing.T) {
	env := standaloneEnv(t)
	code, out, errOut := invoke(t, env, "settings", "reveal", "--chats", "claude-code=on")
	if code != 0 || !strings.Contains(out, "kept 24 hours, chats from Claude Code") {
		t.Fatalf("on: code %d, %q %q", code, out, errOut)
	}
	if code, out, _ := invoke(t, env, "settings", "reveal", "--keep-hours", "12"); code != 0 || !strings.Contains(out, "kept 12 hours, chats from Claude Code") {
		t.Fatalf("keep hours: code %d, %q", code, out)
	}
	if code, out, _ := invoke(t, env, "settings", "reveal", "--chats", "claude-code=off"); code != 0 || strings.Contains(out, "chats") {
		t.Fatalf("off: code %d, %q", code, out)
	}
	if code, _, errOut := invoke(t, env, "settings", "reveal", "--chats", "example-ai=on"); code != 2 || !strings.Contains(errOut, "claude-code") {
		t.Fatalf("unknown: code %d, %q", code, errOut)
	}
}
