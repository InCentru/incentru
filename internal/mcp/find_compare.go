// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/tasks"
)

// notTold is the state of a line whose values the AI tool can't tell apart from what it sees.
const notTold = "not_told"

// compareNote is in every comparison, whether anything was left out or not.
const compareNote = "This is from incentru's list, as read at read_at. not_known: the system did not say, which is not the same as " +
	"missing. not_told: a value is hidden from you, so ask the person to look at the page in incentru. A group is here only when its " +
	"names in two systems can be shown to be the same."

type comparedSystem struct {
	Connection string     `json:"connection"`
	Found      string     `json:"found"`
	ID         any        `json:"id,omitempty"`
	Off        *bool      `json:"off,omitempty"`
	Updated    any        `json:"updated_at,omitempty"`
	SyncedFrom any        `json:"synced_from,omitempty"`
	ReadAt     *time.Time `json:"read_at,omitempty"`
}

type comparedValue struct {
	Connection string `json:"connection"`
	Value      any    `json:"value,omitempty"`
	// State is set where there is no value: empty or not_known, and in or out for a group.
	State string `json:"state,omitempty"`
}

type comparedLine struct {
	Detail string          `json:"detail"`
	State  string          `json:"state"`
	Values []comparedValue `json:"values"`
}

// compareFound compares what the systems in byID, those the query may reach, say of the one person or
// thing that matched. It answers nil when more than one did, or when only one system has it.
func (s *server) compareFound(conns []local.Connection, byID map[string]*local.Connection, all []local.Connection, matched []index.Hit) (map[string]any, error) {
	if len(matched) == 0 {
		return nil, nil
	}
	searcher, err := s.cfg.Index.SearcherOf(s.kinds(conns, func(id string) bool { return byID[id] != nil }))
	if err != nil || searcher == nil {
		return nil, err
	}
	pairs, err := s.cfg.Index.Store.Pairs()
	if err != nil {
		return nil, err
	}
	comparer := &index.Comparer{Searcher: searcher, Pairs: pairs, Module: tasks.SnapModules(s.cfg.Registry, all)}
	cmp := comparer.One(matched)
	if cmp == nil || !cmp.Several() {
		return nil, nil
	}

	sides := s.maskedSides(comparer, cmp, byID)
	type systemKeys struct{ id, updated, synced func() any }
	ids := make([]systemKeys, len(cmp.Sides))
	for i, side := range cmp.Sides {
		ids[i].id = sides[i].put(side.ID(), "id")
		if t := side.Updated(); !t.IsZero() {
			ids[i].updated = sides[i].put(t.UTC().Format(time.RFC3339), "updated_at")
		}
		if from := side.Kept().SyncedFrom; from != nil && *from != "" {
			ids[i].synced = sides[i].put(*from, "synced_from")
		}
	}
	texts := make([][]func() any, len(cmp.Lines))
	for i := range cmp.Lines {
		texts[i] = readLine(sides, &cmp.Lines[i])
	}
	var taint *readInfo
	for _, side := range sides {
		if info := side.mask(); info != nil && taint == nil {
			taint = info
		}
	}

	out := struct {
		Kind    string           `json:"kind"`
		Systems []comparedSystem `json:"systems"`
		Lines   []comparedLine   `json:"details"`
		Note    string           `json:"note"`
	}{Kind: cmp.Kind, Lines: []comparedLine{}, Note: compareNote}
	statuses := s.cfg.Index.Store.Statuses()
	for _, st := range cmp.Systems {
		sys := comparedSystem{Connection: st.Snap.ConnName, Found: st.Found}
		read, entry := st.Snap.At, ""
		if st.Side >= 0 {
			side := cmp.Sides[st.Side]
			sys.ID = ids[st.Side].id()
			if side.Account != nil {
				if on := side.Account.On(); on != nil {
					off := !*on
					sys.Off = &off
				}
			}
			if side.Record != nil {
				entry = side.Record.Entry
			}
			if f := ids[st.Side].updated; f != nil {
				sys.Updated = f()
			}
			if f := ids[st.Side].synced; f != nil {
				sys.SyncedFrom = f()
			}
		}
		if k := index.IndexEntry(comparer.Module(st.Snap), cmp.Kind, entry); k != nil {
			status := statuses[st.Snap.Conn]
			if l := status.List(k); l != nil && !l.Read.IsZero() {
				read = l.Read
			}
		}
		if !read.IsZero() {
			sys.ReadAt = &read
		}
		out.Systems = append(out.Systems, sys)
	}
	for i := range cmp.Lines {
		if l := toldLine(cmp, &cmp.Lines[i], texts[i]); l != nil {
			out.Lines = append(out.Lines, *l)
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	answer := textResult(string(raw), false)
	if taint != nil {
		answer[readKey] = *taint
	}
	return answer, nil
}

func (s *server) maskedSides(c *index.Comparer, cmp *index.Comparison, byID map[string]*local.Connection) []*maskedSide {
	out := make([]*maskedSide, len(cmp.Sides))
	for i, side := range cmp.Sides {
		out[i] = &maskedSide{s: s, conn: byID[side.Snap.Conn], entry: c.Entry(side), settings: s.masking()}
	}
	return out
}

// readLine puts the values of the line on their sides, and gives how each reads once they are masked.
func readLine(sides []*maskedSide, l *index.Line) []func() any {
	out := make([]func() any, len(l.Values))
	for j := range l.Values {
		v := &l.Values[j]
		if v.State == index.ValueNotKnown && !l.IsGroup() || l.IsGroup() && v.Group == nil {
			continue
		}
		out[j] = sides[v.Side].put(v.Text, sides[v.Side].fields(l, v)...)
	}
	return out
}

// mayMatch says whether the task that makes systems agree may use a line for the AI tool: the tool
// has to be told by the line that the systems differ, and be allowed to carry the value to the other
// system itself. Otherwise what the task does would tell it something of a hidden value.
func (s *server) mayMatch(c *index.Comparer, cmp *index.Comparison, l *index.Line, from *index.LineValue, to string) bool {
	conns, _ := s.usable()
	byID := map[string]*local.Connection{}
	for i := range conns {
		byID[conns[i].ID] = &conns[i]
	}
	for _, v := range l.Values {
		if byID[cmp.Sides[v.Side].Snap.Conn] == nil {
			return false
		}
	}
	sides := s.maskedSides(c, cmp, byID)
	texts := readLine(sides, l)
	for _, side := range sides {
		side.mask()
	}
	told := toldLine(cmp, l, texts)
	if told == nil || told.State == notTold || l.IsGroup() {
		return told != nil && told.State != notTold
	}
	for i := range l.Values {
		if &l.Values[i] == from {
			return from.State == index.ValueEmpty || texts[i] != nil && s.carry(to, from.Text, texts[i]())
		}
	}
	return false
}

// toldLine is the line as the AI tool may know it, given how each value reads for it: the state is
// told only as far as those readings tell it. It is nil for a group whose names in the systems
// can't be seen to be the same, because the line itself would say that they are.
func toldLine(cmp *index.Comparison, l *index.Line, texts []func() any) *comparedLine {
	if l.IsGroup() {
		out := &comparedLine{Detail: "group", State: l.State}
		var names []reading
		for i, v := range l.Values {
			if texts[i] == nil {
				continue // the system has no such group
			}
			shown := texts[i]()
			names = append(names, reading{v.Text, shown})
			out.Values = append(out.Values, comparedValue{Connection: cmp.Sides[v.Side].Snap.ConnName, Value: shown, State: v.State})
		}
		if toldState(names, index.LineSame) != index.LineSame {
			return nil
		}
		return out
	}
	detail, _, _ := strings.Cut(strings.TrimPrefix(l.Detail, index.FactPrefix), "@")
	out := &comparedLine{Detail: detail, State: l.State}
	var known []reading
	for i, v := range l.Values {
		value := comparedValue{Connection: cmp.Sides[v.Side].Snap.ConnName}
		switch {
		case texts[i] == nil:
			value.State = v.State
		case v.State == index.ValueEmpty:
			if shown := texts[i](); shown != "" {
				value.Value, out.State = shown, notTold // that it is empty is hidden too
			} else {
				value.State = v.State
			}
		default:
			value.Value = texts[i]()
			known = append(known, reading{v.Text, value.Value})
		}
		out.Values = append(out.Values, value)
	}
	if out.State != notTold && out.State != index.LineNotKnown {
		out.State = toldState(known, l.State)
	}
	return out
}

// reading is a value, and how the AI tool reads it.
type reading struct {
	text  string
	shown any
}

// toldState is state when the readings tell it by themselves, and notTold when saying it would tell
// something of a hidden value.
func toldState(values []reading, state string) string {
	readable, hidden, alike := 0, 0, true
	for _, v := range values {
		shown, _ := v.shown.(string)
		switch {
		case shown == "":
			return notTold
		case shown == v.text:
			readable++
		case slices.Equal(masking.Tokens(shown), []string{shown}):
			hidden++
		default: // left out, or only partly hidden
			return notTold
		}
		first, _ := values[0].shown.(string)
		alike = alike && shown == first
	}
	switch {
	case hidden == 0, state == index.LineDifferent && readable == 0, state != index.LineDifferent && alike:
		return state
	}
	return notTold
}

// maskedSide masks what one system says of the thing the way a read of that system is masked.
type maskedSide struct {
	s        *server
	conn     *local.Connection
	entry    *contract.IndexKind
	settings masking.Settings
	// objects hold the values by field. There is more than one where two values have one field.
	objects []map[string]any
	masked  []map[string]any
}

// put adds the value under the strictest of the fields, and gives how it reads once mask ran.
func (m *maskedSide) put(text string, fields ...string) func() any {
	field := fields[0]
	for _, f := range fields {
		rule := m.settings.Rule(f, m.conn.ID)
		if rule == masking.Never {
			field = f
			break
		}
		if rule != masking.Real && m.settings.Rule(field, m.conn.ID) == masking.Real {
			field = f
		}
	}
	at := slices.IndexFunc(m.objects, func(o map[string]any) bool { _, taken := o[field]; return !taken })
	if at < 0 {
		at = len(m.objects)
		m.objects = append(m.objects, map[string]any{})
	}
	m.objects[at][field] = text
	return func() any { return m.masked[at][field] }
}

// mask masks the values, and gives what the answer has to note about reading them, or nil.
func (m *maskedSide) mask() *readInfo {
	var taint *readInfo
	for _, o := range m.objects {
		masked := map[string]any{}
		if raw, err := json.Marshal(o); err == nil {
			text, rep := m.s.maskOutput(m.conn, raw, outputRecords)
			if v, err := decode([]byte(text)); err == nil {
				if v, ok := v.(map[string]any); ok {
					masked = v
				}
			}
			c, _ := m.s.cfg.Registry.Get(m.conn.Connector)
			if info := (readInfo{conn: m.conn.Name, outside: c != nil && outsideContent(m.conn, c), rep: rep}); info.taints() && taint == nil {
				taint = &info
			}
		}
		m.masked = append(m.masked, masked)
	}
	return taint
}

// fields are the fields a value may be known by: what the line is about, and every field the
// integration reads it from.
func (m *maskedSide) fields(l *index.Line, v *index.LineValue) []string {
	if l.IsGroup() {
		return []string{"groups", "name"}
	}
	var out []string
	expression := ""
	switch l.Detail {
	case index.DetailName, index.DetailEmail, index.DetailLogin:
		out = []string{l.Detail}
		if m.entry != nil {
			field := l.Detail
			if field == index.DetailName {
				field = "title"
			}
			expression = m.entry.Fields[field]
		}
	default:
		if m.entry != nil {
			for _, f := range m.entry.Facts {
				if f.Label == v.Label {
					expression = f.Value
				}
			}
		}
	}
	read := fieldsRead(expression)
	if len(out) == 0 && len(read) == 0 { // nothing says where it comes from
		out = []string{strings.ToLower(strings.TrimPrefix(l.Detail, index.FactPrefix))}
	}
	return append(out, read...)
}

var (
	fieldPath = regexp.MustCompile(`([A-Za-z_]\w*)((?:\.\??[A-Za-z_]\w*|\[\??["'][^"']+["']\])+)(\s*\()?`)
	// namedField is a field named in a call, as in get(row, 'department').
	namedField  = regexp.MustCompile(`,\s*["']([A-Za-z_][^"']*)["']\s*[,)]`)
	connSetting = regexp.MustCompile(`get\(conn,\s*["'][^"']*["']`)
	fieldStep   = regexp.MustCompile(`[A-Za-z_][^"'\].?\[]*`)
)

// fieldsRead are the names of the fields a CEL expression reads, the connection's own settings aside.
func fieldsRead(expression string) []string {
	var out []string
	for _, m := range namedField.FindAllStringSubmatch(connSetting.ReplaceAllString(expression, ""), -1) {
		if name := m[1][strings.LastIndex(m[1], ".")+1:]; !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, m := range fieldPath.FindAllStringSubmatch(expression, -1) {
		if m[1] == "conn" {
			continue
		}
		steps := fieldStep.FindAllString(m[2], -1)
		if m[3] != "" { // the last one is a function
			steps = steps[:len(steps)-1]
		}
		if len(steps) > 0 && !slices.Contains(out, steps[len(steps)-1]) {
			out = append(out, steps[len(steps)-1])
		}
	}
	return out
}
