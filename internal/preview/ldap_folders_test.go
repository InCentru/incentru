// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
)

func TestPreviewsOfGroupsAndFolders(t *testing.T) {
	who := []any{map[string]any{"dn": "uid=ann,dc=example,dc=org", "name": "Ann"}}
	for _, c := range []struct {
		action string
		in     map[string]any
		before map[string]any
		want   string
	}{
		{"create_group", map[string]any{"name": "Sales", "members": []any{"ann"}}, nil, "Place:  > where most groups are\nMembers:  > 1\nJoins:  > ann"},
		{"create_folder", map[string]any{"name": "Offices", "parent_dn": "Sites"}, nil, "Place:  > Sites"},
		{"update_group", map[string]any{"group_dn": "Sales", "description": "New"},
			map[string]any{"entries": []any{map[string]any{"dn": "cn=Sales", "attributes": map[string]any{"description": []any{"Old"}}}}}, "Description: Old > New"},
		{"delete_group", map[string]any{"group_dn": "Sales"}, map[string]any{"name": "Sales", "leaves": who},
			"Members: 1 > nothing is deleted while it has members"},
		{"delete_group", map[string]any{"group_dn": "Sales", "with_members": true}, map[string]any{"name": "Sales", "leaves": who},
			"Entry: exists > deleted\nLeaves: Ann > "},
		{"rename_folder", map[string]any{"dn": "ou=Old,dc=example,dc=org", "name": "New"},
			map[string]any{"entries": []any{map[string]any{"dn": "ou=Old"}, map[string]any{"dn": "uid=ann,ou=Old"}}}, "Name: Old > New\nIn it, with a new full name each:  > 1"},
		{"delete_folder", map[string]any{"dn": "Old"}, nil, "Entry: exists > deleted"},
		{"restore_deleted", map[string]any{"id": "x"}, map[string]any{"keeps_all": false, "deleted": []any{map[string]any{"name": "Ann", "was_in": "ou=People"}}},
			"Entry: deleted > exists\nPlace:  > ou=People\nDoes not come back:  > the password, the groups and most details"},
	} {
		p := ldapChange(c.action, c.in)
		if got := rowsOf(p, c.before); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.action, got, c.want)
		}
		if p.Undo != connector.UndoYes {
			t.Errorf("%s can't be undone", c.action)
		}
	}
	p := ldapChange("delete_group", map[string]any{"group_dn": "Sales"})
	if back := p.Back.Rows(map[string]any{"entries": []any{}}, true); len(back) != 1 || !strings.Contains(p.Back.ReadInput["filter"].(string), "(cn=Sales)") {
		t.Errorf("looking again: %v by %v", back, p.Back.ReadInput)
	}
}
