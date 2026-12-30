// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"maps"
	"slices"
	"strings"

	"github.com/go-ldap/ldap/v3"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
)

// loginAttrs are the attributes that hold a login: an entry made under another name is found by them.
var loginAttrs = []string{"uid", "sAMAccountName"}

// backLimit is how many entries with the same login or name are looked at.
const backLimit = 10

type backEntry struct {
	dn    string
	attrs map[string][]string
}

// backEntries are all the entries a search returned.
func backEntries(out map[string]any) []backEntry {
	list, _ := out["entries"].([]any)
	var found []backEntry
	for _, x := range list {
		e, _ := x.(map[string]any)
		found = append(found, backEntry{dn: str(e["dn"]), attrs: entryAttrs(map[string]any{"entries": []any{x}})})
	}
	return found
}

func sameDN(a, b string) bool {
	x, err := ldap.ParseDN(a)
	if err != nil {
		return strings.EqualFold(a, b)
	}
	y, err := ldap.ParseDN(b)
	return err == nil && x.EqualFold(y)
}

func parentOf(dn string) string {
	return strings.TrimSpace(strings.TrimPrefix(dn[len(rdnOfDN(dn)):], ","))
}

// searchUnder finds entries anywhere under base.
func searchUnder(base, filter string, attrs []string) (string, map[string]any) {
	list := []any{}
	for _, a := range attrs {
		list = append(list, a)
	}
	return "search", map[string]any{"base_dn": base, "scope": "subtree", "filter": filter, "attributes": list, "size_limit": backLimit}
}

// found is row with the values read now, which an entry that isn't there has none of. A value the
// directory gives in other capitals or spaces, as it does with a DN, is written as the change has it.
func found(row connector.PreviewRow, now string) connector.PreviewRow {
	if now == "" {
		return row.WithBefore(i18n.F("nothing"))
	}
	return row.WithBefore(i18n.V(now))
}

func placeRow(want, dn string) connector.PreviewRow {
	row := connector.Row(i18n.F("Place"), i18n.V(want))
	if dn == "" {
		return found(row, "")
	}
	if at := parentOf(dn); !sameDN(at, want) {
		return found(row, at)
	}
	return found(row, want)
}

// addedBack finds the entry an add makes: by its login when it has one, so that one made under
// another name or in another place below the same parent is found too, else by its DN.
func addedBack(dn string, classes []string, attrs map[string]any) *connector.PreviewBack {
	rdn, parent := rdnOfDN(dn), parentOf(dn)
	named, _, _ := strings.Cut(rdn, "=")
	named = strings.TrimSpace(named)
	var ask []string
	filter := ""
	for _, k := range slices.Sorted(maps.Keys(attrs)) {
		if connector.LDAPCredential(k) {
			continue
		}
		ask = append(ask, k)
		login := slices.ContainsFunc(loginAttrs, func(a string) bool { return strings.EqualFold(a, k) })
		if v := strs(attrs[k]); login && len(v) == 1 && strings.TrimSpace(v[0]) != "" {
			filter += "(" + k + "=" + ldap.EscapeFilter(v[0]) + ")"
		}
	}
	ask = append(ask, "objectClass")
	if !slices.ContainsFunc(ask, func(a string) bool { return strings.EqualFold(a, named) }) {
		ask = append(ask, named)
	}
	read, input := readEntry(dn, ask)
	if filter != "" && parent != "" {
		read, input = searchUnder(parent, "(|"+filter+")", append(ask, nameAttrs...))
	}
	return &connector.PreviewBack{Read: read, ReadInput: input, Rows: func(now map[string]any, ok bool) []connector.PreviewRow {
		e, one := backEntry{}, true
		if ok {
			e, one = pickEntry(backEntries(now), dn)
		}
		row := func(r connector.PreviewRow, now string) connector.PreviewRow {
			if !one {
				return r
			}
			return found(r, now)
		}
		state := ""
		if e.attrs != nil {
			state = i18n.F("exists").English()
		}
		entry := connector.Row(i18n.F("Entry"), i18n.F("exists"))
		if one {
			if state == "" {
				entry = found(entry, "")
			} else {
				entry = entry.WithBefore(i18n.F("exists"))
			}
		}
		rows := []connector.PreviewRow{entry}
		if !one {
			return rows
		}
		if parent != "" {
			rows = append(rows, placeRow(parent, e.dn))
		}
		if !slices.ContainsFunc(slices.Collect(maps.Keys(attrs)), func(k string) bool { return strings.EqualFold(k, named) }) {
			rows = append(rows, row(connector.Row(i18n.V(named), i18n.V(firstValue(dn))), strings.Join(e.attrs[strings.ToLower(named)], ", ")))
		}
		if len(classes) > 0 {
			// A directory adds the classes that those asked for build on.
			var has []string
			for _, c := range classes {
				if slices.ContainsFunc(e.attrs["objectclass"], func(x string) bool { return strings.EqualFold(x, c) }) {
					has = append(has, c)
				}
			}
			rows = append(rows, row(connector.Row(i18n.V("objectClass"), list(classes)), strings.Join(has, ", ")))
		}
		for _, k := range sortedKeys(attrs) {
			if connector.LDAPCredential(k) {
				rows = append(rows, connector.Row(i18n.V(k), i18n.F("a new value")))
				continue
			}
			rows = append(rows, row(connector.Row(i18n.V(k), list(strs(attrs[k]))), strings.Join(e.attrs[strings.ToLower(k)], ", ")))
		}
		return rows
	}}
}

// pickEntry is the entry with the DN, or the only one found. It isn't known which it is when there
// are several others.
func pickEntry(all []backEntry, dn string) (e backEntry, known bool) {
	for _, x := range all {
		if sameDN(x.dn, dn) {
			return x, true
		}
	}
	switch len(all) {
	case 0:
		return backEntry{}, true
	case 1:
		return all[0], true
	}
	return backEntry{}, false
}

// personBack finds the account create_person makes by its login, when it is known where it goes.
func personBack(in map[string]any, parent string) *connector.PreviewBack {
	login := str(in["login"])
	if login == "" || parent == "" {
		return nil
	}
	filter := ""
	for _, a := range loginAttrs {
		filter += "(" + a + "=" + ldap.EscapeFilter(login) + ")"
	}
	read, input := searchUnder(parent, "(|"+filter+")", []string{"uid", "sAMAccountName", "mail", "givenName", "sn"})
	return &connector.PreviewBack{Read: read, ReadInput: input, Rows: func(now map[string]any, ok bool) []connector.PreviewRow {
		var all []backEntry
		if ok {
			all = backEntries(now)
		}
		rows := []connector.PreviewRow{connector.Row(i18n.F("Password"), i18n.F("a new password"))}
		if len(all) > 1 {
			return append(rows, connector.Row(i18n.F("Login"), i18n.V(login)))
		}
		e := backEntry{}
		if len(all) == 1 {
			e = all[0]
		}
		first := func(names ...string) string {
			for _, n := range names {
				if v := e.attrs[strings.ToLower(n)]; len(v) > 0 {
					return v[0]
				}
			}
			return ""
		}
		rows = append(rows, found(connector.Row(i18n.F("Login"), i18n.V(login)), first(loginAttrs...)), placeRow(parent, e.dn))
		for _, x := range []struct {
			in, attr string
			label    i18n.Msg
		}{{"email", "mail", i18n.F("Email address")}, {"first_name", "givenName", i18n.F("First name")}, {"last_name", "sn", i18n.F("Last name")}} {
			if want := str(in[x.in]); want != "" {
				rows = append(rows, found(connector.Row(x.label, i18n.V(want)), first(x.attr)))
			}
		}
		return rows
	}}
}

// movedBack finds the entry by its name in the whole directory, as far as its DN tells where that
// begins, else only in the place it is to be moved to.
func movedBack(dn, parent string) *connector.PreviewBack {
	d, err := ldap.ParseDN(dn)
	if err != nil || len(d.RDNs) == 0 || len(d.RDNs[0].Attributes) != 1 {
		return nil
	}
	root := []string{}
	for _, r := range slices.Backward(d.RDNs) {
		if len(r.Attributes) != 1 || !strings.EqualFold(r.Attributes[0].Type, "dc") {
			break
		}
		root = append(root, r.String())
	}
	if len(root) == 0 {
		return nil
	}
	slices.Reverse(root)
	a := d.RDNs[0].Attributes[0]
	read, input := searchUnder(strings.Join(root, ","), "("+a.Type+"="+ldap.EscapeFilter(a.Value)+")", nameAttrs)
	old, moved := parentOf(dn), rdnOfDN(dn)+","+parent
	return &connector.PreviewBack{Read: read, ReadInput: input, Rows: func(now map[string]any, ok bool) []connector.PreviewRow {
		row := connector.Row(i18n.F("Place"), i18n.V(parent))
		if !ok {
			return []connector.PreviewRow{row}
		}
		all := backEntries(now)
		for _, x := range all {
			if sameDN(x.dn, moved) {
				return []connector.PreviewRow{found(row, parent)}
			}
		}
		for _, x := range all {
			if sameDN(x.dn, dn) {
				return []connector.PreviewRow{found(row, old)}
			}
		}
		if len(all) == 1 {
			return []connector.PreviewRow{found(row, parentOf(all[0].dn))}
		}
		return []connector.PreviewRow{row}
	}}
}

func deletedBack(read string, input map[string]any) *connector.PreviewBack {
	return &connector.PreviewBack{Read: read, ReadInput: input, Rows: func(now map[string]any, ok bool) []connector.PreviewRow {
		state := i18n.F("deleted")
		if ok && entryAttrs(now) != nil {
			state = i18n.F("exists")
		}
		return []connector.PreviewRow{connector.Row(i18n.F("Entry"), i18n.F("deleted")).WithBefore(state)}
	}}
}
