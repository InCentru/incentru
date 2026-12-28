// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"slices"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

func TestDirectoryComputesMemberOf(t *testing.T) {
	d := NewDirectory("example")
	addr, err := d.ListenAndServe(t.Context(), "127.0.0.1:0", make(chan error, 1))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := ldap.DialURL("ldap://" + addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Bind(d.BindDN, d.Password); err != nil {
		t.Fatal(err)
	}

	engineering := "cn=engineering,ou=groups," + BaseDN
	admins := "cn=administrators,ou=groups," + BaseDN
	filter := "(&(uid=omar.haddad)(memberOf=" + engineering + "))"
	search := func(attrs ...string) *ldap.Entry {
		t.Helper()
		res, err := conn.Search(ldap.NewSearchRequest(PeopleDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
			0, 0, false, filter, attrs, nil))
		if err != nil || len(res.Entries) != 1 {
			t.Fatalf("search %v: %+v, %v", attrs, res, err)
		}
		return res.Entries[0]
	}
	if got := search("*").GetAttributeValues("memberOf"); len(got) != 0 {
		t.Errorf("wildcard returned memberOf: %v", got)
	}
	if got := search("memberOf").GetAttributeValues("memberOf"); !slices.Equal(got, []string{engineering, admins}) {
		t.Errorf("memberOf: %v", got)
	}
	change := ldap.NewModifyRequest(admins, nil)
	change.Delete("member", []string{personDN("omar.haddad")})
	if err := conn.Modify(change); err != nil {
		t.Fatal(err)
	}
	if got := search("memberOf").GetAttributeValues("memberOf"); !slices.Equal(got, []string{engineering}) {
		t.Errorf("memberOf after group changed: %v", got)
	}
}
