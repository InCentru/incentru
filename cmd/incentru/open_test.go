// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/client"
)

// clientSetups counts the times `setup --write` set the background Client up.
var clientSetups int

// Tests start no background process and use no service manager.
func init() {
	clientSetup = func(string, bool, io.Writer, io.Writer) { clientSetups++ }
	spawnClient = func(string) error { return errors.New("tests start no Client") }
	spawnHelper = func(string, ...string) error { return errors.New("tests start no process") }
	systemService = func() (bool, bool) { return false, false }
	userService = func(io.Writer) background.System {
		return background.System{GOOS: "none", Run: func(string, ...string) error { return errors.New("no service manager in tests") }}
	}
}

// runningClient starts a Client on a free port for dir and records it as `incentru client` does.
func runningClient(t *testing.T, dir string) *client.Server {
	t.Helper()
	getenv := func(n string) string { return map[string]string{"INCENTRU_STATE_DIR": dir}[n] }
	ops := &nodeOps{directory: dir, explicitDir: true, getenv: getenv, log: quietLog()}
	return startClient(t, client.Config{Ops: ops, StateDir: dir})
}

// startClient starts the Client cfg describes and records it in its state folder.
func startClient(t *testing.T, cfg client.Config) *client.Server {
	t.Helper()
	dir := cfg.StateDir
	s, err := client.Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.WriteClient(dir, s.Port(), s.Key()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return s
}

func TestIncentruAloneOpensTheRunningClient(t *testing.T) {
	dir := t.TempDir()
	s := runningClient(t, dir)
	env := map[string]string{"INCENTRU_STATE_DIR": dir}
	code, out, errOut := invoke(t, env)
	prefix := fmt.Sprintf("http://127.0.0.1:%d/#t=", s.Port())
	if code != 0 || !strings.Contains(out, prefix) || strings.Contains(out, s.URL()) {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if !strings.Contains(out, fmt.Sprintf("ssh -L %d:127.0.0.1:%d", s.Port(), s.Port())) {
		t.Fatalf("no way in from another machine: %q", out)
	}
	code, out, _ = invoke(t, env, "client", "--no-browser")
	if code != 0 || !strings.Contains(out, "already running") || !strings.Contains(out, prefix) {
		t.Fatalf("client: code %d, stdout %q", code, out)
	}
	if code, out, _ := invoke(t, env, "client", "--background"); code != 0 || out != "" {
		t.Fatalf("a second background Client: code %d, stdout %q", code, out)
	}
}

func TestIncentruAloneStartsTheClient(t *testing.T) {
	code, _, errOut := invoke(t, map[string]string{"INCENTRU_STATE_DIR": t.TempDir(), "DISPLAY": ":0"})
	if code != 1 || !strings.Contains(errOut, "tests start no Client") {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
}

func TestIncentruAloneWithNoScreenExplainsTheServer(t *testing.T) {
	code, out, errOut := invoke(t, map[string]string{"INCENTRU_STATE_DIR": t.TempDir(), "SSH_CONNECTION": "192.0.2.1 22"})
	if code != 0 || !strings.Contains(out, "incentru server") || errOut != "" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if !strings.Contains(headlessText(false), "incentru server install") ||
		!strings.Contains(headlessText(true), asAdmin("incentru server status")) {
		t.Fatal("the text does not say what to run next")
	}
	if hasDesktop("linux", func(k string) string { return map[string]string{"SSH_TTY": "/dev/pts/0"}[k] }) ||
		!hasDesktop("linux", func(k string) string { return map[string]string{"WAYLAND_DISPLAY": "wayland-0"}[k] }) {
		t.Fatal("hasDesktop is wrong")
	}
}

func TestInstallNeedsTheDefaultStateDirectory(t *testing.T) {
	code, _, errOut := invoke(t, map[string]string{"INCENTRU_STATE_DIR": t.TempDir()}, "client", "--install")
	if code != 2 || !strings.Contains(errOut, "default state directory") {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
}
