// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector_test

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/demo"
)

const (
	personBase = "dc=example,dc=org"
	annDN      = "uid=ann.lee,ou=people,dc=example,dc=org"
)

// people is a directory with a few people, and an ldap connection to it.
func people(t *testing.T, posix bool) map[string]any {
	t.Helper()
	d := &demo.Directory{BindDN: "cn=admin,dc=example,dc=org", Password: "admin-pass"}
	d.Add(personBase, "objectClass", "domain")
	d.Add("ou=people,dc=example,dc=org", "objectClass", "organizationalUnit")
	d.Add("ou=guests,dc=example,dc=org", "objectClass", "organizationalUnit")
	class := []string{"objectClass", "inetOrgPerson", "objectClass", "simpleSecurityObject"}
	extra := func(uid, gid string) []string {
		if !posix {
			return nil
		}
		return []string{"objectClass", "posixAccount", "uidNumber", uid, "gidNumber", gid, "homeDirectory", "/home/staff/x", "loginShell", "/bin/bash"}
	}
	d.Add(annDN, append(slices.Clone(class), append(extra("2001", "500"), "cn", "Ann Lee", "uid", "ann.lee", "mail", "ann.lee@example.org",
		"departmentNumber", "Finance", "title", "Head of Finance", "telephoneNumber", "123", "description", "secret note")...)...)
	d.Add("uid=ben,ou=people,dc=example,dc=org", append(slices.Clone(class), append(extra("2007", "500"), "cn", "Ben Ray", "uid", "ben")...)...)
	d.Add("uid=root2,ou=guests,dc=example,dc=org", append(slices.Clone(class), append(extra("65534", "0"), "cn", "Root Two", "uid", "root2")...)...)
	d.Add("cn=logins,dc=example,dc=org", "objectClass", "posixGroup", "cn", "logins", "gidNumber", "500", "memberUid", "ann.lee")
	d.Add("cn=unique,dc=example,dc=org", "objectClass", "groupOfUniqueNames", "cn", "unique", "uniqueMember", annDN)
	address, err := d.ListenAndServe(t.Context(), "127.0.0.1:0", make(chan error, 1))
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"uri": "ldap://" + address, "bind_dn": d.BindDN, "bind_password": d.Password, "base_dn": personBase}
}

func direct() connector.LDAP {
	return connector.LDAP{Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}
}

func invoke(t *testing.T, conn map[string]any, action string, in map[string]any) map[string]any {
	t.Helper()
	out, err := direct().Invoke(t.Context(), connector.Call{Action: action, Input: in, Connection: conn})
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	return out
}

func entryOf(t *testing.T, conn map[string]any, dn string) map[string]any {
	t.Helper()
	out := invoke(t, conn, "search", map[string]any{"base_dn": dn, "scope": "base", "filter": "(objectClass=*)"})
	rows := out["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("%s: %d entries", dn, len(rows))
	}
	return rows[0].(map[string]any)
}

func TestCreatePersonLikeAColleague(t *testing.T) {
	conn := people(t, true)
	out := invoke(t, conn, "create_person", map[string]any{"first_name": "Mia", "last_name": "O'Neil, Jr", "login": "mia.oneil",
		"email": "mia.oneil@example.org", "password": "First-Pass-1", "like_dn": annDN})
	if out["dn"] != "uid=mia.oneil,ou=people,dc=example,dc=org" || out["must_change"] != false || out["login"] != "mia.oneil" {
		t.Fatalf("%v", out)
	}
	e := entryOf(t, conn, out["dn"].(string))
	for k, want := range map[string]any{"cn": "Mia O'Neil, Jr", "sn": "O'Neil, Jr", "mail": "mia.oneil@example.org", "departmentNumber": "Finance",
		"uidNumber": "2008", "gidNumber": "500", "homeDirectory": "/home/staff/mia.oneil", "loginShell": "/bin/bash",
		"title": nil, "telephoneNumber": nil, "description": nil} {
		if e[k] != want {
			t.Errorf("%s: %v, want %v", k, e[k], want)
		}
	}
	if classes := e["objectClass"].([]any); slices.Contains(classes, any("simpleSecurityObject")) || !slices.Contains(classes, any("posixAccount")) {
		t.Errorf("classes %v", classes)
	}
	// They can sign in with the password.
	as := map[string]any{"uri": conn["uri"], "bind_dn": out["dn"], "bind_password": "First-Pass-1", "base_dn": personBase}
	invoke(t, as, "search", map[string]any{"filter": "(uid=ann.lee)"})

	// Groups that list logins or unique members take them too.
	for group, want := range map[string]string{"cn=logins,dc=example,dc=org": "mia.oneil", "cn=unique,dc=example,dc=org": out["dn"].(string)} {
		in := map[string]any{"group_dn": group, "member_dn": out["dn"]}
		invoke(t, conn, "group_add_member", in)
		raw, _ := json.Marshal(entryOf(t, conn, group))
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s: %s", group, raw)
		}
		invoke(t, conn, "group_remove_member", in)
		if raw, _ = json.Marshal(entryOf(t, conn, group)); strings.Contains(string(raw), want) {
			t.Errorf("%s after removing: %s", group, raw)
		}
	}
}

func TestCreatePersonWithoutAColleagueGoesWhereMostPeopleAre(t *testing.T) {
	conn := people(t, false)
	out := invoke(t, conn, "create_person", map[string]any{"first_name": "Zed", "login": "zed", "password": "First-Pass-1"})
	if out["dn"] != "uid=zed,ou=people,dc=example,dc=org" {
		t.Fatalf("%v", out)
	}
	if e := entryOf(t, conn, out["dn"].(string)); e["sn"] != "Zed" || e["uidNumber"] != nil {
		t.Fatalf("%v", e)
	}
}

// A first group that gives administrator rights is never copied.
func TestCreatePersonNeverCopiesARootGroup(t *testing.T) {
	conn := people(t, true)
	out := invoke(t, conn, "create_person", map[string]any{"first_name": "Zed", "login": "zed", "password": "First-Pass-1",
		"like_dn": "uid=root2,ou=guests,dc=example,dc=org"})
	if e := entryOf(t, conn, out["dn"].(string)); e["gidNumber"] != nil || slices.Contains(e["objectClass"].([]any), any("posixAccount")) {
		t.Fatalf("%v", e)
	}
}

func TestCreatePersonRefusals(t *testing.T) {
	conn := people(t, false)
	for want, in := range map[string]map[string]any{
		`login "ann.lee" is already taken`:                     {"first_name": "Ann", "login": "ann.lee", "password": "First-Pass-1"},
		`email address "ann.lee@example.org" is already taken`: {"first_name": "Ann", "login": "ann2", "email": "ann.lee@example.org", "password": "First-Pass-1"},
		`"login" is required`:                                  {"first_name": "Ann", "password": "First-Pass-1"},
		"outside this connection's write boundary":             {"first_name": "Ann", "login": "ann2", "password": "First-Pass-1", "parent_dn": "dc=example,dc=com"},
		// The directory refuses the password, and the half-made account goes again.
		"password policy (length, complexity or history). No account was made": {"first_name": "Ann", "login": "ann2", "password": "short"},
	} {
		_, err := direct().Invoke(t.Context(), connector.Call{Action: "create_person", Input: in, Connection: conn})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", in, err)
		}
		if e, ok := err.(*connector.Error); !ok || !e.NoSideEffects {
			t.Errorf("%s: says something may have changed", want)
		}
	}
	if out := invoke(t, conn, "search", map[string]any{"filter": "(uid=ann2)"}); out["count"] != 0 {
		t.Fatalf("a half-made account is left: %v", out)
	}
	ad := map[string]any{"uri": "ldap://127.0.0.1:1", "bind_dn": "x", "bind_password": "y", "base_dn": personBase, "directory_type": "active_directory"}
	in := map[string]any{"first_name": "Ann", "login": "ann", "password": "First-Pass-1"}
	if ps := direct().Precheck(connector.Call{Action: "create_person", Input: in, Connection: ad}); len(ps) != 1 || !strings.Contains(ps[0], "encrypted connection") {
		t.Errorf("a plain connection: %v", ps)
	}
	ad["uri"], in["login"] = "ldaps://127.0.0.1:1", "a-login-longer-than-twenty"
	if ps := direct().Precheck(connector.Call{Action: "create_person", Input: in, Connection: ad}); len(ps) != 1 || !strings.Contains(ps[0], "at most 20 characters") {
		t.Errorf("a long login: %v", ps)
	}
}

func TestAdminName(t *testing.T) {
	for name, want := range map[string]bool{"Domain Admins": true, "sysadmins": true, "administrators": true, "wheel": true, "Administratori": true,
		"wp-admin": true, "IT-Admins2": true, "AdminGroup": true, "admin_staff": true, "Administrative staff": false, "Owners": true, "administrator": true, "Finance": false, "Administration": false, "Badminton": false, "Product owners": false, "Roots": false} {
		if connector.AdminName(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}

// Against the OpenLDAP of TestLDAPAgainstADirectory, which checks the schema.
func TestCreatePersonAgainstADirectory(t *testing.T) {
	uri := os.Getenv("INCENTRU_TEST_LDAP_URI")
	if uri == "" {
		t.Skip("INCENTRU_TEST_LDAP_URI is not set")
	}
	conn := map[string]any{"uri": uri, "bind_dn": "cn=admin,dc=example,dc=org", "bind_password": "admin", "base_dn": personBase}
	const ou = "ou=joining,dc=example,dc=org"
	ann, wheel, logins := "cn=Ann Lee,"+ou, "cn=wheel,"+ou, "cn=logins,"+ou
	clean := func() {
		for _, dn := range []string{ann, "cn=Mia Ek," + ou, `cn=Mia Ek \28mia2\29,` + ou, "cn=Mia Ek (mia2)," + ou, wheel, logins, ou} {
			_, _ = direct().Invoke(context.Background(), connector.Call{Action: "delete", Input: map[string]any{"dn": dn}, Connection: conn})
		}
	}
	clean()
	t.Cleanup(clean)
	invoke(t, conn, "add", map[string]any{"dn": ou, "object_class": []any{"organizationalUnit"}})
	invoke(t, conn, "add", map[string]any{"dn": logins, "object_class": []any{"posixGroup"}, "attributes": map[string]any{"gidNumber": "700"}})
	invoke(t, conn, "add", map[string]any{"dn": ann, "object_class": []any{"inetOrgPerson", "posixAccount", "shadowAccount"}, "attributes": map[string]any{
		"sn": "Lee", "uid": "ann.lee", "uidNumber": "3000", "gidNumber": "700", "homeDirectory": "/home/ann.lee", "loginShell": "/bin/sh",
		"departmentNumber": "7", "l": "Oslo", "manager": ann, "title": "Boss"}})
	for i, login := range []string{"mia", "mia2"} {
		out := invoke(t, conn, "create_person", map[string]any{"first_name": "Mia", "last_name": "Ek", "login": login, "password": "First-Pass-1", "like_dn": ann})
		e := entryOf(t, conn, out["dn"].(string))
		if e["uidNumber"] != []string{"3001", "3002"}[i] || e["l"] != "Oslo" || e["title"] != nil {
			t.Fatalf("%v", e)
		}
		invoke(t, map[string]any{"uri": uri, "bind_dn": out["dn"], "bind_password": "First-Pass-1", "base_dn": out["dn"]}, "search",
			map[string]any{"scope": "base", "filter": "(objectClass=*)"})
		in := map[string]any{"group_dn": logins, "member_dn": out["dn"]}
		invoke(t, conn, "group_add_member", in)
		if raw, _ := json.Marshal(entryOf(t, conn, logins)["memberUid"]); !strings.Contains(string(raw), login) {
			t.Fatalf("members: %s", raw)
		}
		if again := invoke(t, conn, "group_add_member", in); again["changed"] != false {
			t.Fatalf("a second time: %v", again)
		}
		invoke(t, conn, "group_remove_member", in)
	}
}

// Against the Samba domain controller of TestLDAPAgainstActiveDirectory.
func TestCreatePersonAgainstActiveDirectory(t *testing.T) {
	raw := os.Getenv("INCENTRU_TEST_AD")
	if raw == "" {
		t.Skip("INCENTRU_TEST_AD is not set")
	}
	var env struct{ LDAPS, CA, Password string }
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(env.CA)
	if err != nil {
		t.Fatal(err)
	}
	conn := map[string]any{"uri": env.LDAPS, "bind_dn": "CN=Administrator,CN=Users,DC=example,DC=org", "bind_password": env.Password,
		"base_dn": "DC=example,DC=org", "directory_type": "active_directory", "ca_cert": string(ca)}
	const ou = "OU=Joining,DC=example,DC=org"
	ann, mia, mia2 := "CN=Ann Joining,"+ou, `CN=Mia Ek\, Jr,`+ou, `CN=Mia Ek\, Jr (mia2),`+ou
	clean := func() {
		for _, dn := range []string{ann, mia, mia2, ou} {
			_, _ = direct().Invoke(context.Background(), connector.Call{Action: "delete", Input: map[string]any{"dn": dn}, Connection: conn})
		}
	}
	clean()
	t.Cleanup(clean)
	invoke(t, conn, "add", map[string]any{"dn": ou, "object_class": []any{"organizationalUnit"}})
	invoke(t, conn, "add", map[string]any{"dn": ann, "object_class": []any{"user"}, "attributes": map[string]any{"sAMAccountName": "ann.joining",
		"userPrincipalName": "ann.joining@example.org", "department": "Finance", "company": "Example Org", "title": "Boss", "l": "Oslo"}})
	for i, want := range []string{mia, mia2} {
		login := []string{"mia", "mia2"}[i]
		out := invoke(t, conn, "create_person", map[string]any{"first_name": "Mia", "last_name": "Ek, Jr", "login": login,
			"email": login + "@example.org", "password": "Kq7f-Wm3x-Rt9z-Ab4c", "like_dn": ann})
		if out["must_change"] != true || !strings.EqualFold(out["dn"].(string), want) {
			t.Fatalf("%v, want %s", out, want)
		}
		e := entryOf(t, conn, out["dn"].(string))
		if e["userAccountControl"] != "512" || e["pwdLastSet"] != "0" || e["userPrincipalName"] != login+"@example.org" ||
			e["department"] != "Finance" || e["title"] != nil {
			t.Fatalf("%v", e)
		}
	}
	_, err = direct().Invoke(t.Context(), connector.Call{Action: "create_person", Connection: conn, Input: map[string]any{
		"first_name": "Weak", "login": "weak", "password": "abc", "like_dn": ann}})
	if err == nil || !strings.Contains(err.Error(), "password policy") || !strings.Contains(err.Error(), "No account was made") {
		t.Fatalf("a weak password: %v", err)
	}
	if out := invoke(t, conn, "search", map[string]any{"filter": "(sAMAccountName=weak)"}); out["count"] != 0 {
		t.Fatal("a half-made account is left")
	}
}
