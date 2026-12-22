// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// state030 is a state directory incentru 0.3.0 made, with invented data only; its README says how.
const state030 = "testdata/state-0.3.0"

// state030Time is shortly after state030 was made: its waiting change has not expired yet.
var state030Time = time.Date(2026, 12, 22, 20, 56, 0, 0, time.UTC)

// state030Session is the browser session the 0.3.0 Client handed out in state030.
const state030Session = "XyBrNWIGRFqAfjogH4KU4_d3zG2Tj0HZH-olNrwqBTk"

// copy030 copies state030 to a new state directory with the modes incentru gives its files, and
// returns the environment of a machine that uses it.
func copy030(t *testing.T) map[string]string {
	t.Helper()
	env := standaloneEnv(t)
	dir := env["INCENTRU_STATE_DIR"]
	err := filepath.WalkDir(state030, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(state030, path)
		to := filepath.Join(dir, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o700)
		}
		if d.Name() == "README.md" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

// TestUpgradeFrom030 runs this build on a machine set up with incentru 0.3.0: everything set up
// there is still there and works, and what this build saves stays readable by 0.3.0.
func TestUpgradeFrom030(t *testing.T) {
	env := copy030(t)
	dir := env["INCENTRU_STATE_DIR"]
	getenv := func(k string) string { return env[k] }
	ctx := context.Background()
	ops := &nodeOps{directory: dir, explicitDir: true, getenv: getenv, log: quietLog(),
		now: func() time.Time { return state030Time }}

	// The first screen: connections, the owner's choices, past the first-run setup.
	v, err := ops.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v.Connections != 3 || !v.FirstRunClosed || !v.MaskingChosen || !v.ApproveChanges || v.ApprovalsPending != 1 {
		t.Fatalf("overview: %+v", v)
	}

	// The settings and masking rules the owner chose.
	store, err := local.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	data, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := data.Settings
	if s.History == nil || s.History.KeepDays == nil || *s.History.KeepDays != 14 ||
		s.Reveal == nil || s.Reveal.KeepHours == nil || *s.Reveal.KeepHours != 48 || s.Masking == nil {
		t.Fatalf("settings: %+v", s)
	}
	directory := data.Connections[data.Find("demo-directory")].ID
	if !slices.ContainsFunc(s.Masking.Exceptions, func(e local.Exception) bool {
		return e.Field == "telephonenumber" && e.Rule == "never" && e.ConnectionID == directory
	}) || len(s.Masking.Classes) != 1 || s.Masking.Classes[0].Field != "title" {
		t.Fatalf("masking: %+v", s.Masking)
	}

	// A secret sealed by 0.3.0 opens.
	key, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	notes := data.Connections[data.Find("notes-api")]
	sealed, _ := notes.Config["api_key"].(map[string]any)
	ref, _ := sealed["secret_ref"].(string)
	if _, value, err := key.Get(ref); err != nil || value != "example-notes-key-0001" {
		t.Fatalf("the notes-api secret: %q %v", value, err)
	}

	// The changes AI tools asked for: one waits, one was approved and used.
	ap, err := ops.Approvals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, c := range ap.Changes {
		states[c.ID] = c.State
	}
	if states["ld3qe7hc"] != "pending" || states["rmwb5eyp"] != "used" {
		t.Fatalf("approvals: %v", states)
	}

	// The AI sessions and the activity record.
	sessions, err := ops.Sessions(ctx)
	if err != nil || len(sessions.Sessions) == 0 {
		t.Fatalf("AI sessions: %+v %v", sessions, err)
	}
	if code, out, errOut := invoke(t, env, "activity", "verify"); code != 0 {
		t.Fatalf("activity verify: %s%s", out, errOut)
	}

	// The browser 0.3.0 signed in is still signed in, and the first-run setup stays closed.
	srv, err := client.Start(client.Config{Ops: ops, Log: quietLog(), StateDir: dir, Now: ops.now})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/overview", nil)
	req.Host = fmt.Sprintf("127.0.0.1:%d", srv.Port())
	req.Header.Set("Authorization", "Bearer "+state030Session)
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"first_run_closed":true`) {
		t.Fatalf("the browser 0.3.0 signed in: %d %s", w.Code, w.Body)
	}

	// The waiting change can still be decided.
	if _, err := ops.DecideApproval(ctx, "ld3qe7hc", false, ""); err != nil {
		t.Fatal(err)
	}

	// AI tools start `incentru mcp` with the command 0.3.0 wrote: with the state directory in
	// the environment, or with --state-dir.
	for name, args := range map[string][]string{"environment": nil, "flag": {"--state-dir", dir}} {
		e := map[string]string{"INCENTRU_LOCKS_FILE": env["INCENTRU_LOCKS_FILE"]}
		if args == nil {
			e["INCENTRU_STATE_DIR"] = dir
		}
		tools := listTools(t, e, args...)
		for _, want := range []string{"read_demo-directory__search", "demo-directory__modify", "read_notes-api__request"} {
			if !slices.Contains(tools, want) {
				t.Errorf("%s: no tool %s in %v", name, want, tools)
			}
		}
	}

	// A read through Example Org is masked as the owner chose, and a change waits for approval
	// and then runs.
	r := upgradedDemo(t, env)
	p := r.mcp()
	defer p.close()
	read := p.call("read_demo-directory__search", map[string]any{"input": map[string]any{
		"filter": "(uid=jonas.berg)", "attributes": []string{"cn", "title", "telephoneNumber"}}})
	if read.isErr || !strings.Contains(read.text, "[never sent to the model]") || !strings.Contains(read.text, "Software Engineer") ||
		strings.Contains(read.text, "Jonas") {
		t.Fatalf("read: %s", read.text)
	}
	change := map[string]any{"input": map[string]any{"dn": "uid=jonas.berg,ou=people,dc=example,dc=org",
		"changes": map[string]any{"title": map[string]any{"op": "replace", "values": []string{"Staff Engineer"}}}}}
	id := held(t, p.call("demo-directory__modify", change))
	r.approve(id)
	ran(t, p.call("demo-directory__modify", change))

	// What this build saved is still a format 0.3.0 reads.
	raw, err := os.ReadFile(filepath.Join(dir, local.DataFile))
	if err != nil {
		t.Fatal(err)
	}
	var head struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(raw, &head) != nil || head.Version != 1 {
		t.Fatalf("local.json: %s", raw[:min(len(raw), 200)])
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "client-sessions.json")); bytes.Contains(raw, []byte(`"scope"`)) &&
		!bytes.Contains(raw, []byte(`"scoped_sessions"`)) {
		t.Fatalf("a limited session is listed with the full ones: %s", raw)
	}
}

// listTools starts `incentru mcp` with args and env, as an AI tool does, and returns its tools.
func listTools(t *testing.T, env map[string]string, args ...string) []string {
	t.Helper()
	cmd := mcpCommand(t, env)
	cmd.Args = append(cmd.Args, args...)
	cmd.Stdin = strings.NewReader(strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"cursor","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n") + "\n")
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("mcp %v: %v\n%s", args, err, errOut.String())
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		var m struct {
			ID     int `json:"id"`
			Result struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(line), &m) == nil && m.ID == 2 {
			for _, tl := range m.Result.Tools {
				names = append(names, tl.Name)
			}
		}
	}
	return names
}

// upgradedDemo starts the sample systems for the demo connections 0.3.0 added, and a Client.
func upgradedDemo(t *testing.T, env map[string]string) *approvalRig {
	t.Helper()
	getenv := func(k string) string { return env[k] }
	dir := env["INCENTRU_STATE_DIR"]
	store, err := local.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var log bytes.Buffer
	if _, err := startDemo(ctx, store, dir, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, nil,
		func(line string) { log.WriteString(line + "\n") }); err != nil {
		t.Fatal(err)
	}
	return approvalRigFor(t, env, func() string { return log.String() })
}

// TestUpgradeAndBackTo030 runs incentru 0.3.0 (INCENTRU_OLD_BINARY) on a machine this build
// used: its connections, settings and AI tools still work there.
func TestUpgradeAndBackTo030(t *testing.T) {
	old := os.Getenv("INCENTRU_OLD_BINARY")
	if old == "" {
		t.Skip("INCENTRU_OLD_BINARY names no incentru 0.3.0 binary")
	}
	env := copy030(t)
	dir := env["INCENTRU_STATE_DIR"]
	getenv := func(k string) string { return env[k] }
	ctx := context.Background()
	ops := &nodeOps{directory: dir, explicitDir: true, getenv: getenv, log: quietLog()}
	// This build saves what it adds, and AI tools use it.
	if _, err := ops.SetFirstRun(ctx, true); err != nil {
		t.Fatal(err)
	}
	r := upgradedDemo(t, env)
	p := r.mcp()
	if a := p.call("read_demo-directory__search", map[string]any{"input": map[string]any{"filter": "(uid=jonas.berg)"}}); a.isErr {
		t.Fatalf("read: %s", a.text)
	}
	p.close()
	runOld := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(old, args...)
		cmd.Env = []string{"HOME=" + t.TempDir(), "INCENTRU_STATE_DIR=" + dir, "INCENTRU_LOCKS_FILE=" + env["INCENTRU_LOCKS_FILE"]}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("0.3.0 %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	if out := runOld("version"); !strings.Contains(out, "0.3.0") {
		t.Fatalf("not 0.3.0: %s", out)
	}
	if out := runOld("connection", "list"); !strings.Contains(out, "demo-directory") || !strings.Contains(out, "notes-api") {
		t.Fatalf("0.3.0 connection list: %s", out)
	}
	if out := runOld("settings"); !strings.Contains(out, "kept 14 days") || !strings.Contains(out, "telephonenumber=never") {
		t.Fatalf("0.3.0 settings: %s", out)
	}
	runOld("status")
	cmd := exec.Command(old, "mcp")
	cmd.Env = []string{"HOME=" + t.TempDir(), "INCENTRU_STATE_DIR=" + dir, "INCENTRU_LOCKS_FILE=" + env["INCENTRU_LOCKS_FILE"]}
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"cursor","version":"1"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n")
	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "read_demo-directory__search") {
		t.Fatalf("0.3.0 mcp: %v\n%s", err, out)
	}
	runOld("activity", "verify")
}
