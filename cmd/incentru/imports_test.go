// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
)

// enrolledOps is a Client on a node enrolled in org_1, keeping one local connection "demo".
func enrolledOps(t *testing.T) (*nodeOps, map[string]string) {
	t.Helper()
	env := standaloneEnv(t)
	getenv := func(k string) string { return env[k] }
	ops := &nodeOps{directory: stateDir("", getenv), explicitDir: true, getenv: getenv, log: quietLog()}
	if _, err := ops.SaveConnection(context.Background(), client.ConnectionEdit{New: true, Name: "demo",
		Connector: "echo", Secrets: map[string]string{"prefix": "s3cret:"}}); err != nil {
		t.Fatal(err)
	}
	store, err := identity.Open(ops.directory)
	if err != nil {
		t.Fatal(err)
	}
	state, err := identity.New("https://server.example", "node")
	if err != nil {
		t.Fatal(err)
	}
	state.Current.Chain = [][]byte{{1}}
	state.AgentID, state.OrgID, state.ImportDefault = "agt_1", "org_1", true
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	return ops, env
}

// The owner chooses a connection; once the organisation answers it is imported, and the local
// copy can no longer be changed.
func TestClientChoosesImportsAndRefusesEditingAnImportedOne(t *testing.T) {
	ops, env := enrolledOps(t)
	ctx := context.Background()
	if v, err := ops.Overview(ctx); err != nil || v.ImportsUndecided != 1 || !v.ImportDefault {
		t.Fatalf("overview: %+v %v", v, err)
	}
	list, err := ops.ChooseImports(ctx, []client.ImportChoice{{Name: "demo", Import: true, Personal: true}})
	if err != nil || len(list) != 1 || list[0].Import != local.ImportPending || !list[0].Personal {
		t.Fatalf("choose: %+v %v", list, err)
	}
	_, err = ops.ChooseImports(ctx, []client.ImportChoice{{Name: "nope", Import: true}})
	wantProblem(t, err, http.StatusNotFound)

	_, data, _ := ops.open()
	if err := local.SaveImports(ops.directory, local.Imports{OrgID: "org_1", Done: map[string]local.ImportOutcome{
		data.Connections[0].ID: {ConnectionID: "42", Name: "demo-2", At: time.Now()},
	}}); err != nil {
		t.Fatal(err)
	}
	list, err = ops.Connections(ctx)
	if err != nil || list[0].Import != local.ImportImported || list[0].ImportedAs != "demo-2" {
		t.Fatalf("connections: %+v %v", list, err)
	}
	_, err = ops.SaveConnection(ctx, client.ConnectionEdit{Name: "demo", Set: map[string]any{"note": "x"}})
	wantProblem(t, err, http.StatusConflict)
	_, err = ops.ChooseImports(ctx, []client.ImportChoice{{Name: "demo", Import: true}})
	wantProblem(t, err, http.StatusConflict)

	if code, _, errOut := invoke(t, env, "connection", "set", "demo", "--set", "note=x"); code != 1 ||
		!strings.Contains(errOut, "imported to the organisation as demo-2") {
		t.Fatalf("set: code %d, %q", code, errOut)
	}
	if code, out, _ := invoke(t, env, "connection", "list"); code != 0 || !strings.Contains(out, "imported as demo-2") {
		t.Fatalf("list: code %d, %q", code, out)
	}
}

func TestConnectionImportChoosesAll(t *testing.T) {
	ops, env := enrolledOps(t)
	if code, out, errOut := invoke(t, env, "connection", "import", "--all", "--personal=false"); code != 0 ||
		!strings.Contains(out, "chosen to import: demo") {
		t.Fatalf("import: code %d, %q %q", code, out, errOut)
	}
	_, data, err := ops.open()
	if c := data.Connections[0]; err != nil || c.Import == nil || !c.Import.Import || c.Import.Personal ||
		c.Import.OrgID != "org_1" {
		t.Fatalf("choice: %+v %v", c.Import, err)
	}
	if code, out, _ := invoke(t, env, "status"); code != 0 || !strings.Contains(out, "1 pending") {
		t.Fatalf("status: code %d, %q", code, out)
	}
}
