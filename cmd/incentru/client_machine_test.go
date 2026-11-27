// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

func TestClientMachine(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	m, err := ops.Machine(ctx)
	if err != nil || m.Version != version.Version || m.Enrolled || m.NodeRunning || m.StateDir != ops.directory ||
		m.HistoryKeepDays == 0 || m.BackgroundProblem == "" {
		t.Fatalf("machine: %+v %v", m, err)
	}
	days, mb := 0, int64(5)
	if m, err = ops.SetHistory(ctx, &days, &mb); err != nil || m.HistoryKeepDays != 0 || m.HistoryMaxMB != 5 {
		t.Fatalf("history: %+v %v", m, err)
	}
	bad := -1
	_, err = ops.SetHistory(ctx, &bad, nil)
	wantProblem(t, err, http.StatusBadRequest)

	// The background Client serves the default state directory only.
	_, err = ops.SetBackground(ctx, true)
	wantProblem(t, err, http.StatusConflict)
	ops.explicitDir = false
	var spawned []string
	old := spawnHelper
	t.Cleanup(func() { spawnHelper = old })
	spawnHelper = func(_ string, args ...string) error { spawned = args; return nil }
	if r, err := ops.SetBackground(ctx, true); err != nil || !r.Closing || !slices.Contains(spawned, "--install") {
		t.Fatalf("on: %+v %v %q", r, err, spawned)
	}
}

func TestClientChecksForAnUpdate(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	manifest, _ := json.Marshal(update.Manifest{Schema: update.Schema, Version: "999.0.0", Files: []update.File{}})
	sig, err := update.Sign(priv, manifest)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + update.ManifestFile:
			w.Write(manifest)
		case "/" + update.SignatureFile:
			w.Write(sig)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ops := testOps(t, map[string]string{"INCENTRU_DOWNLOAD_URL": srv.URL})
	ctx := context.Background()

	// A release signed by a key this build does not trust is refused.
	_, err = ops.CheckUpdate(ctx)
	wantProblem(t, err, http.StatusBadGateway)

	old := updateKeys
	t.Cleanup(func() { updateKeys = old })
	updateKeys = func() map[string]ed25519.PublicKey { return map[string]ed25519.PublicKey{update.KeyID(pub): pub} }
	c, err := ops.CheckUpdate(ctx)
	if err != nil || c.Latest != "999.0.0" || !c.Newer || c.How == "" {
		t.Fatalf("check: %+v %v", c, err)
	}
}
