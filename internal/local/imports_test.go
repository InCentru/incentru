// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package local

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestImportStatus(t *testing.T) {
	t0 := time.Now()
	choice := func(org string, imp bool, at time.Time) *ImportChoice {
		return &ImportChoice{OrgID: org, Import: imp, At: at}
	}
	answers := Imports{OrgID: "org_1", Done: map[string]ImportOutcome{
		"a": {ConnectionID: "42", Name: "a"},
		"r": {Problem: "taken", At: t0},
	}}
	for _, tc := range []struct {
		c    Connection
		org  string
		want string
	}{
		{Connection{ID: "x", Import: choice("org_1", true, t0)}, "", ""},
		{Connection{ID: "a"}, "org_1", ImportImported},
		{Connection{ID: "x"}, "org_1", ImportUndecided},
		{Connection{ID: "x", Import: choice("org_2", true, t0)}, "org_1", ImportUndecided},
		{Connection{ID: "x", Import: choice("org_1", false, t0)}, "org_1", ImportDeclined},
		{Connection{ID: "r", Import: choice("org_1", true, t0.Add(-time.Minute))}, "org_1", ImportRefused},
		{Connection{ID: "r", Import: choice("org_1", true, t0.Add(time.Minute))}, "org_1", ImportPending},
		{Connection{ID: "a", Import: choice("org_2", true, t0)}, "org_2", ImportPending},
	} {
		if got, _ := ImportStatus(tc.c, answers, tc.org); got != tc.want {
			t.Errorf("%s in %q: %q, want %q", tc.c.ID, tc.org, got, tc.want)
		}
	}
}

func TestImportsRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if im, err := LoadImports(dir); err != nil || len(im.Done) != 0 {
		t.Fatalf("empty: %+v %v", im, err)
	}
	want := Imports{OrgID: "org_1", Done: map[string]ImportOutcome{"a": {ConnectionID: "42", Name: "a"}}}
	if err := SaveImports(dir, want); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadImports(dir); err != nil || got.OrgID != "org_1" || got.Done["a"].ConnectionID != "42" {
		t.Fatalf("loaded %+v %v", got, err)
	}
}
