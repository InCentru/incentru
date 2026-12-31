// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/pem"
	"io"
	"net"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/sessions"
)

func TestAIAddressSetting(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	env := func(string) string { return "" }
	for _, tc := range []struct {
		arg string
		ok  bool
	}{
		{"--url http://incentru.example.org/mcp", false}, {"--url https://incentru.example.org/mcp?token=bad", false}, {"--url https://incentru.example.org/mcp", true}, {"--off", true},
	} {
		args := append([]string{"--state-dir", dir}, strings.Fields(tc.arg)...)
		if got := settingsAIAddress(args, io.Discard, io.Discard, env); (got == 0) != tc.ok {
			t.Fatal(tc.arg, got)
		}
		store, err := local.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		data, e := store.Load()
		if e != nil || (data.Settings.AIAddress.URL != "") != (tc.ok && tc.arg != "--off") {
			t.Fatal(tc.arg, e)
		}
	}
}

func TestMCPClients(t *testing.T) {
	if os.Getenv("INCENTRU_MCP_CLIENTS") == "" {
		t.Skip("requires the MCP SDKs in tools/mcp-clients")
	}
	dir := filepath.Join(t.TempDir(), "state")
	if _, e := pairing.OpenServer(dir, "office"); e != nil {
		t.Fatal(e)
	}
	writePairedApps(t, dir, `[{"name":"App","fingerprint":"A"}]`)
	pair, e := pairing.OpenServer(dir, "office")
	if e != nil {
		t.Fatal(e)
	}
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := ln.Addr().String()
	ln.Close()
	target, _ := url.Parse("http://" + addr)
	proxy := httptest.NewTLSServer(httputil.NewSingleHostReverseProxy(target))
	defer proxy.Close()
	cert := filepath.Join(dir, "ca.pem")
	if e := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: proxy.Certificate().Raw}), 0600); e != nil {
		t.Fatal(e)
	}
	o := &nodeOps{directory: dir, getenv: func(string) string { return "" }, server: true, log: quietLog()}
	a := local.AIAddress{URL: proxy.URL + "/mcp", Listen: addr}
	handler, e := o.startAI(t.Context(), a, "", pair)
	if e != nil {
		t.Fatal(e)
	}
	defer handler.close()
	for _, args := range [][]string{{"node", "client.mjs"}, {"go", "run", "."}} {
		t.Run(args[0], func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, args[0], args[1:]...)
			cmd.Dir = "../../tools/mcp-clients"
			cmd.Env = append(os.Environ(), "NO_PROXY=127.0.0.1", "no_proxy=127.0.0.1", "NODE_USE_ENV_PROXY=0", "SSL_CERT_FILE="+cert, "NODE_EXTRA_CA_CERTS="+cert, "MCP_URL="+a.URL, "APP_CODE="+handler.owner.Code("A"))
			if b, e := cmd.CombinedOutput(); e != nil {
				t.Fatalf("%v: %s", e, b)
			}
		})
	}
}

func TestSessionHistoryBelongsToThePerson(t *testing.T) {
	ops := testOps(t, nil)
	ids := map[string]string{}
	for _, person := range []string{"anna", "ben", ""} {
		id := approval.NewID()
		ids[person] = id
		w, _ := recordFor(t, ops, id)
		w.Begin(sessions.Start{Tool: "Example", Person: person})
		step(t, w, sessions.Step{What: sessions.Asked, System: "crm", Action: "modify"})
		if err := w.End(); err != nil {
			t.Fatal(err)
		}
	}
	anna := rules.As(t.Context(), "anna")
	list, e := ops.Sessions(anna)
	if e != nil || len(list.Sessions) != 1 || list.Sessions[0].ID != ids["anna"] {
		t.Fatalf("history: %+v %v", list, e)
	}
	if _, e := ops.Session(anna, ids["ben"]); e == nil {
		t.Fatal("another person's record was visible")
	}
	if _, e := ops.ClearSessions(anna, ids["ben"]); e == nil {
		t.Fatal("another person's record was deleted")
	}
	if _, e := ops.ClearSessions(anna, ""); e != nil {
		t.Fatal(e)
	}
	if _, e := ops.Session(anna, ids["anna"]); e == nil {
		t.Fatal("record survived deletion")
	}
	if _, e := ops.Session(rules.As(t.Context(), "ben"), ids["ben"]); e != nil {
		t.Fatal(e)
	}
}

// On a person's own computer every session is theirs, also one from before the rules named them.
func TestOwnComputerKeepsSessionsFromBeforeTheRules(t *testing.T) {
	ops, _ := enrolledOps(t)
	id := approval.NewID()
	w, _ := recordFor(t, ops, id)
	w.Begin(sessions.Start{Tool: "Example"})
	step(t, w, sessions.Step{What: sessions.Asked, System: "demo", Action: "echo"})
	if err := w.End(); err != nil {
		t.Fatal(err)
	}
	signRulesFor(t, ops.directory, 1, []contract.RulePerson{{ID: "priya", Name: "Priya Nair", Nodes: []string{"agt_1"}}, {ID: "tomas", Name: "Tomas Berg"}},
		contract.Rule{System: "demo", Who: contract.RuleWho{Person: "priya"}, Level: contract.LevelChange})
	for person, want := range map[string]int{"priya": 1, "tomas": 0} {
		if list, err := ops.Sessions(rules.As(t.Context(), person)); err != nil || len(list.Sessions) != want {
			t.Errorf("%s sees %d sessions, want %d: %v", person, len(list.Sessions), want, err)
		}
	}
	ops.server = true // on a server, a session without a person is nobody's
	if list, err := ops.Sessions(rules.As(t.Context(), "priya")); err != nil || len(list.Sessions) != 0 {
		t.Errorf("on a server: %+v %v", list, err)
	}
}

func TestAddressHealthUsesTheConfiguredResource(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if _, e := pairing.OpenServer(dir, "office"); e != nil {
		t.Fatal(e)
	}
	writePairedApps(t, dir, `[{"name":"App","fingerprint":"A"}]`)
	pair, e := pairing.OpenServer(dir, "office")
	if e != nil {
		t.Fatal(e)
	}
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := ln.Addr().String()
	ln.Close()
	o := &nodeOps{directory: dir, getenv: func(string) string { return "" }, server: true, log: quietLog()}
	a := local.AIAddress{URL: "http://" + addr + "/mcp", Listen: addr}
	handler, e := o.startAI(t.Context(), a, "", pair)
	if e != nil {
		t.Fatal(e)
	}
	defer handler.close()
	if got := o.checkAddress(t.Context(), a.URL); got.problem {
		t.Fatal(got.item("en").Text)
	}
	if got := o.checkAddress(t.Context(), a.URL+"x"); !got.problem {
		t.Fatal("accepted another address")
	}
}
