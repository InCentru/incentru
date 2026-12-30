// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/preview"
)

// maxShownColumns is the most columns a table made from an output has.
const maxShownColumns = 6

var (
	// listNotes are the fields beside a list that only say which part of it was read.
	listNotes = []string{"count", "more", "next_page", "next", "truncated", "page", "offset", "cursor"}
	// listTotals are the fields that say how long the whole list is. Beside other fields they can
	// be the thing's own, such as an order's total.
	listTotals = []string{"total", "total_count", "total_pages", "pages", "per_page", "page_size", "limit"}
	// nameFields are the fields that name a thing; they come first.
	nameFields = []string{"name", "title", "subject", "display_name", "full_name"}
)

// sentences prefers the action's account of the whole result. When only individual
// records speak, keep their order and the same row limit as the table.
func sentences(a *contract.Action, out any) []string {
	if a == nil {
		return nil
	}
	declares := func(schema map[string]any) bool {
		props, _ := schema["properties"].(map[string]any)
		field, _ := props["says"].(map[string]any)
		items, _ := field["items"].(map[string]any)
		return field["type"] == "array" && items["type"] == "string"
	}
	var lines []string
	read := func(value any) {
		m, _ := value.(map[string]any)
		values, _ := m["says"].([]any)
		for _, v := range values {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				lines = append(lines, s)
			}
		}
	}
	if declares(a.OutputSchema) {
		read(out)
		if len(lines) > 0 {
			return lines
		}
	}
	m, _ := out.(map[string]any)
	fields, _ := a.OutputSchema["properties"].(map[string]any)
	for _, key := range arranged(fields, "", a.OutputOrder) {
		field, _ := fields[key].(map[string]any)
		items, _ := field["items"].(map[string]any)
		if field["type"] != "array" || !declares(items) {
			continue
		}
		rows, _ := m[key].([]any)
		for _, row := range rows[:min(len(rows), MaxShownRows)] {
			read(row)
		}
	}
	return lines
}

// autoShow shows the output of a read action that says nothing about how: a list as a table, a
// thing as its fields, and a thing that holds lists as its fields and then each list. Fields
// come in the order of the action's output schema (order), names first and ids last.
func autoShow(label string, out any, order []string) *Shown {
	sh := &Shown{Label: label}
	switch x := out.(type) {
	case nil:
		sh.Columns = []string{"", ""}
	case []any:
		showTable(sh, x, "", order)
	case map[string]any:
		showObject(sh, x, "", order)
	default:
		sh.Value = preview.Words(out)
	}
	return sh
}

// part is one list found in an output, with the path of its key.
type part struct {
	path string
	list []any
}

// showObject shows m, whose fields are at prefix in order.
func showObject(sh *Shown, m map[string]any, prefix string, order []string) {
	// A thing on its own under one key, such as {"order": {...}}, is shown as itself.
	if inner, key := onlyThing(m); inner != nil {
		showObject(sh, inner, prefix+key+".", order)
		return
	}
	facts, parts := split(m, prefix, order)
	flat := map[string]any{}
	for k, v := range facts {
		inner, nested := v.(map[string]any)
		if !nested {
			flat[k] = v
		}
		for k2, v2 := range inner {
			if !empty(v2) || plain(v2) {
				flat[k+" "+k2] = v2
			}
		}
	}
	if len(parts) == 1 && len(flat) == 0 {
		showTable(sh, parts[0].list, parts[0].path+".", order)
		return
	}
	sh.Columns = []string{"", ""}
	for _, k := range arranged(flat, prefix, order) {
		if v := cell(flat[k]); v != "" {
			sh.Rows = append(sh.Rows, []string{preview.Humanize(k), v})
		}
	}
	for _, p := range parts {
		key := p.path[strings.LastIndex(p.path, ".")+1:]
		t := &Shown{Label: preview.Humanize(key)}
		showTable(t, p.list, p.path+".", order)
		sh.Parts = append(sh.Parts, t)
	}
}

// onlyThing is the one object m holds, with its key, when there is nothing else but that it was
// found; else nil.
func onlyThing(m map[string]any) (map[string]any, string) {
	var inner map[string]any
	key := ""
	for k, v := range m {
		if k == "found" && v == true {
			continue
		}
		x, ok := v.(map[string]any)
		if !ok || len(x) == 0 || inner != nil {
			return nil, ""
		}
		inner, key = x, k
	}
	return inner, key
}

// split parts m's fields into its facts and its lists of things, those one level down included.
// A list of plain values is a fact, unless nothing else is there to show.
func split(m map[string]any, prefix string, order []string) (map[string]any, []part) {
	facts := map[string]any{}
	var parts []part
	for _, k := range arranged(m, prefix, order) {
		switch v := m[k].(type) {
		case []any:
			if len(v) > 0 && plain(v) || len(v) == 0 && !listsThings(prefix+k, order) && len(m) > 1 {
				facts[k] = v
				continue
			}
			parts = append(parts, part{prefix + k, v})
		case map[string]any:
			inner := map[string]any{}
			for _, k2 := range arranged(v, prefix+k+".", order) {
				if l, ok := v[k2].([]any); ok && len(l) > 0 && !plain(l) {
					parts = append(parts, part{prefix + k + "." + k2, l})
					continue
				}
				inner[k2] = v[k2]
			}
			facts[k] = inner
		default:
			facts[k] = v
		}
	}
	if facts["found"] == true && len(m) > 1 {
		delete(facts, "found") // what was found is there to see
	}
	if len(m) > 1 {
		delete(facts, "says")
	}
	if len(parts) > 0 {
		for _, k := range listNotes {
			delete(facts, k)
		}
		if !slices.ContainsFunc(sortedKeys(facts), func(k string) bool { return !slices.Contains(listTotals, k) }) {
			clear(facts)
		}
		return facts, parts
	}
	// Nothing but notes beside the only list of plain values: the list is what there is to show.
	var only []string
	for _, k := range arranged(facts, prefix, order) {
		if _, ok := facts[k].([]any); ok {
			only = append(only, k)
		} else if !slices.Contains(listNotes, k) && !slices.Contains(listTotals, k) {
			return facts, nil
		}
	}
	if len(only) != 1 {
		return facts, nil
	}
	return nil, []part{{prefix + only[0], facts[only[0]].([]any)}}
}

// listsThings says the output schema describes fields of the items of the list at path.
func listsThings(path string, order []string) bool {
	return slices.ContainsFunc(order, func(p string) bool { return strings.HasPrefix(p, path+".") })
}

// showTable shows list as a table of at most maxShownColumns columns of plain values.
func showTable(sh *Shown, list []any, prefix string, order []string) {
	all := map[string]any{}
	flat := make([]map[string]any, len(list))
	for i, r := range list {
		if rm, ok := r.(map[string]any); ok {
			flat[i] = flatten(rm)
			for k, v := range flat[i] {
				if old, seen := all[k]; !seen || empty(old) {
					all[k] = v
				}
			}
		}
	}
	keys := arranged(all, prefix, order)
	if len(keys) > maxShownColumns {
		// With more fields than fit, one no row fills in gives way to one some row does.
		slices.SortStableFunc(keys, func(a, b string) int {
			switch ea, eb := empty(all[a]), empty(all[b]); {
			case ea == eb:
				return 0
			case eb:
				return -1
			}
			return 1
		})
		keys = keys[:maxShownColumns]
	}
	if len(keys) == 0 {
		keys = []string{"value"}
	}
	for i, r := range list {
		if i >= MaxShownRows {
			sh.More = len(list) - MaxShownRows
			break
		}
		row := make([]string, len(keys))
		for j, k := range keys {
			switch {
			case flat[i] != nil:
				row[j] = cell(flat[i][k])
			case j == 0:
				row[j] = cell(r)
			}
		}
		sh.Rows = append(sh.Rows, row)
	}
	for _, k := range keys {
		sh.Columns = append(sh.Columns, preview.Humanize(k))
	}
}

// arranged are m's keys in the order to show them: names, the other fields in the schema's
// order, those it does not describe, and ids. A key of a nested field is "customer name".
func arranged(m map[string]any, prefix string, order []string) []string {
	at := make(map[string]int, len(order))
	for i, p := range order {
		if rest, ok := strings.CutPrefix(p, prefix); ok {
			at[strings.ReplaceAll(rest, ".", " ")] = i
		}
	}
	group := func(k string) int {
		switch {
		case slices.Contains(nameFields, k):
			return 0
		case isID(k):
			return 3
		}
		if _, ok := at[k]; ok {
			return 1
		}
		return 2
	}
	keys := sortedKeys(m)
	slices.SortStableFunc(keys, func(a, b string) int {
		if d := group(a) - group(b); d != 0 {
			return d
		}
		return at[a] - at[b]
	})
	return keys
}

// isID says the field holds an id, which tells a person little.
func isID(key string) bool {
	last := key[strings.LastIndexAny(key, "_ ")+1:]
	return slices.Contains([]string{"id", "ids", "uid", "guid", "uuid", "dn"}, strings.ToLower(last))
}

// link gives each row of what is shown the person or thing it is about, when the index has it. The
// rows of the action that fills an index list are that list's things; those of another action are
// the things it is about, when each has the id the list reads.
func (e *Engine) link(ctx context.Context, shown *Shown, s *System, action string, out any, order []string) {
	m := s.conn.Module()
	if m == nil || m.Index == nil || e.cfg.Index == nil {
		return
	}
	searcher, err := e.cfg.Index(ctx)
	if err != nil || searcher == nil {
		return
	}
	snap := snapOf(searcher, s.conn)
	if snap == nil {
		return
	}
	var kinds []int
	own := false
	for i, k := range m.Index.Kinds {
		if k.Action == action {
			kinds, own = append(kinds, i), true
		}
	}
	sh, list := tableOf(shown, out, order, own)
	if sh == nil || len(sh.Rows) == 0 || len(sh.Rows) > len(list) {
		return
	}
	if !own {
		about := aboutOf(m, action)
		for i, k := range m.Index.Kinds {
			if about.Label != "" && k.Kind == about.Kind && k.Label == about.Label {
				kinds = append(kinds, i)
			}
		}
	}
	links := make([]string, len(sh.Rows))
	found := false
	for _, i := range kinds {
		k := m.Index.Kinds[i]
		rows := list
		if own {
			if v, err := connector.EvalTask(k.Rows, map[string]any{"out": out, "conn": settings(s.conn)}); err == nil {
				if l, ok := v.([]any); ok && len(l) == len(list) {
					rows = l
				}
			}
		}
		entry := ""
		if first := slices.IndexFunc(m.Index.Kinds, func(o contract.IndexKind) bool { return o.Kind == k.Kind }); first != i {
			entry = k.Label
		}
		for r := range links {
			row, ok := rows[r].(map[string]any)
			if links[r] != "" || !ok || !own && !hasIDOf(k, row) {
				continue
			}
			v, err := connector.EvalTask(k.Fields["id"], map[string]any{"row": row, "conn": settings(s.conn)})
			if err != nil {
				continue
			}
			if id := rowID(v); id != "" {
				links[r] = linkTo(searcher, snap, k.Kind, entry, id)
				found = found || links[r] != ""
			}
		}
	}
	if found {
		sh.Links = links
	}
}

var idField = regexp.MustCompile(`\brow\.(\w+)`)

// hasIDOf says the row has every field the list reads its things' ids from.
func hasIDOf(k contract.IndexKind, row map[string]any) bool {
	fields := idField.FindAllStringSubmatch(k.Fields["id"], -1)
	return len(fields) > 0 && !slices.ContainsFunc(fields, func(f []string) bool { return empty(row[f[1]]) })
}

func rowID(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// linkTo is "person/<id>" or "thing/<ref>" of what the index has under the id, or "".
func linkTo(s *index.Searcher, snap *index.Snapshot, kind, entry, id string) string {
	if kind == index.KindPerson {
		if p := s.People.Of(snap.Conn, id); p != nil {
			return "person/" + p.ID
		}
		return ""
	}
	ref := index.EntryRef(snap.Conn, kind, entry, id)
	if at, group, record := s.Thing(ref); at == nil || group == nil && record == nil {
		return ""
	}
	return "thing/" + ref
}

// tableOf is the table of sh whose rows can be linked, and the list it was made of: the output
// itself, or the one list it holds. A list beside a thing's own fields is linked only when own
// says the action is the one that lists those things.
func tableOf(sh *Shown, out any, order []string, own bool) (*Shown, []any) {
	switch x := out.(type) {
	case []any:
		return sh, x
	case map[string]any:
		_, parts := split(x, "", order)
		switch {
		case len(parts) != 1:
		case len(sh.Parts) == 0:
			return sh, parts[0].list
		case own && len(sh.Parts) == 1:
			return sh.Parts[0], parts[0].list
		}
	}
	return nil, nil
}

// cell is a value of a table in words. One that is missing or empty text leaves its cell empty;
// an empty list says that there is nothing.
func cell(v any) string {
	if v == nil || v == "" {
		return ""
	}
	return preview.Words(v)
}
