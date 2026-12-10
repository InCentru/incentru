// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package aitools

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var srv = Server{Command: "/usr/local/bin/incentru", Args: []string{"mcp", "--state-dir", "/srv/my state"}}

func tool(t *testing.T, id string) Tool {
	t.Helper()
	x, ok := Find(id)
	if !ok {
		t.Fatalf("no tool %q", id)
	}
	return x
}

func TestSnippets(t *testing.T) {
	want := map[string]string{
		"cursor":      `{"mcpServers":{"incentru":{"type":"stdio","command":"/usr/local/bin/incentru","args":["mcp","--state-dir","/srv/my state"]}}}`,
		"claude-code": `{"mcpServers":{"incentru":{"command":"/usr/local/bin/incentru","args":["mcp","--state-dir","/srv/my state"]}}}`,
		"vscode":      `{"servers":{"incentru":{"type":"stdio","command":"/usr/local/bin/incentru","args":["mcp","--state-dir","/srv/my state"]}}}`,
		"gemini":      `{"mcpServers":{"incentru":{"command":"/usr/local/bin/incentru","args":["mcp","--state-dir","/srv/my state"]}}}`,
	}
	for id, w := range want {
		var got any
		if err := json.Unmarshal([]byte(tool(t, id).Snippet(srv)), &got); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		raw, _ := marshal(got, false)
		var wantv any
		_ = json.Unmarshal([]byte(w), &wantv)
		wraw, _ := marshal(wantv, false)
		if string(raw) != string(wraw) {
			t.Errorf("%s snippet = %s, want %s", id, raw, wraw)
		}
	}
	codex := tool(t, "codex").Snippet(srv)
	if codex != "[mcp_servers.incentru]\ncommand = \"/usr/local/bin/incentru\"\nargs = [\"mcp\", \"--state-dir\", \"/srv/my state\"]\n" {
		t.Errorf("codex snippet = %q", codex)
	}
	if g := tool(t, "generic").Snippet(srv); !strings.Contains(g, "command: /usr/local/bin/incentru\n") {
		t.Errorf("generic snippet = %q", g)
	}
	if c := tool(t, "claude-code").AddCommand(srv, "linux"); c != "claude mcp add --scope user incentru -- /usr/local/bin/incentru mcp --state-dir '/srv/my state'" {
		t.Errorf("claude-code add = %q", c)
	}
	if c := tool(t, "gemini").AddCommand(Server{Command: `C:\Program Files\incentru.exe`, Args: []string{"mcp"}}, "windows"); c != `gemini mcp add --scope user incentru "C:\Program Files\incentru.exe" mcp` {
		t.Errorf("gemini add on windows = %q", c)
	}
	for _, x := range Tools() {
		if x.Snippet(srv) == "" || x.How == "" {
			t.Errorf("%s has no snippet or how", x.ID)
		}
	}
}

func TestMergeJSON(t *testing.T) {
	cursor := tool(t, "cursor")
	out, changed, err := cursor.Merge(nil, srv)
	if err != nil || !changed || !strings.Contains(string(out), `"incentru"`) {
		t.Fatalf("empty file: %s %v %v", out, changed, err)
	}
	existing := []byte(`{"theme":"dark","mcpServers":{"other":{"command":"x"}}}`)
	out, changed, err = cursor.Merge(existing, srv)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	var got map[string]map[string]json.RawMessage
	var top map[string]any
	_ = json.Unmarshal(out, &top)
	_ = json.Unmarshal([]byte(`{"mcpServers":`+string(mustGet(t, out, "mcpServers"))+`}`), &got)
	if top["theme"] != "dark" || got["mcpServers"]["other"] == nil || got["mcpServers"]["incentru"] == nil {
		t.Errorf("merged = %s", out)
	}
	again, changed, err := cursor.Merge(out, srv)
	if err != nil || changed || string(again) != string(out) {
		t.Errorf("second merge changed = %v, err %v", changed, err)
	}
	if _, _, err := cursor.Merge([]byte("// comment\n{}"), srv); !errors.Is(err, ErrNotJSON) {
		t.Errorf("jsonc: err = %v", err)
	}
}

func mustGet(t *testing.T, raw []byte, key string) json.RawMessage {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m[key]
}

func TestMergeTOML(t *testing.T) {
	codex := tool(t, "codex")
	out, changed, _ := codex.Merge([]byte("model = \"x\"\n"), srv)
	if !changed || !strings.HasPrefix(string(out), "model = \"x\"\n\n[mcp_servers.incentru]\n") {
		t.Errorf("append = %q", out)
	}
	existing := "model = \"x\"\n\n[mcp_servers.incentru]\ncommand = \"old\"\nargs = []\n\n[mcp_servers.incentru.env]\nA = \"1\"\n\n[other]\nk = 1\n"
	out, changed, _ = codex.Merge([]byte(existing), srv)
	want := "model = \"x\"\n\n" + codex.Snippet(srv) + "\n[mcp_servers.incentru.env]\nA = \"1\"\n\n[other]\nk = 1\n"
	if !changed || string(out) != want {
		t.Errorf("replace = %q\nwant %q", out, want)
	}
	if _, changed, _ := codex.Merge(out, srv); changed {
		t.Error("second merge changed the file")
	}
	win := tomlBlock(codex, Server{Command: `C:\Tools\incentru.exe`, Args: []string{"mcp"}})
	if !strings.Contains(win, `command = "C:\\Tools\\incentru.exe"`) {
		t.Errorf("windows path = %q", win)
	}
}

func TestFiles(t *testing.T) {
	desktop := tool(t, "claude-desktop")
	cases := map[string]Env{
		"/Users/ana/Library/Application Support/Claude/claude_desktop_config.json": {GOOS: "darwin", Home: "/Users/ana"},
		"/home/ana/.config/Claude/claude_desktop_config.json":                      {GOOS: "linux", Home: "/home/ana", ConfigDir: "/home/ana/.config"},
	}
	for want, env := range cases {
		if got := desktop.UserFile(env); got != want {
			t.Errorf("%s: %s, want %s", env.GOOS, got, want)
		}
	}
	codex := tool(t, "codex")
	if got := codex.UserFile(Env{Home: "/h", CodexHome: "/c"}); got != "/c/config.toml" {
		t.Errorf("CODEX_HOME: %s", got)
	}
	if tool(t, "claude-code").UserFile != nil || tool(t, "claude-code").ProjectFile != ".mcp.json" {
		t.Error("claude-code must not write a user file")
	}
}

func TestMergeGuide(t *testing.T) {
	out, changed := MergeGuide([]byte("# Project\n"))
	if !changed || !strings.HasPrefix(string(out), "# Project\n\n"+GuideStart) {
		t.Fatalf("append = %q", out)
	}
	again, changed := MergeGuide(append(out, []byte("\nmore\n")...))
	if changed || strings.Count(string(again), GuideStart) != 1 || !strings.HasSuffix(string(again), "more\n") {
		t.Errorf("replace = %q, changed %v", again, changed)
	}
}

func TestMergeAllow(t *testing.T) {
	cc, _ := Find("claude-code")
	out, changed, err := cc.MergeAllow(nil)
	if err != nil || !changed || !strings.Contains(string(out), `"mcp__incentru__read_*"`) {
		t.Fatalf("empty: %v %s", err, out)
	}
	if again, changed, _ := cc.MergeAllow(out); changed || !bytes.Equal(again, out) {
		t.Fatalf("second merge changed: %s", again)
	}
	if _, _, err := cc.MergeAllow([]byte(`{"permissions": {"allow": "all"}}`)); err == nil {
		t.Fatal("a broken allow list was rewritten")
	}
	if cursor, _ := Find("cursor"); cursor.AllowRules() != nil {
		t.Fatal("rules for a tool whose format incentru doesn't know")
	}
}

func TestConfigured(t *testing.T) {
	home := t.TempDir()
	env := Env{GOOS: "linux", Home: home, ConfigDir: filepath.Join(home, ".config")}
	if Configured(env, Name) {
		t.Fatal("configured with no files")
	}
	cursor := tool(t, "cursor").UserFile(env)
	if err := os.MkdirAll(filepath.Dir(cursor), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cursor, []byte(`{"mcpServers":{"other":{}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if Configured(env, Name) {
		t.Fatal("configured by another server")
	}
	if err := os.WriteFile(cursor, []byte(`{"mcpServers":{"incentru":{"command":"incentru"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !Configured(env, Name) {
		t.Fatal("not configured")
	}
	codex := Env{GOOS: "linux", Home: t.TempDir()}
	path := tool(t, "codex").UserFile(codex)
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte("[mcp_servers.incentru]\ncommand = \"incentru\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !Configured(codex, Name) {
		t.Fatal("codex not configured")
	}
}

func TestFoundAndHasServer(t *testing.T) {
	e := Env{GOOS: "linux", Home: t.TempDir()}
	none := func(string) (string, error) { return "", os.ErrNotExist }
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	cursor, _ := Find("cursor")
	if cursor.Found(e, none, exists) {
		t.Fatal("cursor found in an empty home")
	}
	if err := os.Mkdir(filepath.Join(e.Home, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !cursor.Found(e, none, exists) {
		t.Fatal("cursor not found by its folder")
	}
	codex, _ := Find("codex")
	if !codex.Found(e, func(p string) (string, error) { return "/usr/bin/" + p, nil }, exists) {
		t.Fatal("codex not found by its program")
	}
	claude, _ := Find("claude-code")
	if err := os.WriteFile(filepath.Join(e.Home, ".claude.json"), []byte(`{"mcpServers":{"incentru":{}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !claude.HasServer(e, Name) || !Configured(e, Name) {
		t.Fatal("claude code's servers not read")
	}
}

func TestEntry(t *testing.T) {
	home := t.TempDir()
	env := Env{GOOS: "linux", Home: home, ConfigDir: filepath.Join(home, ".config")}
	s := Server{Command: `/opt/incentru "x"/incentru`, Args: []string{"mcp", "--state-dir", `C:\x`}}
	cursor, _ := Find("cursor")
	codex, _ := Find("codex")
	if _, st := cursor.Entry(env); st != EntryNone {
		t.Fatalf("missing file: %v", st)
	}
	for _, tool := range []Tool{cursor, codex} {
		path := tool.UserFile(env)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		out, _, err := tool.Merge(nil, s)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, out, 0o600); err != nil {
			t.Fatal(err)
		}
		got, st := tool.Entry(env)
		if st != EntryFound || got.Command != s.Command || strings.Join(got.Args, "|") != strings.Join(s.Args, "|") {
			t.Fatalf("%s: got %v %+v", tool.ID, st, got)
		}
	}
	if err := os.WriteFile(cursor.UserFile(env), []byte("// note\n{\"mcpServers\": {\"incentru\": {}}}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, st := cursor.Entry(env); st != EntryUnreadable {
		t.Fatalf("file with comments: %v", st)
	}
}
