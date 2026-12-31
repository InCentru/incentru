// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

func TestMembersOfALargeGroupAreReadInParts(t *testing.T) {
	const all = 100_000
	d := newLargeDirectory(all, 2)
	d.ad = true
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := heap()
	in := map[string]any{"group_dn": "CN=Everyone,DC=example,DC=org", "only_people": true, "nested": false, "page": ""}
	n, parts := 0, 0
	for {
		out, err := LDAP{Dial: d.dial}.Invoke(t.Context(), Call{Action: "list_group_members", Input: in, Connection: largeConn})
		if err != nil {
			t.Fatal(err)
		}
		rows := out["members"].([]any)
		n, parts = n+len(rows), parts+1
		if len(rows) > partRows {
			t.Fatalf("a part of %d", len(rows))
		}
		if parts == all/partRows/2 {
			if now := heap(); now > before+20<<20 {
				t.Errorf("half-way it holds %d MB more", (now-before)>>20)
			}
		}
		if out["next"] == nil {
			if out["more"] != false {
				t.Errorf("more after the last part")
			}
			break
		}
		in["page"] = out["next"]
	}
	if n != all {
		t.Errorf("%d members", n)
	}
	d.closed(t)
}

// Active Directory gives the first 1,500 members with a group and the rest when asked again.
func TestMembersAreReadWholeByReading(t *testing.T) {
	d := newLargeDirectory(3200, 3200)
	conn := map[string]any{"uri": "ldap://ldap.example.org", "bind_dn": "CN=reader,DC=example,DC=org", "bind_password": "pw"}
	n, in := 0, map[string]any{"group_dn": "CN=Everyone,DC=example,DC=org", "page": ""}
	for in["page"] != nil {
		out, err := LDAP{Dial: d.dial}.Invoke(t.Context(), Call{Action: "list_group_members", Input: in, Connection: conn})
		if err != nil {
			t.Fatal(err)
		}
		n += len(out["members"].([]any))
		in["page"] = out["next"]
	}
	if n != 3200 {
		t.Errorf("%d members", n)
	}
	d.closed(t)
}

func TestMembersPageIsForItsOwnList(t *testing.T) {
	d := newLargeDirectory(2000, 2)
	d.ad = true
	call := func(action string, in map[string]any) (map[string]any, error) {
		return LDAP{Dial: d.dial}.Invoke(t.Context(), Call{Action: action, Input: in, Connection: largeConn})
	}
	out, err := call("list_group_members", map[string]any{"group_dn": "CN=Few,DC=example,DC=org", "only_people": true})
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []struct {
		action string
		in     map[string]any
	}{{"search", map[string]any{"filter": "(cn=*)"}}, {"list_user_groups", map[string]any{"dn": "CN=Person 1,DC=example,DC=org"}}} {
		other.in["page"] = out["next"]
		if _, err := call(other.action, other.in); err == nil || !strings.Contains(err.Error(), "no longer there") {
			t.Errorf("%s went on with a list of members: %v", other.action, err)
		}
	}
	if _, err := call("list_group_members", map[string]any{"group_dn": "CN=Few,DC=example,DC=org", "page": out["next"]}); err != nil {
		t.Errorf("its own list: %v", err)
	}
	for _, name := range heldNames() {
		held.drop(name)
	}
	d.closed(t)
}

func heldNames() (names []string) {
	held.mu.Lock()
	defer held.mu.Unlock()
	for n := range held.m {
		names = append(names, n)
	}
	return names
}

// groupOnly is a directory with one group that refuses the requests with these numbers.
type groupOnly struct {
	members map[string]bool
	asked   int
	refuse  map[int]uint16
}

func (g *groupOnly) Modify(r *ldap.ModifyRequest) error {
	g.asked++
	if code := g.refuse[g.asked]; code != 0 {
		return ldap.NewError(code, errors.New("refused"))
	}
	for _, c := range r.Changes {
		for _, v := range c.Modification.Vals {
			if c.Operation == ldap.AddAttribute {
				g.members[v] = true
			} else {
				delete(g.members, v)
			}
		}
	}
	if len(g.members) == 0 {
		return ldap.NewError(ldap.LDAPResultObjectClassViolation, errors.New("empty"))
	}
	return nil
}

func TestManyMembersChangeInPartsOrNotAtAll(t *testing.T) {
	some := func(name string, n int) (out []string) {
		for i := range n {
			out = append(out, fmt.Sprintf("cn=%s %d", name, i))
		}
		return out
	}
	add, remove := some("new", 2500), some("old", 1500)
	for name, c := range map[string]struct {
		refuse    map[int]uint16
		requests  int
		left      int // how many of the old ones are in it after
		came      int
		says      string
		meanwhile bool
	}{
		"all of them":    {nil, 5, 0, 2500, "", false},
		"one refused":    {map[int]uint16{4: ldap.LDAPResultInsufficientAccessRights}, 7, 1500, 0, "Insufficient", false},
		"changed":        {map[int]uint16{2: ldap.LDAPResultAttributeOrValueExists}, 3, 1500, 0, "Exists", true},
		"not taken back": {map[int]uint16{3: ldap.LDAPResultBusy, 5: ldap.LDAPResultBusy}, 5, 1500, 1000, "1000 joined: cn=new 0, ", false},
	} {
		t.Run(name, func(t *testing.T) {
			g := &groupOnly{members: map[string]bool{}, refuse: c.refuse}
			for _, m := range remove {
				g.members[m] = true
			}
			meanwhile, err := writeMembers(g, "cn=team", "member", add, remove)
			if (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) || meanwhile != c.meanwhile {
				t.Errorf("%v, %v", meanwhile, err)
			}
			old, came := 0, 0
			for m := range g.members {
				if strings.Contains(m, "old") {
					old++
				} else {
					came++
				}
			}
			if g.asked != c.requests || old != c.left || came != c.came {
				t.Errorf("%d requests, %d stayed, %d came", g.asked, old, came)
			}
		})
	}
}

func TestMemberInputIsCheckedBeforeTheDirectoryIsAsked(t *testing.T) {
	conn := map[string]any{"base_dn": "ou=staff,dc=example,dc=org"}
	for _, c := range []struct {
		action string
		in     map[string]any
		says   string
	}{
		{"set_group_members", map[string]any{"group_dn": "Sales"}, "'members' is required"},
		{"set_group_members", map[string]any{"group_dn": "Sales", "members": []any{}}, "allow_empty"},
		{"set_group_members", map[string]any{"group_dn": "cn=x,dc=example,dc=org", "members": []any{"ann"}}, "write boundary"},
		{"set_group_members", map[string]any{"group_dn": "Sales", "members": []any{"cn=x,dc=example,dc=org"}}, "write boundary"},
		{"change_group_members", map[string]any{"group_dn": "Sales"}, "say who comes"},
		{"change_group_members", map[string]any{"add": []any{"ann"}}, `"group_dn" is required`},
		{"restore_group_members", map[string]any{"group_dn": "cn=x,ou=staff,dc=example,dc=org", "left": []any{"cn=x,dc=example,dc=org"}}, "write boundary"},
		{"list_group_members", map[string]any{}, `"group_dn" is required`},
		{"list_user_groups", map[string]any{"dn": "ann", "page": 2}, "'page' must be text"},
		{"set_group_members", map[string]any{"group_dn": "Sales", "members": []any{"ann"}}, ""},
	} {
		got := strings.Join(LDAP{}.Precheck(Call{Action: c.action, Input: c.in, Connection: conn}), "; ")
		if (got == "") != (c.says == "") || !strings.Contains(got, c.says) {
			t.Errorf("%s %v: %q", c.action, c.in, got)
		}
	}
}
