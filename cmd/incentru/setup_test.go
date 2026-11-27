// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runText(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(context.Background(), args, &out, &errb, func(string) string { return "" })
	return code, out.String(), errb.String()
}

func TestSetupList(t *testing.T) {
	code, out, _ := runText(t, "setup")
	if code != 0 || !strings.Contains(out, "cursor") || !strings.Contains(out, "codex") || !strings.Contains(out, "generic") {
		t.Fatalf("%d %s", code, out)
	}
	if code, _, _ := runText(t, "setup", "nope"); code != 2 {
		t.Errorf("unknown tool exit = %d", code)
	}
}

func TestSetupWrite(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(file, []byte(`{"mcpServers":{"other":{"command":"x"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	before := clientSetups
	code, out, errs := runText(t, "setup", "cursor", "--write", "--file", file, "--command", "/opt/incentru")
	if code != 0 || !strings.Contains(out, "Added incentru") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if clientSetups != before+1 {
		t.Error("writing the configuration does not set the background Client up")
	}
	got, _ := os.ReadFile(file)
	if !strings.Contains(string(got), `"/opt/incentru"`) || !strings.Contains(string(got), `"other"`) {
		t.Errorf("file = %s", got)
	}
	if bak, err := os.ReadFile(file + ".bak"); err != nil || !strings.Contains(string(bak), "other") {
		t.Errorf("backup: %s %v", bak, err)
	}
	if _, out, _ := runText(t, "setup", "cursor", "--write", "--file", file, "--command", "/opt/incentru"); !strings.Contains(out, "Already set up") {
		t.Errorf("second run: %s", out)
	}
	code, _, errs = runText(t, "setup", "claude-code", "--write")
	if code == 0 || !strings.Contains(errs, "claude mcp add --scope user incentru") {
		t.Errorf("claude-code user scope: %d %s", code, errs)
	}
	code, out, _ = runText(t, "setup", "codex", "--command", "/opt/incentru")
	if code != 0 || !strings.Contains(out, "[mcp_servers.incentru]") || !strings.Contains(out, "codex mcp add incentru -- /opt/incentru mcp") {
		t.Errorf("codex print: %s", out)
	}
}

func TestInstructionsWrite(t *testing.T) {
	file := filepath.Join(t.TempDir(), "AGENTS.md")
	for range 2 {
		if code, _, errs := runText(t, "instructions", "--write", "--file", file); code != 0 {
			t.Fatal(errs)
		}
	}
	got, _ := os.ReadFile(file)
	if strings.Count(string(got), "incentru:start") != 1 || !strings.Contains(string(got), "dry_run") {
		t.Errorf("file = %s", got)
	}
	if code, out, _ := runText(t, "instructions"); code != 0 || !strings.Contains(out, "placeholders") ||
		!strings.Contains(out, "`incentru` opens it") || !strings.Contains(out, "show_user") {
		t.Errorf("print: %s", out)
	}
}

func TestSetupLetsReadsRunWithoutAsking(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(".claude", 0o755); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(".claude", "settings.json")
	if err := os.WriteFile(settings, []byte(`{"model":"x","permissions":{"allow":["Bash(ls)"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runText(t, "setup", "claude-code", "--write", "--project", "--command", "/opt/incentru")
	if code != 0 || !strings.Contains(out, "Let incentru's reads run without asking in "+settings) {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	got, _ := os.ReadFile(settings)
	for _, want := range []string{`"model": "x"`, `"Bash(ls)"`, `"mcp__incentru__search"`, `"mcp__incentru__read_*"`} {
		if !strings.Contains(string(got), want) {
			t.Fatalf("settings lack %s: %s", want, got)
		}
	}
	if _, out, _ := runText(t, "setup", "claude-code", "--write", "--project", "--command", "/opt/incentru"); strings.Contains(out, "reads run") {
		t.Errorf("second run: %s", out)
	}
	if again, _ := os.ReadFile(settings); !bytes.Equal(again, got) {
		t.Errorf("second run changed the settings: %s", again)
	}
	if _, out, _ := runText(t, "setup", "cursor"); !strings.Contains(out, "every tool whose name starts with read_") {
		t.Errorf("cursor print: %s", out)
	}
}
