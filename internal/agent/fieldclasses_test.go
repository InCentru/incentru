// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// classified is a directory whose schema marks "pin" as secret.
type classified struct{ reads *int }

func (classified) Manifest() connector.Manifest {
	return connector.Manifest{Key: "vault", Version: "1", Actions: []connector.Action{{Key: "read", ReadOnly: true}},
		Classes: map[string]string{"badge": "identifier"}}
}

func (classified) Invoke(context.Context, connector.Call) (map[string]any, error) {
	return map[string]any{"pin": "4711", "badge": "B-1"}, nil
}

func (c classified) FieldClasses(context.Context, map[string]any) (map[string]connector.FieldClass, error) {
	*c.reads++
	return map[string]connector.FieldClass{"pin": {Class: "credential", Why: "the directory marks it confidential"}}, nil
}

func readTask(dry bool) *agentv2.Task {
	return &agentv2.Task{TaskId: "r", DryRun: dry, Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
		Connector: "vault", Action: "read", Connection: &agentv2.Connection{Id: "x", ConfigJson: []byte(`{}`)}}}}
}

func TestSchemaClassesAreLearnedOnUse(t *testing.T) {
	dir := t.TempDir()
	reads := 0
	a := New(Config{Registry: connector.NewRegistry(classified{&reads}), FieldClassesDir: dir})
	if r := a.RunLocal(context.Background(), readTask(true)); r.GetFailed() != nil {
		t.Fatal(r.GetFailed())
	}
	if reads != 0 {
		t.Fatal("a dry run read the schema")
	}
	if got := a.Masking().Rule("pin", "x"); got == masking.Never {
		t.Fatal("pin is never sent before the schema was read")
	}
	if r := a.RunLocal(context.Background(), readTask(false)); r.GetFailed() != nil {
		t.Fatal(r.GetFailed())
	}
	if got := a.Masking().Rule("pin", "x"); got != masking.Never {
		t.Fatalf("pin: %s", got)
	}
	if got := a.Masking().Rule("pin", "y"); got == masking.Never {
		t.Fatal("pin is never sent on another connection")
	}
	if c := a.Masking().Class("badge", "x"); c.Class != masking.Identifier || c.Source != masking.SourceConnector {
		t.Fatalf("badge: %+v", c)
	}
	a.RunLocal(context.Background(), readTask(false))
	if reads != 1 {
		t.Fatalf("the schema was read %d times", reads)
	}
	saved, err := LoadFieldClasses(dir)
	if err != nil || saved["x"].Schema["pin"].Class != "credential" || saved["x"].Connector != "vault" {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	// A new agent on the same directory knows it before any task.
	b := New(Config{Registry: connector.NewRegistry(classified{&reads}), FieldClassesDir: dir})
	if got := b.Masking().Rule("pin", "x"); got != masking.Never {
		t.Fatalf("reloaded pin: %s", got)
	}
}

func TestDeclaredFieldClasses(t *testing.T) {
	a := New(Config{Registry: connector.Builtin()})
	a.DeclareFieldClasses("h", "http", map[string]connector.FieldClass{"api_secret_value": {Class: "credential"}, "recovery": {Class: "credential", Why: "writeOnly"}})
	if got := a.Masking().Rule("recovery", "h"); got != masking.Never {
		t.Fatalf("recovery: %s", got)
	}
}
