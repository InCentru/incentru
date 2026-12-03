// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/identity"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

type stubRestorer struct {
	got      string
	admitErr error
}

func (s *stubRestorer) RestoreOrgKey(kit []byte) (string, error) {
	s.got = string(kit)
	return "k1", nil
}

func (s *stubRestorer) Trust(fp string) (string, error) {
	s.got = fp
	return "6e75-6362-9896-b556", nil
}

func (s *stubRestorer) OpenRunData(map[string]*agentv2.SealedData) (map[string][]byte, error) {
	return nil, nil
}

func (s *stubRestorer) SealRunData(map[string][]byte) (map[string]*agentv2.SealedData, error) {
	return nil, nil
}

func (s *stubRestorer) Admit(key []byte) error {
	s.got = string(key)
	return s.admitErr
}

func TestRecoverHandsTheKitToTheRunningNode(t *testing.T) {
	dir, err := os.MkdirTemp("", "ic") // short: a Unix socket path has a length limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	env := map[string]string{"INCENTRU_STATE_DIR": dir}

	withStdin(t, "KIT-TEXT\n")
	if code, _, errOut := invoke(t, env, "recover"); code != 1 || !strings.Contains(errOut, "not enrolled") {
		t.Fatalf("not enrolled: code %d, %q", code, errOut)
	}
	if code, _, _ := invoke(t, env, "recover", "KIT-TEXT"); code != 2 {
		t.Fatal("took the kit from an argument")
	}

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
	withStdin(t, "KIT-TEXT\n")
	if code, _, errOut := invoke(t, env, "recover"); code != 1 || !strings.Contains(errOut, "not running") {
		t.Fatalf("no node: code %d, %q", code, errOut)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &stubRestorer{}
	path := filepath.Join(dir, control.SocketFile)
	go control.Serve(ctx, path, s, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for range 100 {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	withStdin(t, "KIT-TEXT\n")
	code, out, errOut := invoke(t, env, "recover")
	if code != 0 || !strings.Contains(out, "key id k1") || s.got != "KIT-TEXT" {
		t.Fatalf("code %d, %q %q, node saw %q", code, out, errOut, s.got)
	}
}

// The Client hands the kit to the running node through the same control socket.
func TestClientRecoverReachesTheRunningNode(t *testing.T) {
	dir, err := os.MkdirTemp("", "ic") // short: a Unix socket path has a length limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &stubRestorer{}
	path := filepath.Join(dir, control.SocketFile)
	go control.Serve(ctx, path, s, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for range 100 {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	ops := &nodeOps{directory: dir, log: quietLog()}
	if keyID, err := ops.Recover(ctx, []byte("KIT-TEXT")); err != nil || keyID != "k1" || s.got != "KIT-TEXT" {
		t.Fatalf("recover: %q %v, node saw %q", keyID, err, s.got)
	}
}
