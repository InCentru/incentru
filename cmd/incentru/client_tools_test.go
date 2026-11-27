// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
)

func TestClientAddsIncentruToAToolForEveryProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ops, ctx := testOps(t, nil), context.Background()
	r, err := ops.SetUpTool(ctx, client.ToolSetup{ID: "gemini", Rules: true})
	if err != nil {
		t.Fatal(err)
	}
	settings, guide := filepath.Join(home, ".gemini", "settings.json"), filepath.Join(home, ".gemini", "GEMINI.md")
	if !slices.Contains(r.Files, settings) || !slices.Contains(r.Files, guide) {
		t.Fatalf("files: %+v", r)
	}
	raw, _ := os.ReadFile(settings)
	if !strings.Contains(string(raw), `"incentru"`) || !strings.Contains(string(raw), "--state-dir") {
		t.Fatalf("settings: %s", raw)
	}
	r, err = ops.SetUpTool(ctx, client.ToolSetup{ID: "gemini", Rules: true})
	if err != nil || len(r.Files) != 0 || !strings.Contains(strings.Join(r.Messages, " "), "already") {
		t.Fatalf("second time: %+v %v", r, err)
	}
	raw, _ = os.ReadFile(guide)
	if strings.Count(string(raw), "incentru") == 0 {
		t.Fatalf("guide: %s", raw)
	}
}

func TestClientAddsIncentruToAProjectOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ops, ctx := testOps(t, nil), context.Background()
	project := t.TempDir()
	r, err := ops.SetUpTool(ctx, client.ToolSetup{ID: "claude-code", Project: project, Rules: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(project, ".mcp.json"), filepath.Join(project, ".claude", "settings.json"),
		filepath.Join(project, "CLAUDE.md")}
	for _, f := range want {
		if !slices.Contains(r.Files, f) {
			t.Fatalf("missing %s: %+v", f, r)
		}
	}
	for _, bad := range []string{"relative/dir", project + "/../x", filepath.Join(project, "missing")} {
		_, err := ops.SetUpTool(ctx, client.ToolSetup{ID: "cursor", Project: bad})
		wantProblem(t, err, http.StatusBadRequest)
	}
	_, err = ops.SetUpTool(ctx, client.ToolSetup{ID: "claude-desktop", Project: project})
	wantProblem(t, err, http.StatusBadRequest)
}

func TestClientRunsAToolsAddCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	oldLook, oldRun := lookCommand, runCommand
	t.Cleanup(func() { lookCommand, runCommand = oldLook, oldRun })
	var ran []string
	lookCommand = func(name string) (string, error) {
		if name != "claude" {
			return "", exec.ErrNotFound
		}
		return "/opt/claude", nil
	}
	runCommand = func(_ context.Context, path string, args []string) ([]byte, error) {
		ran = append([]string{path}, args...)
		return nil, nil
	}
	ops, ctx := testOps(t, nil), context.Background()
	r, err := ops.SetUpTool(ctx, client.ToolSetup{ID: "claude-code"})
	if err != nil || r.Ran == "" || len(ran) < 8 || ran[0] != "/opt/claude" || ran[1] != "mcp" || ran[6] != "--" {
		t.Fatalf("ran %q: %+v %v", ran, r, err)
	}
	if !slices.Contains(r.Files, filepath.Join(home, ".claude", "settings.json")) {
		t.Fatalf("allow rules: %+v", r)
	}
	runCommand = func(context.Context, string, []string) ([]byte, error) {
		return []byte("MCP server incentru already exists in user config"), errors.New("exit status 1")
	}
	if r, err = ops.SetUpTool(ctx, client.ToolSetup{ID: "claude-code"}); err != nil {
		t.Fatalf("already there: %+v %v", r, err)
	}
	_, err = ops.SetUpTool(ctx, client.ToolSetup{ID: "vscode"})
	wantProblem(t, err, http.StatusUnprocessableEntity)
	_, err = ops.SetUpTool(ctx, client.ToolSetup{ID: "cursor", RulesOnly: true})
	wantProblem(t, err, http.StatusBadRequest)
}
