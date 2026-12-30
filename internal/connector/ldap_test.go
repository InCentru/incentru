// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// A filter that isn't valid is refused before the directory is asked, without repeating it.
func TestLDAPExplainsAFilterThatIsNotValid(t *testing.T) {
	for _, filter := range []string{"(objectClass=inetOrgPerson)(sn=Rivera)", "sn=Rivera", "(sn=Rivera", `(sn=Rivera\zz)`} {
		_, err := (LDAP{}).Invoke(context.Background(), Call{Action: "search", Input: map[string]any{"filter": filter}})
		e, ok := err.(*Error)
		if !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || !e.NoSideEffects || e.Detail != "" ||
			!strings.Contains(e.Message, "inside (&...)") || strings.Contains(e.Message, "Rivera") {
			t.Errorf("%s: %+v", filter, err)
		}
	}
}

// A write outside the connection's base_dn is refused before anything is sent.
func TestLDAPRefusesAWriteOutsideTheBaseDN(t *testing.T) {
	l := LDAP{Dial: nil}
	conn := map[string]any{"uri": "ldap://127.0.0.1:1", "bind_dn": "cn=x", "bind_password": "y",
		"base_dn": "ou=People,dc=example,dc=org"}
	for _, in := range []map[string]any{
		{"dn": "cn=admin,dc=example,dc=org", "changes": map[string]any{"description": map[string]any{"op": "replace", "values": []any{"x"}}}},
		{"dn": "cn=a,ou=People,dc=example,dc=org", "new_parent_dn": "ou=Elsewhere,dc=example,dc=org"},
		{"dn": "not a dn", "changes": map[string]any{}},
	} {
		action := "modify"
		if in["new_parent_dn"] != nil {
			action = "move"
		}
		_, err := l.Invoke(context.Background(), Call{Action: action, Input: in, Connection: conn})
		e, ok := err.(*Error)
		if !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || !e.NoSideEffects {
			t.Fatalf("%s %v: %v", action, in["dn"], err)
		}
	}
}

func TestADPasswordIsQuotedUTF16LE(t *testing.T) {
	if got := adPassword("ab"); got != "\"\x00a\x00b\x00\"\x00" {
		t.Fatalf("%q", got)
	}
}

// Against a real directory: INCENTRU_TEST_LDAP_URI, e.g. ldap://127.0.0.1:11389 for
// `docker run -p 127.0.0.1:11389:389 -e LDAP_DOMAIN=example.org -e LDAP_ADMIN_PASSWORD=admin
// osixia/openldap:1.5.0`.
func TestLDAPAgainstADirectory(t *testing.T) {
	uri := os.Getenv("INCENTRU_TEST_LDAP_URI")
	if uri == "" {
		t.Skip("INCENTRU_TEST_LDAP_URI is not set")
	}
	password := os.Getenv("INCENTRU_TEST_LDAP_PASSWORD")
	if password == "" {
		password = "admin"
	}
	l, ctx := NewLDAP(), context.Background()
	conn := map[string]any{"uri": uri, "bind_dn": "cn=admin,dc=example,dc=org",
		"bind_password": password, "base_dn": "dc=example,dc=org"}
	do := func(action string, in map[string]any) map[string]any {
		t.Helper()
		out, err := l.Invoke(ctx, Call{Action: action, Input: in, Connection: conn})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}
	people, staff := "ou=People,dc=example,dc=org", "ou=Staff,dc=example,dc=org"
	ann := "uid=ann,ou=People,dc=example,dc=org"
	team := "cn=team,ou=People,dc=example,dc=org"
	for _, dn := range []string{"uid=ann2,ou=People,dc=example,dc=org", ann, "uid=ann,ou=Staff,dc=example,dc=org", team, people, staff} {
		_, _ = l.Invoke(ctx, Call{Action: "delete", Input: map[string]any{"dn": dn}, Connection: conn})
	}

	for _, ou := range []string{people, staff} {
		do("add", map[string]any{"dn": ou, "object_class": []any{"organizationalUnit"}})
	}
	do("add", map[string]any{"dn": ann, "object_class": []any{"inetOrgPerson"},
		"attributes": map[string]any{"cn": "Ann Lee", "sn": "Lee", "mail": "ann@example.org"}})
	do("add", map[string]any{"dn": team, "object_class": []any{"groupOfNames"},
		"attributes": map[string]any{"member": ann}})

	found := do("search", map[string]any{"filter": "(uid=ann)"})
	if found["count"] != 1 || found["rows"].([]any)[0].(map[string]any)["mail"] != "ann@example.org" {
		t.Fatalf("search: %v", found)
	}
	// This directory keeps when an entry was made and no sign-ins.
	known := do("search", map[string]any{"filter": "(uid=ann)", "facts": []any{"created_at", "last_sign_in"}})
	row := known["rows"].([]any)[0].(map[string]any)
	if at, err := time.Parse(time.RFC3339, fmt.Sprint(row["created_at"])); err != nil || time.Since(at) > time.Hour || row["last_sign_in"] != nil {
		t.Fatalf("facts: %v", row)
	}
	if not := known["not_kept"].(map[string]any); len(not) != 1 || not["last_sign_in"] != true {
		t.Fatalf("not kept: %v", not)
	}
	mod := do("modify", map[string]any{"dn": ann, "changes": map[string]any{
		"title": map[string]any{"op": "replace", "values": []any{"Engineer"}}}})
	if b, _ := mod["before"].(map[string]any); b == nil || len(b["title"].([]any)) != 0 {
		t.Fatalf("modify before a title: %v", mod)
	}
	mod = do("modify", map[string]any{"dn": ann, "changes": map[string]any{
		"title":        map[string]any{"op": "replace", "values": []any{"Lead"}},
		"userPassword": map[string]any{"op": "replace", "values": []any{"another-password"}}}})
	if b, _ := mod["before"].(map[string]any); b == nil || b["title"].([]any)[0] != "Engineer" || b["userPassword"] != nil {
		t.Fatalf("modify before values: %v", mod)
	}
	do("set_password", map[string]any{"dn": ann, "password": "a-new-password"})
	withHash := do("search", map[string]any{"filter": "(uid=ann)", "attributes": []any{"*"}})
	if row := withHash["rows"].([]any)[0].(map[string]any); row["userPassword"] != nil {
		t.Fatalf("a search read the password hash out: %v", row)
	}
	if out := do("group_add_member", map[string]any{"group_dn": team, "member_dn": ann}); out["changed"] != false {
		t.Fatalf("adding an existing member changed something: %v", out)
	}
	if out := do("find_available", map[string]any{"attribute": "uid", "candidate": "ann"}); out["value"] != "ann2" {
		t.Fatalf("find_available: %v", out)
	}
	if out := do("clone", map[string]any{"dn": ann, "new_dn": "uid=ann2,ou=People,dc=example,dc=org",
		"overrides": map[string]any{"cn": "Ann Two"}}); out["replayed_memberships"] != 1 {
		t.Fatalf("clone: %v", out)
	}
	if out := do("move", map[string]any{"dn": ann, "new_parent_dn": staff}); out["new_dn"] != "uid=ann,ou=Staff,dc=example,dc=org" {
		t.Fatalf("move: %v", out)
	}

	out, err := l.Test(ctx, conn)
	if err != nil || out["ok"] != true {
		t.Fatalf("test: %v %v", out, err)
	}
	checks := out["checks"].([]any)
	if checks[0].(map[string]any)["key"] != "reach" || checks[1].(map[string]any)["title"] != "Signed in as admin" ||
		checks[2].(map[string]any)["ok"] != nil || out["counts"].(map[string]any)["people"].(int) < 1 {
		t.Fatalf("test checks: %v", out)
	}
	disc, err := l.Discover(ctx, conn)
	if err != nil || len(disc["containers"].([]any)) < 2 || len(disc["object_classes"].([]any)) == 0 {
		t.Fatalf("discover: %v", err)
	}
	items, err := l.Search(ctx, conn, Query{Text: "Ann*)(", Limit: 5})
	if err != nil || len(items["items"].([]any)) != 0 {
		t.Fatalf("an escaped query matched: %v %v", items, err)
	}
	items, err = l.Search(ctx, conn, Query{Text: "ann", Limit: 5})
	if err != nil || len(items["items"].([]any)) != 2 || !strings.HasPrefix(items["items"].([]any)[0].(map[string]any)["label"].(string), "Ann") {
		t.Fatalf("search: %v %v", items, err)
	}

	bad := map[string]any{"uri": uri, "bind_dn": "cn=admin,dc=example,dc=org", "bind_password": "wrong"}
	if _, err := l.Test(ctx, bad); err == nil || err.(*Error).Code != agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED {
		t.Fatalf("a wrong password: %v", err)
	}
}
