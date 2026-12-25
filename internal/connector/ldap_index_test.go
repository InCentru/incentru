// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"testing"
	"time"
)

// The directory's list of people says whether an account is off or an administrator's only where
// the directory does.
func TestLDAPIndexTellsNotKnownFromNo(t *testing.T) {
	k := &Builtin().Module("ldap").Index.Kinds[0]
	for _, c := range []struct {
		name, kind string
		attributes map[string]any
		off, admin any
	}{
		{"nothing said", "openldap", map[string]any{"cn": "Ada"}, nil, nil},
		{"turned off", "openldap", map[string]any{"cn": "Ada", "pwdAccountLockedTime": "000001010000Z"}, true, nil},
		{"locked for a while", "openldap", map[string]any{"cn": "Ada", "pwdAccountLockedTime": "20261224080000Z"}, false, nil},
		{"on in Active Directory", "active_directory", map[string]any{"cn": "Ada", "userAccountControl": "512"}, false, false},
		{"off in Active Directory", "active_directory", map[string]any{"cn": "Ada", "userAccountControl": "514", "adminCount": "1"}, true, true},
		{"not readable in Active Directory", "active_directory", map[string]any{"cn": "Ada"}, nil, false},
	} {
		read := func(context.Context, string, map[string]any) (map[string]any, error) {
			return map[string]any{"entries": []any{map[string]any{"dn": "uid=ada", "attributes": c.attributes}}}, nil
		}
		var rows []IndexRow
		if _, err := ListIndex(context.Background(), k, map[string]any{"directory_type": c.kind}, time.Time{}, read, func(p []IndexRow) bool {
			rows = append(rows, p...)
			return true
		}); err != nil || len(rows) != 1 {
			t.Fatalf("%s: %d rows, %v", c.name, len(rows), err)
		}
		if f := rows[0].Fields; f["off"] != c.off || f["admin"] != c.admin {
			t.Errorf("%s: off %v, admin %v, want %v and %v", c.name, f["off"], f["admin"], c.off, c.admin)
		}
	}
}
