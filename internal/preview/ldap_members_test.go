// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func rowsOf(p *Plan, before map[string]any) string {
	var out []string
	for _, r := range p.Make(before, before == nil, time.Now(), nil).Rows {
		out = append(out, fmt.Sprintf("%s: %s > %s", r.Field, r.Before, r.After))
	}
	return strings.Join(out, "\n")
}

func TestMembersPreviewNamesWhoComesAndGoes(t *testing.T) {
	who := func(name string, n int) (out []any) {
		for i := range n {
			out = append(out, map[string]any{"dn": "cn=x", "name": fmt.Sprintf("%s %d", name, i)})
		}
		return out
	}
	in := map[string]any{"group_dn": "cn=sales,dc=example,dc=org", "members": []any{"ann", "ben"}}
	p := ldapChange("set_group_members", in)
	if p.Read != "compare_group_members" {
		t.Fatalf("reads %q", p.Read)
	}
	got := rowsOf(p, map[string]any{"name": "Sales", "joins": who("New", 1), "leaves": who("Old", 2), "stays": float64(1)})
	if want := "Members: 3 > 2\nJoins:  > New 0\nLeaves: Old 0 > \nLeaves: Old 1 > "; got != want {
		t.Errorf("got\n%s", got)
	}
	long := rowsOf(p, map[string]any{"joins": who("New", 5000), "leaves": who("Old", 100), "stays": 0})
	if n := strings.Count(long, "\n") + 1; n > MaxRows || !strings.Contains(long, "Joins:  > and 4983 more") || !strings.HasSuffix(long, "Leaves: and 83 more > ") {
		t.Errorf("%d rows:\n%s", n, long)
	}
	if got := rowsOf(p, map[string]any{"stays": 2, "unknown": []any{"ann"}}); !strings.Contains(got, "Not in the directory, so nothing will change: ann > not found") {
		t.Errorf("an unknown name:\n%s", got)
	}
	if got := rowsOf(p, nil); got != "Members:  > 2" {
		t.Errorf("without the read:\n%s", got)
	}
	back := ldapChange("restore_group_members", map[string]any{"group_dn": "cn=sales", "joined": []any{"cn=New"}, "left": []any{"cn=Old"}})
	if got := rowsOf(back, nil); got != "Joins:  > Old\nLeaves: New > " {
		t.Errorf("the undo:\n%s", got)
	}
}
