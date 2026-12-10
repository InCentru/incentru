// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/go-ldap/ldap/v3"

	"github.com/InCentru/incentru/internal/connector"
)

// credentialAttrs are the attributes whose values a preview never reads or shows.
var credentialAttrs = []string{"userpassword", "unicodepwd", "authpassword", "pwdhistory",
	"ntpwdhistory", "lmpwdhistory", "supplementalcredentials", "dbcspwd", "sambantpassword",
	"sambalmpassword"}

func isCredential(attr string) bool { return slices.Contains(credentialAttrs, strings.ToLower(attr)) }

// nameAttrs are read with every entry, to name it.
var nameAttrs = []string{"displayName", "cn"}

// ppolicyLocked is the pwdAccountLockedTime value that turns an account off for good.
const ppolicyLocked = "000001010000Z"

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

func list(vals []string) string {
	if len(vals) == 0 {
		return "nothing"
	}
	return strings.Join(vals, ", ")
}

// accountRow is the account's state now and after, for unlock, enable and disable.
func accountRow(before map[string]any, now func(map[string][]string) (string, bool), after string) []connector.PreviewRow {
	row := connector.PreviewRow{Field: "Account", After: after}
	if attrs := entryAttrs(before); attrs != nil {
		if s, ok := now(attrs); ok {
			row.Before, row.HasBefore = s, true
		}
	}
	return []connector.PreviewRow{row}
}

func locked(attrs map[string][]string) (string, bool) {
	if v := attrs["lockouttime"]; len(v) > 0 && v[0] != "0" {
		return "locked", true
	}
	if len(attrs["pwdaccountlockedtime"]) > 0 {
		return "locked", true
	}
	return "not locked", true
}

func turnedOff(attrs map[string][]string) (string, bool) {
	if v := attrs["useraccountcontrol"]; len(v) > 0 {
		n, err := strconv.Atoi(v[0])
		if err != nil {
			return "", false
		}
		if n&2 != 0 {
			return "turned off", true
		}
		return "turned on", true
	}
	if v := attrs["pwdaccountlockedtime"]; len(v) > 0 && v[0] == ppolicyLocked {
		return "turned off", true
	}
	if v := attrs["nsaccountlock"]; len(v) > 0 && strings.EqualFold(v[0], "true") {
		return "turned off", true
	}
	return "turned on", true
}

// ldapPlan is the plan for an LDAP change, and the summary it gives with the entry's name.
func ldapPlan(action string, in map[string]any) (*connector.PreviewPlan, func(string) string) {
	dn := str(in["dn"])
	named := func(build func(attrs map[string][]string, before map[string]any) []connector.PreviewRow, dn string) func(map[string]any) (string, []connector.PreviewRow, error) {
		return func(before map[string]any) (string, []connector.PreviewRow, error) {
			attrs := entryAttrs(before)
			return nameOf(attrs, dn), build(attrs, before), nil
		}
	}
	switch action {
	case "unlock":
		read, input := readEntry(dn, []string{"lockoutTime", "pwdAccountLockedTime"})
		return &connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoYes,
				UndoHow: "Turn the account off if it should not be used.",
				Build: named(func(_ map[string][]string, before map[string]any) []connector.PreviewRow {
					return accountRow(before, locked, "unlocked")
				}, dn)},
			func(t string) string { return "Unlock " + t + "’s account" }
	case "enable", "disable":
		after, verb, back := "turned on", "Turn on ", "Turn the account off again."
		if action == "disable" {
			after, verb, back = "turned off", "Turn off ", "Turn the account on again."
		}
		read, input := readEntry(dn, []string{"userAccountControl", "pwdAccountLockedTime", "nsAccountLock"})
		return &connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoYes, UndoHow: back,
				Build: named(func(_ map[string][]string, before map[string]any) []connector.PreviewRow {
					return accountRow(before, turnedOff, after)
				}, dn)},
			func(t string) string { return verb + t + "’s account" }
	case "modify":
		changes, _ := in["changes"].(map[string]any)
		names := sortedKeys(changes)
		var readable []string
		for _, n := range names {
			if !isCredential(n) {
				readable = append(readable, n)
			}
		}
		read, input := readEntry(dn, readable)
		return &connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoYes,
				UndoHow: "Set the old values back.",
				Build: named(func(attrs map[string][]string, _ map[string]any) []connector.PreviewRow {
					var rows []connector.PreviewRow
					for _, n := range names {
						spec, _ := changes[n].(map[string]any)
						rows = append(rows, modifyRow(n, spec, attrs))
					}
					return rows
				}, dn)},
			func(t string) string { return "Change " + t }
	case "group_add_member", "group_remove_member":
		group, member := str(in["group_dn"]), str(in["member_dn"])
		after, verb := "yes", func(t string) string { return "Add " + t + " to " + firstValue(group) }
		if action == "group_remove_member" {
			after, verb = "no", func(t string) string { return "Remove " + t + " from " + firstValue(group) }
		}
		input := map[string]any{"base_dn": group, "scope": "base",
			"filter": "(member=" + ldap.EscapeFilter(member) + ")", "attributes": []any{"cn"}, "size_limit": 1}
		return &connector.PreviewPlan{Read: "search", ReadInput: input, Undo: connector.UndoYes,
				UndoHow: map[bool]string{true: "Remove them from the group again.", false: "Add them to the group again."}[after == "yes"],
				Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
					row := connector.PreviewRow{Field: "Member of " + firstValue(group), After: after}
					if before != nil {
						row.Before, row.HasBefore = "no", true
						if entryAttrs(before) != nil {
							row.Before = "yes"
						}
					}
					return firstValue(member), []connector.PreviewRow{row}, nil
				}},
			verb
	case "move":
		parent := str(in["new_parent_dn"])
		old := ""
		if i := len(rdnOfDN(dn)); i < len(dn) {
			old = strings.TrimPrefix(dn[i:], ",")
		}
		return &connector.PreviewPlan{Undo: connector.UndoYes, UndoHow: "Move it back.",
				Build: func(map[string]any) (string, []connector.PreviewRow, error) {
					return firstValue(dn), []connector.PreviewRow{{Field: "Place", Before: old, After: parent, HasBefore: old != ""}}, nil
				}},
			func(t string) string { return "Move " + t }
	case "add":
		attrs, _ := in["attributes"].(map[string]any)
		return &connector.PreviewPlan{Undo: connector.UndoYes, UndoHow: "Delete the new entry.",
				Build: func(map[string]any) (string, []connector.PreviewRow, error) {
					var rows []connector.PreviewRow
					if oc := strs(in["object_class"]); len(oc) > 0 {
						rows = append(rows, connector.PreviewRow{Field: "objectClass", After: list(oc)})
					}
					for _, k := range sortedKeys(attrs) {
						v := list(strs(attrs[k]))
						if isCredential(k) {
							v = "a new value"
						}
						rows = append(rows, connector.PreviewRow{Field: k, After: v})
					}
					return firstValue(dn), rows, nil
				}},
			func(t string) string { return "Create " + t }
	case "delete":
		read, input := readEntry(dn, nil)
		return &connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoNo,
				UndoHow: "A deleted entry can’t be brought back.",
				Build: named(func(map[string][]string, map[string]any) []connector.PreviewRow {
					return []connector.PreviewRow{{Field: "Entry", Before: "exists", After: "deleted", HasBefore: true}}
				}, dn)},
			func(t string) string { return "Delete " + t }
	case "set_password":
		read, input := readEntry(dn, nil)
		return &connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoNo,
				UndoHow: "The old password can’t be set back.",
				Build: named(func(map[string][]string, map[string]any) []connector.PreviewRow {
					return []connector.PreviewRow{{Field: "Password", After: "a new password"}}
				}, dn)},
			func(t string) string { return "Set a new password for " + t }
	}
	return nil, nil
}

// modifyRow is one attribute a modify changes, with its values now when they were read.
func modifyRow(name string, spec map[string]any, attrs map[string][]string) connector.PreviewRow {
	row := connector.PreviewRow{Field: name}
	if isCredential(name) {
		row.After = "a new value"
		return row
	}
	vals := strs(spec["values"])
	now, read := attrs[strings.ToLower(name)]
	if attrs != nil {
		read = true
		row.Before, row.HasBefore = list(now), true
	}
	switch str(spec["op"]) {
	case "add":
		if read {
			row.After = list(append(slices.Clone(now), vals...))
		} else {
			row.After = "adds " + list(vals)
		}
	case "delete":
		switch {
		case len(vals) == 0:
			row.After = "nothing"
		case read:
			var left []string
			for _, v := range now {
				if !slices.ContainsFunc(vals, func(d string) bool { return strings.EqualFold(d, v) }) {
					left = append(left, v)
				}
			}
			row.After = list(left)
		default:
			row.After = "removes " + list(vals)
		}
	default:
		row.After = list(vals)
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
