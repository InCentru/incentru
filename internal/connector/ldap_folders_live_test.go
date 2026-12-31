// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/demo"
)

// Every change of groups and folders, and its undo, leaves the directory as it was.
func TestLDAPFoldersAgainstRealDirectories(t *testing.T) {
	for _, d := range realDirectories(t) {
		t.Run(d.name, func(t *testing.T) {
			if d.conn["uri"] == "" {
				t.Skip("no address for this directory")
			}
			const root = "ou=Offices Test,dc=example,dc=org"
			isAD := d.group == "group"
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
			refused := func(want, action string, in map[string]any) {
				t.Helper()
				if _, err := try(action, in); err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%s %v: %v, want %q", action, in, err, want)
				}
			}
			clear := func() {
				out, err := try("search", map[string]any{"base_dn": root, "filter": "(objectClass=*)", "attributes": []any{"cn"}})
				if err != nil {
					return
				}
				var dns []string
				for _, e := range out["entries"].([]any) {
					dns = append(dns, e.(map[string]any)["dn"].(string))
				}
				slices.SortFunc(dns, func(a, b string) int { return strings.Count(b, ",") - strings.Count(a, ",") })
				for _, dn := range dns {
					_, _ = try("delete", map[string]any{"dn": dn})
				}
			}
			clear()
			t.Cleanup(clear)
			// state is everything under the root, with what a person sees of it.
			state := func() string {
				t.Helper()
				out := do("search", map[string]any{"base_dn": root, "filter": "(objectClass=*)",
					"attributes": []any{"cn", "ou", "description", "member", "groupType", "sAMAccountName", "mail"}})
				var lines []string
				for _, e := range out["entries"].([]any) {
					m := e.(map[string]any)
					attrs := m["attributes"].(map[string]any)
					line := strings.ToLower(m["dn"].(string))
					for _, k := range []string{"cn", "ou", "description", "member", "groupType", "sAMAccountName", "mail"} {
						for name, v := range attrs {
							if strings.EqualFold(name, k) {
								vals := strings.Split(strings.ToLower(fmt.Sprint(v)), " cn=")
								slices.Sort(vals)
								line += fmt.Sprint(" ", k, vals)
							}
						}
					}
					lines = append(lines, line)
				}
				slices.Sort(lines)
				return strings.Join(lines, "\n")
			}
			same := func(what, want string) {
				t.Helper()
				if got := state(); got != want {
					t.Errorf("%s left\n%s\nwant\n%s", what, got, want)
				}
			}

			made := do("create_folder", map[string]any{"name": "Offices Test", "description": "Where people work"})
			if !strings.EqualFold(made["dn"].(string), root) {
				t.Fatalf("made %v", made)
			}
			people := do("create_folder", map[string]any{"name": "Test People", "parent_dn": "Offices Test"})["dn"].(string)
			groups := do("create_folder", map[string]any{"name": "Test Groups", "parent_dn": root})["dn"].(string)
			for _, n := range []string{"Ann", "Ben"} {
				attrs, class := map[string]any{"sn": n, "mail": strings.ToLower(n) + ".office@example.org"}, "inetOrgPerson"
				if isAD {
					class, attrs["sAMAccountName"] = "user", "office."+strings.ToLower(n)
				} else {
					attrs["uid"] = "office." + strings.ToLower(n)
				}
				do("add", map[string]any{"dn": "cn=Office " + n + "," + people, "object_class": []any{class}, "attributes": attrs})
			}

			empty := state()
			team := do("create_group", map[string]any{"name": "Office Team", "description": "Everybody", "parent_dn": "Test Groups", "members": []any{"office.ann", "Office Ben"}})
			if team["members"] != 2 {
				t.Errorf("made %v", team)
			}
			refused("already", "create_group", map[string]any{"name": "Office Team", "members": []any{"office.ann"}})
			refused("not in the directory", "create_group", map[string]any{"name": "Office Other", "members": []any{"office.nobody"}})
			do("delete", map[string]any{"dn": team["dn"], "if_unchanged": team["after"]})
			same("undoing a new group", empty)
			if !d.mayEmpty && d.name != "sample" {
				refused("nobody in it", "create_group", map[string]any{"name": "Office Empty", "parent_dn": groups})
			}
			team = do("create_group", map[string]any{"name": "Office Team", "description": "Everybody", "parent_dn": "Test Groups", "members": []any{"office.ann", "Office Ben"}})
			do("create_group", map[string]any{"name": "Office All", "parent_dn": groups, "members": []any{"Office Team"}})
			full := state()

			changed := do("update_group", map[string]any{"group_dn": "Office Team", "description": "Nobody else"})
			if !strings.Contains(state(), "nobody else") {
				t.Error("the description did not change")
			}
			do("restore", map[string]any{"dn": changed["dn"], "before": changed["before"], "if_unchanged": changed["after"]})
			same("undoing a new description", full)

			refused("with_members", "delete_group", map[string]any{"group_dn": "Office Team"})
			gone := do("delete_group", map[string]any{"group_dn": "Office Team", "with_members": true})
			if strings.Contains(state(), "office team") && d.name != "sample" && d.name != "OpenLDAP" {
				t.Errorf("after deleting the group:\n%s", state())
			}
			back := do("put_back", map[string]any{"dn": gone["dn"], "id": gone["id"], "before": gone["before"]})
			if fmt.Sprint(back["missing"]) != "[]" || back["same_entry"] != isAD {
				t.Errorf("put back %v", back)
			}
			same("putting a group back", full)

			refused("not empty", "delete_folder", map[string]any{"dn": "Test Groups"})
			refused("not a folder", "delete_folder", map[string]any{"dn": "dc=example,dc=org"})
			spare := do("create_folder", map[string]any{"name": "Test Spare", "description": "Not used", "parent_dn": root})
			spared := state()
			gone = do("delete_folder", map[string]any{"dn": "Test Spare"})
			same("deleting a folder", full)
			do("put_back", map[string]any{"dn": gone["dn"], "id": gone["id"], "before": gone["before"]})
			same("putting a folder back", spared)
			do("delete_folder", map[string]any{"dn": spare["dn"]})

			moved := do("rename_folder", map[string]any{"dn": "Test People", "name": "Test Staff"})
			if now := state(); strings.Contains(now, "test people") || !strings.Contains(now, "member[cn=office ann,ou=test staff") && !strings.Contains(now, "cn=office ann,ou=test staff") {
				t.Errorf("after renaming:\n%s", now)
			}
			if moved["links_left"] != 0 || moved["all_checked"] != true {
				t.Errorf("renaming said %v", moved)
			}
			do("rename_folder_back", map[string]any{"dn": moved["new_dn"], "name": moved["old_name"]})
			same("giving a folder its old name", full)
			// A name that differs only in its case is the same DN, so no group is out of date.
			moved = do("rename_folder", map[string]any{"dn": "Test People", "name": "TEST people"})
			if moved["links_fixed"] != 0 || moved["links_left"] != 0 || moved["all_checked"] != true {
				t.Errorf("a new case said %v", moved)
			}
			do("rename_folder_back", map[string]any{"dn": moved["new_dn"], "name": moved["old_name"]})
			refused("already", "rename_folder", map[string]any{"dn": "Test People", "name": "Test Groups"})

			if !isAD {
				if out := do("list_deleted", map[string]any{}); out["is_kept"] != false || out["why_not"] == nil {
					t.Errorf("deleted entries: %v", out)
				}
				refused("only Active Directory", "restore_deleted", map[string]any{"id": "6f9619ff-8b86-d011-b42d-00c04fc964ff"})
				return
			}
			for kind, types := range map[string]map[string]string{
				"security": {"": "-2147483646", "global": "-2147483646", "domain_local": "-2147483644", "universal": "-2147483640"},
				"mail":     {"global": "2", "domain_local": "4", "universal": "8"},
			} {
				for scope, want := range types {
					in := map[string]any{"name": "Office Scope", "parent_dn": groups, "kind": kind}
					if scope != "" {
						in["scope"] = scope
					}
					g := do("create_group", in)
					if !strings.Contains(state(), "groupType[["+want+"]]") {
						t.Errorf("%s %s made\n%s", kind, scope, state())
					}
					do("delete", map[string]any{"dn": g["dn"], "if_unchanged": g["after"]})
				}
			}
			do("delete", map[string]any{"dn": "cn=Office Ann," + people})
			without := state()
			find := func() map[string]any {
				t.Helper()
				var newest map[string]any
				for _, e := range do("list_deleted", map[string]any{"query": "office ann"})["deleted"].([]any) {
					m := e.(map[string]any)
					if newest == nil || m["deleted_at"].(string) >= newest["deleted_at"].(string) {
						newest = m
					}
				}
				return newest
			}
			was := find()
			if was["name"] != "Office Ann" || !strings.EqualFold(was["was_in"].(string), people) {
				t.Fatalf("deleted: %v", was)
			}
			if one := do("list_deleted", map[string]any{"id": was["id"]}); one["count"] != 1 {
				t.Errorf("by its id: %v", one)
			}
			again := do("restore_deleted", map[string]any{"id": was["id"]})
			if !strings.EqualFold(again["dn"].(string), "cn=Office Ann,"+people) {
				t.Errorf("restored %v", again)
			}
			t.Logf("restored: %v", again)
			do("delete", map[string]any{"dn": again["dn"], "if_unchanged": again["after"]})
			same("undoing a restore", without)
			into := do("restore_deleted", map[string]any{"id": find()["id"], "parent_dn": "Test Groups"})
			if !strings.EqualFold(into["dn"].(string), "cn=Office Ann,"+groups) {
				t.Errorf("restored %v", into)
			}
		})
	}
}

// The lists of accounts give who is on them, or say why the directory can't tell.
func TestLDAPAccountListsAgainstRealDirectories(t *testing.T) {
	for _, d := range realDirectories(t) {
		t.Run(d.name, func(t *testing.T) {
			if d.conn["uri"] == "" {
				t.Skip("no address for this directory")
			}
			for action, in := range map[string]map[string]any{
				"list_unused_accounts": {"days": 1, "with_never": true}, "list_passwords_ending": {"days": 400, "with_ended": true}, "list_locked_accounts": {},
			} {
				started := time.Now()
				out, err := connector.NewLDAP().Invoke(t.Context(), connector.Call{Action: action, Input: in, Connection: d.conn})
				if err != nil {
					t.Errorf("%s: %v", action, err)
					continue
				}
				rows, _ := out["accounts"].([]any)
				if len(rows) == 0 && out["why_not"] == nil && out["no_date"] == nil && action != "list_locked_accounts" {
					t.Errorf("%s says nothing: %v", action, out)
				}
				t.Logf("%s: %d accounts, %v, %v in %v", action, len(rows), out["why_not"], out["no_date"], time.Since(started).Round(time.Millisecond))
			}
		})
	}
}

// A connection can't rename or delete the folder it works in, or the one its own account is in.
func TestLDAPKeepsTheFoldersAConnectionNeeds(t *testing.T) {
	_, conn := serve(t, func(d *demo.Directory) {
		d.Add("ou=Staff,"+base, "objectClass", "organizationalUnit", "ou", "Staff")
		d.Add("ou=Service,"+base, "objectClass", "organizationalUnit", "ou", "Service")
		d.BindDN = "uid=helper,ou=Service," + base
	})
	narrow := maps.Clone(conn)
	narrow["base_dn"] = "ou=Staff," + base
	for _, c := range []struct {
		conn map[string]any
		in   map[string]any
		want string
	}{
		{narrow, map[string]any{"dn": "Staff", "name": "People"}, "looks for everything in it"},
		{conn, map[string]any{"dn": "Service", "name": "Other"}, "signs in with is in it"},
		{conn, map[string]any{"dn": "ou=Staff," + base, "name": "People"}, ""},
	} {
		_, err := connector.NewLDAP().Invoke(t.Context(), connector.Call{Action: "rename_folder", Input: c.in, Connection: c.conn})
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%v: %v, want %q", c.in, err, c.want)
		}
	}
}
