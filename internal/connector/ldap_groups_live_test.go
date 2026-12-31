// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/demo"
)

type realDirectory struct {
	name     string
	conn     map[string]any
	group    string // the class of its groups
	mayEmpty bool
}

// realDirectories are the sample directory and the real ones the other live tests describe.
func realDirectories(t *testing.T) []realDirectory {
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
	_, sample := serve(t, func(*demo.Directory) {})
	real := func(uri, bind, password string) map[string]any {
		return map[string]any{"uri": uri, "bind_dn": bind, "bind_password": password, "base_dn": "dc=example,dc=org"}
	}
	domain := real(ad.LDAPS, "CN=Administrator,CN=Users,DC=example,DC=org", ad.Password)
	domain["ca_cert"], domain["directory_type"] = ad.CA, "active_directory"
	return []realDirectory{
		{"sample", sample, "groupOfNames", false},
		{"OpenLDAP", real(os.Getenv("INCENTRU_TEST_LDAP_URI"), "cn=admin,dc=example,dc=org", "admin"), "groupOfNames", false},
		{"389 Directory Server", real(os.Getenv("INCENTRU_TEST_389"), "cn=Directory Manager", "Test-Admin-Pass1"), "groupOfNames", true},
		{"Active Directory", domain, "group", true},
	}
}

func TestLDAPGroupsAgainstRealDirectories(t *testing.T) {
	for _, d := range realDirectories(t) {
		t.Run(d.name, func(t *testing.T) {
			if d.conn["uri"] == "" {
				t.Skip("no address for this directory")
			}
			const root = "ou=Nested,dc=example,dc=org"
			isAD := d.group == "group"
			person := func(name string) string { return "cn=Nest " + name + "," + root }
			group := func(name string) string { return "cn=Nest " + name + "," + root }
			try := func(action string, in map[string]any) (map[string]any, error) {
				return connector.NewLDAP().Invoke(context.WithoutCancel(t.Context()), connector.Call{Action: action, Input: in, Connection: d.conn})
			}
			do := func(action string, in map[string]any) map[string]any {
				t.Helper()
				out, err := try(action, in)
				if err != nil {
					t.Fatalf("%s: %v", action, err)
				}
				return out
			}
			people := []string{"Ann", "Ben", "Cy", "Dee"}
			groups := []string{"Top", "Mid", "Low", "Unique", "Posix"}
			clear := func() {
				for _, n := range append(slices.Clone(groups), people...) {
					_, _ = try("delete", map[string]any{"dn": group(n)})
				}
				_, _ = try("delete", map[string]any{"dn": root})
			}
			clear()
			do("add", map[string]any{"dn": root, "object_class": []any{"organizationalUnit"}})
			t.Cleanup(clear)
			for _, n := range people {
				low := strings.ToLower(n)
				attrs, class := map[string]any{"sn": n, "mail": "nest." + low + "@example.org", "displayName": "Nest " + n}, "inetOrgPerson"
				if isAD {
					class, attrs["sAMAccountName"] = "user", "nest."+low
				} else {
					attrs["uid"] = "nest." + low
				}
				do("add", map[string]any{"dn": person(n), "object_class": []any{class}, "attributes": attrs})
			}
			// Low has Top in it, so the groups go round.
			made := func(name string, members ...any) {
				do("add", map[string]any{"dn": group(name), "object_class": []any{d.group}, "attributes": map[string]any{"member": members}})
			}
			made("Low", person("Cy"))
			made("Mid", person("Ben"), group("Low"))
			made("Top", person("Ann"), group("Mid"))
			do("group_add_member", map[string]any{"group_dn": group("Low"), "member_dn": group("Top")})

			// said is a list as "name kind direct way", sorted.
			said := func(out map[string]any, key string) string {
				var got []string
				for _, r := range out[key].([]any) {
					m := r.(map[string]any)
					line := strings.TrimPrefix(fmt.Sprint(m["name"]), "Nest ")
					if m["direct"] != true {
						line += " by " + strings.ReplaceAll(strings.Trim(fmt.Sprint(m["way"]), "[]"), "Nest ", "")
					}
					got = append(got, line)
				}
				slices.Sort(got)
				return strings.Join(got, "; ")
			}
			members := func(g string, in map[string]any) string {
				t.Helper()
				ask := map[string]any{"group_dn": g}
				for k, v := range in {
					ask[k] = v
				}
				return said(do("list_group_members", ask), "members")
			}
			is := func(what, got, want string) {
				t.Helper()
				if got != want {
					t.Errorf("%s:\n got %s\nwant %s", what, got, want)
				}
			}
			is("everybody", members(group("Top"), nil), "Ann; Ben by Mid; Cy by Mid Low; Low by Mid; Mid")
			is("only people", members("Nest Top", map[string]any{"only_people": true}), "Ann; Ben by Mid; Cy by Mid Low")
			is("direct", members(group("Top"), map[string]any{"nested": false}), "Ann; Mid")
			main := ""
			if isAD {
				main = "Domain Users; "
			}
			is("groups", said(do("list_user_groups", map[string]any{"dn": "nest.cy"}), "groups"),
				strings.TrimPrefix(map[bool]string{true: "Domain Users; Low; Mid by Low; Top by Low Mid; Users by Domain Users", false: "Low; Mid by Low; Top by Low Mid"}[isAD], ""))
			is("direct groups", said(do("list_user_groups", map[string]any{"dn": person("Cy"), "nested": false}), "groups"), main+"Low")
			is("a group's groups", said(do("list_user_groups", map[string]any{"dn": group("Mid"), "nested": true}), "groups"), "Low by Top; Top")
			if isAD {
				got := strings.Split(members("Domain Users", map[string]any{"only_people": true}), "; ")
				for _, name := range []string{"Ann", "Ben", "Cy", "Dee"} {
					if !slices.Contains(got, name) {
						t.Errorf("%s has the group as main one and is not among its people: %q", name, got)
					}
				}
				if _, err := try("set_group_members", map[string]any{"group_dn": "Domain Users", "members": []any{"nest.ann"}}); err == nil || !strings.Contains(err.Error(), "main group") {
					t.Errorf("took out accounts whose main group it is: %v", err)
				}
				if got := do("change_group_members", map[string]any{"group_dn": "Domain Users", "add": []any{"nest.ann"}}); got["changed"] != false {
					t.Errorf("added an account to its main group: %v", got)
				}
			}

			// The members are set by login, address and DN, and come back with the undo.
			direct := map[string]any{"nested": false}
			wanted := []any{"nest.cy", "nest.dee@example.org", person("Ben"), ""}
			diff := do("compare_group_members", map[string]any{"group_dn": group("Mid"), "members": wanted})
			if len(diff["joins"].([]any)) != 2 || len(diff["leaves"].([]any)) != 1 || diff["stays"] != 1 || diff["name"] != "Nest Mid" {
				t.Errorf("compared: %v", diff)
			}
			undo := func(out map[string]any) map[string]any {
				return map[string]any{"group_dn": out["group_dn"], "joined": out["joined"], "left": out["left"]}
			}
			set := do("set_group_members", map[string]any{"group_dn": "nest mid", "members": wanted})
			is("set", members(group("Mid"), direct), "Ben; Cy; Dee")
			if again := do("set_group_members", map[string]any{"group_dn": group("Mid"), "members": wanted}); again["changed"] != false {
				t.Errorf("set twice: %v", again)
			}
			// What somebody else changes in between stays.
			do("group_add_member", map[string]any{"group_dn": group("Mid"), "member_dn": person("Ann")})
			do("restore_group_members", undo(set))
			is("undone", members(group("Mid"), direct), "Ann; Ben; Low")
			changed := do("change_group_members", map[string]any{"group_dn": group("Mid"), "add": []any{"Nest Dee", "nest.ben"}, "remove": []any{"nest.ann", "nest.cy"}})
			is("changed", members(group("Mid"), direct), "Ben; Dee; Low")
			do("restore_group_members", undo(changed))
			is("changed back", members(group("Mid"), direct), "Ann; Ben; Low")

			// Nothing changes for a name nobody has.
			_, err := try("set_group_members", map[string]any{"group_dn": group("Mid"), "members": []any{"nest.ann", "nest.nobody", person("Gone")}})
			if err == nil || !strings.Contains(err.Error(), "nest.nobody, "+person("Gone")) {
				t.Errorf("unknown names: %v", err)
			}
			for _, in := range []map[string]any{{"members": []any{}}, {"members": []any{" "}}} {
				in["group_dn"] = group("Mid")
				if _, err := try("set_group_members", in); err == nil || !strings.Contains(err.Error(), "allow_empty") {
					t.Errorf("emptied the group: %v", err)
				}
			}
			is("refused", members(group("Mid"), direct), "Ann; Ben; Low")
			emptied, err := try("set_group_members", map[string]any{"group_dn": group("Mid"), "members": []any{}, "allow_empty": true})
			if d.mayEmpty != (err == nil) {
				t.Errorf("a group with nobody in it: %v", err)
			}
			if err == nil {
				is("emptied", members(group("Mid"), direct), "")
				do("restore_group_members", undo(emptied))
			}
			is("after emptying", members(group("Mid"), direct), "Ann; Ben; Low")
			if isAD {
				return
			}

			// Groups that list their members in other ways.
			do("add", map[string]any{"dn": group("Unique"), "object_class": []any{"groupOfUniqueNames"}, "attributes": map[string]any{"uniqueMember": person("Ann")}})
			do("add", map[string]any{"dn": group("Posix"), "object_class": []any{"posixGroup"}, "attributes": map[string]any{"gidNumber": "7001", "memberUid": []any{"nest.ann", "nest.left"}}})
			is("logins", members(group("Posix"), nil), "Ann; nest.left")
			is("groups of all kinds", said(do("list_user_groups", map[string]any{"dn": "nest.ann", "nested": false}), "groups"), "Mid; Posix; Top; Unique")
			for name, was := range map[string]string{"Unique": "Ann", "Posix": "Ann; nest.left"} {
				set := do("set_group_members", map[string]any{"group_dn": group(name), "members": []any{person("Ben"), "nest.dee"}})
				is(name, members(group(name), nil), "Ben; Dee")
				do("restore_group_members", undo(set))
				is(name+" undone", members(group(name), nil), was)
			}
		})
	}
}
