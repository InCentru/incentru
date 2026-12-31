// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/go-ldap/ldap/v3"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
)

// Previews of making, describing, renaming, deleting and restoring groups and folders. Where an
// input names one by its DN or by its name, the preview finds it the same way.

const (
	groupFilter  = "(|(objectClass=group)(objectClass=groupOfNames)(objectClass=groupOfUniqueNames)(objectClass=groupOfMembers)(objectClass=posixGroup))"
	folderFilter = "(|(objectClass=organizationalUnit)(objectClass=container)(objectClass=nsContainer))"
)

func looksLikeDN(s string) bool {
	d, err := ldap.ParseDN(s)
	return err == nil && len(d.RDNs) > 0
}

// readNamed reads the entry a DN or a name stands for.
func readNamed(text, kind string, attrs ...string) (string, map[string]any) {
	if looksLikeDN(text) {
		return readEntry(text, attrs)
	}
	is, any := "="+ldap.EscapeFilter(text)+")", ""
	for _, a := range []string{"cn", "ou", "sAMAccountName", "mail", "displayName"} {
		any += "(" + a + is
	}
	return searchUnder("", "(&"+kind+"(|"+any+"))", attrs)
}

// madeBack looks whether what a change made is there now.
func madeBack(kind, naming, name string) *connector.PreviewBack {
	read, input := searchUnder("", "(&"+kind+"("+naming+"="+ldap.EscapeFilter(name)+"))", []string{naming, "description"})
	return &connector.PreviewBack{Read: read, ReadInput: input, Rows: func(now map[string]any, ok bool) []connector.PreviewRow {
		row := connector.Row(i18n.F("Entry"), i18n.F("exists"))
		if ok && len(backEntries(now)) > 0 {
			return []connector.PreviewRow{row.WithBefore(i18n.F("exists"))}
		}
		return []connector.PreviewRow{row.WithBefore(i18n.F("nothing"))}
	}}
}

// goneBack looks whether what a change deleted is gone now.
func goneBack(text, kind string) *connector.PreviewBack {
	read, input := readNamed(text, kind, "cn", "ou")
	return deletedBack(read, input)
}

func foldersPlan(action string, in map[string]any, names map[string]string) (*connector.PreviewPlan, func(i18n.Msg) i18n.Msg) {
	name, about := strings.TrimSpace(str(in["name"])), strings.TrimSpace(str(in["description"]))
	group := cmp.Or(names["group_dn"], firstValue(str(in["group_dn"])))
	folder := cmp.Or(names["dn"], firstValue(str(in["dn"])))
	switch action {
	case "create_group", "create_folder":
		kind, naming, place := folderFilter, "ou", i18n.F("at the top of the directory")
		made, verb := i18n.F("Delete the folder if it is still empty."), func(t i18n.Msg) i18n.Msg { return i18n.F("Make the folder %s", t) }
		if action == "create_group" {
			kind, naming, place = groupFilter, "cn", i18n.F("where most groups are")
			made, verb = i18n.F("Delete the group if it has not changed."), func(t i18n.Msg) i18n.Msg { return i18n.F("Make the group %s", t) }
		}
		if parent := str(in["parent_dn"]); parent != "" {
			place = i18n.V(parent)
		}
		return withUndo(&connector.PreviewPlan{Undo: connector.UndoYes, Back: madeBack(kind, naming, name),
			Build: func(map[string]any) (string, []connector.PreviewRow, error) {
				rows := []connector.PreviewRow{connector.Row(i18n.F("Place"), place)}
				if about != "" {
					rows = append(rows, connector.Row(i18n.F("Description"), i18n.V(about)))
				}
				if in["kind"] == "mail" {
					rows = append(rows, connector.Row(i18n.F("Kind"), i18n.F("for email only")))
				}
				if scope := str(in["scope"]); scope != "" {
					rows = append(rows, connector.Row(i18n.F("Scope"), i18n.V(scope)))
				}
				members := strs(in["members"])
				if len(members) > 0 {
					rows = append(rows, connector.Row(i18n.F("Members"), i18n.V(strconv.Itoa(len(members)))))
				}
				return name, append(rows, moveRows(firstValues(in["members"]), nil)...), nil
			}}, made), verb
	case "update_group":
		read, input := readNamed(str(in["group_dn"]), groupFilter, "cn", "description")
		return withUndo(&connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoYes,
				Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
					row := connector.Row(i18n.F("Description"), i18n.V(about))
					if attrs := entryAttrs(before); attrs != nil {
						row = row.WithBefore(i18n.V(strings.Join(attrs["description"], ", ")))
					}
					return group, []connector.PreviewRow{row}, nil
				}}, i18n.F("Put the old values back if the entry has not changed.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Change %s", t) }
	case "delete_group":
		return withUndo(&connector.PreviewPlan{Read: "compare_group_members", ReadInput: map[string]any{"group_dn": in["group_dn"], "members": []any{}},
				Undo: connector.UndoYes, Back: goneBack(str(in["group_dn"]), groupFilter),
				Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
					rows := []connector.PreviewRow{connector.Row(i18n.F("Entry"), i18n.F("deleted")).WithBefore(i18n.F("exists"))}
					if before == nil {
						return group, rows, nil
					}
					members := namesIn(before["leaves"])
					if len(members) > 0 && in["with_members"] != true {
						rows = []connector.PreviewRow{connector.Row(i18n.F("Members"), i18n.F("nothing is deleted while it has members")).
							WithBefore(i18n.V(strconv.Itoa(len(members))))}
						return cmp.Or(str(before["name"]), group), rows, nil
					}
					return cmp.Or(str(before["name"]), group), append(rows, moveRows(nil, members)...), nil
				}}, i18n.F("Make the group again with its members.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Delete the group %s", t) }
	case "delete_folder":
		read, input := readNamed(str(in["dn"]), folderFilter, "ou", "cn")
		return withUndo(&connector.PreviewPlan{Read: read, ReadInput: input, Undo: connector.UndoYes, Back: goneBack(str(in["dn"]), folderFilter),
				Build: func(map[string]any) (string, []connector.PreviewRow, error) {
					return folder, []connector.PreviewRow{connector.Row(i18n.F("Entry"), i18n.F("deleted")).WithBefore(i18n.F("exists"))}, nil
				}}, i18n.F("Make the folder again.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Delete the folder %s", t) }
	case "rename_folder", "rename_folder_back":
		plan := &connector.PreviewPlan{Undo: connector.UndoYes,
			Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
				rows := []connector.PreviewRow{connector.Row(i18n.F("Name"), i18n.V(name)).WithBefore(i18n.V(folder))}
				if n := len(backEntries(before)) - 1; n > 0 {
					inside := i18n.V(strconv.Itoa(n))
					if before["more"] == true {
						inside = i18n.P(n, "more than %d", "more than %d")
					}
					rows = append(rows, connector.Row(i18n.F("In it, with a new full name each"), inside))
				}
				return folder, rows, nil
			}}
		if dn := str(in["dn"]); looksLikeDN(dn) {
			plan.Read, plan.ReadInput = searchUnder(dn, "(objectClass=*)", []string{"1.1"})
			plan.ReadInput["size_limit"] = 1000
		}
		how := i18n.F("Give it its old name again.")
		if action == "rename_folder_back" {
			plan.Undo, how = connector.UndoNo, i18n.F("This can't be undone.")
		}
		return withUndo(plan, how), func(t i18n.Msg) i18n.Msg { return i18n.F("Rename the folder %s", t) }
	case "put_back":
		return withUndo(&connector.PreviewPlan{Undo: connector.UndoNo,
				Build: func(map[string]any) (string, []connector.PreviewRow, error) {
					return folder, []connector.PreviewRow{connector.Row(i18n.F("Entry"), i18n.F("exists")).WithBefore(i18n.F("deleted"))}, nil
				}}, i18n.F("This can't be undone.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Put %s back", t) }
	}
	// restore_deleted
	return withUndo(&connector.PreviewPlan{Read: "list_deleted", ReadInput: map[string]any{"id": in["id"]}, Undo: connector.UndoYes,
			Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
				rows := []connector.PreviewRow{connector.Row(i18n.F("Entry"), i18n.F("exists")).WithBefore(i18n.F("deleted"))}
				title, place := cmp.Or(names["id"], str(in["id"])), str(in["parent_dn"])
				if list, _ := before["deleted"].([]any); len(list) == 1 {
					e, _ := list[0].(map[string]any)
					title, place = cmp.Or(str(e["name"]), title), cmp.Or(place, str(e["was_in"]))
				}
				if place != "" {
					rows = append(rows, connector.Row(i18n.F("Place"), i18n.V(place)))
				}
				if before["keeps_all"] == false {
					rows = append(rows, connector.Row(i18n.F("Does not come back"), i18n.F("the password, the groups and most details")))
				}
				return title, rows, nil
			}}, i18n.F("Delete it again if it has not changed.")),
		func(t i18n.Msg) i18n.Msg { return i18n.F("Restore %s", t) }
}
