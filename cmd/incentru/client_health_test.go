// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/health"
)

func healthItem(v health.View, id string) (health.Item, bool) {
	for _, a := range v.Areas {
		for _, it := range a.Items {
			if it.ID == id {
				return it, true
			}
		}
	}
	return health.Item{}, false
}

func TestHealthFixesAStaleAITool(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	ops, ctx := testOps(t, nil), context.Background()
	ops.health.checked = time.Now() // no network checks
	file := filepath.Join(home, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	stale := `{"mcpServers":{"incentru":{"type":"stdio","command":"/old/place/incentru","args":["mcp"]}}}`
	if err := os.WriteFile(file, []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := ops.Health(ctx, client.HealthLocal{Port: client.DefaultPort}, false)
	if err != nil {
		t.Fatal(err)
	}
	it, ok := healthItem(v, "ai-stale")
	if !ok || it.Subject != "cursor" || it.Fix == nil || it.Fix.Action != health.ActionUpdateAITool {
		t.Fatalf("stale tool not found: %+v", v)
	}
	v, err = ops.FixHealth(ctx, client.HealthLocal{Port: client.DefaultPort}, it.Fix.Action, it.Subject)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := healthItem(v, "ai-stale"); ok || !v.Areas[1].OK || !strings.Contains(v.Areas[1].Summary, "Cursor is connected") {
		t.Fatalf("after the fix: %+v", v.Areas[1])
	}
}

func TestHealthShowsSystemsAndLeavesThemOutOfDiagnostics(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	ops := testOps(t, map[string]string{"INCENTRU_DOWNLOAD_URL": "http://127.0.0.1:1"})
	ctx := context.Background()
	old := clockOffset
	clockOffset = func(context.Context, func(string) string) (time.Duration, bool) { return 9 * time.Minute, true }
	t.Cleanup(func() { clockOffset = old })
	for _, name := range []string{"example-directory", "example-wiki"} {
		if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: name, Connector: "echo",
			Set: map[string]any{"note": "admin@example.org at ldap.example.org"}, Secrets: map[string]string{"prefix": "s3cret-value:"}}); err != nil {
			t.Fatal(err)
		}
	}
	local := client.HealthLocal{Port: client.DefaultPort}
	v, err := ops.Health(ctx, local, true)
	if err != nil {
		t.Fatal(err)
	}
	if v.Areas[2].Summary != "All 2 systems answer." {
		t.Fatalf("systems: %+v", v.Areas[2])
	}
	if it, ok := healthItem(v, "clock"); !ok || !strings.Contains(it.Text, "9 minutes fast") {
		t.Fatalf("clock: %+v", v.Areas[0])
	}
	ops.mu.Lock()
	ops.tests["example-wiki"] = client.TestResult{Problem: "denied", Message: "invalid credentials for admin@example.org", Tested: time.Now()}
	ops.mu.Unlock()
	v, err = ops.Health(ctx, local, false)
	if err != nil {
		t.Fatal(err)
	}
	if it, ok := healthItem(v, "system-signin"); !ok || !strings.HasPrefix(it.Fix.Label, "Sign in to ") || strings.Contains(it.Text, "invalid credentials") {
		t.Fatalf("denied: %+v", v.Areas[2])
	}
	out, err := ops.Diagnostics(ctx, local)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"example-directory", "example-wiki", "example.org", "s3cret", home, ops.directory, "invalid credentials"} {
		if strings.Contains(string(out), bad) {
			t.Errorf("diagnostics has %q:\n%s", bad, out)
		}
	}
	if !strings.Contains(string(out), "problem denied") || !strings.Contains(string(out), "540s") {
		t.Errorf("diagnostics:\n%s", out)
	}
}

func TestTurningOffTheUpdateCheckAsksTheReleaseServerNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		// A clock an hour off, so Health has a problem to show while the check is on.
		w.Header().Set("Date", time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat))
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	ops := testOps(t, map[string]string{"INCENTRU_DOWNLOAD_URL": srv.URL})
	ctx, local := context.Background(), client.HealthLocal{Port: client.DefaultPort}
	look := func(force bool) health.View {
		t.Helper()
		v, err := ops.Health(ctx, local, force)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if m, err := ops.Machine(ctx); err != nil || !m.UpdateCheck {
		t.Fatalf("the check should start on: %+v, %v", m, err)
	}
	if _, ok := healthItem(look(false), "clock"); !ok || asked.Load() < 2 {
		t.Fatalf("on: clock problem %v, %d requests", ok, asked.Load())
	}

	if m, err := ops.SetUpdateCheck(ctx, false); err != nil || m.UpdateCheck {
		t.Fatalf("turning it off: %+v, %v", m, err)
	}
	asked.Store(0)
	v := look(true)
	if n := asked.Load(); n != 0 {
		t.Fatalf("off: %d requests", n)
	}
	if _, ok := healthItem(v, "clock"); ok {
		t.Error("off: Health still shows the clock's last result")
	}
	if a := v.Areas[3]; !a.OK || !strings.Contains(a.Summary, "automatic check is off") {
		t.Errorf("off: %+v", a)
	}
	if _, _ = ops.CheckUpdate(ctx); asked.Load() == 0 {
		t.Error("off: checking by hand asked nothing")
	}

	if _, err := ops.SetUpdateCheck(ctx, true); err != nil {
		t.Fatal(err)
	}
	asked.Store(0)
	if look(false); asked.Load() < 2 {
		t.Errorf("on again: %d requests", asked.Load())
	}
}
