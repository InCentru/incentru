// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

func localConnection(t *testing.T, env *secrets.Envelope) *agentv2.Connection {
	t.Helper()
	ref, err := env.Put(secrets.ConnectionSecretName("local-1", "prefix"), "secret-prefix:")
	if err != nil {
		t.Fatal(err)
	}
	return &agentv2.Connection{Id: "local-1", ConfigJson: []byte(`{"prefix":{"secret_ref":"` + ref + `"}}`)}
}

// A local run opens the connection's secret with the local key; the same connection sent as a
// stream task does not open, even when the node holds an org key.
func TestALocalSecretOpensOnlyOnALocalRun(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	conn := localConnection(t, env)
	test := &agentv2.Task{TaskId: "lt", Kind: &agentv2.Task_TestConnection{
		TestConnection: &agentv2.TestConnection{Connector: "echo", Connection: conn}}}

	// No State, no Store: a local run needs neither.
	local := New(Config{Registry: connector.Builtin(), Local: env})
	r := local.RunLocal(context.Background(), test)
	if got := string(r.GetSucceeded().GetOutputJson()); got != `{"ok":true,"prefix":"***"}` {
		t.Fatalf("local run %v", r)
	}

	a, out := keyHolder(t, "agt_1", Config{Local: env})
	a.onCreateOrgKey()
	wrapped(t, out)
	a.onAssign(&agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: &agentv2.Task{TaskId: "st", Kind: test.Kind}})
	if got := result(t, a, "st").GetReleased().GetReason(); got != agentv2.ReleaseReason_RELEASE_REASON_SECRET_UNAVAILABLE {
		t.Fatalf("a stream task opened a local secret: %v", got)
	}
}

func TestALocalRunKeepsTheOwnersLocks(t *testing.T) {
	a := New(Config{Registry: connector.Builtin(), Locks: locks.Locks{ReadOnly: true}})
	r := a.RunLocal(context.Background(), &agentv2.Task{TaskId: "w", Kind: &agentv2.Task_Invoke{
		Invoke: &agentv2.Invoke{Connector: "ldap", Action: "add"}}})
	if r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY {
		t.Fatalf("not refused: %v", r)
	}
}

func TestStandaloneWritesItsHeartbeat(t *testing.T) {
	dir := t.TempDir()
	a := New(Config{StateDir: dir})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- a.RunStandalone(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		raw, err := os.ReadFile(filepath.Join(dir, HealthFile))
		if err == nil && strings.HasPrefix(string(raw), StandalonePrefix) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no standalone heartbeat: %q %v", raw, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestALocalRunReturnsTheTargetsTextApart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"uid=zoe.unknown exists"}`))
	}))
	defer srv.Close()
	a := New(Config{Registry: connector.Builtin()})
	task := func() *agentv2.Task {
		return &agentv2.Task{TaskId: "d", Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
			Connector: "http", Action: "request", InputJson: []byte(`{"method":"POST","fail_on_error":true}`),
			Connection: &agentv2.Connection{Id: "h", ConfigJson: []byte(`{"base_url":"` + srv.URL + `"}`)}}}}
	}
	r, detail := a.RunLocalDetail(context.Background(), task())
	msg := r.GetFailed().GetError().GetMessage()
	if strings.Contains(msg, "zoe.unknown") || !strings.HasSuffix(msg, "answered HTTP 409") ||
		detail != `{"error":"uid=zoe.unknown exists"}` {
		t.Fatalf("message %q, detail %q", msg, detail)
	}
	if got := a.RunLocal(context.Background(), task()).GetFailed().GetError().GetMessage(); got != msg+": "+detail {
		t.Fatalf("combined message %q", got)
	}
}

// A refresh token the target rotates during a local run is saved into the connection, so a later
// run, in this process or another one, sends the new token.
func TestALocalRunSavesARotatedRefreshToken(t *testing.T) {
	var grants []string
	var access atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_ = r.ParseForm()
			grants = append(grants, r.Form.Get("refresh_token"))
			n := strconv.FormatInt(access.Add(1), 10)
			_, _ = w.Write([]byte(`{"access_token":"at` + n + `","refresh_token":"rt` + n + `","expires_in":3600}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer at"+strconv.FormatInt(access.Load(), 10) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	d, err := connector.NewDeclarative([]byte(`{"key":"rotating","name":"Rotating","kind":"declarative","language":2,
		"base_url":"conn.base","auth":[{"type":"oauth2_refresh_token","token_url":"conn.base + '/token'",
		"client_id":"'example-client'","refresh_token":"conn.refresh_token"}],
		"actions":{"go":{"requests":[{"name":"x","method":"GET","path":"'/x'"}],"output":"{'ok': r.x.body.ok}"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	store, err := local.Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	env, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	c := local.Connection{ID: "local-r", Name: "r", Connector: "rotating", Config: map[string]any{"base": srv.URL}}
	if err := local.SetSecret(env, &c, "refresh_token", "rt0"); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(local.Data{Connections: []local.Connection{c}}); err != nil {
		t.Fatal(err)
	}
	a := New(Config{Registry: connector.NewRegistry(d), Local: env, LocalStore: store})
	run := func() string {
		t.Helper()
		data, err := store.Load()
		if err != nil {
			t.Fatal(err)
		}
		conn, err := data.Connections[0].Proto()
		if err != nil {
			t.Fatal(err)
		}
		r := a.RunLocal(context.Background(), &agentv2.Task{TaskId: "r", Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
			Connector: "rotating", Action: "go", InputJson: []byte(`{}`), Connection: conn}}})
		if r.GetSucceeded() == nil {
			t.Fatalf("run: %v", r)
		}
		if data, err = store.Load(); err != nil {
			t.Fatal(err)
		}
		_, saved, err := env.Get(data.Connections[0].Config["refresh_token"].(map[string]any)["secret_ref"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	if saved := run(); saved != "rt1" {
		t.Fatalf("saved after the first refresh: %q", saved)
	}
	access.Add(1) // the target revokes the access token: the next run refreshes with the saved token
	if saved := run(); saved != "rt3" || strings.Join(grants, ",") != "rt0,rt1" {
		t.Fatalf("saved %q after the refreshes %v", saved, grants)
	}
}
