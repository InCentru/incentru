// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"reflect"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func TestLDAPSetsDetailsOfTheIndex(t *testing.T) {
	const dn = "cn=Ada Example,ou=People,dc=example,dc=org"
	k := Builtin().Module("ldap").Index.Kinds[0]
	name := k.Set["title"]
	for _, c := range []struct {
		set             *contract.IndexSet
		directory, attr string
	}{
		{&name, "other", "displayName"},
		{k.Facts[0].Set, "active_directory", "title"},
		{k.Facts[1].Set, "active_directory", "department"},
		{k.Facts[1].Set, "other", "departmentNumber"},
		{k.Facts[1].Set, "", "departmentNumber"},
	} {
		conn := map[string]any{}
		if c.directory != "" {
			conn["directory_type"] = c.directory
		}
		for value, values := range map[string][]any{"Finance": {"Finance"}, "": {}} {
			in, err := SetInput(c.set, conn, dn, value)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"dn": dn, "changes": map[string]any{c.attr: map[string]any{"op": "replace", "values": values}}}
			if c.set.Action != "modify" || !reflect.DeepEqual(in, want) {
				t.Errorf("%s in %q to %q: %#v", c.attr, c.directory, value, in)
			}
		}
	}
}
