// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/identity"
)

func testOps(t *testing.T, extra map[string]string) *nodeOps {
	env := standaloneEnv(t)
	for k, v := range extra {
		env[k] = v
	}
	getenv := func(k string) string { return env[k] }
	return &nodeOps{directory: stateDir("", getenv), explicitDir: true, getenv: getenv, log: quietLog()}
}

func wantProblem(t *testing.T, err error, status int) {
	t.Helper()
	var p *client.Problem
	if !errors.As(err, &p) || p.Status != status {
		t.Fatalf("want a %d problem, got %v", status, err)
	}
}

func TestClientKeepsAConnectionWithASealedSecret(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	_, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "demo", Connector: "echo",
		Set: map[string]any{"note": "kept"}, Secrets: map[string]string{"prefix": "s3cret-value:"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(ops.directory, "local.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cret-value") {
		t.Fatal("local.json holds the secret in plain")
	}
	list, err := ops.Connections(ctx)
	if err != nil || len(list) != 1 || list[0].Config["prefix"] != "(secret)" || list[0].Config["note"] != "kept" {
		t.Fatalf("connections: %+v %v", list, err)
	}
	if r, err := ops.TestConnection(ctx, "demo"); err != nil || !r.Works {
		t.Fatalf("test: %+v %v", r, err)
	}
	_, err = ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "demo", Connector: "echo"})
	wantProblem(t, err, http.StatusConflict)
	_, err = ops.SaveConnection(ctx, client.ConnectionEdit{Name: "demo", Set: map[string]any{"password": "x"}})
	wantProblem(t, err, http.StatusBadRequest)
	if err := ops.RemoveConnection(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, ops.RemoveConnection(ctx, "demo"), http.StatusNotFound)
}

func TestClientMaskingKeepsTheFloor(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_MASKING_FLOOR": "masked"}), context.Background()
	_, err := ops.SetMasking(ctx, client.MaskingEdit{Level: "real"})
	wantProblem(t, err, http.StatusForbidden)
	v, err := ops.SetMasking(ctx, client.MaskingEdit{Level: "layout", Plain: []string{" Country "},
		Exceptions: []client.Exception{{Field: "email", Rule: "standin"}}})
	if err != nil || v.Level != "layout" || v.Floor != "masked" || v.Plain[0] != "country" || len(v.Exceptions) != 1 {
		t.Fatalf("masking: %+v %v", v, err)
	}
}

func TestClientMCPConfig(t *testing.T) {
	ops := testOps(t, nil)
	c, err := ops.MCPConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bin, _ := os.Executable()
	bin, _ = filepath.EvalSymlinks(bin)
	if len(c.Tools) < 7 || c.Instructions == "" || !filepath.IsAbs(bin) {
		t.Fatalf("config: %+v", c)
	}
	for _, x := range c.Tools {
		if !strings.Contains(x.Snippet, bin) || !strings.Contains(x.Snippet, "--state-dir") {
			t.Errorf("%s snippet: %s", x.ID, x.Snippet)
		}
	}
}

func TestClientJoinRefusesAnEnrolledNode(t *testing.T) {
	ops := testOps(t, nil)
	store, err := identity.Open(ops.directory)
	if err != nil {
		t.Fatal(err)
	}
	state, err := identity.New("https://server.example", "node")
	if err != nil {
		t.Fatal(err)
	}
	state.Current.Chain = [][]byte{{1}}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	_, err = ops.Join(context.Background(), "a-setup-key", "")
	wantProblem(t, err, http.StatusConflict)
	if v, err := ops.Overview(context.Background()); err != nil || !v.Enrolled {
		t.Fatalf("overview: %+v %v", v, err)
	}
}
