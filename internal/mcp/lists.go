// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
)

const (
	toolReadMore = "read_more"

	// maxRows is how many items of a list one call may ask for, unless Config.Rows is higher.
	maxRows = 100
	// maxGroups is how many groups count_by gives.
	maxGroups = 50
	// The lists kept for read_more: how many, and how long they may be together, as JSON.
	maxLists     = 10
	maxListBytes = 8 << 20
)

// view is how a call wants the lists of its answer: the fields of each item, the field to count the
// items by, and how many items to send. The zero view is the whole items, Config.Rows of them.
//
// A view chooses from the masked answer: every item is masked whole first, so a name one field
// gives away is hidden in the others even when only those are sent.
type view struct {
	input   map[string]any
	action  string
	empty   *bool
	fields  []string
	countBy string
	rows    int
}

// viewSchema is what a tool that reads takes for a view. The instructions explain it once.
func viewSchema() map[string]any {
	return map[string]any{
		"fields":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"count_by": map[string]any{"type": "string"},
		"rows":     map[string]any{"type": "integer"},
	}
}

// viewOf reads a call's view from its arguments.
func (s *server) viewOf(args map[string]any) (view, error) {
	var v view
	if x := args["fields"]; x != nil {
		list, ok := x.([]any)
		if !ok {
			return v, invalid("fields is a list of field names")
		}
		for _, f := range list {
			name, ok := f.(string)
			if !ok {
				return v, invalid("fields is a list of field names")
			}
			v.fields = append(v.fields, name)
		}
	}
	if x := args["count_by"]; x != nil {
		name, ok := x.(string)
		if !ok {
			return v, invalid("count_by is the name of one field")
		}
		v.countBy = name
	}
	n, given, err := whole(args, "rows")
	if err != nil {
		return v, err
	}
	if given {
		v.rows = min(n, max(maxRows, s.cfg.Rows))
	}
	return v, nil
}

// whole reads the argument called name, a whole number of at least 1.
func whole(args map[string]any, name string) (n int, given bool, err error) {
	x := args[name]
	if x == nil {
		return 0, false, nil
	}
	num, ok := x.(json.Number)
	if ok {
		var i int64
		if i, err = num.Int64(); err == nil && i >= 1 {
			return int(min(i, 1<<30)), true, nil
		}
	}
	return 0, false, invalid("%s is a whole number of at least 1", name)
}

// listAt is a list in an answer that is not inside another list: the keys that lead to it, its
// items as they were read, and whether they are objects.
type listAt struct {
	path    []string
	items   []any
	objects bool
}

// listsIn are the lists in v that are not inside another list, in the order of their keys.
func listsIn(v any, path []string) []listAt {
	switch x := v.(type) {
	case []any:
		return []listAt{{path: slices.Clone(path), items: x,
			objects: slices.ContainsFunc(x, func(i any) bool { _, ok := i.(map[string]any); return ok })}}
	case map[string]any:
		var out []listAt
		for _, k := range slices.Sorted(maps.Keys(x)) {
			out = append(out, listsIn(x[k], append(path, k))...)
		}
		return out
	}
	return nil
}

// at is the value path leads to in v.
func at(v any, path []string) any {
	for _, k := range path {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

// put replaces the value path leads to in v, whose maps masking made, and returns v.
func put(v any, path []string, with any) any {
	if len(path) == 0 {
		return with
	}
	if m, ok := at(v, path[:len(path)-1]).(map[string]any); ok {
		m[path[len(path)-1]] = with
	}
	return v
}

// sentItems are the items masked, a list as masking sent it, holds: all of them or, when it was
// cut, the first rows. ok is false when masking did not send it as a list.
func sentItems(masked any) (items []any, ok bool) {
	if m, isMap := masked.(map[string]any); isMap {
		masked = m["rows"]
	}
	items, ok = masked.([]any)
	return items, ok
}

// maskView is the output raw of a call to conn as the AI tool reads it: masked, with the lists in
// it as v asks. Its error is for the AI tool to read.
func (s *server) maskView(conn *local.Connection, raw []byte, v view) (string, masking.Report, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return "{}", masking.Report{}, nil
	}
	read, err := decode(raw)
	if err != nil {
		return unreadable, masking.Report{}, nil
	}
	out, rep, err := s.maskLists(conn, read, v)
	if err != nil {
		return "", masking.Report{}, err
	}
	s.rememberIDs(conn.ID, out)
	return compactJSON(out), rep, nil
}

func (s *server) maskLists(conn *local.Connection, read any, v view) (any, masking.Report, error) {
	lists := listsIn(read, nil)
	ms, rows := s.masking(), s.cfg.Rows
	if v.rows > 0 {
		rows = v.rows
	}
	if v.countBy != "" {
		ms.Summarizer, rows = nil, 0 // every item is read to be counted, so none is worth a summary
	} else {
		ms.OnCut = func(items []any, field string) string { return s.keepList(conn, field, items, v.fields, rows) }
	}
	masked, rep := masking.MaskReport(read, s.table, ms, conn.ID, "", rows)
	s.sample(conn.ID, read)
	if v.empty != nil {
		*v.empty = len(lists) > 0 && !slices.ContainsFunc(lists, func(l listAt) bool { return len(l.items) > 0 })
	}

	// Only a list that masking sent can be shaped: one it left out has no fields to name.
	lists = slices.DeleteFunc(lists, func(l listAt) bool {
		_, ok := sentItems(at(masked, l.path))
		return !ok
	})
	objects := slices.DeleteFunc(slices.Clone(lists), func(l listAt) bool { return !l.objects })
	if v.countBy != "" {
		if len(objects) == 0 {
			if len(lists) > 0 {
				return countOnly(masked, lists), rep, nil
			}
			return nil, rep, errors.New("this answer has no list to count")
		}
		counted := slices.DeleteFunc(slices.Clone(objects), func(l listAt) bool { return !slices.Contains(fieldsOf(l.items), v.countBy) })
		if len(counted) == 0 {
			return nil, rep, unknownField([]string{v.countBy}, objects)
		}
		for _, l := range counted {
			field := ""
			if n := len(l.path); n > 0 {
				field = l.path[n-1]
			}
			items, _ := sentItems(at(masked, l.path))
			groups := groupBy(items, v.countBy)
			if id := s.keepList(conn, field, l.items, v.fields, 0); id != "" {
				groups["list"] = id
			}
			masked = put(masked, l.path, groups)
		}
		rest := slices.DeleteFunc(lists, func(l listAt) bool {
			return slices.ContainsFunc(counted, func(c listAt) bool { return slices.Equal(c.path, l.path) })
		})
		masked = countOnly(masked, rest)
		keepFields(&rep, masked, v.countBy)
		return masked, rep, nil
	}
	if len(v.fields) > 0 {
		var unknown []string
		for _, f := range v.fields {
			if !slices.ContainsFunc(objects, func(l listAt) bool { return slices.Contains(fieldsOf(l.items), f) }) {
				unknown = append(unknown, f)
			}
		}
		record, isRecord := masked.(map[string]any)
		switch {
		case len(objects) > 0 && len(unknown) > 0:
			return nil, rep, unknownField(unknown, objects)
		case len(objects) == 0 && len(lists) == 0 && isRecord:
			// One record and no list: the fields are the record's.
			for _, f := range v.fields {
				if _, ok := record[f]; !ok {
					return nil, rep, unknownField([]string{f}, []listAt{{items: []any{record}}})
				}
			}
			onlyFields(record, v.fields)
		}
	}
	for _, l := range objects {
		sent := at(masked, l.path)
		items, _ := sentItems(sent)
		tidy(items, v.fields)
		if m, ok := sent.(map[string]any); ok && len(v.fields) > 0 {
			delete(m, "fields") // the AI tool chose from them already
		}
	}
	if len(v.fields) > 0 {
		keepFields(&rep, masked)
	}
	return masked, rep, nil
}

// countOnly puts in masked, in place of each of lists, how many items it has.
func countOnly(masked any, lists []listAt) any {
	for _, l := range lists {
		masked = put(masked, l.path, map[string]any{"count": len(l.items)})
	}
	return masked
}

// fieldsOf are the keys of items, each once, sorted.
func fieldsOf(items []any) []string {
	seen := map[string]bool{}
	for _, item := range items {
		m, _ := item.(map[string]any)
		for k := range m {
			seen[k] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

func unknownField(names []string, lists []listAt) error {
	var fields []string
	for _, l := range lists {
		for _, f := range fieldsOf(l.items) {
			if !slices.Contains(fields, f) {
				fields = append(fields, f)
			}
		}
	}
	return fmt.Errorf("No item has the field %s. The fields are: %s.", strings.Join(names, ", "), strings.Join(fields, ", "))
}

// tidy keeps, in each of items, masked objects of a list, only fields (all when there are none),
// and leaves out what is empty: null, "", [] and {}. false and 0 say something and stay.
func tidy(items []any, fields []string) {
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			if len(fields) > 0 {
				onlyFields(m, fields)
			}
			dropEmpty(m)
		}
	}
}

func onlyFields(m map[string]any, fields []string) {
	maps.DeleteFunc(m, func(k string, _ any) bool { return !slices.Contains(fields, k) })
}

func dropEmpty(v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, item := range x {
			dropEmpty(item)
			if isEmpty(item) {
				delete(x, k)
			}
		}
	case []any:
		for _, item := range x {
			dropEmpty(item)
		}
	}
}

func isEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// keepFields leaves in rep the fields that sent, and more, still name. What rep counts of free text
// read stays whole: the session then waits for approvals as if all of it had been sent.
func keepFields(rep *masking.Report, sent any, more ...string) {
	names := map[string]bool{}
	for _, f := range more {
		names[f] = true
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, item := range x {
				names[k] = true
				walk(item)
			}
		case []any:
			for _, item := range x {
				walk(item)
			}
		}
	}
	walk(sent)
	maps.DeleteFunc(rep.Fields, func(name string, _ *masking.FieldTally) bool { return !names[name] })
}

// groupBy counts items, masked, by the value of field, the largest group first and equal ones in
// the order they were found.
func groupBy(items []any, field string) map[string]any {
	type group struct {
		Value any `json:"value"`
		Count int `json:"count"`
	}
	var groups []*group
	byValue := map[string]*group{}
	for _, item := range items {
		m, _ := item.(map[string]any)
		key := compactJSON(m[field])
		g := byValue[key]
		if g == nil {
			g = &group{Value: m[field]}
			byValue[key] = g
			groups = append(groups, g)
		}
		g.Count++
	}
	slices.SortStableFunc(groups, func(a, b *group) int { return b.Count - a.Count })
	out := map[string]any{"count": len(items), "of": "the items the system returned"}
	if len(groups) > maxGroups {
		rest := 0
		for _, g := range groups[maxGroups:] {
			rest += g.Count
		}
		out["in_smaller_groups"] = rest
		groups = groups[:maxGroups]
	}
	out["groups"] = groups
	return out
}

// keptList is a list one call read, as it was read. It is masked each time some of it is sent.
type keptList struct {
	id     string
	conn   string // the connection's id
	field  string
	items  []any
	bytes  int
	fields []string // what the call that read it asked for
	next   int      // the first item not sent yet, from 1
}

// keepList keeps items, read from conn as the value of field, for read_more and returns the list's
// id; "" when it is too long to keep. The first sent of them went out already. The oldest lists make
// room.
func (s *server) keepList(conn *local.Connection, field string, items []any, fields []string, sent int) string {
	l := &keptList{conn: conn.ID, field: field, items: items, bytes: len(compactJSON(items)), fields: fields, next: sent + 1}
	if l.bytes > maxListBytes {
		return ""
	}
	s.listsMade++
	l.id = fmt.Sprintf("l%d", s.listsMade)
	s.lists = append(s.lists, l)
	total := 0
	for _, k := range s.lists {
		total += k.bytes
	}
	for len(s.lists) > maxLists || total > maxListBytes {
		total -= s.lists[0].bytes
		s.lists = slices.Delete(s.lists, 0, 1)
	}
	return l.id
}

func readMoreTool() tool {
	props := viewSchema()
	props["list"] = map[string]any{"type": "string", "description": "the id a cut list came with"}
	props["from"] = map[string]any{"type": "integer", "description": "the first item, from 1; without it, the next one not sent yet"}
	return tool{name: toolReadMore, title: "Read more of a list", readOnly: true,
		description: fmt.Sprintf("Gives more items of a list that came cut, at most %d at a time, or counts them.", maxRows),
		schema:      map[string]any{"type": "object", "properties": props, "required": []string{"list"}}}
}

// readMore sends more of a kept list, or counts it.
func (s *server) readMore(e *activity.Entry, args map[string]any) (any, error) {
	id, _ := args["list"].(string)
	v, err := s.viewOf(args)
	if err != nil {
		return nil, err
	}
	from, given, err := whole(args, "from")
	if err != nil {
		return nil, err
	}
	gone := textResult("This list is not kept any more. Make the call that gave it again.", true)
	i := slices.IndexFunc(s.lists, func(l *keptList) bool { return l.id == id })
	if i < 0 {
		return gone, nil
	}
	l := s.lists[i]
	conns, err := s.usable()
	if err != nil {
		return nil, err
	}
	ci := slices.IndexFunc(conns, func(c local.Connection) bool { return c.ID == l.conn })
	if ci < 0 { // its connection was removed, or a lock leaves it out now
		s.lists = slices.Delete(s.lists, i, i+1)
		return gone, nil
	}
	conn := &conns[ci]
	e.Connection = conn.Name
	s.lists = append(slices.Delete(s.lists, i, i+1), l)

	has := fieldsOf(l.items)
	asked := slices.Clone(v.fields)
	if v.countBy != "" {
		asked = append(asked, v.countBy)
	}
	if unknown := slices.DeleteFunc(asked, func(f string) bool { return slices.Contains(has, f) }); len(unknown) > 0 {
		return textResult(unknownField(unknown, []listAt{{items: l.items}}).Error(), true), nil
	}
	read := s.readFrom(conn)
	ms := s.masking()
	var out map[string]any
	if v.countBy != "" {
		ms.Summarizer = nil
		items, rep := masking.MaskItems(l.items, 0, len(l.items), s.table, ms, conn.ID, l.field, s.cfg.Rows)
		out = groupBy(items, v.countBy)
		keepFields(&rep, out, v.countBy)
		read.rep = rep
	} else {
		if !given {
			from = l.next
		}
		if from > len(l.items) {
			return textResult(fmt.Sprintf("The list has %d items, and there is none from %d on.", len(l.items), from), true), nil
		}
		rows, fields := s.cfg.Rows, l.fields
		if v.rows > 0 {
			rows = v.rows
		}
		if len(v.fields) > 0 {
			fields = v.fields
		}
		to := min(from-1+rows, len(l.items))
		items, rep := masking.MaskItems(l.items, from-1, to, s.table, ms, conn.ID, l.field, s.cfg.Rows)
		tidy(items, fields)
		out = map[string]any{"count": len(l.items), "from": from, "rows": items}
		if to < len(l.items) {
			out["next"] = to + 1
		}
		l.next = to + 1
		if len(fields) > 0 {
			keepFields(&rep, items)
		}
		read.rep = rep
	}
	s.rememberIDs(conn.ID, out)
	res := textResult(compactJSON(out), false)
	v.action = toolReadMore
	s.hiddenNote(res, conn, v, read.rep)
	res[readKey] = read
	return res, nil
}
