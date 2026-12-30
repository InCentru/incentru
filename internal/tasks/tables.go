// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// TableGiven is what a person gives for a table of a task when they run it: a spreadsheet, or rows
// as text. Without one the table is read where the task says.
type TableGiven struct {
	// Rows is a JSON list of objects, read a row at a time.
	Rows json.RawMessage `json:"-"`
	// Open opens the spreadsheet, Name gives its format by its extension, and Sheet is the sheet to
	// read, the first one when it is empty.
	Open  func() (io.ReadCloser, error) `json:"-"`
	Name  string                        `json:"name,omitempty"`
	Sheet string                        `json:"sheet,omitempty"`
	// Text are rows with their columns between tabs, commas or semicolons, the first one with the
	// columns' names. A single column needs no name.
	Text string `json:"text,omitempty"`
	// Columns name the column to use for a column of the table, by its key.
	Columns map[string]string `json:"columns,omitempty"`
	// Chosen says Columns has every column to use: one it does not name has no values.
	Chosen bool `json:"chosen,omitempty"`

	// Each, when set, gives the rows instead: part after part of what a spreadsheet's action gives, each
	// with the copy an AI tool may read. File is the name of the file they are from.
	Each func(take func(part, seen any) error) error `json:"-"`
	File string                                      `json:"file,omitempty"`

	// draft is what the rows were read for before, when they were (ReadTable).
	draft *TableDraft
}

// GivenTables are the labels of the task's tables whose rows a person gives.
func (d Def) GivenTables() []string {
	var out []string
	for _, t := range d.Tables {
		if t.From == nil {
			out = append(out, t.Label)
		}
	}
	return out
}

// EachFrom is the title of the list the stage goes through, the name of the system it comes from and
// the words for the fields of its things.
func (d Def) EachFrom(st Stage) (title, conn string, label func(field string) i18n.Msg) {
	for _, t := range d.Tables {
		if t.Key != st.Each.Table {
			continue
		}
		if t.Source != nil {
			conn = strings.Join(t.Source.Def.Systems(), ", ")
		}
		return t.Label, conn, func(field string) i18n.Msg {
			for _, c := range t.Columns {
				if c.Key == field {
					return i18n.V(c.Label)
				}
			}
			return i18n.V(field)
		}
	}
	var src Def
	for _, x := range d.AllStages() {
		if x.Key == st.Each.Step {
			src = x.Def
		}
	}
	return src.Title, strings.Join(src.Systems(), ", "), func(field string) i18n.Msg { return FieldLabel(src.ActionOf(), st.Each.List, field) }
}

// PlanTable is a table a plan was worked out from.
type PlanTable struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// ID is the kept table: see tableFiles.
	ID    string `json:"id"`
	Count int    `json:"count"`
	// Title is the action it was read with, or what the person gave, and Conn its system.
	Title string `json:"title"`
	Conn  string `json:"conn,omitempty"`
	// File is the name of the file its rows are from, when an AI tool named one a person gave it.
	File string    `json:"file,omitempty"`
	At   time.Time `json:"at"`
}

// TableDef is a table of a task on this machine's systems.
type TableDef struct {
	contract.OwnTable
	// Source is the action it is read with, as a step, when it is read with one.
	Source *Stage
	// Row is what is known of a row before it is read.
	Row *Shape
}

// table works out where a table is read, and what its columns are.
func (b *ownBuild) table(ctx context.Context, t contract.OwnTable) (TableDef, *i18n.Msg) {
	if b.broken(t.Key) {
		return TableDef{OwnTable: t, Row: &Shape{Open: true, Label: i18n.V(t.Label)}}, nil
	}
	d := TableDef{OwnTable: t, Row: &Shape{Label: i18n.V(t.Label), Fields: map[string]*Shape{}}}
	var item *Shape
	if t.From != nil && t.From.Result == nil {
		st, problem := b.stage2(ctx, contract.OwnStep{Key: t.Key, System: t.From.System, Action: t.From.Action, Input: t.From.Input}, sees{steps: map[string]*Shape{}})
		if problem != nil {
			return d, problem
		}
		d.Source = &st
		if a := st.Def.ActionOf(); a == nil || !a.ReadOnly {
			return d, note(i18n.F("%s changes something, and a table only reads.", i18n.M(st.Def.Title)))
		}
		if item = st.Gives.thing(splitPath(t.From.List)); item == nil {
			return d, note(i18n.F("%s gives no list at %s.", i18n.M(st.Def.Title), i18n.V(t.From.List)))
		}
	}
	for _, c := range t.Columns {
		x := &Shape{Open: true}
		if item != nil {
			if x = columnShape(item, c.SourceName()); x == nil {
				return d, note(i18n.F("%s gives no %s.", i18n.M(d.Source.Def.Title), i18n.V(c.SourceName())))
			}
			if problem := x.unasked(); problem != nil {
				return d, problem
			}
		}
		y := *x
		if t.From == nil {
			y.Given = c.Key + " " + c.Label
		}
		y.Label, y.Number, y.YesNo = i18n.V(c.Label), c.Kind() == "number", c.Kind() == "yes_no"
		if c.Kind() == contract.ColumnList {
			// Each value of the column comes from the same place.
			of := y
			for of.Items != nil {
				of = *of.Items
			}
			of.Label, of.Number, of.YesNo, of.Fact, of.Fields = y.Label, false, false, nil, nil
			y = Shape{Conn: of.Conn, Path: of.Path, Label: y.Label, Items: &of}
		}
		if x.Fact != nil {
			f := *x.Fact
			f.Label = y.Label
			y.Fact = &f
		}
		d.Row.Fields[c.Key] = &y
	}
	return d, nil
}

// columnShape is the field of the item with the name, as columnAt finds it.
func columnShape(item *Shape, name string) *Shape {
	if x := item.Fields[name]; x != nil {
		return x
	}
	for _, k := range sortedShape(item.Fields) {
		if FoldColumn(k) == FoldColumn(name) {
			return item.Fields[k]
		}
	}
	if contract.CheckOwnPath(name) == nil {
		return item.at(splitPath(name))
	}
	if item.Open {
		return item.at([]string{name})
	}
	return nil
}

// tableColumn is a column with what its values say about how they are written.
type tableColumn struct {
	contract.OwnColumn
	// Decimal is the decimal sign of its numbers and Order that of its dates, as in colReader.
	// Unsure says values disagree about it.
	Decimal  string `json:"decimal,omitempty"`
	Order    string `json:"order,omitempty"`
	Unsure   bool   `json:"unsure,omitempty"`
	Date1904 bool   `json:"date1904,omitempty"`
}

func cellOf(v any, raw string) (listCell, bool) {
	s, ok := v.(string)
	return listCell{text: strings.TrimSpace(s), raw: raw}, ok
}

// learn takes in a value before any is read.
func (c *tableColumn) learn(v any, raw string) {
	cell, ok := cellOf(v, raw)
	if !ok || c.Unsure {
		return
	}
	is, found := "", &c.Decimal
	switch c.Kind() {
	case "number":
		if b := decimalSign([]listCell{cell}); b != 0 {
			is = string(b)
		}
	case "date":
		is, found = dateOrder([]listCell{cell}), &c.Order
	}
	if is != "" && *found != "" && *found != is {
		c.Unsure = true
	}
	if is != "" {
		*found = is
	}
	if c.Unsure {
		*found = ""
	}
}

// value is the value of a cell as the column takes it, or why it has none.
func (c *tableColumn) value(v any, raw string) (any, *i18n.Msg) {
	r := colReader{in: contract.TaskInput{Type: c.Kind()}, order: c.Order, date1904: c.Date1904}
	if c.Decimal != "" {
		r.decimal = c.Decimal[0]
	}
	cell, text := cellOf(v, raw)
	if text && cell.text == "" || v == nil {
		if c.Kind() == "text" {
			return "", nil
		}
		return nil, nil
	}
	wrong := func(why *i18n.Msg) *i18n.Msg { return note(i18n.F("%s: %s", i18n.V(c.Label), *why)) }
	switch x := v.(type) {
	case []any:
		if c.Kind() == contract.ColumnList {
			out := []any{}
			for _, y := range x {
				if !scalar(y) {
					return nil, wrong(note(i18n.F("it is not a plain value.")))
				}
				if !empty(y) {
					out = append(out, plainText(y))
				}
			}
			return out, nil
		}
		if len(x) == 1 {
			return c.value(x[0], raw)
		}
		if c.Kind() != "text" {
			return nil, wrong(note(i18n.F("there are several values, and it takes one.")))
		}
		return x, nil
	case map[string]any:
		return nil, wrong(note(i18n.F("it is not a plain value.")))
	case float64:
		switch c.Kind() {
		case "number":
			return x, nil
		case "text":
			return plainText(x), nil
		}
		cell = listCell{text: plainText(x)}
	case bool:
		switch c.Kind() {
		case "yes_no":
			return x, nil
		case "text":
			return plainText(x), nil
		}
		cell = listCell{text: plainText(x)}
	}
	if c.Kind() == "date" {
		if t, err := time.Parse(time.RFC3339Nano, cell.text); err == nil {
			return t.Format(time.DateOnly), nil
		}
	}
	out, _, why := r.read(cell)
	if why != nil {
		return nil, wrong(why)
	}
	return out, nil
}

// tableSource puts the rows of a source into a table.
type tableSource struct {
	w     *tableWriter
	of    contract.OwnTable
	path  []string
	names map[string][]string
	// none are the columns the rows have nothing for.
	none map[string]bool
	// at is where each column stands in a row, once one had it, and fields the names a row has.
	at     map[string][]string
	fields []string
	// listed says the source names its columns itself.
	listed bool
	// hide leaves the names a row has out of what is said, since they can be values.
	hide bool
	rows int
	size int
}

var errTableLimit = errors.New("the table is too large")

// take adds the rows of a part. seen is the copy of it whoever asked for the plan may see.
func (t *tableSource) take(real, seen any) error {
	if m, ok := real.(map[string]any); ok {
		if cols, ok := m["columns"].([]any); ok && !t.listed {
			var names []string
			for _, c := range cols {
				if s, ok := c.(string); ok {
					names = append(names, s)
				}
			}
			if t.listed = len(names) == len(cols) && len(cols) > 0; t.listed {
				t.fields = names
				if why := t.missing(func(c contract.OwnColumn) bool { return !t.has(c, names) }); why != nil {
					return why
				}
			}
		}
		if m[connector.Date1904Key] == true {
			for _, c := range t.w.t.head.Columns {
				c.Date1904 = true
			}
		}
	}
	return t.walk(real, seen, t.path, 0, nil, false)
}

// has says one of the names is the column's.
func (t *tableSource) has(c contract.OwnColumn, names []string) bool {
	return t.none[c.Key] || slices.ContainsFunc(t.names[c.Key], func(want string) bool {
		first, _, _ := strings.Cut(want, ".")
		return slices.ContainsFunc(names, func(n string) bool { return n == want || n == first || !t.hide && FoldColumn(n) == FoldColumn(want) })
	})
}

// missing says which column the source does not have, or nil.
func (t *tableSource) missing(gone func(c contract.OwnColumn) bool) error {
	for _, c := range t.of.Columns {
		if !gone(c) {
			continue
		}
		title, name := i18n.V(t.of.Label), i18n.V(t.names[c.Key][0])
		if t.hide || len(t.fields) == 0 {
			// The names can be a first row that has no names in it.
			return whyNot(i18n.F("%s has no column %s.", title, name))
		}
		have := t.fields
		if len(have) > 12 {
			have = append(slices.Clone(have[:12]), "…")
		}
		return whyNot(i18n.F("%s has no column %s. It has %s.", title, name, i18n.V(strings.Join(have, ", "))))
	}
	return nil
}

func (t *tableSource) walk(real, seen any, path []string, n int, stored map[string]any, inside bool) error {
	switch x := real.(type) {
	case []any:
		for i, y := range x {
			at, kept := n, stored
			if m, ok := y.(map[string]any); ok {
				if r, ok := m["row"].(float64); ok {
					at = int(r)
				}
				if s, ok := m[connector.StoredKey].(map[string]any); ok {
					kept = s
				}
			}
			if err := t.walk(y, itemOf(seen, i, len(x)), path, at, kept, true); err != nil {
				return err
			}
		}
	case map[string]any:
		if len(path) > 0 {
			return t.walk(x[path[0]], fieldOf(seen, path[0]), path[1:], n, stored, inside)
		}
		if inside {
			return t.row(both{x, seen}, n, stored)
		}
	case nil:
	default:
		if inside && len(path) == 0 {
			return t.row(both{map[string]any{contract.PlainThing: x}, map[string]any{contract.PlainThing: seen}}, n, nil)
		}
	}
	return nil
}

func (t *tableSource) row(x both, n int, stored map[string]any) error {
	if t.rows++; t.rows > contract.MaxOwnRows {
		return errTableLimit
	}
	if n == 0 {
		n = t.rows
	}
	from := x.real.(map[string]any)
	if t.fields == nil {
		t.fields = sortedKeys(from)
	}
	k := keptRow{N: n}
	real, seen := make(map[string]any, len(t.of.Columns)), make(map[string]any, len(t.of.Columns))
	for _, c := range t.of.Columns {
		if t.none[c.Key] {
			continue
		}
		path := t.at[c.Key]
		if path == nil {
			if path = columnAt(from, t.names[c.Key], t.hide); path == nil {
				continue
			}
			t.at[c.Key] = path
		}
		v := thingAtPath(x, path)
		real[c.Key], seen[c.Key] = v.real, v.seen
		if raw, _ := stored[path[0]].(string); raw != "" && len(path) == 1 {
			if k.Raw == nil {
				k.Raw = map[string]string{}
			}
			k.Raw[c.Key] = raw
		}
		if s, ok := v.real.(string); ok {
			t.size += len(s)
		} else if v.real != nil {
			raw, _ := json.Marshal(v.real)
			t.size += len(raw)
		}
	}
	if t.size > contract.MaxOwnTableBytes {
		return errTableLimit
	}
	k.Pair = *keepPair(both{real, seen})
	return t.w.add(k)
}

// columnAt is where the first of the names that is there stands in the row. exact takes only a name
// as it is written: what an AI tool may see goes by the name.
func columnAt(row map[string]any, names []string, exact bool) []string {
	for _, name := range names {
		if _, ok := row[name]; ok {
			return []string{name}
		}
		want := FoldColumn(name)
		for _, k := range sortedKeys(row) {
			if !exact && want != "" && FoldColumn(k) == want {
				return []string{k}
			}
		}
		if path := splitPath(name); len(path) > 1 {
			if v := thingAtPath(both{row, row}, path); v.real != nil {
				return path
			}
		}
	}
	return nil
}

// readTables reads the task's tables, before its first step.
func (e *Engine) readTables(ctx context.Context, p *Plan, d Def, searcher *index.Searcher) error {
	p.open = newOpenTables(e.cfg.Store)
	if p.req.sample {
		p.open.files = &memFiles{}
	}
	for _, t := range d.Tables {
		kept, err := e.readTable(ctx, p, d, t, searcher)
		if l := p.req.look; l != nil && ctx.Err() == nil {
			if err != nil {
				l.out.Unread[t.Key] = why(err)
				l.went(l.out.Unread[t.Key])
				continue
			}
			l.out.Counts[t.Key] = map[string]int{"": kept.Count}
		}
		if err != nil {
			p.dropTables()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		p.Tables = append(p.Tables, kept)
	}
	return nil
}

func (e *Engine) readTable(ctx context.Context, p *Plan, d Def, t TableDef, searcher *index.Searcher) (*PlanTable, error) {
	out := &PlanTable{Key: t.Key, Label: t.Label, At: e.cfg.Now()}
	given, isGiven := p.req.Tables[t.Key]
	for k := range given.Columns {
		if !slices.ContainsFunc(t.Columns, func(c contract.OwnColumn) bool { return c.Key == k }) {
			return nil, &InputError{Msg: i18n.F("%s has no column %s.", i18n.V(t.Label), i18n.V(k))}
		}
	}
	src := &tableSource{of: t.OwnTable, names: map[string][]string{}, none: map[string]bool{}, at: map[string][]string{}, hide: p.BySeen}
	head := tableHead{ID: t.OwnTable.ID}
	for _, c := range t.Columns {
		head.Columns = append(head.Columns, &tableColumn{OwnColumn: c})
		src.names[c.Key] = c.Names()
		if t.From != nil && !isGiven {
			src.names[c.Key] = []string{c.SourceName()}
		}
		if name := given.Columns[c.Key]; name != "" {
			src.names[c.Key] = []string{name}
		} else if given.Chosen {
			if c.Required || c.Key == t.OwnTable.ID {
				return nil, &InputError{Msg: i18n.F("%s has no column %s.", i18n.V(t.Label), i18n.V(c.Label))}
			}
			src.none[c.Key] = true
		}
	}
	src.w = newTable(p.open.files, head)
	kept := false
	defer func() {
		if !kept {
			src.w.drop()
		}
	}()
	var err error
	switch {
	case isGiven:
		out.File = given.File
		out.Title, err = given.read(ctx, src)
	case t.From == nil:
		return nil, &InputError{Msg: i18n.F("Give the rows of %s: the task reads them from no system.", i18n.V(t.Label))}
	case t.From.Result != nil:
		out.Title, err = e.readResult(p, *t.From.Result, src)
	default:
		out.Title, out.Conn = t.Source.Def.Title, t.Source.Def.Parts[0].Conn.Name
		err = e.readSource(ctx, p, d, t, src, searcher)
	}
	var why *problem
	switch {
	case errors.As(err, &why):
		return nil, &InputError{Msg: why.msg}
	case errors.Is(err, errTableLimit):
		return nil, &InputError{Msg: tooLarge(t.Label)}
	case err != nil:
		return nil, &InputError{Msg: partsWhy(err, t.Label, src.rows)}
	}
	if src.rows > 0 {
		// Where the source does not name its columns, a value nobody has can also be a column that
		// is not there: that matters where a row needs it.
		if err := src.missing(func(c contract.OwnColumn) bool {
			return src.at[c.Key] == nil && (c.Required || c.Key == t.OwnTable.ID)
		}); err != nil {
			return nil, &InputError{Msg: *msgOf(err)}
		}
	} else if !t.MayBeEmpty {
		return nil, &InputError{Msg: i18n.F("%s has no rows, so nothing was done.", i18n.V(t.Label))}
	}
	table, err := src.w.done()
	if err != nil {
		return nil, err
	}
	p.open.add(table)
	kept = true
	out.ID, out.Count = table.id, table.head.Count
	return out, nil
}

func tooLarge(label string) i18n.Msg {
	return i18n.F("%s is too large: a table has at most %s rows and %s MB.", i18n.V(label),
		i18n.V(strconv.Itoa(contract.MaxOwnRows)), i18n.V(strconv.Itoa(contract.MaxOwnTableBytes>>20)))
}

// readSource reads the table with its action.
func (e *Engine) readSource(ctx context.Context, p *Plan, d Def, t TableDef, src *tableSource, searcher *index.Searcher) error {
	st, part := *t.Source, t.Source.Def.Parts[0]
	src.path = splitPath(t.From.List)
	key := ""
	if len(src.path) > 0 {
		key = src.path[0]
	}
	s := &System{Conn: part.Conn.Name, ConnID: part.Conn.ID, Connector: part.Conn.Connector, Action: true, conn: part.Conn,
		Stage: st.Key, StageOf: st.Def.ID, StageTitle: st.Def.Title}
	s.Given = given(st, d, func(string) *System { return nil })
	read, failed := false, error(nil)
	s.read = func(ctx context.Context, action string, in map[string]any, info callInfo) string {
		read = true
		msg, err := e.readParts(ctx, s, action, key, in, info, func(out any) error {
			seen := out
			if p.BySeen {
				if p.seen == nil {
					return whyNot(i18n.F("The task changed since it was planned."))
				}
				seen = p.seen(s.Conn, withoutStored(out))
			}
			return src.take(out, seen)
		})
		failed = err
		return msg
	}
	if err := e.planStage(ctx, p, s, st.Def, part, map[string]*System{}, searcher, &previews{}); err != nil {
		return err
	}
	switch why := cmpMsg(s.Blocked, s.LeftOut); {
	case failed != nil:
		return failed
	case why != nil:
		return whyNot(*why)
	case !read:
		return whyNot(i18n.F("%s could not be read in %s.", i18n.V(t.Label), i18n.V(s.Conn)))
	}
	if it := s.Steps[0].Items[0]; it.Message != "" {
		if p.BySeen {
			// The system's own words can hold a value.
			return whyNot(i18n.F("%s could not be read in %s.", i18n.V(t.Label), i18n.V(s.Conn)))
		}
		return whyNot(i18n.F("%s could not be read in %s: %s", i18n.V(t.Label), i18n.V(s.Conn), i18n.V(it.Message)))
	}
	return nil
}

func cmpMsg(all ...*i18n.Msg) *i18n.Msg {
	for _, m := range all {
		if m != nil {
			return m
		}
	}
	return nil
}

// withoutStored is the part of a list without the second form of its numbers.
func withoutStored(out any) any {
	m, ok := out.(map[string]any)
	rows, isList := m["rows"].([]any)
	if !ok || !isList {
		return out
	}
	some := make([]any, len(rows))
	for i, r := range rows {
		some[i] = r
		if x, ok := r.(map[string]any); ok && x[connector.StoredKey] != nil {
			y := make(map[string]any, len(x))
			for k, v := range x {
				if k != connector.StoredKey {
					y[k] = v
				}
			}
			some[i] = y
		}
	}
	return withField(m, "rows", some)
}

// read puts what the person gave into the table, and says what it is.
func (g TableGiven) read(ctx context.Context, src *tableSource) (string, error) {
	if g.Rows != nil {
		dec := json.NewDecoder(bytes.NewReader(g.Rows))
		if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
			return "", errors.New("give a list of rows")
		}
		for _, c := range src.of.Columns {
			src.names[c.Key] = append([]string{c.Key}, c.Names()...)
		}
		for dec.More() {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			var row map[string]any
			if err := dec.Decode(&row); err != nil || row == nil {
				return "", errors.New("give each row as an object")
			}
			for _, c := range src.of.Columns {
				if at := columnAt(row, src.names[c.Key], false); at != nil {
					v := thingAtPath(both{row, row}, at).real
					if v == "" {
						v = nil
					}
					row[c.Key] = v
					src.at[c.Key] = []string{c.Key}
				}
			}
			if err := src.row(both{row, row}, 0, nil); err != nil {
				return "", err
			}
		}
		return src.of.Label, nil
	}
	src.path = []string{"rows", "values"}
	if g.Each != nil {
		return g.File, g.Each(func(part, seen any) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return src.take(part, seen)
		})
	}
	return g.parts(ctx, src, func(part map[string]any) error {
		raw, err := json.Marshal(part)
		if err != nil {
			return err
		}
		var out any
		if err := json.Unmarshal(raw, &out); err != nil {
			return err
		}
		return src.take(out, out)
	})
}

// parts gives the rows to take, part after part, and says what they are called. Rows of a single
// column without a name are for the column of src that alone names.
func (g TableGiven) parts(ctx context.Context, src *tableSource, take func(part map[string]any) error) (string, error) {
	in := map[string]any{"sheet": g.Sheet}
	name, r := g.Name, io.ReadCloser(nil)
	if g.Open != nil {
		var err error
		if r, err = g.Open(); err != nil {
			return name, err
		}
		defer r.Close()
	}
	if g.Open == nil || strings.EqualFold(name[strings.LastIndex(name, ".")+1:], "txt") {
		text := g.Text
		if r != nil {
			b, err := io.ReadAll(io.LimitReader(r, contract.MaxOwnTableBytes+1))
			if err != nil {
				return name, err
			}
			text = string(b)
		} else {
			name = i18n.F("Pasted rows").English()
		}
		if len(text) > contract.MaxOwnTableBytes {
			return name, errTableLimit
		}
		if key := src.alone(text); key != "" {
			src.names[key], src.hide = []string{contract.PlainThing}, true
			text = contract.PlainThing + "\n" + quoted(text)
		}
		return name, connector.StreamTable(ctx, "rows.csv", strings.NewReader(text), in, take)
	}
	return name, connector.StreamTable(ctx, name, r, in, take)
}

// alone is the key of the column a single column of rows without a name is for, or "" when the rows
// have several columns, or their first line is a name.
func (t *tableSource) alone(text string) string {
	first := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if strings.ContainsAny(line, ",;\t") {
			return ""
		}
		if first == "" {
			first = line
		}
	}
	named := slices.ContainsFunc(t.of.Columns, func(c contract.OwnColumn) bool {
		return columnAt(map[string]any{first: ""}, t.names[c.Key], false) != nil
	})
	if first == "" || named {
		return ""
	}
	if t.of.ID != "" {
		return t.of.ID
	}
	for _, c := range t.of.Columns {
		if c.Required {
			return c.Key
		}
	}
	return t.of.Columns[0].Key
}

// quoted is each line of the text as one cell.
func quoted(text string) string {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	for line := range strings.Lines(text) {
		_ = w.Write([]string{strings.TrimSpace(line)})
	}
	w.Flush()
	return b.String()
}

// readResult puts what a task went through in its last run into the table.
func (e *Engine) readResult(p *Plan, f contract.OwnResultOf, src *tableSource) (string, error) {
	name := f.Task
	none := whyNot(i18n.F("%s has no finished run yet, so there is no result to use.", i18n.V(name)))
	if e.cfg.Store == nil {
		return name, none
	}
	r, b, err := e.lastRun(f.Task, f.Step)
	if err != nil {
		return name, err
	}
	if r == nil {
		return name, none
	}
	if name = r.Plan.Title; b == nil {
		return name, nil
	}
	all, err := e.cfg.Store.loadIndex(b.ID)
	if err != nil {
		return name, err
	}
	for _, line := range all {
		if len(f.Ended) > 0 && !slices.Contains(f.Ended, line.ended()) {
			continue
		}
		t, err := e.cfg.Store.loadThing(b.ID, line.N)
		if err != nil {
			return name, err
		}
		x := t.Thing.both()
		m, ok := x.real.(map[string]any)
		if !ok {
			continue
		}
		if m[contract.BlockEnded] == nil {
			m = withField(m, contract.BlockEnded, line.ended()).(map[string]any)
		}
		var seen any = m
		if p.BySeen {
			seen = hidden{} // another run's copy says nothing about who may see it now
		}
		if err := src.row(both{m, seen}, 0, nil); err != nil {
			return name, err
		}
	}
	return name, nil
}

// lastRun is the task's last run that is over and got to its block with the key, or to its first one,
// with what the block went through: nil when there was nothing to go through.
func (e *Engine) lastRun(task, block string) (*Run, *Things, error) {
	runs, err := e.Runs()
	if err != nil {
		return nil, nil, err
	}
	var last *Run
	var things *Things
	for _, r := range runs {
		if r.Plan.Task != task || !r.Over() || last != nil && !r.Started.After(last.Started) {
			continue
		}
		i := slices.IndexFunc(r.Plan.Systems, func(s *System) bool {
			return s.Each != nil && s.Conn == "" && (block == "" || s.Stage == block)
		})
		if i < 0 {
			continue
		}
		switch s := r.Plan.Systems[i]; {
		case s.Things != nil && s.Things.ID != "":
			last, things = r, s.Things
		case !s.Off && s.Blocked == nil && s.LeftOut != nil:
			last, things = r, nil
		}
	}
	return last, things, nil
}

// planTable is the task's table with the key, or nil. The plan of the whole task has the tables, and the
// plan of one thing of a block finds them there.
func (p *Plan) planTable(key string) *PlanTable {
	for p.in != nil {
		p = p.in.outer.p
	}
	if i := slices.IndexFunc(p.Tables, func(t *PlanTable) bool { return t.Key == key }); i >= 0 {
		return p.Tables[i]
	}
	return nil
}

// tableOf is the kept table with the task's key.
func (p *Plan) tableOf(key string) (*keptTable, *PlanTable, error) {
	x := p.planTable(key)
	if x == nil || p.open == nil {
		return nil, nil, whyNot(i18n.F("The task changed since it was planned."))
	}
	t, err := p.open.table(x.ID)
	if err != nil {
		return nil, nil, whyNot(i18n.F("%s is no longer kept on this computer: run the task again.", i18n.V(x.Label)))
	}
	return t, x, nil
}

// Words say where the table comes from.
func (t *PlanTable) Words() i18n.Msg {
	rows := i18n.P(t.Count, "%d row", "%d rows")
	if t.Conn == "" {
		return i18n.F("%s: %s from %s", i18n.V(t.Label), rows, i18n.V(t.Title))
	}
	return i18n.F("%s: %s from %s in %s", i18n.V(t.Label), rows, i18n.M(t.Title), i18n.V(t.Conn))
}

// RowsFrom marks the columns of the tables a person gives as said by whoever asks for the plan, who gives
// their rows in this one: they are no secret to them.
func (d Def) RowsFrom(tables map[string]TableGiven) {
	for _, t := range d.Tables {
		if _, ok := tables[t.Key]; ok && t.From == nil {
			for _, x := range t.Row.Fields {
				for _, y := range append(x.Leaves(), x) {
					y.Mine = true
				}
			}
		}
	}
}

// FileColumn is the column of a file that a column of a table is read from. Hidden says an AI tool gets its
// values as placeholders.
type FileColumn struct {
	Name   string
	Hidden bool
}

// RowsFromFile says the rows of the table with the key come from a file whose values belong to conn, and
// from which of its columns. What a step may do with them is then judged like a system's values.
func (d Def) RowsFromFile(table string, conn Conn, columns map[string]FileColumn) {
	for _, t := range d.Tables {
		if t.Key != table || t.From != nil {
			continue
		}
		for key, x := range t.Row.Fields {
			c, ok := columns[key]
			for _, y := range append(x.Leaves(), x) {
				y.Given = ""
				if y.Mine = ok && !c.Hidden; ok && c.Hidden {
					y.Conn, y.Path, y.Column = conn, "", c.Name
				}
			}
		}
	}
}

// GivenFor is what was given for the table the things of the block are rows of, some of them or all. Each
// then has the line of its row.
func (p *Plan) GivenFor(s *System) (TableGiven, bool) {
	g, ok := p.req.Tables[p.tableBehind(s)]
	return g, ok
}
