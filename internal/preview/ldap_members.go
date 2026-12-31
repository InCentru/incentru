// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
)

// movesShown is how many of those who join and leave a group a preview names.
const movesShown = 34

// memberMove is somebody who joins or leaves a group.
type memberMove struct {
	name  string
	joins bool
}

func (m memberMove) row() connector.PreviewRow {
	if m.joins {
		return connector.Row(i18n.F("Joins"), i18n.V(m.name)).WithBefore(i18n.V(""))
	}
	return connector.Row(i18n.F("Leaves"), i18n.V("")).WithBefore(i18n.V(m.name))
}

// moveRows names who joins and who leaves, and counts the rest. When there are too many of both,
// each gets half of the rows.
func moveRows(joins, leaves []string) []connector.PreviewRow {
	nj, nl := min(len(joins), movesShown), min(len(leaves), movesShown)
	if nj+nl > movesShown {
		nl = min(nl, max(movesShown/2, movesShown-nj))
		nj = movesShown - nl
	}
	var rows []connector.PreviewRow
	for _, n := range joins[:nj] {
		rows = append(rows, memberMove{n, true}.row())
	}
	if more := len(joins) - nj; more > 0 {
		rows = append(rows, connector.Row(i18n.F("Joins"), i18n.P(more, "and %d more", "and %d more")).WithBefore(i18n.V("")))
	}
	for _, n := range leaves[:nl] {
		rows = append(rows, memberMove{n, false}.row())
	}
	if more := len(leaves) - nl; more > 0 {
		rows = append(rows, connector.Row(i18n.F("Leaves"), i18n.V("")).WithBefore(i18n.P(more, "and %d more", "and %d more")))
	}
	return rows
}

// namesIn are the names of the entries a comparison lists.
func namesIn(v any) []string {
	entries, _ := v.([]any)
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		m, _ := e.(map[string]any)
		out = append(out, cmp.Or(str(m["name"]), firstValue(str(m["dn"]))))
	}
	return out
}

func firstValues(v any) []string {
	out := slices.Clone(strs(v))
	for i, dn := range out {
		out[i] = firstValue(dn)
	}
	return out
}

// count is a whole number of an answer, which is a float64 once it was JSON.
func count(v any) int {
	n, _ := strconv.Atoi(fmt.Sprint(v))
	return n
}

// membersPlan is the plan for a change of who is in a group: who comes and who goes, by name.
func membersPlan(action string, in map[string]any, names map[string]string) (*connector.PreviewPlan, func(i18n.Msg) i18n.Msg) {
	group := cmp.Or(names["group_dn"], firstValue(str(in["group_dn"])))
	if action == "restore_group_members" {
		// The input says who came and went, so they are the ones who go and come back.
		return withUndo(&connector.PreviewPlan{Undo: connector.UndoNo,
				Build: func(map[string]any) (string, []connector.PreviewRow, error) {
					return group, moveRows(firstValues(in["left"]), firstValues(in["joined"])), nil
				}}, i18n.F("This can't be undone.")),
			func(t i18n.Msg) i18n.Msg { return i18n.F("Put back who was in %s", t) }
	}
	exact := action == "set_group_members"
	ask := map[string]any{"group_dn": in["group_dn"]}
	keys := []string{"add", "remove"}
	if exact {
		keys = []string{"members"}
	}
	for _, k := range keys {
		if in[k] != nil {
			ask[k] = in[k]
		}
	}
	verb := func(t i18n.Msg) i18n.Msg { return i18n.F("Add and remove members of %s", t) }
	if exact {
		verb = func(t i18n.Msg) i18n.Msg { return i18n.F("Set exactly who is in %s", t) }
	}
	return withUndo(&connector.PreviewPlan{Read: "compare_group_members", ReadInput: ask, Undo: connector.UndoYes,
		Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
			if before == nil {
				if exact {
					return group, []connector.PreviewRow{connector.Row(i18n.F("Members"), i18n.V(strconv.Itoa(len(strs(in["members"])))))}, nil
				}
				return group, moveRows(firstValues(in["add"]), firstValues(in["remove"])), nil
			}
			joins, leaves, stays := namesIn(before["joins"]), namesIn(before["leaves"]), count(before["stays"])
			rows := []connector.PreviewRow{connector.Row(i18n.F("Members"), i18n.V(strconv.Itoa(stays+len(joins)))).
				WithBefore(i18n.V(strconv.Itoa(stays + len(leaves))))}
			if unknown := strs(before["unknown"]); len(unknown) > 0 {
				rows = append(rows, connector.Row(i18n.F("Not in the directory, so nothing will change"), i18n.F("not found")).WithBefore(list(unknown)))
			}
			if unclear := strs(before["unclear"]); len(unclear) > 0 {
				rows = append(rows, connector.Row(i18n.F("More than one entry has this name, so nothing will change"), i18n.F("not clear")).WithBefore(list(unclear)))
			}
			return cmp.Or(str(before["name"]), group), append(rows, moveRows(joins, leaves)...), nil
		}}, i18n.F("Take out who joined and put back who left.")), verb
}
