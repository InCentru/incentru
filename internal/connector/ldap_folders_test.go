// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/demo"
)

func runLDAP(t *testing.T, conn map[string]any, action string, in map[string]any) map[string]any {
	t.Helper()
	out, err := connector.NewLDAP().Invoke(t.Context(), connector.Call{Action: action, Input: in, Connection: conn})
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	return out
}

// Where groups list logins, a new group does too, with a number of its own.
func TestLDAPMakesAGroupLikeTheOthers(t *testing.T) {
	_, conn := serve(t, func(d *demo.Directory) {
		d.Add("ou=Unix,"+base, "objectClass", "organizationalUnit", "ou", "Unix")
		d.Add("cn=ops,ou=Unix,"+base, "objectClass", "posixGroup", "cn", "ops", "gidNumber", "5004", "memberUid", "ann")
		d.Add("uid=ann,"+base, "objectClass", "inetOrgPerson", "uid", "ann", "cn", "Ann Example", "mail", "ann@example.org")
	})
	made := runLDAP(t, conn, "create_group", map[string]any{"name": "web  team", "members": []any{"ann@example.org", "Ann Example"}})
	if made["dn"] != "cn=web team,ou=Unix,"+base || made["members"] != 1 {
		t.Fatalf("made %v", made)
	}
	e := search(t, conn, map[string]any{"filter": "(cn=web team)", "attributes": []any{"gidNumber", "memberUid", "objectClass"}})
	if got := fmt.Sprint(row(e, 0)); !strings.Contains(got, "5005") || !strings.Contains(got, "memberUid:ann") || !strings.Contains(got, "posixGroup") {
		t.Errorf("the group is %s", got)
	}
}

// A login that a group lists can be taken out after its account is gone.
func TestLDAPTakesOutALoginWithoutAnAccount(t *testing.T) {
	_, conn := serve(t, func(d *demo.Directory) {
		d.Add("cn=ops,"+base, "objectClass", "posixGroup", "cn", "ops", "gidNumber", "5004", "memberUid", "ann", "memberUid", "gone")
		d.Add("uid=ann,"+base, "objectClass", "inetOrgPerson", "uid", "ann", "cn", "Ann Example")
	})
	out := runLDAP(t, conn, "change_group_members", map[string]any{"group_dn": "ops", "remove": []any{"gone"}})
	if fmt.Sprint(out["left"]) != "[gone]" || out["stays"] != 1 {
		t.Errorf("changed %v", out)
	}
}

// A group with more members than one request takes is made, deleted and put back whole.
func TestLDAPMakesALargeGroup(t *testing.T) {
	const size = 1100
	_, conn := serve(t, func(d *demo.Directory) {
		for i := range size {
			d.Add(fmt.Sprintf("uid=p%d,%s", i, base), "objectClass", "inetOrgPerson", "uid", fmt.Sprintf("p%d", i), "cn", fmt.Sprintf("Person %d", i))
		}
	})
	var all []any
	for i := range size {
		all = append(all, fmt.Sprintf("uid=p%d,%s", i, base))
	}
	if made := runLDAP(t, conn, "create_group", map[string]any{"name": "Everybody", "parent_dn": base, "members": all}); made["members"] != size {
		t.Fatalf("made with %v members", made["members"])
	}
	gone := runLDAP(t, conn, "delete_group", map[string]any{"group_dn": "Everybody", "with_members": true})
	runLDAP(t, conn, "put_back", map[string]any{"dn": gone["dn"], "id": gone["id"], "before": gone["before"]})
	same := runLDAP(t, conn, "compare_group_members", map[string]any{"group_dn": "Everybody", "members": all})
	if same["stays"] != size {
		t.Errorf("%v of %d members came back", same["stays"], size)
	}
}

func TestLDAPListsAccountsByTheirDates(t *testing.T) {
	at := func(days int) string { return time.Now().UTC().AddDate(0, 0, days).Format("20060102150405Z") }
	_, conn := serve(t, func(d *demo.Directory) {
		person := func(uid string, attrs ...string) {
			d.Add("uid="+uid+","+base, append([]string{"objectClass", "inetOrgPerson", "uid", uid, "cn", uid}, attrs...)...)
		}
		person("old", "authTimestamp", at(-200), "passwordExpirationTime", at(5))
		person("new", "authTimestamp", at(-2), "passwordExpirationTime", at(50))
		person("off", "authTimestamp", at(-300), "pwdAccountLockedTime", "000001010000Z")
		person("never", "createTimestamp", at(-400), "passwordExpirationTime", at(-1))
		person("starter", "createTimestamp", at(-3))
		person("shut", "pwdAccountLockedTime", at(0))
	})
	for _, c := range []struct {
		action string
		in     map[string]any
		want   string
	}{
		{"list_unused_accounts", map[string]any{}, "old"},
		{"list_unused_accounts", map[string]any{"days": 1}, "old new"},
		{"list_unused_accounts", map[string]any{"with_never": true, "with_turned_off": true}, "old off never"},
		{"list_passwords_ending", map[string]any{}, "old"},
		{"list_passwords_ending", map[string]any{"days": 60, "with_ended": true}, "old new never"},
		{"list_locked_accounts", map[string]any{}, "shut"},
	} {
		out := runLDAP(t, conn, c.action, c.in)
		var got []string
		for _, r := range out["accounts"].([]any) {
			got = append(got, r.(map[string]any)["login"].(string))
		}
		if strings.Join(got, " ") != c.want || out["is_kept"] != true {
			t.Errorf("%s %v: %v, want %s (%v)", c.action, c.in, got, c.want, out["why_not"])
		}
	}
	for _, days := range []any{0, -1, 1.5} {
		if _, err := connector.NewLDAP().Invoke(t.Context(), connector.Call{Action: "list_unused_accounts", Input: map[string]any{"days": days}, Connection: conn}); err == nil {
			t.Errorf("%v days are taken", days)
		}
	}
}
