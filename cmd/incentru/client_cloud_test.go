// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/roster"
)

func TestClientLeavesTheOrganisation(t *testing.T) {
	ops, _ := enrolledOps(t)
	ctx := context.Background()
	if _, err := ops.SetNodeSystems(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.ChooseImports(ctx, []client.ImportChoice{{Name: "demo", Import: true}}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{roster.FileName, locks.AddedFile} {
		if err := os.WriteFile(filepath.Join(ops.directory, f), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lstore, err := local.Open(ops.directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveWorkflows(ops.directory, lstore, "https://cp.example.org/api", "inc_pat_left"); err != nil {
		t.Fatal(err)
	}
	_, err = ops.Leave(ctx, "someone-else")
	wantProblem(t, err, http.StatusBadRequest)

	v, err := ops.Leave(ctx, "node")
	if err != nil || v.Enrolled {
		t.Fatalf("left: %+v %v", v, err)
	}
	for _, f := range append([]string{"identity.json"}, joinedFiles...) {
		if _, err := os.Stat(filepath.Join(ops.directory, f)); !os.IsNotExist(err) {
			t.Errorf("%s is still there", f)
		}
	}
	if data, err := lstore.Load(); err != nil || data.Settings.Workflows != nil || data.Settings.TellSystems != nil {
		t.Fatalf("organisation settings outlived the membership: %v", err)
	}
	list, err := ops.Connections(ctx)
	if err != nil || len(list) != 1 || list[0].Import != "" {
		t.Fatalf("connections: %+v %v", list, err)
	}
	if r, err := ops.TestConnection(ctx, "demo"); err != nil || !r.Works {
		t.Fatalf("test: %+v %v", r, err)
	}
	_, err = ops.Leave(ctx, "node")
	wantProblem(t, err, http.StatusConflict)
}

func TestClientKeepsANodeConnectedOnlyWhenEnrolled(t *testing.T) {
	ops := testOps(t, nil)
	ops.explicitDir = false
	_, err := ops.SetNode(context.Background(), true)
	wantProblem(t, err, http.StatusConflict)
	if _, err := identity.Open(ops.directory); err != nil {
		t.Fatal(err)
	}
	_, err = ops.Preflight(context.Background(), "", "")
	wantProblem(t, err, http.StatusBadRequest)
	_, err = ops.Trust(context.Background(), "abc")
	wantProblem(t, err, http.StatusBadRequest)
}
