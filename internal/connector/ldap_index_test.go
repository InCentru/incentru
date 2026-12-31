// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// foundEntry is an entry as a search gives it when it is asked for the facts Find shows.
func foundEntry(dn string, attributes map[string]any) map[string]any {
	raw := map[string][]string{}
	for k, v := range attributes {
		raw[k], _ = strings_(v)
	}
	facts := factsOf(ldap.NewEntry(dn, raw), time.Now())
	return map[string]any{"dn": dn, "attributes": attributes, "facts": map[string]any{
		"last_sign_in": facts["last_sign_in"], "turned_off": facts["turned_off"]}}
}

// The directory's list of people says whether an account is off or an administrator's only where
// the directory does.
func TestLDAPIndexTellsNotKnownFromNo(t *testing.T) {
	k := &Builtin().Module("ldap").Index.Kinds[0]
	for _, c := range []struct {
		name, kind string
		attributes map[string]any
		off, admin any
		signedIn   any
	}{
		{"nothing said", "openldap", map[string]any{"cn": "Ada"}, nil, nil, nil},
		{"turned off", "openldap", map[string]any{"cn": "Ada", "pwdAccountLockedTime": "000001010000Z"}, true, nil, nil},
		{"locked for a while", "openldap", map[string]any{"cn": "Ada", "pwdAccountLockedTime": "20261224080000Z"}, false, nil, nil},
		{"a password policy and no lock", "openldap", map[string]any{"cn": "Ada", "pwdChangedTime": "20261101080000Z"}, false, nil, nil},
		{"last sign-in", "openldap", map[string]any{"cn": "Ada", "authTimestamp": "20261224081502Z"}, nil, nil, "2026-12-24T08:15:02Z"},
		{"last sign-in with fractions", "openldap", map[string]any{"cn": "Ada", "pwdLastSuccess": "20261224081502.123456Z"}, nil, nil, "2026-12-24T08:15:02Z"},
		{"on in Active Directory", "active_directory", map[string]any{"cn": "Ada", "userAccountControl": "512"}, false, false, nil},
		{"off in Active Directory", "active_directory", map[string]any{"cn": "Ada", "userAccountControl": "514", "adminCount": "1"}, true, true, nil},
		{"not readable in Active Directory", "active_directory", map[string]any{"cn": "Ada"}, nil, false, nil},
		{"off in an Active Directory nobody said is one", "", map[string]any{"cn": "Ada", "userAccountControl": "514"}, true, nil, nil},
	} {
		read := func(context.Context, string, map[string]any) (map[string]any, error) {
			return map[string]any{"entries": []any{foundEntry("uid=ada", c.attributes)}}, nil
		}
		var rows []IndexRow
		if _, err := ListIndex(context.Background(), k, map[string]any{"directory_type": c.kind}, time.Time{}, read, func(p []IndexRow) bool {
			rows = append(rows, p...)
			return true
		}); err != nil || len(rows) != 1 {
			t.Fatalf("%s: %d rows, %v", c.name, len(rows), err)
		}
		if f := rows[0].Fields; f["off"] != c.off || f["admin"] != c.admin || f["last_sign_in"] != c.signedIn {
			t.Errorf("%s: off %v, admin %v, last sign-in %v, want %v, %v and %v", c.name, f["off"], f["admin"], f["last_sign_in"], c.off, c.admin, c.signedIn)
		}
	}
}

func TestADirectoryIsAskedForANameWithItEscaped(t *testing.T) {
	for _, k := range Builtin().Module("ldap").Index.Kinds {
		for kind, want := range map[string]string{
			"active_directory": `(anr=ana \28x\29\2a\5c)`,
			"openldap":         `(cn=*\28x\29\2a\5c*)`,
		} {
			filter := ""
			read := func(_ context.Context, _ string, in map[string]any) (map[string]any, error) {
				filter, _ = in["filter"].(string)
				return map[string]any{"entries": []any{foundEntry("uid=ana", map[string]any{"cn": "Ana"})}}, nil
			}
			rows, err := FindIndex(t.Context(), &k, map[string]any{"directory_type": kind}, `ana (x)*\`, read)
			if err != nil || len(rows) != 1 || !strings.Contains(filter, want) {
				t.Errorf("%s, %s: %d rows, %v, asked %s", k.Label, kind, len(rows), err, filter)
			}
			if _, err := ldap.CompileFilter(filter); err != nil {
				t.Errorf("%s, %s: %v", k.Label, kind, err)
			}
		}
	}
}

func TestLDAPReadsTheDepartmentItsKindOfDirectoryUses(t *testing.T) {
	k := &Builtin().Module("ldap").Index.Kinds[0]
	for _, c := range []struct {
		kind       string
		attributes map[string]any
		want       string
	}{
		{"active_directory", map[string]any{"department": "Sales", "departmentNumber": "7"}, "Sales"},
		{"active_directory", map[string]any{"departmentNumber": "7"}, "7"},
		{"other", map[string]any{"department": "Sales", "departmentNumber": []any{"7", "8"}}, "7, 8"},
		{"other", map[string]any{}, ""},
	} {
		c.attributes["whenChanged"] = "20261201080000.0Z"
		r, err := MapIndexRow(k, map[string]any{"directory_type": c.kind}, foundEntry("uid=ada", c.attributes))
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, f := range r.Facts {
			got = f.Text
		}
		if got != c.want || (c.want == "") != slices.Contains(r.Empty, "Department") || r.Fields["updated"] != "20261201080000.0Z" {
			t.Errorf("%s %v: %+v", c.kind, c.attributes, r)
		}
	}
}
