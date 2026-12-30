// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

// Against the real directories the other live tests describe. Real servers keep times and counters
// on an entry that a sign-in or an undone change moves; none of that may stop an undo.
func TestLDAPUndoAgainstRealDirectories(t *testing.T) {
	var ad struct{ LDAPS, CA, Password string }
	if raw := os.Getenv("INCENTRU_TEST_AD"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &ad); err != nil {
			t.Fatalf("INCENTRU_TEST_AD: %v", err)
		}
		pem, err := os.ReadFile(ad.CA)
		if err != nil {
			t.Fatal(err)
		}
		ad.CA = string(pem)
	}
	for _, d := range []struct{ name, uri, bind, password, class, group string }{
		{"OpenLDAP", os.Getenv("INCENTRU_TEST_LDAP_URI"), "cn=admin,dc=example,dc=org", "admin", "inetOrgPerson", "groupOfNames"},
		{"389 Directory Server", os.Getenv("INCENTRU_TEST_389"), "cn=Directory Manager", "Test-Admin-Pass1", "inetOrgPerson", "groupOfNames"},
		{"Active Directory", ad.LDAPS, "CN=Administrator,CN=Users,DC=example,DC=org", ad.Password, "user", "group"},
	} {
		t.Run(d.name, func(t *testing.T) {
			if d.uri == "" {
				t.Skip("no address for this directory")
			}
			const (
				root = "OU=Undo,DC=example,DC=org"
				ann  = "CN=Undo Ann," + root
				ben  = "CN=Undo Ben," + root
				team = "CN=Undo Team," + root
				pw   = "First-Pass-1"
			)
			conn := map[string]any{"uri": d.uri, "bind_dn": d.bind, "bind_password": d.password, "base_dn": "DC=example,DC=org"}
			if ad.CA != "" && d.uri == ad.LDAPS {
				conn["ca_cert"], conn["directory_type"] = ad.CA, "active_directory"
			}
			try := func(action string, in map[string]any) (map[string]any, error) {
				return NewLDAP().Invoke(t.Context(), Call{Action: action, Input: in, Connection: conn})
			}
			do := func(action string, in map[string]any) map[string]any {
				t.Helper()
				out, err := try(action, in)
				if err != nil {
					t.Fatalf("%s: %v", action, err)
				}
				return out
			}
			set := func(dn, attr string, vals ...any) map[string]any {
				t.Helper()
				out := do("modify", map[string]any{"dn": dn, "changes": map[string]any{attr: map[string]any{"op": "replace", "values": vals}}})
				return map[string]any{"dn": dn, "before": out["before"], "if_unchanged": out["after"]}
			}
			for _, dn := range []string{team, ann, ben, root} {
				_, _ = try("delete", map[string]any{"dn": dn})
			}
			do("add", map[string]any{"dn": root, "object_class": []any{"organizationalUnit"}})
			t.Cleanup(func() {
				for _, dn := range []string{team, ann, ben, root} {
					_, _ = NewLDAP().Invoke(context.Background(), Call{Action: "delete", Input: map[string]any{"dn": dn}, Connection: conn})
				}
			})
			for _, dn := range []string{ann, ben} {
				attrs := map[string]any{"sn": "Lee"}
				if d.class == "user" {
					attrs["sAMAccountName"] = strings.ToLower(strings.ReplaceAll(firstRDN(t, dn), " ", "."))
				}
				do("add", map[string]any{"dn": dn, "object_class": []any{d.class}, "attributes": attrs})
				do("set_password", map[string]any{"dn": dn, "password": pw})
			}
			if d.class == "user" {
				do("enable", map[string]any{"dn": ann})
			}

			// Two changes of one entry come off one after the other, and a sign-in is no change.
			first, second := set(ann, "description", "New"), set(ann, "title", "Manager")
			tls := map[string]any{}
			for k, v := range conn {
				tls[k] = v
			}
			tls["bind_dn"], tls["bind_password"] = ann, pw
			c, err := NewLDAP().open(t.Context(), tls)
			if err != nil {
				t.Fatalf("sign in: %v", err)
			}
			c.Close()
			tls["bind_password"] = "Wrong-Pass-1"
			if c, err := NewLDAP().open(t.Context(), tls); err == nil {
				c.Close()
				t.Fatal("signed in with a wrong password")
			}
			do("restore", second)
			do("restore", first)

			// A group that got a member and lost it again is as it was made.
			made := do("add", map[string]any{"dn": team, "object_class": []any{d.group}, "attributes": map[string]any{"member": ann}})
			members := map[string]any{"group_dn": team, "member_dn": ben}
			do("group_add_member", members)
			gone := map[string]any{"dn": team, "if_unchanged": made["after"]}
			if _, err := try("delete", gone); err == nil || !strings.Contains(err.Error(), "member") {
				t.Fatalf("deleted a group that changed: %v", err)
			}
			do("group_remove_member", members)
			do("delete", gone)
			c, err = NewLDAP().open(t.Context(), conn)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if _, err := c.Search(ldap.NewSearchRequest(team, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 0, 0, false, "(objectClass=*)", nil, nil)); !ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
				t.Fatalf("the group is still there: %v", err)
			}
		})
	}
}
