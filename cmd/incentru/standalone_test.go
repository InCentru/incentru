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
	"time"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/local"
)

// standaloneEnv is a fresh state directory and an empty lock file, so nothing on the machine
// running the tests counts.
func standaloneEnv(t *testing.T) map[string]string {
	t.Helper()
	dir := t.TempDir()
	locksFile := filepath.Join(dir, "locks.json")
	if err := os.WriteFile(locksFile, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{"INCENTRU_STATE_DIR": filepath.Join(dir, "state"), "INCENTRU_LOCKS_FILE": locksFile}
}

func withStdin(t *testing.T, text string) {
	t.Helper()
	old := stdin
	stdin = strings.NewReader(text)
	t.Cleanup(func() { stdin = old })
}

func TestLocalConnectionsAreKeptTestedAndRemoved(t *testing.T) {
	env := standaloneEnv(t)
	withStdin(t, "secret-prefix:\n")
	if code, out, errOut := invoke(t, env, "connection", "add", "echo", "--name", "demo",
		"--set", "greeting=hello", "--secret", "prefix"); code != 0 || out != "added demo\n" {
		t.Fatalf("add: code %d, %q %q", code, out, errOut)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "demo", "--set", "api_password=x"); code != 1 ||
		!strings.Contains(errOut, "--secret") {
		t.Fatalf("a secret-shaped --set: code %d, %q", code, errOut)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "demo", "--json", `auth={"user":"u","password":"x"}`); code != 1 ||
		!strings.Contains(errOut, "--secret") {
		t.Fatalf("a secret nested in --json: code %d, %q", code, errOut)
	}
	raw, err := os.ReadFile(filepath.Join(env["INCENTRU_STATE_DIR"], local.DataFile))
	if err != nil || strings.Contains(string(raw), "secret-prefix:") || !strings.Contains(string(raw), "secret_ref") {
		t.Fatalf("local.json keeps the secret in the clear or not at all: %s %v", raw, err)
	}

	if code, out, _ := invoke(t, env, "connection", "list"); code != 0 || !strings.Contains(out, "demo") ||
		!strings.Contains(out, "echo") {
		t.Fatalf("list: code %d, %q", code, out)
	}
	if code, out, _ := invoke(t, env, "connection", "show", "demo"); code != 0 || !strings.Contains(out, `"prefix": "(secret)"`) ||
		strings.Contains(out, "secret-prefix:") || !strings.Contains(out, `"greeting": "hello"`) {
		t.Fatalf("show: code %d, %q", code, out)
	}
	if code, out, errOut := invoke(t, env, "connection", "test", "demo"); code != 0 || !strings.HasPrefix(out, "works\n") ||
		strings.Contains(out, "secret-prefix:") {
		t.Fatalf("test: code %d, %q %q", code, out, errOut)
	}

	if code, out, _ := invoke(t, env, "connection", "remove", "demo"); code != 0 || out != "removed demo\n" {
		t.Fatalf("remove: code %d, %q", code, out)
	}
	if _, out, _ := invoke(t, env, "connection", "list"); out != "no local connections\n" {
		t.Fatalf("list after remove: %q", out)
	}
}

func TestLocalMaskingSettingsKeepTheFloor(t *testing.T) {
	env := standaloneEnv(t)
	code, out, errOut := invoke(t, env, "settings", "masking", "--level", "layout", "--plain", "status",
		"--exception", "email=standin")
	if code != 0 || !strings.Contains(out, "masking:        layout") || !strings.Contains(out, "email=standin on every connection") {
		t.Fatalf("masking: code %d, %q %q", code, out, errOut)
	}
	if _, out, _ := invoke(t, env, "settings"); !strings.Contains(out, "plain fields:   status") {
		t.Fatalf("settings: %q", out)
	}
	env["INCENTRU_MASKING_FLOOR"] = "masked"
	if code, _, errOut := invoke(t, env, "settings", "masking", "--level", "real"); code != 1 ||
		!strings.Contains(errOut, "masking_floor") {
		t.Fatalf("looser than the floor: code %d, %q", code, errOut)
	}
}

func TestLocalHistorySettings(t *testing.T) {
	env := standaloneEnv(t)
	if _, out, _ := invoke(t, env, "settings"); !strings.Contains(out, "run history:    kept 30 days, at most 1024 MB") {
		t.Fatalf("default: %q", out)
	}
	code, out, errOut := invoke(t, env, "settings", "history", "--keep-days", "7", "--max-mb", "200")
	if code != 0 || !strings.Contains(out, "run history:    kept 7 days, at most 200 MB") {
		t.Fatalf("history: code %d, %q %q", code, out, errOut)
	}
	if code, out, _ := invoke(t, env, "settings", "history", "--keep-days", "0"); code != 0 || !strings.Contains(out, "run history:    off") {
		t.Fatalf("off: code %d, %q", code, out)
	}
	if code, _, _ := invoke(t, env, "settings", "history", "--max-mb", "0"); code != 2 {
		t.Fatalf("max-mb 0: code %d", code)
	}
}

func TestUpWithoutAKeyRunsStandalone(t *testing.T) {
	env := standaloneEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int)
	var errOut bytes.Buffer
	go func() {
		done <- run(ctx, []string{"up"}, &bytes.Buffer{}, &errOut, func(k string) string { return env[k] })
	}()
	beat := filepath.Join(env["INCENTRU_STATE_DIR"], agent.HealthFile)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(beat); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no heartbeat from a standalone node")
		}
	}
	if code, out, _ := invoke(t, env, "health"); code != 0 || out != "healthy (standalone)\n" {
		t.Errorf("health: code %d, %q", code, out)
	}
	if code, out, _ := invoke(t, env, "status"); code != 0 || !strings.HasPrefix(out, "standalone (not enrolled)\n") {
		t.Errorf("status: code %d, %q", code, out)
	}
	cancel()
	if code := <-done; code != 0 || !strings.Contains(errOut.String(), "running standalone") {
		t.Fatalf("up: code %d, %s", code, errOut.String())
	}
}
