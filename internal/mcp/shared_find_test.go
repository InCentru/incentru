// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/secrets"
)

func serveTestFind(t *testing.T, cache *index.Cache) (*atomic.Int32, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	var calls atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := ServeFind(ctx, cache.Store.State, func() (*index.Cache, error) {
			calls.Add(1)
			return cache, nil
		}); err != nil {
			t.Errorf("serve: %v", err)
		}
	}()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	path := filepath.Join(cache.Store.State, findFile)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no search listener")
		}
	}
	return &calls, stop
}

func TestSharedFindMasksEachSessionAndFallsBackAfterShutdown(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	store := index.NewStore(t.TempDir(), env)
	if err := store.Save(&index.Snapshot{Conn: "c1", Accounts: []index.Account{{ID: "u1", Name: "Ann Example", Email: "ann@example.com"}}}); err != nil {
		t.Fatal(err)
	}
	calls, stop := serveTestFind(t, &index.Cache{Store: store})
	for i := range 3 {
		if i == 2 {
			stop()
		}
		cfg := config(&people{}, locks.Locks{})
		cfg.Index = &index.Cache{Store: store}
		got := session(t, cfg, initialize, call(2, "read_crm__find", `{"input":{}}`), call(3, "find", `{"query":"[email 1]"}`))
		text, failed := resultText(t, got[3])
		if failed || !strings.Contains(text, "[email 1]") || strings.Contains(text, "ann@example.com") || strings.Contains(text, "Ann Example") {
			t.Fatalf("session %d: %s", i, text)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("shared searches: %d", calls.Load())
	}
}

func TestSharedFindAppliesListPermissionsBeforeLinkingAndReadsRefreshes(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	store := index.NewStore(t.TempDir(), env)
	save := func(conn, name string) {
		t.Helper()
		if err := store.Save(&index.Snapshot{Conn: conn, Accounts: []index.Account{{ID: "u1", Name: name, Email: "ann@example.com", Groups: []string{"g1"}}}, Groups: []index.Group{{ID: "g1", Name: "Ann Team"}}}); err != nil {
			t.Fatal(err)
		}
	}
	save("c1", "Ann Example")
	save("c2", "Ann Elsewhere")
	serveTestFind(t, &index.Cache{Store: store})
	q := findQuery{Words: "Ann", Limit: 10, Visible: map[string]index.Kinds{"c1": nil}}
	full, ok := q.shared(t.Context(), store)
	if !ok || len(full) != 1 || full[0].Conn != "c1" || len(full[0].Found.Groups) != 1 {
		t.Fatalf("full search: %+v", full)
	}
	q.Visible["c1"] = index.Kinds{}
	if got, ok := q.shared(t.Context(), store); !ok || len(got) != 0 {
		t.Fatal("an empty set of lists must allow nothing")
	}
	q.Visible["c1"] = index.Kinds{index.KindKey("person", ""): true}
	check := func(name string) {
		t.Helper()
		got, ok := q.shared(t.Context(), store)
		if !ok || len(got) != 1 || got[0].Conn != "c1" {
			t.Fatal("expected only the allowed connection")
		}
		f := got[0].Found
		if len(f.Groups) != 0 || len(f.People) != 1 || f.People[0]["name"] != name || f.People[0]["groups"] != nil {
			t.Fatalf("restricted search: %+v", f)
		}
	}
	check("Ann Example")
	save("c1", "Ann Updated")
	// Give the refresh a distinct stamp even on a coarse file system.
	at := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(store.State, index.Dir, "c1.snap"), at, at); err != nil {
		t.Fatal(err)
	}
	check("Ann Updated")
}

func TestACompareWorksWhileSearchesAreShared(t *testing.T) {
	cfg := config(&people{}, locks.Locks{})
	comparing(t, &cfg, func(crm, _, _ *index.Snapshot) { crm.Accounts[0].Facts[0].Value = "Sales" })
	calls, _ := serveTestFind(t, &index.Cache{Store: cfg.Index.Store})
	got, _ := comparedAnn(t, cfg)
	if len(got.Systems) != 3 || calls.Load() != 0 {
		t.Fatalf("systems compared: %d, shared searches: %d", len(got.Systems), calls.Load())
	}
	if text, failed := resultText(t, session(t, cfg, initialize, call(2, "find", `{"query":"ann example"}`))[2]); failed || !strings.Contains(text, `"found"`) || calls.Load() != 1 {
		t.Fatalf("shared searches: %d, got %s", calls.Load(), text)
	}
}

func TestSharedFindLeavesAPortNobodyHoldsAlone(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	store := index.NewStore(t.TempDir(), env)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var reached atomic.Bool
	go func() {
		if c, err := ln.Accept(); err == nil {
			reached.Store(true)
			c.Close()
		}
	}()
	raw := fmt.Sprintf(`{"Port":%d,"ID":"gone"}`, ln.Addr().(*net.TCPAddr).Port)
	if err := os.WriteFile(filepath.Join(store.State, findFile), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	q := findQuery{Words: "Ann", Limit: 10, Visible: map[string]index.Kinds{"c1": nil}}
	if _, ok := q.shared(t.Context(), store); ok || reached.Load() {
		t.Fatal("asked a program that took over the port of a stopped one")
	}
}

func TestSharedFindRequiresTheSameKeyAndStateDirectory(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	store := index.NewStore(t.TempDir(), env)
	serveTestFind(t, &index.Cache{Store: store})
	other, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	q := findQuery{Words: "Ann", Limit: 10, Visible: map[string]index.Kinds{"c1": nil}}
	if _, ok := q.shared(t.Context(), index.NewStore(store.State, other)); ok {
		t.Fatal("accepted another key")
	}
	raw, err := os.ReadFile(filepath.Join(store.State, findFile))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, findFile), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := q.shared(t.Context(), index.NewStore(dir, env)); ok {
		t.Fatal("accepted a copied state directory")
	}
}
