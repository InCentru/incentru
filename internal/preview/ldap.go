// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/i18n"

	"github.com/go-ldap/ldap/v3"

	"github.com/InCentru/incentru/internal/connector"
)

// nameAttrs are read with every entry, to name it.
var nameAttrs = []string{"displayName", "cn"}

// ppolicyLocked is the pwdAccountLockedTime value that turns an account off for good.
const ppolicyLocked = "000001010000Z"

// memberFilter matches a group that has the entry dn as a member, whether the group lists its
// members by their DN or, as a posixGroup does, by their login.
func memberFilter(dn string) string {
	v := ldap.EscapeFilter(dn)
	f := "(member=" + v + ")(uniqueMember=" + v + ")"
	if d, err := ldap.ParseDN(dn); err == nil && len(d.RDNs) > 0 {
		for _, a := range d.RDNs[0].Attributes {
			if strings.EqualFold(a.Type, "uid") {
				f += "(memberUid=" + ldap.EscapeFilter(a.Value) + ")"
			}
		}
	}
	return "(|" + f + ")"
}

// readEntry is the search that reads attrs of the entry dn.
func readEntry(dn string, attrs []string) (string, map[string]any) {
	list := make([]any, 0, len(attrs)+len(nameAttrs))
	for _, a := range append(slices.Clone(attrs), nameAttrs...) {
		list = append(list, a)
	}
	return "search", map[string]any{"base_dn": dn, "scope": "base", "filter": "(objectClass=*)",
		"attributes": list, "size_limit": 1}
}

// entryAttrs are the attributes of the one entry a search returned, by lower-case name; nil when
// it returned none.
func entryAttrs(out map[string]any) map[string][]string {
	entries, _ := out["entries"].([]any)
	if len(entries) == 0 {
		return nil
	}
	e, _ := entries[0].(map[string]any)
	attrs, _ := e["attributes"].(map[string]any)
	got := map[string][]string{}
	for k, v := range attrs {
		var vals []string
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				vals = append(vals, fmt.Sprint(e))
			}
		case nil:
		default:
			vals = []string{fmt.Sprint(x)}
		}
		got[strings.ToLower(k)] = vals
	}
	return got
}

// firstValue is the first value of the first RDN of dn: "Priya Nair" for "cn=Priya Nair,ou=people".
func firstValue(dn string) string {
	d, err := ldap.ParseDN(dn)
	if err != nil || len(d.RDNs) == 0 || len(d.RDNs[0].Attributes) == 0 {
		return dn
	}
	return d.RDNs[0].Attributes[0].Value
}

// nameOf names an entry by what was read of it, else by its DN.
func nameOf(attrs map[string][]string, dn string) string {
	for _, a := range nameAttrs {
		if v := attrs[strings.ToLower(a)]; len(v) > 0 && strings.TrimSpace(v[0]) != "" {
			return v[0]
		}
	}
	return firstValue(dn)
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func strs(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			out = append(out, fmt.Sprint(e))
		}
	case []string:
		out = x
	case string:
		out = []string{x}
	}
	return out
}

func list(vals []string) i18n.Msg {
	if len(vals) == 0 {
		return i18n.F("nothing")
	}
	return i18n.V(strings.Join(vals, ", "))
}

// accountRow shows the account before and after enable or disable.
func accountRow(before map[string]any, now func(map[string][]string) (i18n.Msg, bool), after i18n.Msg) []connector.PreviewRow {
	row := connector.Row(i18n.F("Account"), after)
	if attrs := entryAttrs(before); attrs != nil {
		if s, ok := now(attrs); ok {
			row = row.WithBefore(s)
		}
	}
	return []connector.PreviewRow{row}
}

// isLocked says whether an account is locked, and whether the directory tells.
func isLocked(attrs map[string][]string) (locked, known bool) {
	if v := attrs["lockouttime"]; len(v) > 0 {
		return v[0] != "0", true
	}
	if v := attrs["accountunlocktime"]; len(v) > 0 {
		return connector.LDAP389Locked(v[0], time.Now())
	}
	return len(attrs["pwdaccountlockedtime"]) > 0, attrs != nil
}

func unlockRows(attrs map[string][]string, _ map[string]any) []connector.PreviewRow {
	row := connector.Row(i18n.F("Account"), i18n.F("unlocked"))
	locked, known := isLocked(attrs)
	switch count := attrs["passwordretrycount"]; {
	case known && locked:
		row = row.WithBefore(i18n.F("locked"))
	case connector.LDAPKerberosAccount(ldap.NewEntry("", attrs)):
		// Every FreeIPA server counts failed sign-ins for itself, so another one may have locked it.
	case known && len(count) > 0 && count[0] != "0":
		row = connector.Row(i18n.F("Account"), i18n.F("failed sign-ins set back to 0"))
	case known:
		row = connector.Row(i18n.F("Account"), i18n.F("not locked")).WithBefore(i18n.F("not locked"))
	}
	row.Reads = i18n.F("not locked").English()
	return []connector.PreviewRow{row}
}

func turnedOff(attrs map[string][]string) (i18n.Msg, bool) {
	if v := attrs["useraccountcontrol"]; len(v) > 0 {
		n, err := strconv.Atoi(v[0])
		if err != nil {
			return i18n.Msg{}, false
		}
		if n&2 != 0 {
			return i18n.F("turned off"), true
		}
		return i18n.F("turned on"), true
	}
	if v := attrs["pwdaccountlockedtime"]; len(v) > 0 && v[0] == ppolicyLocked {
		return i18n.F("turned off"), true
	}
	if v := attrs["nsaccountlock"]; len(v) > 0 && strings.EqualFold(v[0], "true") {
		return i18n.F("turned off"), true
	}
	return i18n.F("turned on"), true
}

// ldapPlan is the plan for an LDAP change, and what it says it does with the entry's name. names
// are the names of what the inputs hold, by input.
func ldapPlan(action string, in map[string]any, names map[string]string) (*connector.PreviewPlan, func(i18n.Msg) i18n.Msg) {
	dn := str(in["dn"])
	named := func(build func(attrs map[string][]string, before map[string]any) []connector.PreviewRow, dn string) func(map[string]any) (string, []connector.PreviewRow, error) {
		return func(before map[string]any) (string, []connector.PreviewRow, error) {
			attrs := entryAttrs(before)
			name := nameOf(attrs, dn)
			if attrs == nil && names["dn"] != "" {
				name = names["dn"]
			}
			return name, build(attrs, before), nil
		}
	}
	switch action {
	case "unlock":
		read, input := readEntry(dn, connector.LDAPUnlockAttributes())
		return withUndo(&connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoYes,
				Build: named(unlockRows, dn)}, i18n.F("Turn the account off if it should not be used.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Unlock %s’s account", t) }
	case "enable", "disable":
		after, back := i18n.F("turned on"), i18n.F("Turn the account off again.")
		verb := func(t i18n.Msg) i18n.Msg { return i18n.F("Turn on %s’s account", t) }
		if action == "disable" {
			after, back = i18n.F("turned off"), i18n.F("Turn the account on again.")
			verb = func(t i18n.Msg) i18n.Msg { return i18n.F("Turn off %s’s account", t) }
		}
		read, input := readEntry(dn, []string{"userAccountControl", "pwdAccountLockedTime", "nsAccountLock"})
		return withUndo(&connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoYes,
				Build: named(func(_ map[string][]string, before map[string]any) []connector.PreviewRow {
					return accountRow(before, turnedOff, after)
				}, dn)}, back),
			verb
	case "modify", "restore":
		changes, _ := in["changes"].(map[string]any)
		if action == "restore" {
			before, _ := in["before"].(map[string]any)
			changes = make(map[string]any, len(before))
			for k, vals := range before {
				changes[k] = map[string]any{"op": "replace", "values": vals}
			}
		}
		attrNames := sortedKeys(changes)
		var readable []string
		for _, n := range attrNames {
			if !connector.LDAPCredential(n) {
				readable = append(readable, n)
			}
		}
		undo, how := connector.UndoYes, i18n.F("Put the old values back if the entry has not changed.")
		switch {
		case action == "restore":
			undo, how = connector.UndoNo, i18n.F("This can't be undone.")
		case len(readable) == 0:
			undo, how = connector.UndoNo, i18n.F("Passwords cannot be restored.")
		case len(readable) < len(attrNames):
			how = i18n.F("Put the old values back if the entry has not changed. Passwords cannot be restored.")
		}
		read, input := readEntry(dn, readable)
		return withUndo(&connector.PreviewPlan{Read: read, ReadInput: input, Undo: undo,
				Build: named(func(attrs map[string][]string, _ map[string]any) []connector.PreviewRow {
					var rows []connector.PreviewRow
					for _, n := range attrNames {
						spec, _ := changes[n].(map[string]any)
						rows = append(rows, modifyRow(n, spec, attrs))
					}
					return rows
				}, dn)}, how),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Change %s", t) }
	case "group_add_member", "group_remove_member":
		group, member := str(in["group_dn"]), str(in["member_dn"])
		groupName := i18n.V(cmp.Or(names["group_dn"], firstValue(group)))
		after, back := i18n.F("yes"), i18n.F("Remove them from the group again.")
		verb := func(t i18n.Msg) i18n.Msg { return i18n.F("Add %s to %s", t, groupName) }
		if action == "group_remove_member" {
			after, back = i18n.F("no"), i18n.F("Add them to the group again.")
			verb = func(t i18n.Msg) i18n.Msg { return i18n.F("Remove %s from %s", t, groupName) }
		}
		input := map[string]any{"base_dn": group, "scope": "base",
			"filter": memberFilter(member), "attributes": []any{"cn"}, "size_limit": 1}
		return withUndo(&connector.PreviewPlan{Read: "search", ReadInput: input, Undo: connector.UndoYes,
				Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
					row := connector.Row(i18n.F("Member of %s", groupName), after)
					if before != nil {
						now := i18n.F("no")
						if entryAttrs(before) != nil {
							now = i18n.F("yes")
						}
						row = row.WithBefore(now)
					}
					return cmp.Or(names["member_dn"], firstValue(member)), []connector.PreviewRow{row}, nil
				}}, back),
			verb
	case "set_group_members", "change_group_members", "restore_group_members":
		return membersPlan(action, in, names)
	case "create_group", "update_group", "delete_group", "create_folder", "rename_folder", "rename_folder_back", "delete_folder", "put_back", "restore_deleted":
		return foldersPlan(action, in, names)
	case "move":
		parent := str(in["new_parent_dn"])
		old := ""
		if i := len(rdnOfDN(dn)); i < len(dn) {
			old = strings.TrimPrefix(dn[i:], ",")
		}
		return withUndo(&connector.PreviewPlan{Undo: connector.UndoYes, Back: movedBack(dn, parent),
				Build: func(map[string]any) (string, []connector.PreviewRow, error) {
					row := connector.Row(i18n.F("Place"), i18n.V(parent))
					if old != "" {
						row = row.WithBefore(i18n.V(old))
					}
					return cmp.Or(names["dn"], firstValue(dn)), []connector.PreviewRow{row}, nil
				}}, i18n.F("Move it back.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Move %s", t) }
	case "add":
		attrs, _ := in["attributes"].(map[string]any)
		return withUndo(&connector.PreviewPlan{Undo: connector.UndoYes, Back: addedBack(dn, strs(in["object_class"]), attrs),
				Build: func(map[string]any) (string, []connector.PreviewRow, error) {
					var rows []connector.PreviewRow
					if oc := strs(in["object_class"]); len(oc) > 0 {
						rows = append(rows, connector.Row(i18n.V("objectClass"), list(oc)))
					}
					for _, k := range sortedKeys(attrs) {
						v := list(strs(attrs[k]))
						if connector.LDAPCredential(k) {
							v = i18n.F("a new value")
						}
						rows = append(rows, connector.Row(i18n.V(k), v))
					}
					return firstValue(dn), rows, nil
				}}, i18n.F("Delete the new entry if it has not changed.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Create %s", t) }
	case "create_person":
		like, parent := str(in["like_dn"]), str(in["parent_dn"])
		if parent == "" && like != "" {
			parent = strings.TrimSpace(strings.TrimPrefix(like[len(rdnOfDN(like)):], ","))
		}
		return withUndo(&connector.PreviewPlan{Undo: connector.UndoYes, Back: personBack(in, parent),
				Build: func(map[string]any) (string, []connector.PreviewRow, error) {
					rows := []connector.PreviewRow{connector.Row(i18n.F("Login"), i18n.V(str(in["login"])))}
					if email := str(in["email"]); email != "" {
						rows = append(rows, connector.Row(i18n.F("Email address"), i18n.V(email)))
					}
					place := i18n.F("where most people are")
					if parent != "" {
						place = i18n.V(parent)
					}
					rows = append(rows, connector.Row(i18n.F("Place"), place), connector.Row(i18n.F("Password"), i18n.F("a new password")))
					return strings.TrimSpace(str(in["first_name"]) + " " + str(in["last_name"])), rows, nil
				}}, i18n.F("Delete the new account.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Make an account for %s", t) }
	case "delete":
		read, input := readEntry(dn, nil)
		return withUndo(&connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoNo, Back: deletedBack(read, input),
				Build: named(func(map[string][]string, map[string]any) []connector.PreviewRow {
					return []connector.PreviewRow{connector.Row(i18n.F("Entry"), i18n.F("deleted")).WithBefore(i18n.F("exists"))}
				}, dn)}, i18n.F("A deleted entry can’t be brought back.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Delete %s", t) }
	case "set_password":
		read, input := readEntry(dn, nil)
		return withUndo(&connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoNo,
				Build: named(func(map[string][]string, map[string]any) []connector.PreviewRow {
					return []connector.PreviewRow{connector.Row(i18n.F("Password"), i18n.F("a new password"))}
				}, dn)}, i18n.F("The old password can’t be set back.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Set a new password for %s", t) }
	}
	return nil, nil
}

// modifyRow is one attribute a modify changes, with its values now when they were read.
func modifyRow(name string, spec map[string]any, attrs map[string][]string) connector.PreviewRow {
	if connector.LDAPCredential(name) {
		return connector.Row(i18n.V(name), i18n.F("a new value"))
	}
	vals := strs(spec["values"])
	now, read := attrs[strings.ToLower(name)]
	if attrs != nil {
		read = true
	}
	var after i18n.Msg
	switch str(spec["op"]) {
	case "add":
		if read {
			after = list(append(slices.Clone(now), vals...))
		} else {
			after = i18n.F("adds %s", list(vals))
		}
	case "delete":
		switch {
		case len(vals) == 0:
			after = i18n.F("nothing")
		case read:
			var left []string
			for _, v := range now {
				if !slices.ContainsFunc(vals, func(d string) bool { return strings.EqualFold(d, v) }) {
					left = append(left, v)
				}
			}
			after = list(left)
		default:
			after = i18n.F("removes %s", list(vals))
		}
	default:
		after = list(vals)
	}
	row := connector.Row(i18n.V(name), after)
	if attrs != nil {
		row = row.WithBefore(list(now))
	}
	return row
}

// rdnOfDN is the first RDN of dn, as written.
func rdnOfDN(dn string) string {
	for i := 0; i < len(dn); i++ {
		switch dn[i] {
		case '\\':
			i++
		case ',':
			return dn[:i]
		}
	}
	return dn
}

// withUndo is p with how as the way to undo its change.
func withUndo(p *connector.PreviewPlan, how i18n.Msg) *connector.PreviewPlan {
	p.SetUndo(how)
	return p
}
