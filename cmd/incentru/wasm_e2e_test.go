// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/wasmtest"
)

// The WebAssembly test installs the sample connectors in examples/wasm the way a developer does
// (incentru integrations install --dev), starts the demo, and drives them through `incentru mcp`
// with approve_changes on: what the AI sees is masked, a change waits for the person, and the
// activity record keeps both. The Go sample is built here; the Rust sample runs when
// INCENTRU_RUST_SAMPLE names a directory that holds it built.

// sampleDir copies the sample module in src, with code as its connector.wasm, to a new directory.
func sampleDir(t *testing.T, src string, code []byte) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"connector.json", "logo.svg"} {
		raw, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, name), raw)
	}
	writeFile(t, filepath.Join(dir, "connector.wasm"), code)
	return dir
}

func TestWasmSamplesEndToEnd(t *testing.T) {
	goSample := filepath.Join("..", "..", "examples", "wasm", "go-helpdesk")
	samples := map[string]string{"demo-helpdesk-go": sampleDir(t, goSample, wasmtest.Build(t, goSample, true))}
	if dir := os.Getenv("INCENTRU_RUST_SAMPLE"); dir != "" {
		samples["demo-helpdesk-rust"] = dir
	}
	env := standaloneEnv(t)
	for _, dir := range samples {
		if code, out, errOut := invoke(t, env, "integrations", "install", "--dev", dir); code != 0 || !strings.Contains(out, "not verified") {
			t.Fatalf("install %s: %d %s%s", dir, code, out, errOut)
		}
	}
	if code, out, _ := invoke(t, env, "connector", "list"); !strings.Contains(out, "example_helpdesk_go") || !strings.Contains(out, "(not verified)") {
		t.Fatalf("connector list: %d %s", code, out)
	}

	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var mu sync.Mutex
	var lines []string
	if _, err := startDemo(ctx, store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, nil, func(line string) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, line)
	}); err != nil {
		t.Fatal(err)
	}
	for name := range samples {
		// Reading tickets, which outside people write, holds every later change for approval on its
		// own; this test is about approve_changes.
		if code, out, errOut := invoke(t, env, "connection", "set", name, "--outside-content=false"); code != 0 {
			t.Fatalf("connection set %s: %s%s", name, out, errOut)
		}
	}
	env["INCENTRU_APPROVE_CHANGES"] = "true"
	r := approvalRigFor(t, env, func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(lines, "\n")
	})
	ai := r.mcp()

	a := ai.call("read_demo-helpdesk-go__list_tickets", map[string]any{"input": map[string]any{"status": "open"}})
	ran(t, a)
	if !strings.Contains(a.text, "subject") || strings.Contains(a.text, "@example.org") {
		t.Fatalf("list_tickets shows the requesters' addresses: %s", a.text)
	}

	create := map[string]any{"input": map[string]any{"subject": "Printer on the second floor is jammed",
		"requester_email": "sam.taylor@example.org"}}
	dry := map[string]any{"dry_run": true, "input": create["input"]}
	if a := ai.call("demo-helpdesk-go__create_ticket", dry); a.isErr || !strings.Contains(a.text, "dry_run") {
		t.Fatalf("a dry run: %s", a.text)
	}
	r.wantWrites(0)
	id := held(t, ai.call("demo-helpdesk-go__create_ticket", create))
	r.wantWrites(0)
	r.approve(id)
	ran(t, ai.call("demo-helpdesk-go__create_ticket", create))
	r.wantWrites(1)

	if _, ok := samples["demo-helpdesk-rust"]; ok {
		ran(t, ai.call("read_demo-helpdesk-rust__search_articles", map[string]any{"input": map[string]any{"search": "sign-in"}}))
		closeTicket := map[string]any{"input": map[string]any{"id": 2, "note": "Access granted"}}
		id := held(t, ai.call("demo-helpdesk-rust__close_ticket", closeTicket))
		r.approve(id)
		ran(t, ai.call("demo-helpdesk-rust__close_ticket", closeTicket))
		r.wantWrites(2)
	}
	ai.close()

	entries, err := activity.Read(r.dir, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var dryRun, done bool
	for _, e := range entries {
		if e.Connection == "demo-helpdesk-go" && e.Action == "create_ticket" {
			dryRun = dryRun || e.DryRun
			done = done || (e.OK && !e.DryRun && e.Change)
		}
	}
	if !dryRun || !done {
		t.Fatalf("the activity record has the dry run %v and the change %v", dryRun, done)
	}
}
