// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"os"
	"slices"
	"testing"

	"github.com/InCentru/incentru/internal/client"
)

func lockView(t *testing.T, v client.LocksView, name string) client.LockView {
	t.Helper()
	for _, l := range v.Locks {
		if l.Name == name {
			return l
		}
	}
	t.Fatalf("no lock %s", name)
	return client.LockView{}
}

func TestClientUserLocksOnlyAdd(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	if err := os.WriteFile(ops.getenv("INCENTRU_LOCKS_FILE"), []byte(`{"read_only":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// The machine's read-only lock holds although the user's own locks leave it out.
	v, err := ops.SetLocks(ctx, client.UserLocks{ApproveUpdates: true, ApproveChanges: true})
	if err != nil {
		t.Fatal(err)
	}
	ro := lockView(t, v, "read_only")
	if ro.Value != "on" || !slices.Equal(ro.Sources, []string{"this computer"}) || ro.Fixed == "" {
		t.Fatalf("read_only: %+v", ro)
	}
	if au := lockView(t, v, "approve_updates"); au.Value != "on" || !slices.Equal(au.Sources, []string{"you"}) || au.Fixed != "" {
		t.Fatalf("approve_updates: %+v", au)
	}
	if ac := lockView(t, v, "approve_changes"); ac.Value != "on" || !slices.Equal(ac.Sources, []string{"you"}) || ac.Fixed != "" {
		t.Fatalf("approve_changes: %+v", ac)
	}
	inForce, err := ownerLocks("", ops.directory, ops.getenv)
	if err != nil || !inForce.ReadOnly || !inForce.ApproveUpdates || !inForce.ApproveChanges {
		t.Fatalf("in force: %+v %v", inForce, err)
	}
	// A value no lock file may hold is refused.
	_, err = ops.SetLocks(ctx, client.UserLocks{OrgKey: "loose"})
	wantProblem(t, err, http.StatusBadRequest)
}

func TestClientUserReadOnlyLockKeepsChangesOut(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "api", Connector: "http",
		Set: map[string]any{"base_url": "https://api.example.com"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.SetLocks(ctx, client.UserLocks{ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	d, err := ops.Connection(ctx, "api")
	if err != nil || len(d.Actions) != 2 || d.Actions[1].Kind != "change" || !d.Actions[1].Locked {
		t.Fatalf("detail: %+v %v", d.Actions, err)
	}
	// With no locks of the user's own, the file goes.
	if _, err := ops.SetLocks(ctx, client.UserLocks{}); err != nil {
		t.Fatal(err)
	}
	if d, _ := ops.Connection(ctx, "api"); d.Actions[1].Locked {
		t.Fatal("still locked")
	}
}

func TestUserLocksFileRefusesAdministratorLocks(t *testing.T) {
	ops := testOps(t, nil)
	if err := os.MkdirAll(ops.directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ops.directory+"/user-locks.json", []byte(`{"pinned_version":"0.0.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ownerLocks("", ops.directory, ops.getenv); err == nil {
		t.Fatal("a pinned version in the user's locks was accepted")
	}
}
