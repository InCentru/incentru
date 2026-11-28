// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/connector"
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
