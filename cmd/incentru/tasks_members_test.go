// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A task makes a spreadsheet's people the only members of a group, in one change that can be undone.
func TestTaskSetsWhoIsInAGroup(t *testing.T) {
	r := exampleOrg(t)
	dir := filepath.Join(r.ops.directory, "tasks.d")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "exact.json"), []byte(`{"version": 2, "name": "Exact members",
	  "systems": {"dir": {"integration": "ldap"}},
	  "tables": [{"key": "staff", "label": "Staff", "id": "email", "columns": [{"key": "email", "label": "Email", "required": true}]}],
	  "steps": [
	    {"key": "all", "list": {"table": "staff", "do": "unique", "by": "email"}},
	    {"key": "set", "system": "dir", "action": "set_group_members", "input": {
	      "group_dn": {"always": "cn=engineering,ou=groups,dc=example,dc=org"},
	      "members": {"from": {"step": "all", "value": "items.email", "take": "all"}}}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	members := func() string {
		var names []string
		for _, row := range scriptResultRows(r, scriptRead{System: "staff-directory", Action: "list_group_members",
			Input: map[string]any{"group_dn": "cn=engineering,ou=groups,dc=example,dc=org"}, scriptTable: scriptTable{Columns: []string{"Login"}}}) {
			names = append(names, row[0])
		}
		slices.Sort(names)
		return strings.Join(names, " ")
	}
	before := members()
	rows := filepath.Join(t.TempDir(), "staff.csv")
	if err := os.WriteFile(rows, []byte("email\nhana.sato@example.org\npriya.nair@example.org\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := invoke(t, r.env, "tasks", "run", "own:exact", "--rows", rows, "--yes"); code != 0 {
		t.Fatalf("run: %d %s%s", code, out, errOut)
	}
	if got := members(); got != "hana.sato priya.nair" {
		t.Errorf("after: %s", got)
	}
	runs, err := r.ops.TaskRuns(context.Background())
	if err != nil || len(runs) == 0 {
		t.Fatal(err)
	}
	if code, out, errOut := invoke(t, r.env, "tasks", "undo", runs[0].ID); code != 0 {
		t.Fatalf("undo: %d %s%s", code, out, errOut)
	}
	if got := members(); got != before {
		t.Errorf("after the undo: %s, before: %s", got, before)
	}
}
