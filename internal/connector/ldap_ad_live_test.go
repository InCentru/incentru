// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"

	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Against a real Active Directory domain controller: INCENTRU_TEST_AD, a JSON object
//
//	{"ldaps":"ldaps://localhost:10636","ldap":"ldap://localhost:10389","ca":"/path/to/ca.pem","password":"Test-Admin-Pass1"}
//
// for the Samba domain controller in testdata/samba-ad, with a certificate for localhost signed by
// ca.pem in a folder that also holds it as server.pem and server.key:
//
//	docker build -t incentru-test/samba-ad internal/connector/testdata/samba-ad
//	docker run -d --name samba-ad -e AD_ADMIN_PASSWORD=Test-Admin-Pass1 -v "$PWD/certs:/certs:ro" \
//	  -p 127.0.0.1:10389:389 -p 127.0.0.1:10636:636 incentru-test/samba-ad
//
// The domain is EXAMPLE.ORG; it locks an account after three wrong passwords.
func TestLDAPAgainstActiveDirectory(t *testing.T) {
	raw := os.Getenv("INCENTRU_TEST_AD")
	if raw == "" {
		t.Skip("INCENTRU_TEST_AD is not set")
	}
	var env struct{ LDAPS, LDAP, CA, Password string }
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("INCENTRU_TEST_AD: %v", err)
	}
	caPEM, err := os.ReadFile(env.CA)
	if err != nil {
		t.Fatal(err)
	}
	ad := &adLive{t: t, l: NewLDAP(), ca: caPEM, uri: env.LDAPS, adminPassword: env.Password}
	conn := ad.conn(env.LDAPS, nil)

	const (
		base   = "DC=example,DC=org"
		people = "OU=People," + base
		staff  = "OU=Staff," + base
		ann    = "CN=Ann Lee," + people
		annNew = "CN=Ann Lee," + staff
		ben    = "CN=Ben Lee," + people
		team   = "CN=Team," + people
		pw1    = "First-Pass-1"
		pw2    = "Second-Pass-2"
		pw3    = "Third-Pass-3"
	)
	ad.secrets = []string{env.Password, pw1, pw2, pw3}
	for _, dn := range []string{ben, "CN=Cy Lee," + people, ann, annNew, team, people, staff} {
		_, _ = ad.l.Invoke(context.Background(), Call{Action: "delete", Input: map[string]any{"dn": dn}, Connection: conn})
	}

	ad.do(conn, "add", map[string]any{"dn": people, "object_class": []any{"organizationalUnit"}})
	ad.do(conn, "add", map[string]any{"dn": staff, "object_class": []any{"organizationalUnit"}})
	ad.do(conn, "add", map[string]any{"dn": ann, "object_class": []any{"user"}, "attributes": map[string]any{
		"sAMAccountName": "ann.lee", "userPrincipalName": "ann.lee@example.org", "givenName": "Ann",
		"sn": "Lee", "mail": "ann.lee@example.org"}})
	ad.do(conn, "add", map[string]any{"dn": team, "object_class": []any{"group"},
		"attributes": map[string]any{"sAMAccountName": "team"}})

	t.Run("a new user is disabled", func(t *testing.T) {
		if uac := ad.at(t).uac(conn, ann); uac&2 == 0 {
			t.Fatalf("userAccountControl %d", uac)
		}
	})

	t.Run("set and reset a password over LDAPS", func(t *testing.T) {
		a := ad.at(t)
		a.do(conn, "set_password", map[string]any{"dn": ann, "password": pw1})
		a.do(conn, "enable", map[string]any{"dn": ann})
		if uac := a.uac(conn, ann); uac&2 != 0 {
			t.Fatalf("enable left userAccountControl %d", uac)
		}
		if err := a.bindAs(ann, pw1); err != nil {
			t.Fatalf("sign in with the new password: %v", err)
		}
		a.do(conn, "set_password", map[string]any{"dn": ann, "password": pw2})
		if a.bindAs(ann, pw1) == nil {
			t.Fatal("the old password still works")
		}
		if err := a.bindAs(ann, pw2); err != nil {
			t.Fatalf("sign in after a reset: %v", err)
		}
	})

	t.Run("everyday facts", func(t *testing.T) {
		a := ad.at(t)
		if err := a.bindAs(ann, pw2); err != nil {
			t.Fatal(err)
		}
		start := time.Now().Add(-10 * time.Minute)
		row := a.facts(conn, ann)
		for _, f := range []string{"last_sign_in", "pw_changed", "created_at"} {
			if at, err := time.Parse(time.RFC3339, fmt.Sprint(row[f])); err != nil || at.Before(start) {
				t.Errorf("%s: %v", f, row[f])
			}
		}
		if row["turned_off"] != false || row["locked_out"] != false || row["pw_must_change"] != false || row["end_date"] != nil {
			t.Errorf("a new account that signed in: %v", row)
		}
		a.do(conn, "modify", map[string]any{"dn": ann, "changes": map[string]any{
			"accountExpires": map[string]any{"op": "replace", "values": []any{"134111520000000000"}}}})
		if row := a.facts(conn, ann); row["end_date"] != "2025-12-25T16:00:00Z" {
			t.Errorf("with an end date: %v", row)
		}
		a.do(conn, "modify", map[string]any{"dn": ann, "changes": map[string]any{
			"accountExpires": map[string]any{"op": "replace", "values": []any{"0"}}}})
	})

	t.Run("disable and enable", func(t *testing.T) {
		a := ad.at(t)
		a.do(conn, "disable", map[string]any{"dn": ann})
		if row := a.facts(conn, ann); row["turned_off"] != true {
			t.Errorf("turned off: %v", row)
		}
		if uac := a.uac(conn, ann); uac&2 == 0 {
			t.Fatalf("disable left userAccountControl %d", uac)
		}
		if a.bindAs(ann, pw2) == nil {
			t.Fatal("a disabled account signed in")
		}
		a.do(conn, "enable", map[string]any{"dn": ann})
		if err := a.bindAs(ann, pw2); err != nil {
			t.Fatalf("sign in after enable: %v", err)
		}
	})

	t.Run("unlock", func(t *testing.T) {
		a := ad.at(t)
		for range 3 {
			_ = a.bindAs(ann, "Wrong-Pass-9")
		}
		if v := a.attr(conn, ann, "lockoutTime"); v == "" || v == "0" {
			t.Fatalf("three wrong passwords did not lock the account: lockoutTime %q", v)
		}
		if row := a.facts(conn, ann); row["locked_out"] != true || row["turned_off"] != false {
			t.Errorf("locked: %v", row)
		}
		if a.bindAs(ann, pw2) == nil {
			t.Fatal("a locked account signed in")
		}
		a.do(conn, "unlock", map[string]any{"dn": ann})
		if v := a.attr(conn, ann, "lockoutTime"); v != "0" {
			t.Fatalf("unlock left lockoutTime %q", v)
		}
		if err := a.bindAs(ann, pw2); err != nil {
			t.Fatalf("sign in after unlock: %v", err)
		}
		a.do(conn, "unlock", map[string]any{"dn": ann})
	})

	t.Run("group membership", func(t *testing.T) {
		a := ad.at(t)
		in := map[string]any{"group_dn": team, "member_dn": ann}
		for i, want := range []bool{true, false} {
			if out := a.do(conn, "group_add_member", in); out["changed"] != want {
				t.Fatalf("add %d: %v", i+1, out)
			}
		}
		if got := a.attr(conn, ann, "memberOf"); !strings.EqualFold(got, team) {
			t.Fatalf("memberOf %q", got)
		}
		for i, want := range []bool{true, false} {
			if out := a.do(conn, "group_remove_member", in); out["changed"] != want {
				t.Fatalf("remove %d: %v", i+1, out)
			}
		}
	})

	t.Run("modify and read back", func(t *testing.T) {
		a := ad.at(t)
		a.do(conn, "modify", map[string]any{"dn": ann, "changes": map[string]any{
			"title":           map[string]any{"op": "replace", "values": []any{"Engineer"}},
			"telephoneNumber": map[string]any{"op": "replace", "values": []any{"+1 555 0100"}},
			"description":     map[string]any{"op": "add", "values": []any{"Example Org staff"}},
		}})
		a.do(conn, "modify", map[string]any{"dn": ann, "changes": map[string]any{
			"pwdLastSet": map[string]any{"op": "replace", "values": []any{"0"}}}})
		row := a.row(conn, "(sAMAccountName=ann.lee)", "title", "telephoneNumber", "description", "pwdLastSet")
		if row["title"] != "Engineer" || row["telephoneNumber"] != "+1 555 0100" ||
			row["description"] != "Example Org staff" || row["pwdLastSet"] != "0" {
			t.Fatalf("read back: %v", row)
		}
		// -1 sets pwdLastSet to now: the password no longer has to be changed at the next sign-in.
		a.do(conn, "modify", map[string]any{"dn": ann, "changes": map[string]any{
			"description": map[string]any{"op": "delete", "values": []any{"Example Org staff"}},
			"pwdLastSet":  map[string]any{"op": "replace", "values": []any{"-1"}}}})
		if err := a.bindAs(ann, pw2); err != nil {
			t.Fatalf("sign in: %v", err)
		}
		if row := a.row(conn, "(sAMAccountName=ann.lee)", "description"); row["description"] != nil {
			t.Fatalf("description left: %v", row)
		}
	})

	t.Run("what fields hold", func(t *testing.T) {
		a := ad.at(t)
		classes, err := a.l.FieldClasses(context.Background(), conn)
		if err != nil {
			t.Fatal(err)
		}
		if masking.SecretShaped("exampleSecurityAnswer") {
			t.Fatal("the confidential attribute's name alone hides it: pick one the name rule misses")
		}
		if c := classes["examplesecurityanswer"]; c.Class != "credential" || c.Why != whyConfidential {
			t.Fatalf("exampleSecurityAnswer: %+v", c)
		}
		if c := classes["examplekeyblob"]; c.Class != "credential" || c.Why != whyBinary {
			t.Fatalf("exampleKeyBlob: %+v", c)
		}
		if c, ok := classes["examplebadgenumber"]; ok {
			t.Fatalf("exampleBadgeNumber: %+v", c)
		}
		token := "ghp_" + strings.Repeat("Ex4mple", 6)
		set := func(op string, values map[string]string) {
			changes := map[string]any{}
			for k, v := range values {
				vals := []any{}
				if v != "" {
					vals = append(vals, v)
				}
				changes[k] = map[string]any{"op": op, "values": vals}
			}
			a.do(conn, "modify", map[string]any{"dn": ann, "changes": changes})
		}
		set("replace", map[string]string{"exampleSecurityAnswer": "Example Street", "exampleBadgeNumber": "B-1001",
			"department": token, "company": "Example Org", "title": "Engineer"})
		defer set("delete", map[string]string{"exampleSecurityAnswer": "", "exampleBadgeNumber": "", "department": "", "company": ""})

		schema := map[string]masking.Classed{}
		for f, c := range classes {
			schema[f] = masking.Classed{Class: masking.Class(c.Class), Source: masking.SourceSchema, Why: c.Why}
		}
		s := masking.Default("")
		s.Schemas = adSchemas{"ad": schema}
		s.Classes = []masking.ClassChoice{{Field: "company", Conn: "ad", Class: masking.Personal}, {Field: "title", Conn: "ad", Class: masking.Organisational}}
		row := a.row(conn, "(sAMAccountName=ann.lee)", "exampleSecurityAnswer", "exampleBadgeNumber", "department", "company", "title")
		got := masking.Mask(row, masking.NewTable(), s, "ad", "", 0).(map[string]any)
		if got["exampleSecurityAnswer"] != masking.Withheld {
			t.Errorf("a confidential attribute: %v", got["exampleSecurityAnswer"])
		}
		if v := asText(got["exampleBadgeNumber"]); !strings.HasPrefix(v, "[value ") {
			t.Errorf("an unknown custom attribute: %v", v)
		}
		if got["department"] != masking.Withheld {
			t.Errorf("a secret-shaped value in a plain field: %v", got["department"])
		}
		if v := asText(got["company"]); !strings.HasPrefix(v, "[value ") {
			t.Errorf("company on this connection: %v", v)
		}
		if got["title"] != "Engineer" {
			t.Errorf("title on this connection: %v", got["title"])
		}
		other := masking.Mask(row, masking.NewTable(), s, "other", "", 0).(map[string]any)
		if other["company"] != "Example Org" {
			t.Errorf("company on another connection: %v", other["company"])
		}
	})

	t.Run("find an available account name", func(t *testing.T) {
		out := ad.at(t).do(conn, "find_available", map[string]any{"attribute": "sAMAccountName", "candidate": "ann.lee"})
		if out["value"] != "ann.lee2" {
			t.Fatalf("find_available: %v", out)
		}
	})

	t.Run("clone a user", func(t *testing.T) {
		a := ad.at(t)
		a.do(conn, "group_add_member", map[string]any{"group_dn": team, "member_dn": ann})
		out := a.do(conn, "clone", map[string]any{"dn": ann, "new_dn": ben, "overrides": map[string]any{
			"sAMAccountName": "ben.lee", "userPrincipalName": "ben.lee@example.org", "givenName": "Ben",
			"mail": "ben.lee@example.org"}})
		if out["replayed_memberships"] != 1 {
			t.Fatalf("clone: %v", out)
		}
		row := a.row(conn, "(sAMAccountName=ben.lee)", "title", "memberOf", "userAccountControl")
		if row["title"] != "Engineer" || !strings.EqualFold(asText(row["memberOf"]), team) {
			t.Fatalf("the copy: %v", row)
		}
		if uac, _ := strconv.Atoi(asText(row["userAccountControl"])); uac&2 == 0 {
			t.Fatalf("the copy is enabled before it has a password: %v", row)
		}
	})

	t.Run("move between OUs", func(t *testing.T) {
		a := ad.at(t)
		out := a.do(conn, "move", map[string]any{"dn": ann, "new_parent_dn": staff})
		if !strings.EqualFold(asText(out["new_dn"]), annNew) {
			t.Fatalf("move: %v", out)
		}
		if got := a.attr(conn, team, "member"); !strings.Contains(strings.ToLower(got), strings.ToLower(annNew)) {
			t.Fatalf("the group's member did not follow the move: %q", got)
		}
		if err := a.bindAs(annNew, pw2); err != nil {
			t.Fatalf("sign in after the move: %v", err)
		}
	})

	t.Run("typed errors", func(t *testing.T) {
		a := ad.at(t)
		for _, pw := range []string{"Ab1!", "aaaaaaaaaaaa"} {
			e := a.fails(conn, "set_password", map[string]any{"dn": annNew, "password": pw}, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT)
			if !strings.Contains(e.Message, "password policy") || !e.NoSideEffects {
				t.Fatalf("a password the policy refuses: %+v", e)
			}
		}
		a.fails(conn, "add", map[string]any{"dn": "CN=Cy Lee," + people, "object_class": []any{"user"},
			"attributes": map[string]any{"sAMAccountName": "ben.lee"}}, agentv2.ErrorCode_ERROR_CODE_CONFLICT)
		a.fails(conn, "add", map[string]any{"dn": ben, "object_class": []any{"user"},
			"attributes": map[string]any{"sAMAccountName": "ben.other"}}, agentv2.ErrorCode_ERROR_CODE_CONFLICT)
		a.fails(conn, "enable", map[string]any{"dn": "CN=Nobody," + people}, agentv2.ErrorCode_ERROR_CODE_NOT_FOUND)
		wrong := ad.conn(env.LDAPS, map[string]any{"bind_password": "Wrong-Admin-9"})
		a.fails(wrong, "search", map[string]any{"filter": "(sAMAccountName=ann.lee)"}, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED)
	})

	t.Run("plain LDAP", func(t *testing.T) {
		a := ad.at(t)
		plain := ad.conn(env.LDAP, nil)
		e := a.fails(plain, "search", map[string]any{"filter": "(sAMAccountName=ann.lee)"}, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED)
		if !strings.Contains(e.Message, "ldaps://") || !strings.Contains(e.Message, "start_tls") {
			t.Fatalf("not explained: %+v", e)
		}
		startTLS := ad.conn(env.LDAP, map[string]any{"start_tls": true})
		a.do(startTLS, "set_password", map[string]any{"dn": annNew, "password": pw3})
		if err := a.bindAs(annNew, pw3); err != nil {
			t.Fatalf("sign in after a reset over StartTLS: %v", err)
		}
	})

	t.Run("test the connection", func(t *testing.T) {
		out, err := ad.l.Test(context.Background(), conn)
		if err != nil || out["ok"] != true {
			t.Fatalf("test: %v %v", out, err)
		}
		allowed := map[string]bool{}
		for _, c := range out["checks"].([]any) {
			c := c.(map[string]any)
			if k, _ := c["key"].(string); strings.HasPrefix(k, "allow.") {
				allowed[k] = c["ok"] == true
			}
		}
		for _, k := range []string{"allow.create", "allow.accounts", "allow.unlock", "allow.password", "allow.groups"} {
			if !allowed[k] {
				t.Fatalf("%s not allowed for the Administrator: %v", k, asJSON(out))
			}
		}
		if strings.Contains(asJSON(out), env.Password) {
			t.Fatal("test returned the bind password")
		}
	})
}

// adLive runs the connector against a domain controller and reports to t.
type adLive struct {
	t             *testing.T
	l             LDAP
	ca            []byte
	uri           string
	adminPassword string
	secrets       []string
}

func (a *adLive) at(t *testing.T) *adLive {
	c := *a
	c.t = t
	return &c
}

// conn is the Administrator's connection to uri, with extra settings on top.
func (a *adLive) conn(uri string, extra map[string]any) map[string]any {
	c := map[string]any{"uri": uri, "ca_cert": string(a.ca), "bind_dn": "CN=Administrator,CN=Users,DC=example,DC=org",
		"bind_password": a.adminPassword, "base_dn": "DC=example,DC=org", "directory_type": "active_directory"}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

func (a *adLive) invoke(conn map[string]any, action string, in map[string]any) (map[string]any, error) {
	a.t.Helper()
	out, err := a.l.Invoke(context.Background(), Call{Action: action, Input: in, Connection: conn})
	text := asJSON(out)
	if err != nil {
		text += err.Error()
		if e, ok := err.(*Error); ok {
			text += e.Detail
		}
	}
	for _, s := range a.secrets {
		if strings.Contains(text, s) {
			a.t.Fatalf("%s returned a password", action)
		}
	}
	return out, err
}

func (a *adLive) do(conn map[string]any, action string, in map[string]any) map[string]any {
	a.t.Helper()
	out, err := a.invoke(conn, action, in)
	if err != nil {
		a.t.Fatalf("%s: %v", action, err)
	}
	return out
}

func (a *adLive) fails(conn map[string]any, action string, in map[string]any, code agentv2.ErrorCode) *Error {
	a.t.Helper()
	out, err := a.invoke(conn, action, in)
	e, ok := err.(*Error)
	if !ok || e.Code != code {
		a.t.Fatalf("%s: want %v, got %v %v", action, code, out, err)
	}
	return e
}

// row is the one entry filter matches, with the given attributes.
func (a *adLive) row(conn map[string]any, filter string, attrs ...string) map[string]any {
	a.t.Helper()
	list := make([]any, len(attrs))
	for i, s := range attrs {
		list[i] = s
	}
	out := a.do(conn, "search", map[string]any{"filter": filter, "attributes": list})
	rows, _ := out["rows"].([]any)
	if len(rows) != 1 {
		a.t.Fatalf("search %s: %v", filter, out)
	}
	return rows[0].(map[string]any)
}

// attr is one attribute of the entry at dn, as text ("" when it has none).
// facts reads every everyday fact of an account.
func (a *adLive) facts(conn map[string]any, dn string) map[string]any {
	a.t.Helper()
	var names []any
	for _, n := range ldapFactNames() {
		names = append(names, n)
	}
	out := a.do(conn, "search", map[string]any{"base_dn": dn, "filter": "(objectClass=user)", "facts": names})
	rows, _ := out["rows"].([]any)
	if len(rows) != 1 {
		a.t.Fatalf("facts of %s: %v", dn, out)
	}
	return rows[0].(map[string]any)
}

func (a *adLive) attr(conn map[string]any, dn, name string) string {
	a.t.Helper()
	var names []any
	for _, n := range ldapFactNames() {
		names = append(names, n)
	}
	out := a.do(conn, "search", map[string]any{"base_dn": dn, "scope": "base", "filter": "(objectClass=*)",
		"attributes": []any{name}})
	rows, _ := out["rows"].([]any)
	if len(rows) != 1 {
		a.t.Fatalf("read %s: %v", dn, out)
	}
	for k, v := range rows[0].(map[string]any) {
		if strings.EqualFold(k, name) {
			return asText(v)
		}
	}
	return ""
}

func (a *adLive) uac(conn map[string]any, dn string) int {
	a.t.Helper()
	n, err := strconv.Atoi(a.attr(conn, dn, "userAccountControl"))
	if err != nil {
		a.t.Fatalf("userAccountControl: %v", err)
	}
	return n
}

// bindAs signs in to the directory as dn, the way a person would.
func (a *adLive) bindAs(dn, password string) error {
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(a.ca)
	c, err := ldap.DialURL(a.uri, ldap.DialWithTLSConfig(&tls.Config{RootCAs: pool, ServerName: "localhost"}))
	if err != nil {
		a.t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	return c.Bind(dn, password)
}

// asText is a value as text, several values joined by newlines.
func asText(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case []any:
		s := make([]string, len(v))
		for i, x := range v {
			s[i] = asText(x)
		}
		return strings.Join(s, "\n")
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// adSchemas gives the classes of each connection's fields.
type adSchemas map[string]map[string]masking.Classed

func (s adSchemas) Classes(conn string) map[string]masking.Classed { return s[conn] }
