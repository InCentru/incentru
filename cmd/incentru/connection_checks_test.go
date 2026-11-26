// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"testing"
)

func TestFormatChecksListsEachCheckAndWhatWasFound(t *testing.T) {
	out := map[string]any{"ok": true,
		"checks": []any{
			map[string]any{"key": "reach", "ok": true, "title": "Reached the directory", "detail": "dc01.corp.example"},
			map[string]any{"key": "allow.password", "ok": false, "title": "Can't reset passwords", "fix": "Ask the administrator."},
			map[string]any{"key": "allow.groups", "ok": nil, "title": "Couldn't tell about groups"},
		},
		"counts":        map[string]any{"folders": 12, "groups": float64(38), "people": float64(10000)},
		"counts_capped": []any{"people"},
	}
	var b bytes.Buffer
	if !formatChecks(&b, out) {
		t.Fatal("checks were not recognised")
	}
	want := "  ok   Reached the directory\n       dc01.corp.example\n" +
		"  no   Can't reset passwords\n       fix: Ask the administrator.\n" +
		"  ?    Couldn't tell about groups\n" +
		"found: 10000+ people, 38 groups, 12 folders\n"
	if b.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", b.String(), want)
	}
	if formatChecks(&b, map[string]any{"ok": true}) {
		t.Fatal("an output without checks must not be formatted")
	}
}
