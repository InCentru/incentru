// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/demo"
)

func TestLDAPRestoreReplacesOnlyChangedAttributes(t *testing.T) {
	const dn = "cn=team," + base
	_, conn := serve(t, func(d *demo.Directory) {
		d.Add(dn, "objectClass", "groupOfNames", "cn", "team", "member", "a", "member", "b",
			"description", "old", "owner", "c", "authPassword", "private")
	})
	change := invoke(t, conn, "modify", map[string]any{"dn": dn, "changes": map[string]any{
		"member":       map[string]any{"op": "replace", "values": []any{"b", "c"}},
		"description":  map[string]any{"op": "delete"},
		"owner":        map[string]any{"op": "delete", "values": []any{"c"}},
		"info":         map[string]any{"op": "add", "values": []any{"new"}},
		"userPassword": map[string]any{"op": "replace", "values": []any{"new-password"}},
	}})
	if s := strings.ToLower(fmt.Sprint(change)); strings.Contains(s, "password") || strings.Contains(s, "private") {
		t.Fatalf("credential in output: %v", change)
	}
	if now := entryOf(t, conn, dn); now["info"] != "new" || now["description"] != nil {
		t.Fatal(now)
	}
	// A directory can return the same members in another order.
	invoke(t, conn, "modify", map[string]any{"dn": dn, "changes": map[string]any{
		"member": map[string]any{"op": "replace", "values": []any{"c", "b"}},
	}})
	invoke(t, conn, "restore", map[string]any{"dn": dn, "before": change["before"], "if_unchanged": change["after"]})
	got := entryOf(t, conn, dn)
	if !reflect.DeepEqual(got["member"], []any{"a", "b"}) || got["description"] != "old" || got["info"] != nil ||
		got["owner"] != "c" || got["cn"] != "team" {
		t.Fatalf("after restore: %v", got)
	}
}

func TestLDAPRestoreRefusesLaterChanges(t *testing.T) {
	conn := people(t, false)
	set := func(changes map[string]any) map[string]any {
		return invoke(t, conn, "modify", map[string]any{"dn": annDN, "changes": changes})
	}
	out := set(map[string]any{"title": map[string]any{"op": "replace", "values": []any{"Manager"}}})
	set(map[string]any{
		"mail":        map[string]any{"op": "delete"},
		"description": map[string]any{"op": "replace", "values": []any{"private note"}},
		"info":        map[string]any{"op": "add", "values": []any{"new"}},
	})
	in := map[string]any{"dn": annDN, "before": out["before"], "if_unchanged": out["after"]}
	_, err := direct().Invoke(t.Context(), connector.Call{Action: "restore", Input: in, Connection: conn})
	if err == nil || !strings.Contains(err.Error(), "description, info, mail") || strings.Contains(err.Error(), "private") {
		t.Fatalf("undo: %v", err)
	}
	if got := entryOf(t, conn, annDN); got["title"] != "Manager" || got["description"] != "private note" {
		t.Fatalf("overwrote a later change: %v", got)
	}
	invoke(t, conn, "delete", map[string]any{"dn": annDN})
	if _, err := direct().Invoke(t.Context(), connector.Call{Action: "restore", Input: in, Connection: conn}); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("undo after deletion: %v", err)
	}
}

func TestLDAPRestoreAfterASignIn(t *testing.T) {
	conn := people(t, false)
	set := func(name, value string) map[string]any {
		return invoke(t, conn, "modify", map[string]any{"dn": annDN, "changes": map[string]any{
			name: map[string]any{"op": "replace", "values": []any{value}}}})
	}
	out := set("description", "New")
	// Active Directory keeps these on the account.
	set("lastLogon", "134431328671794320")
	set("logonCount", "7")
	invoke(t, conn, "restore", map[string]any{"dn": annDN, "before": out["before"], "if_unchanged": out["after"]})
	if got := entryOf(t, conn, annDN); got["description"] == "New" || got["logonCount"] != "7" {
		t.Fatalf("after restore: %v", got)
	}
}

func TestLDAPPasswordChangeHasNoUndo(t *testing.T) {
	conn := people(t, false)
	out := invoke(t, conn, "modify", map[string]any{"dn": annDN, "changes": map[string]any{
		"userPassword": map[string]any{"op": "replace", "values": []any{"new-password"}},
	}})
	if out["before"] != nil || out["after"] != nil {
		t.Fatalf("password undo: %v", out)
	}
}
