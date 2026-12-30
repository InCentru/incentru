// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/control/controltest"
	"github.com/InCentru/incentru/internal/identity"
)

// enrolledDir is a state directory holding an enrolled identity, with a short path: a Unix socket
// path has a length limit.
func enrolledDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ic")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	inOrganisation(t, dir)
	return dir
}

// inOrganisation gives the state directory the identity of a computer that belongs to one.
func inOrganisation(t *testing.T, dir string) {
	t.Helper()
	store, err := identity.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	state, err := identity.New("https://cp.test", "agt_1")
	if err != nil {
		t.Fatal(err)
	}
	state.AgentID, state.Current.Chain = "agt_1", [][]byte{{1}}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
}

// serveStub serves s on dir's control socket until the test ends.
func serveStub(t *testing.T, dir string, s *stubRestorer) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	path := filepath.Join(dir, control.SocketFile)
	go control.Serve(ctx, path, s, slog.New(slog.NewTextHandler(io.Discard, nil)))
	controltest.Wait(t, path)
}

func TestAdmitHandsTheSetupKeyToTheRunningNode(t *testing.T) {
	dir := enrolledDir(t)
	env := map[string]string{"INCENTRU_STATE_DIR": dir}
	if code, _, errOut := invoke(t, env, "admit", "inc_KEY"); code != 1 || !strings.Contains(errOut, "not running") {
		t.Fatalf("no node: code %d, %q", code, errOut)
	}
	s := &stubRestorer{}
	serveStub(t, dir, s)

	code, out, errOut := invoke(t, env, "admit", "inc_KEY")
	if code != 0 || !strings.HasPrefix(out, "Admitted: ") || s.got != "inc_KEY" {
		t.Fatalf("argument: code %d, %q %q, node saw %q", code, out, errOut, s.got)
	}
	withStdin(t, "inc_STDIN\r\n")
	code, out, errOut = invoke(t, env, "admit")
	if code != 0 || !strings.HasPrefix(out, "Admitted: ") || s.got != "inc_STDIN" {
		t.Fatalf("stdin: code %d, %q %q, node saw %q", code, out, errOut, s.got)
	}
	s.admitErr = errors.New("this key is for another control plane")
	code, _, errOut = invoke(t, env, "admit", "inc_KEY")
	if code != 1 || errOut != "incentru admit: this key is for another control plane\n" {
		t.Fatalf("refused: code %d, %q", code, errOut)
	}
	if code, _, _ := invoke(t, env, "admit", "a", "b"); code != 2 {
		t.Fatalf("two arguments: code %d", code)
	}
}

func TestAdmitRefusesAnUnenrolledNode(t *testing.T) {
	dir, err := os.MkdirTemp("", "ic")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	s := &stubRestorer{}
	serveStub(t, dir, s)
	code, _, errOut := invoke(t, map[string]string{"INCENTRU_STATE_DIR": dir}, "admit", "inc_KEY")
	if code != 1 || !strings.Contains(errOut, "not enrolled") || s.got != "" {
		t.Fatalf("code %d, %q, node saw %q", code, errOut, s.got)
	}
}
