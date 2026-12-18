// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
)

func TestAGroupInputBindsToAnIndexedGroup(t *testing.T) {
	snap := &index.Snapshot{Conn: "c1", ConnName: "Directory", Groups: []index.Group{
		{ID: "g-sales", Name: "Sales", Email: "sales@example.org", URL: "https://example.org/g/sales"},
	}}
	s := &index.Searcher{Snaps: []*index.Snapshot{snap}}
	c := Conn{ID: "c1", Name: "Directory"}
	inputs := []contract.TaskInput{{Key: "team", Type: index.KindGroup, Required: true}}
	for _, given := range []string{"g-sales", "Sales@example.org", "sales"} {
		out, left := bind(inputs, map[string]any{"team": given}, c, s)
		if left != nil {
			t.Fatalf("%s: left out: %s", given, left.English())
		}
		g := out["team"].(map[string]any)
		if g["found"] != true || g["id"] != "g-sales" || g["title"] != "Sales" || g["url"] != "https://example.org/g/sales" {
			t.Fatalf("%s: bound %v", given, g)
		}
	}
	_, left := bind(inputs, map[string]any{"team": "g-other"}, c, s)
	if left == nil || left.English() != "g-other is not in Directory." {
		t.Fatalf("a group not in the index: %v", left)
	}
}
