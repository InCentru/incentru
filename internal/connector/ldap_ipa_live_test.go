// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

// Against a real FreeIPA: INCENTRU_TEST_IPA is its address, such as ldap://localhost:14389, for a
// new server with the domain example.test and the password Test-Admin-Pass1 for the Directory
// Manager. The image quay.io/freeipa/freeipa-server makes one with
//
//	ipa-server-install -U -r EXAMPLE.TEST --no-ntp
func TestLDAPUnlockAgainstFreeIPA(t *testing.T) {
	uri := os.Getenv("INCENTRU_TEST_IPA")
	if uri == "" {
		t.Skip("INCENTRU_TEST_IPA is not set")
	}
	const (
		suffix   = "dc=example,dc=test"
		users    = "cn=users,cn=accounts," + suffix
		ann      = "uid=lock-ann," + users
		operator = "uid=lock-operator," + users // may unlock
		other    = "uid=lock-other," + users    // may not
		role     = "cn=User Administrator,cn=roles,cn=accounts," + suffix
		pw       = "First-Pass-1"
	)
	dial := func() *ldap.Conn {
		t.Helper()
		c, err := ldap.DialURL(uri)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	admin := dial()
	if err := admin.Bind("cn=Directory Manager", "Test-Admin-Pass1"); err != nil {
		t.Fatal(err)
	}
	for _, dn := range []string{ann, operator, other} {
		uid := firstRDN(t, dn)
		req := ldap.NewAddRequest(dn, nil)
		req.Attribute("objectClass", []string{"inetOrgPerson", "inetUser", "posixAccount", "krbPrincipalAux", "krbTicketPolicyAux", "ipaObject"})
		for _, attr := range []string{"uid", "cn", "sn"} {
			req.Attribute(attr, []string{uid})
		}
		req.Attribute("uidNumber", []string{"70001"})
		req.Attribute("gidNumber", []string{"70001"})
		req.Attribute("homeDirectory", []string{"/home/" + uid})
		req.Attribute("ipaUniqueID", []string{"autogenerate"})
		req.Attribute("krbPrincipalName", []string{uid + "@EXAMPLE.TEST"})
		req.Attribute("userPassword", []string{pw})
		if err := admin.Add(req); err != nil {
			t.Fatalf("add %s: %v", dn, err)
		}
		t.Cleanup(func() { _ = admin.Del(ldap.NewDelRequest(dn, nil)) })
	}
	join := ldap.NewModifyRequest(role, nil)
	join.Add("member", []string{operator})
	if err := admin.Modify(join); err != nil {
		t.Fatal(err)
	}

	signIn := func(password string) error { return dial().Bind(ann, password) }
	unlock := func(as string) error {
		_, err := NewLDAP().Invoke(t.Context(), Call{Action: "unlock", Input: map[string]any{"dn": ann},
			Connection: map[string]any{"uri": uri, "bind_dn": as, "bind_password": pw, "base_dn": suffix}})
		return err
	}

	if err := signIn(pw); err != nil {
		t.Fatalf("sign in at first: %v", err)
	}
	for range 10 { // a new server locks an account after 6
		if signIn("wrong") == nil {
			t.Fatal("signed in with the wrong password")
		}
	}
	if signIn(pw) == nil {
		t.Fatal("signed in while locked")
	}
	if err := unlock(other); err == nil || !strings.Contains(err.Error(), "Insufficient Access Rights") {
		t.Errorf("unlock without the permission: %v", err)
	}
	if signIn(pw) == nil {
		t.Fatal("signed in while locked")
	}
	for range 2 {
		if err := unlock(operator); err != nil {
			t.Fatalf("unlock: %v", err)
		}
	}
	if err := signIn(pw); err != nil {
		t.Errorf("sign in after the unlock: %v", err)
	}
}

func firstRDN(t *testing.T, dn string) string {
	t.Helper()
	d, err := ldap.ParseDN(dn)
	if err != nil {
		t.Fatal(err)
	}
	return d.RDNs[0].Attributes[0].Value
}

// A new group is one FreeIPA counts among its own, and it can be deleted and put back.
func TestLDAPGroupsAgainstFreeIPA(t *testing.T) {
	uri := os.Getenv("INCENTRU_TEST_IPA")
	if uri == "" {
		t.Skip("INCENTRU_TEST_IPA is not set")
	}
	conn := map[string]any{"uri": uri, "bind_dn": "uid=admin,cn=users,cn=accounts,dc=example,dc=test",
		"bind_password": "Test-Admin-Pass1", "base_dn": "dc=example,dc=test"}
	do := func(action string, in map[string]any) map[string]any {
		t.Helper()
		out, err := NewLDAP().Invoke(t.Context(), Call{Action: action, Input: in, Connection: conn})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}
	const dn = "cn=web-team,cn=groups,cn=accounts,dc=example,dc=test"
	_, _ = NewLDAP().Invoke(t.Context(), Call{Action: "delete", Input: map[string]any{"dn": dn}, Connection: conn})
	check := func(when string) {
		t.Helper()
		out := do("search", map[string]any{"filter": "(&(objectClass=ipaUserGroup)(cn=web-team))", "attributes": []any{"gidNumber", "ipaUniqueID", "member"}})
		entries := out["entries"].([]any)
		if len(entries) != 1 {
			t.Fatalf("%s: %v", when, out)
		}
		attrs := entries[0].(map[string]any)["attributes"].(map[string]any)
		text := strings.ToLower(fmt.Sprint(attrs))
		if len(attrs) != 3 || strings.Contains(text, "autogenerate") || strings.Contains(text, "[-1]") || !strings.Contains(text, "uid=admin,") {
			t.Errorf("%s: %v", when, attrs)
		}
	}
	made := do("create_group", map[string]any{"name": "web-team", "members": []any{"admin"}})
	if made["dn"] != dn {
		t.Fatalf("made %v", made)
	}
	check("made")
	groups := do("list_user_groups", map[string]any{"dn": "admin"})
	if text := fmt.Sprint(groups["groups"]); !strings.Contains(text, dn) || strings.Contains(text, "cn=compat") {
		t.Errorf("the groups of admin are %s", text)
	}
	members := do("list_group_members", map[string]any{"group_dn": "web-team"})
	if text := fmt.Sprint(members["members"]); members["count"] != 1 || !strings.Contains(text, "login:admin") {
		t.Errorf("the members are %s", text)
	}
	ending := do("list_passwords_ending", map[string]any{"days": 36500, "with_ended": true})
	if text := fmt.Sprint(ending["accounts"]); strings.Count(text, "login:admin") != 1 {
		t.Errorf("the passwords that end are %v", ending)
	}
	gone := do("delete_group", map[string]any{"group_dn": "web-team", "with_members": true})
	back := do("put_back", map[string]any{"dn": gone["dn"], "id": gone["id"], "before": gone["before"]})
	if fmt.Sprint(back["missing"]) != "[]" {
		t.Errorf("put back %v", back)
	}
	check("put back")
	do("delete", map[string]any{"dn": dn})
}
