// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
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

func TestClientConnectionDetailTestCountsAndDraft(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "demo", Connector: "echo",
		Secrets: map[string]string{"prefix": "s3cret-value:"}}); err != nil {
		t.Fatal(err)
	}
	d, err := ops.Connection(ctx, "demo")
	if err != nil || len(d.Actions) != 1 || d.Actions[0] != (client.ActionView{Key: "echo", Kind: "read"}) || d.LastTest != nil {
		t.Fatalf("detail: %+v %v", d, err)
	}
	if len(d.Fields) != 1 || !d.Fields[0].Set || !d.Fields[0].Secret {
		t.Fatalf("fields: %+v", d.Fields)
	}
	r, err := ops.TestConnection(ctx, "demo")
	if err != nil || !r.Works || len(r.Counts) != 2 || r.Counts[0] != (client.Count{Label: "entities", N: 1}) ||
		r.Counts[1] != (client.Count{Label: "fields", N: 1}) {
		t.Fatalf("test: %+v %v", r, err)
	}
	if d, _ := ops.Connection(ctx, "demo"); d.LastTest == nil || !d.LastTest.Works {
		t.Fatalf("last test: %+v", d.LastTest)
	}

	path := filepath.Join(ops.directory, "local.json")
	before, _ := os.ReadFile(path)
	r, err = ops.TestDraft(ctx, client.ConnectionEdit{Name: "draft", Connector: "echo", Secrets: map[string]string{"prefix": "other:"}})
	if err != nil || !r.Works {
		t.Fatalf("draft: %+v %v", r, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("testing a draft changed local.json")
	}
}

func TestClientMaskingPreview(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	for _, level := range []string{"layout", "masked", "real"} {
		p, err := ops.MaskingPreview(ctx, client.MaskingEdit{Level: level, Plain: []string{"department"}})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(p.Masked)
		if strings.Contains(string(raw), "example-password") {
			t.Fatalf("%s: the password reached the preview: %s", level, raw)
		}
		if level == "masked" && (strings.Contains(string(raw), "Ada Example") || strings.Contains(string(raw), "ada@example.org") ||
			p.Masked["department"] != "Finance") {
			t.Fatalf("masked: %s", raw)
		}
	}
	if _, err := os.Stat(filepath.Join(ops.directory, "local.json")); err == nil {
		raw, _ := os.ReadFile(filepath.Join(ops.directory, "local.json"))
		if strings.Contains(string(raw), "masking") {
			t.Fatal("the preview saved masking settings")
		}
	}
}
