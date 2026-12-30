// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// Against a real 389 Directory Server: INCENTRU_TEST_389 is its address, such as
// ldap://localhost:13389, for an empty server started with
//
//	docker run -d --name ds389 -e DS_DM_PASSWORD=Test-Admin-Pass1 -p 127.0.0.1:13389:3389 389ds/dirsrv:3.1
//	docker exec ds389 dsconf localhost backend create --suffix dc=example,dc=org --be-name userroot --create-suffix
func TestLDAPAccountLockAgainst389(t *testing.T) {
	uri := os.Getenv("INCENTRU_TEST_389")
	if uri == "" {
		t.Skip("INCENTRU_TEST_389 is not set")
	}
	const (
		suffix  = "dc=example,dc=org"
		root    = "ou=lock-test," + suffix
		ann     = "uid=ann," + root
		ben     = "uid=ben," + root
		reader  = "uid=reader," + root // may read everything
		limited = "uid=limited," + root
		role    = "cn=off," + root
		pw      = "First-Pass-1"
	)
	admin, err := ldap.DialURL(uri)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if err := admin.Bind("cn=Directory Manager", "Test-Admin-Pass1"); err != nil {
		t.Fatal(err)
	}
	add := func(dn string, attrs map[string][]string) {
		t.Helper()
		req := ldap.NewAddRequest(dn, nil)
		for k, v := range attrs {
			req.Attribute(k, v)
		}
		if err := admin.Add(req); err != nil {
			t.Fatalf("add %s: %v", dn, err)
		}
		t.Cleanup(func() {
			if c, err := ldap.DialURL(uri); err == nil {
				defer c.Close()
				_ = c.Bind("cn=Directory Manager", "Test-Admin-Pass1")
				_ = c.Del(ldap.NewDelRequest(dn, nil))
			}
		})
	}
	add(root, map[string][]string{"objectClass": {"organizationalUnit"}, "aci": {
		`(targetattr="* || nsUniqueId || nsAccountLock")(version 3.0; acl "reader"; allow (all) userdn="ldap:///` + reader + `";)`,
		`(targetattr="uid || objectClass || nsAccountLock")(version 3.0; acl "limited"; allow (read,search,write) userdn="ldap:///` + limited + `";)`,
	}})
	for _, dn := range []string{ann, ben, reader, limited} {
		uid := strings.TrimPrefix(strings.Split(dn, ",")[0], "uid=")
		add(dn, map[string][]string{"objectClass": {"inetOrgPerson"}, "uid": {uid}, "cn": {uid}, "sn": {uid}, "userPassword": {pw}})
	}

	invoke := func(as, action, dn string) error {
		_, err := NewLDAP().Invoke(t.Context(), Call{Action: action, Input: map[string]any{"dn": dn},
			Connection: map[string]any{"uri": uri, "bind_dn": as, "bind_password": pw, "base_dn": suffix}})
		return err
	}
	check := func(when, dn string, off bool) {
		t.Helper()
		c, err := ldap.DialURL(uri)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if err := c.Bind(dn, pw); (err != nil) != off {
			t.Errorf("%s: sign-in as %s: %v", when, dn, err)
		}
		out, err := NewLDAP().Invoke(t.Context(), Call{Action: "search",
			Input:      map[string]any{"base_dn": dn, "scope": "base", "filter": "(objectClass=*)", "facts": []any{"turned_off"}, "attributes": []any{"uid"}},
			Connection: map[string]any{"uri": uri, "bind_dn": reader, "bind_password": pw, "base_dn": suffix}})
		if err != nil {
			t.Fatal(err)
		}
		if got := out["rows"].([]any)[0].(map[string]any)["turned_off"]; got != off {
			t.Errorf("%s: turned_off is %v", when, got)
		}
	}
	for _, as := range []string{reader, limited} {
		for _, action := range []string{"enable", "disable", "disable", "enable", "enable"} {
			if err := invoke(as, action, ann); err != nil {
				t.Fatalf("%s as %s: %v", action, as, err)
			}
			check(action+" as "+as, ann, action == "disable")
		}
	}

	t.Run("unlock after failed sign-ins", func(t *testing.T) {
		const config = "cn=config"
		policy, err := readOne(admin, config, "passwordLockout", "passwordMaxFailure")
		if err != nil {
			t.Fatal(err)
		}
		restore := ldap.NewModifyRequest(config, nil)
		for _, attr := range []string{"passwordLockout", "passwordMaxFailure"} {
			restore.Replace(attr, policy.GetEqualFoldAttributeValues(attr))
		}
		set := ldap.NewModifyRequest(config, nil)
		set.Replace("passwordLockout", []string{"on"})
		set.Replace("passwordMaxFailure", []string{"3"})
		if err := admin.Modify(set); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := admin.Modify(restore); err != nil {
				t.Errorf("restore lockout policy: %v", err)
			}
		}()

		c, err := ldap.DialURL(uri)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		for range 4 {
			if err := c.Bind(ann, "wrong"); err == nil {
				t.Fatal("signed in with the wrong password")
			}
		}
		if err := c.Bind(ann, pw); err == nil {
			t.Fatal("signed in while locked")
		}
		state := func() *ldap.Entry {
			t.Helper()
			e, err := readOne(admin, ann, "accountUnlockTime", "passwordRetryCount")
			if err != nil {
				t.Fatal(err)
			}
			return e
		}
		if e := state(); e.GetEqualFoldAttributeValue("accountUnlockTime") == "" || e.GetEqualFoldAttributeValue("passwordRetryCount") == "" {
			t.Fatalf("missing lockout state: %v", e.Attributes)
		}
		for range 2 {
			_, err := NewLDAP().Invoke(t.Context(), Call{Action: "unlock", Input: map[string]any{"dn": ann},
				Connection: map[string]any{"uri": uri, "bind_dn": "cn=Directory Manager", "bind_password": "Test-Admin-Pass1", "base_dn": suffix}})
			if err != nil {
				t.Fatal(err)
			}
			if e := state(); len(e.Attributes) != 0 {
				t.Fatalf("remaining lockout state: %v", e.Attributes)
			}
		}
		if err := c.Bind(ann, pw); err != nil {
			t.Fatalf("sign in after unlock: %v", err)
		}
	})

	// A role turns ben off, so nothing on the entry can turn ben on.
	templates := "cn=templates," + root
	add(role, map[string][]string{"objectClass": {"ldapSubEntry", "nsRoleDefinition", "nsSimpleRoleDefinition", "nsManagedRoleDefinition"}})
	add(templates, map[string][]string{"objectClass": {"nsContainer"}})
	add(`cn="`+role+`",`+templates, map[string][]string{"objectClass": {"extensibleObject", "cosTemplate", "ldapSubEntry"}, "nsAccountLock": {"true"}})
	add("cn=lock,"+root, map[string][]string{"objectClass": {"ldapSubEntry", "cosSuperDefinition", "cosClassicDefinition"},
		"cosTemplateDn": {templates}, "cosSpecifier": {"nsRole"}, "cosAttribute": {"nsAccountLock operational"}})
	give := ldap.NewModifyRequest(ben, nil)
	give.Add("nsRoleDN", []string{role})
	if err := admin.Modify(give); err != nil {
		t.Fatal(err)
	}
	// The server works out what roles give in the background.
	for range 100 {
		if e, err := readOne(admin, ben, "nsAccountLock"); err != nil {
			t.Fatal(err)
		} else if e.GetEqualFoldAttributeValue("nsAccountLock") != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	check("role", ben, true)
	if err := invoke(reader, "enable", ben); err == nil || !strings.Contains(err.Error(), "still turned off") {
		t.Errorf("enable with a role that turns off: %v", err)
	}
}
