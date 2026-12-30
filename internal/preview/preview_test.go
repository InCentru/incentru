// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/connector"
)

func ldapChange(action string, input map[string]any) *Plan {
	return For(Change{Connector: connector.LDAP{}, Connection: "Example Directory", Action: action, Input: input})
}

func entry(attrs map[string]any) map[string]any {
	return map[string]any{"entries": []any{map[string]any{"dn": "cn=Priya Nair,ou=people,dc=example,dc=org", "attributes": attrs}}}
}

const priya = "cn=Priya Nair,ou=people,dc=example,dc=org"

func TestLDAPUnlockShowsLockedThenUnlocked(t *testing.T) {
	p := ldapChange("unlock", map[string]any{"dn": priya})
	if p.Read != "search" || p.ReadInput["base_dn"] != priya || p.ReadInput["scope"] != "base" {
		t.Fatalf("read: %s %v", p.Read, p.ReadInput)
	}
	got := p.Make(entry(map[string]any{"lockoutTime": []any{"133000000000000000"}, "displayName": []any{"Priya Nair"}}),
		false, time.Now(), nil)
	if got.Summary != "Unlock Priya Nair’s account (Example Directory)" || got.Undo != "yes" || got.ReadAt.IsZero() {
		t.Fatalf("preview: %+v", got)
	}
	if r := got.Rows[0]; r.Field != "Account" || r.Before != "locked" || r.After != "unlocked" || !r.HasBefore {
		t.Fatalf("row: %+v", r)
	}
}

func TestLDAPDisableShowsTurnedOnThenOff(t *testing.T) {
	got := ldapChange("disable", map[string]any{"dn": priya}).Make(entry(map[string]any{"userAccountControl": []any{"512"}}),
		false, time.Now(), nil)
	if r := got.Rows[0]; r.Before != "turned on" || r.After != "turned off" || got.Target != "Priya Nair" {
		t.Fatalf("preview: %+v", got)
	}
}

func TestLDAPModifyShowsEachAttributeBeforeAndAfter(t *testing.T) {
	p := ldapChange("modify", map[string]any{"dn": priya, "changes": map[string]any{
		"title":        map[string]any{"op": "replace", "values": []any{"Engineer"}},
		"userPassword": map[string]any{"op": "replace", "values": []any{"s3cret"}},
	}})
	attrs, _ := p.ReadInput["attributes"].([]any)
	for _, a := range attrs {
		if a == "userPassword" {
			t.Fatalf("a credential is read: %v", attrs)
		}
	}
	got := p.Make(entry(map[string]any{"title": []any{"Analyst"}}), false, time.Now(), nil)
	if got.Undo != "yes" || !strings.Contains(got.UndoHow, "Passwords cannot be restored") {
		t.Fatalf("undo: %s %s", got.Undo, got.UndoHow)
	}
	if r := got.Rows[0]; r.Field != "title" || r.Before != "Analyst" || r.After != "Engineer" {
		t.Fatalf("title: %+v", r)
	}
	if r := got.Rows[1]; r.After != "a new value" || r.Before != "" || r.HasBefore {
		t.Fatalf("password: %+v", r)
	}
}

func TestLDAPPasswordAloneCannotBeUndone(t *testing.T) {
	p := ldapChange("modify", map[string]any{"dn": priya, "changes": map[string]any{
		"unicodePwd": map[string]any{"op": "replace", "values": []any{"private"}},
	}})
	if p.Undo != "no" || !strings.Contains(p.UndoHow, "Passwords cannot be restored") {
		t.Fatalf("undo: %s %s", p.Undo, p.UndoHow)
	}
}

func TestLDAPRestoreShowsAnAttributeComingOff(t *testing.T) {
	p := ldapChange("restore", map[string]any{"dn": priya, "before": map[string]any{"title": []any{}}})
	got := p.Make(entry(map[string]any{"title": []any{"Engineer"}}), false, time.Now(), nil)
	if r := got.Rows[0]; r.Field != "title" || r.Before != "Engineer" || r.After != "nothing" {
		t.Fatalf("title: %+v", r)
	}
}

func TestLDAPDeleteCannotBeUndone(t *testing.T) {
	got := ldapChange("delete", map[string]any{"dn": priya}).Make(nil, true, time.Now(), nil)
	if got.Undo != "no" || !got.ReadFailed || got.Summary != "Delete Priya Nair (Example Directory)" {
		t.Fatalf("preview: %+v", got)
	}
}

func TestOtherChangesShowWhatTheySet(t *testing.T) {
	p := For(Change{Connector: connector.HTTP{}, Connection: "Helpdesk", Action: "request",
		Input: map[string]any{"method": "DELETE", "path": "/tickets/7"}})
	if p.Read != "" {
		t.Fatalf("a read was invented: %s", p.Read)
	}
	got := p.Make(nil, false, time.Now(), nil)
	if got.Undo != "no" || got.Rows[0].After != "DELETE /tickets/7" {
		t.Fatalf("preview: %+v", got)
	}
}

func TestHideKeepsKnownValuesAsPlaceholders(t *testing.T) {
	hide := func(s string) string {
		if s == "Priya Nair" {
			return "[person 1]"
		}
		return s
	}
	got := ldapChange("enable", map[string]any{"dn": priya}).Make(entry(map[string]any{"displayName": []any{"Priya Nair"}}),
		false, time.Now(), hide)
	if got.Target != "[person 1]" || got.Summary != "Turn on [person 1]’s account (Example Directory)" {
		t.Fatalf("preview: %+v", got)
	}
}

func TestWords(t *testing.T) {
	for in, want := range map[string]string{"set_password": "Set password", "displayName": "Display name"} {
		if got := Humanize(in); got != want {
			t.Errorf("Humanize(%q) = %q", in, got)
		}
	}
	if Words(true) != "yes" || Words(nil) != "nothing" || Words([]any{"a", "b"}) != "a, b" {
		t.Error("words")
	}
}

func TestLDAPGroupPreviewReadsEveryKindOfGroup(t *testing.T) {
	for member, want := range map[string]string{
		"uid=ada,ou=people,dc=example,dc=org": "(|(member=uid=ada,ou=people,dc=example,dc=org)(uniqueMember=uid=ada,ou=people,dc=example,dc=org)(memberUid=ada))",
		`uid=a\28b,dc=example,dc=org`:         `(|(member=uid=a\5c28b,dc=example,dc=org)(uniqueMember=uid=a\5c28b,dc=example,dc=org)(memberUid=a\28b))`,
		priya:                                 "(|(member=" + priya + ")(uniqueMember=" + priya + "))",
	} {
		p := ldapChange("group_remove_member", map[string]any{"group_dn": "cn=sales,ou=groups,dc=example,dc=org", "member_dn": member})
		if p.ReadInput["filter"] != want {
			t.Errorf("filter: %v, want %s", p.ReadInput["filter"], want)
		}
	}
}

func TestLDAPUnlockDirectoryLocks(t *testing.T) {
	p := ldapChange("unlock", map[string]any{"dn": priya})
	for _, tt := range []struct{ attr, value, before, after string }{
		{"accountUnlockTime", "29990101000000Z", "locked", "unlocked"},
		{"accountUnlockTime", "19700101000000Z", "locked", "unlocked"},
		{"accountUnlockTime", "20000101000000Z", "not locked", "not locked"},
		{"passwordRetryCount", "2", "", "failed sign-ins set back to 0"},
		{"krbLoginFailedCount", "0", "", "unlocked"},
		{"objectClass", "ipaObject", "", "unlocked"},
	} {
		if !slices.Contains(p.ReadInput["attributes"].([]any), any(tt.attr)) {
			t.Errorf("missing %s in %v", tt.attr, p.ReadInput)
		}
		got := p.Make(entry(map[string]any{tt.attr: tt.value}), false, time.Now(), nil)
		if r := got.Rows[0]; r.Before != tt.before || r.After != tt.after {
			t.Errorf("%s %s: %+v", tt.attr, tt.value, r)
		}
	}
}
