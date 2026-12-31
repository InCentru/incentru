// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/pairing"
)

// writePairedApps writes the apps paired with the server on dir.
func writePairedApps(t *testing.T, dir, apps string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, pairing.ServerDir, "apps.json"), []byte(apps), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLinksOnAServerOpenThePairedApp(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	started := 0
	links := appLinks{dir: dir, startClient: func() { started++ }}
	if got := links.to("approvals/abcd2345"); !strings.HasPrefix(got, "http://127.0.0.1:") || links.place("approvals") != "" || started != 1 {
		t.Fatalf("a person's own computer: %q, %q, started %d", got, links.place("approvals"), started)
	}

	s, err := pairing.OpenServer(dir, "office-server")
	if err != nil {
		t.Fatal(err)
	}
	want := "incentru://on/" + pairing.ServerID(s.Fingerprint()) + "/"
	for _, route := range []string{"approvals/abcd2345", "sessions/abcd2345/1", "task/written:0123456789abcdef"} {
		if got := links.to(route); got != want+route {
			t.Errorf("link to %s = %q", route, got)
		}
	}
	if started != 1 {
		t.Error("a link on a server started a Client there")
	}
	if got := links.place("approvals"); !strings.Contains(got, "no app is paired") || !strings.Contains(got, serverCommand("incentru server pair")) {
		t.Errorf("with no app paired: %q", got)
	}

	writePairedApps(t, dir, `[{"name":"Phone","fingerprint":"A","rights":"approve"}]`)
	if got := links.place("approvals"); got != " (in the InCentru app: switch to the server office-server, then Waiting for you)" {
		t.Errorf("approvals: %q", got)
	}
	for _, page := range []string{"sessions", "task"} {
		if got := links.place(page); !strings.Contains(got, "may only approve changes") || !strings.Contains(got, serverCommand("incentru server rights NAME full")) {
			t.Errorf("%s, with an app that only approves: %q", page, got)
		}
	}
	writePairedApps(t, dir, `[{"name":"Phone","fingerprint":"A","rights":"approve"},{"name":"Laptop","fingerprint":"B"}]`)
	if got := links.place("sessions"); got != " (in the InCentru app: switch to the server office-server, then Activity)" {
		t.Errorf("sessions: %q", got)
	}
	if got := links.place("task"); got != " (in the InCentru app: switch to the server office-server)" {
		t.Errorf("task: %q", got)
	}

	store, err := identity.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	state, err := identity.New("https://server.example", "node")
	if err != nil {
		t.Fatal(err)
	}
	state.Current.Chain = [][]byte{{1}}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	if got := links.to("approvals/abcd2345"); !strings.HasPrefix(got, "http://127.0.0.1:") || links.place("approvals") != "" {
		t.Errorf("a node enrolled in an organisation: %q", got)
	}
}

func TestMCPOnAServerGivesLinksToThePairedApp(t *testing.T) {
	env := standaloneEnv(t)
	if code, _, errOut := invoke(t, env, "connection", "add", "echo", "--name", "demo"); code != 0 {
		t.Fatalf("add: %s", errOut)
	}
	dir := env["INCENTRU_STATE_DIR"]
	s, err := pairing.OpenServer(dir, "office-server")
	if err != nil {
		t.Fatal(err)
	}
	writePairedApps(t, dir, `[{"name":"Laptop","fingerprint":"B"}]`)
	withStdin(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_demo__echo","arguments":{"input":{"message":"hi"}}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"show_user","arguments":{"text":"Hello"}}}
`)
	code, out, errOut := invoke(t, env, "mcp")
	if code != 0 {
		t.Fatalf("mcp: code %d, %s", code, errOut)
	}
	if strings.Contains(out, "127.0.0.1") || strings.Count(out, "incentru://on/"+pairing.ServerID(s.Fingerprint())+"/sessions/") != 2 ||
		!strings.Contains(out, "switch to the server office-server, then Activity") {
		t.Fatalf("answers %s", out)
	}
}
