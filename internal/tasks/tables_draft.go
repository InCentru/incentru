// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"
)

const (
	// maxTableDrafts is how many files read for a table are in memory at once, and tableDraftFor how
	// long one stays there.
	maxTableDrafts = 6
	tableDraftFor  = 30 * time.Minute
	// draftRows is how many rows a person sees of a table before the task is checked.
	draftRows = 5
	// maxSourceDepth is how deep a list can stand in what an action gives to be offered.
	maxSourceDepth = 3
)

// TableDraft is what a person gave for a table of a task, read and with its columns matched, before
// the task is checked with it. It is in memory only.
type TableDraft struct {
	ID string
	// Sheets are the sheets of a workbook, and Sheet the one that was read.
	Sheets []string
	Sheet  string
	// Columns are the columns of the rows, First the first rows, and Count how many rows there are.
	Columns []string
	First   [][]string
	Count   int
	// Match is the key of the table's column for each column of the rows, or "" for one that is not
	// used.
	Match map[string]string
	// Alone is the key of the column the rows are for, when they are a single column without a name.
	Alone string

	who         rules.Caller
	task, table string
	given       TableGiven
	expires     time.Time
}

type tableDrafts struct {
	mu  sync.Mutex
	all []*TableDraft // the oldest first
}

func (d *tableDrafts) prune(now time.Time) {
	d.all = slices.DeleteFunc(d.all, func(x *TableDraft) bool { return now.After(x.expires) })
}

// ReadTable reads what a person gives for a table of a task: a spreadsheet, whose name gives the format
// by its extension, or without a name pasted rows. sheet is the sheet to read, or "" for the first one
// with rows.
func (e *Engine) ReadTable(ctx context.Context, task, table, name string, b []byte, sheet string) (*TableDraft, error) {
	d, err := e.Def(ctx, task)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(d.Tables, func(t TableDef) bool { return t.Key == table })
	if i < 0 {
		return nil, fmt.Errorf("table %q: %w", table, ErrNotFound)
	}
	t := d.Tables[i].OwnTable
	if len(b) > MaxListFile {
		return nil, &ListError{i18n.F("The file is larger than %s MB, the most a list can have.", i18n.V(fmt.Sprint(MaxListFile>>20)))}
	}
	now := e.cfg.Now()
	dr := &TableDraft{ID: newID(), Sheet: sheet, who: rules.From(ctx), task: d.ID, table: table, expires: now.Add(tableDraftFor),
		given: TableGiven{Name: filepath.Base(name), Sheet: sheet, Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }}}
	if name == "" {
		dr.given = TableGiven{Text: string(b)}
	} else if dr.Sheets, err = connector.SheetNames(name, bytes.NewReader(b)); err != nil {
		return nil, &ListError{i18n.V(errText(err))}
	}
	try := []string{sheet}
	if sheet == "" && len(dr.Sheets) > 0 {
		try = dr.Sheets
	}
	for _, sheet := range try {
		if err := dr.read(ctx, t, sheet); err != nil {
			return nil, err
		}
		if dr.Count > 0 {
			break
		}
	}
	if dr.Count == 0 && (!t.MayBeEmpty || len(dr.Columns) == 0) {
		return nil, &ListError{i18n.F("There are no rows in it. The first row names the columns, and each row after it is one thing to do.")}
	}
	if dr.Alone == "" {
		var remembered map[string]string
		if e.cfg.Store != nil {
			remembered = e.cfg.Store.columns()[tableColumnsOf(d.ID, table)]
		}
		dr.Match = matchTable(t, dr.Columns, remembered)
	}
	e.tables.mu.Lock()
	defer e.tables.mu.Unlock()
	e.tables.prune(now)
	e.tables.all = append(e.tables.all, dr)
	e.tables.all = slices.Delete(e.tables.all, 0, max(0, len(e.tables.all)-maxTableDrafts))
	return dr, nil
}

// read reads the rows of the sheet to their end.
func (dr *TableDraft) read(ctx context.Context, t contract.OwnTable, sheet string) error {
	dr.given.Sheet, dr.Sheet, dr.Columns, dr.First, dr.Count, dr.Alone = sheet, sheet, nil, nil, 0, ""
	src := &tableSource{of: t, names: map[string][]string{}}
	for _, c := range t.Columns {
		src.names[c.Key] = c.Names()
	}
	_, err := dr.given.parts(ctx, src, func(part map[string]any) error {
		if dr.Columns == nil {
			cols, _ := part["columns"].([]any)
			for _, c := range cols {
				dr.Columns = append(dr.Columns, plainText(c))
			}
		}
		rows, _ := part["rows"].([]any)
		if dr.Count += len(rows); dr.Count > contract.MaxOwnRows {
			return errTableLimit
		}
		for _, r := range rows[:min(len(rows), draftRows-len(dr.First))] {
			x, _ := r.(map[string]any)
			values, _ := x["values"].(map[string]any)
			line := make([]string, len(dr.Columns))
			for i, c := range dr.Columns {
				line[i] = cellText(values[c])
			}
			dr.First = append(dr.First, line)
		}
		return nil
	})
	switch {
	case errors.Is(err, errTableLimit):
		return &ListError{tooLarge(t.Label)}
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return &ListError{i18n.V(errText(err))}
	}
	if src.hide {
		for key, names := range src.names {
			if slices.Contains(names, contract.PlainThing) {
				dr.Alone = key
			}
		}
	}
	return nil
}

// tableColumnsOf names the remembered columns of a task's table.
func tableColumnsOf(task, table string) string { return task + "#" + table }

// matchTable matches the columns of the rows to those of the table, by their names and then by what the
// person chose before.
func matchTable(t contract.OwnTable, columns []string, remembered map[string]string) map[string]string {
	out, taken := map[string]string{}, map[string]bool{}
	for _, c := range columns {
		out[c] = ""
	}
	give := func(column, key string) {
		if out[column] == "" && !taken[key] {
			out[column], taken[key] = key, true
		}
	}
	for _, c := range t.Columns {
		for _, name := range c.Names() {
			i := slices.IndexFunc(columns, func(x string) bool {
				return out[x] == "" && (x == name || FoldColumn(name) != "" && FoldColumn(x) == FoldColumn(name))
			})
			if i >= 0 {
				give(columns[i], c.Key)
				break
			}
		}
	}
	for _, c := range columns {
		key := remembered[FoldColumn(c)]
		if slices.ContainsFunc(t.Columns, func(x contract.OwnColumn) bool { return x.Key == key }) {
			give(c, key)
		}
	}
	return out
}

// Given is the draft of a table as a plan takes it, with match in place of its Match when it is not nil.
func (e *Engine) Given(ctx context.Context, draft string, match map[string]string) (TableGiven, error) {
	e.tables.mu.Lock()
	defer e.tables.mu.Unlock()
	e.tables.prune(e.cfg.Now())
	i := slices.IndexFunc(e.tables.all, func(x *TableDraft) bool { return x.ID == draft })
	if i < 0 || e.cfg.Rules.Current() != nil && e.tables.all[i].who != rules.From(ctx) {
		return TableGiven{}, &InputError{Msg: i18n.F("The file is no longer in memory. Choose it again.")}
	}
	dr := e.tables.all[i]
	g := dr.given
	g.draft = dr
	if dr.Alone != "" {
		return g, nil
	}
	if match == nil {
		match = dr.Match
	}
	g.Chosen, g.Columns = true, map[string]string{}
	for _, c := range dr.Columns {
		if key := match[c]; key != "" {
			if g.Columns[key] != "" {
				return TableGiven{}, &InputError{Msg: i18n.F("Two columns are chosen for the same thing: %s and %s.", i18n.V(g.Columns[key]), i18n.V(c))}
			}
			g.Columns[key] = c
		}
	}
	return g, nil
}

// TableOf is the task and the table a draft was read for.
func (g TableGiven) TableOf() (task, table string) {
	if g.draft == nil {
		return "", ""
	}
	return g.draft.task, g.draft.table
}

// rememberTables keeps what the columns were matched to, for the next file.
func (e *Engine) rememberTables(task string, given map[string]TableGiven) {
	for key, g := range given {
		if g.draft == nil || !g.Chosen || e.cfg.Store == nil {
			continue
		}
		match := map[string]string{}
		for to, column := range g.Columns {
			match[column] = to
		}
		if err := e.cfg.Store.rememberColumns(tableColumnsOf(task, key), match); err != nil {
			e.cfg.Log.Warn("the columns of a table could not be remembered", "err", err)
		}
	}
}

// SourceDraft are the lists a system gave, for a person to choose the rows of a table from.
type SourceDraft struct{ Lists []SourceList }

// SourceList is one list in what an action gave.
type SourceList struct {
	// Path is where it stands, as OwnSource.List has it.
	Path string
	// Columns are what its things have, by path, First the first ones, and Count how many came. More
	// says the system has more of them.
	Columns []string
	First   [][]string
	Count   int
	More    bool
}

// ReadSource runs an action of a system that only reads, and gives the lists in what it says. It runs as
// a task does, so the rules of who may read what count, and the activity has it.
func (e *Engine) ReadSource(ctx context.Context, system, action string, input map[string]any, by By) (*SourceDraft, error) {
	id := PrefixAction + system + ":" + action
	d, err := e.Def(ctx, id)
	if errors.Is(err, ErrNotFound) {
		err = e.Hidden(ctx, id, by)
	}
	if err != nil {
		return nil, err
	}
	if a := d.ActionOf(); a == nil || !a.ReadOnly {
		return nil, &InputError{Msg: i18n.F("%s changes something, and a table only reads.", i18n.M(d.Title))}
	}
	p, err := e.Plan(ctx, id, Request{Inputs: input, By: by}, nil)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	delete(e.plans, p.ID)
	e.mu.Unlock()
	if why := p.Blocked(); len(why) > 0 {
		return nil, &ListError{why[0]}
	}
	out := &SourceDraft{}
	for _, s := range p.Systems {
		if s.LeftOut != nil {
			return nil, &ListError{*s.LeftOut}
		}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.Message != "" {
					return nil, &ListError{i18n.V(it.Message)}
				}
				m, _ := it.Out.(map[string]any)
				more := it.Shown != nil && it.Shown.Cut || partsLeft(nil, nil, m, 0, false)
				out.find(it.Out, nil, more)
			}
		}
	}
	return out, nil
}

// find adds the lists of objects in v, which stands at the path.
func (d *SourceDraft) find(v any, path []string, more bool) {
	m, ok := v.(map[string]any)
	if !ok || len(path) >= maxSourceDepth {
		return
	}
	for _, k := range sortedKeys(m) {
		at := append(slices.Clone(path), k)
		if list, ok := m[k].([]any); ok {
			if l, ok := sourceList(list, at, m["columns"]); ok {
				l.More = more
				d.Lists = append(d.Lists, l)
			}
			continue
		}
		d.find(m[k], at, more)
	}
}

// sourceList is the list as rows, when its things are objects. columns are their fields in the order the
// system has them, when it says.
func sourceList(list []any, path []string, columns any) (SourceList, bool) {
	rows := make([]map[string]any, 0, len(list))
	inner := len(list) > 0 // a row of a spreadsheet has its cells in "values"
	for _, x := range list {
		m, ok := x.(map[string]any)
		if !ok {
			return SourceList{}, false
		}
		_, has := m["values"].(map[string]any)
		inner = inner && has
		rows = append(rows, m)
	}
	if len(rows) == 0 {
		return SourceList{}, false
	}
	if inner {
		path = append(slices.Clone(path), "values")
		for i := range rows {
			rows[i] = rows[i]["values"].(map[string]any)
		}
	}
	l := SourceList{Path: strings.Join(path, "."), Count: len(rows)}
	add := func(name string) {
		if !slices.Contains(l.Columns, name) && len(l.Columns) < 100 {
			l.Columns = append(l.Columns, name)
		}
	}
	if named, _ := columns.([]any); len(named) > 0 {
		for _, c := range named {
			if s, ok := c.(string); ok && rows[0][s] != nil {
				add(s)
			}
		}
	}
	for _, r := range rows[:min(len(rows), 50)] {
		for _, k := range sortedKeys(r) {
			if k == connector.StoredKey {
				continue
			}
			fields, ok := r[k].(map[string]any)
			if !ok {
				add(k)
				continue
			}
			for _, f := range sortedKeys(fields) {
				if _, deeper := fields[f].(map[string]any); !deeper && contract.CheckOwnPath(k+"."+f) == nil {
					add(k + "." + f)
				}
			}
		}
	}
	for _, r := range rows[:min(len(rows), draftRows)] {
		line := make([]string, len(l.Columns))
		for i, c := range l.Columns {
			line[i] = sourceCell(r, c)
		}
		l.First = append(l.First, line)
	}
	return l, true
}

func sourceCell(row map[string]any, column string) string {
	v, ok := row[column]
	if !ok {
		v = thingAtPath(both{row, row}, splitPath(column)).real
	}
	if list, ok := v.([]any); ok {
		parts := make([]string, 0, len(list))
		for _, x := range list {
			if scalar(x) {
				parts = append(parts, plainText(x))
			}
		}
		return cutText(strings.Join(parts, ", "), 200)
	}
	if !scalar(v) {
		return ""
	}
	return cutText(cellText(v), 200)
}

func cellText(v any) string {
	if v == nil {
		return ""
	}
	return plainText(v)
}
