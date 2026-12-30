// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/files"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
)

// The files tool answers about the lists the person gave: which there are, what their columns hold,
// some of their rows, counts, and which of a column's values a system has. The rows are read, compared
// and counted here; the AI tool gets short answers, masked like those of a system.

const (
	toolFiles = "files"

	// What the activity log calls the calls of the tool.
	filesList  = "files"
	filesRows  = "files_rows"
	filesCount = "files_count"
	filesMatch = "files_match"
	filesSave  = "files_save"

	firstRows     = 5
	maxFileGroups = 50
	maxResults    = 10
	// maxCell is how much of a long text in a cell an answer has.
	maxCell = 2000
	// rowKey is the number of a row in an answer. A column's name can't be hidden behind it.
	rowKey = "#"
)

// What a comparison says of a row.
const (
	matchNone   = byte(iota) // the cell is empty
	matchYes                 // the list has the value
	matchNo                  // it doesn't
	matchUnsure              // nobody can say without telling the AI tool more than it may know
)

var matchWords = map[byte]string{matchYes: "yes", matchNo: "no", matchUnsure: "unsure"}

// matched is the column a comparison made: an answer for each row of a sheet.
type matched struct {
	file  string
	sheet int
	name  string
	rows  []byte
}

func filesTool() tool {
	text := map[string]any{"type": "string"}
	return tool{name: toolFiles, title: "Lists the user gave", readOnly: true,
		description: "Reads lists the user gave. No arguments: the files. `file`: its columns and first rows. `where`, `fields`, `rows`, " +
			"`after` (a row's #): rows. `match`: which values of `column` are in the `field` of a list a connection's read action gives; " +
			"adds a column of yes, no or unsure to use in `where`, `count_by` and `fields`. `save_as`: keeps the chosen rows as a file for the user.",
		schema: map[string]any{"type": "object", "properties": map[string]any{
			"file": text, "sheet": text,
			"path":     map[string]any{"type": "string", "description": "opens a file in a folder the user allowed"},
			"fields":   map[string]any{"type": "array", "items": text},
			"rows":     map[string]any{"type": "integer"},
			"after":    map[string]any{"type": "integer"},
			"count_by": text,
			"where": map[string]any{"type": "array", "description": "{field, is, value}; is: " + strings.Join(contract.OwnConditions[:10], ", ") + "...",
				"items": map[string]any{"type": "object"}},
			"match":   map[string]any{"type": "object", "description": "{column, connection, action, input, list, field}"},
			"save_as": text,
		}}}
}

// given are the files this session may read, as they were when the call began.
func (s *server) given() []files.File {
	if all := s.lent.Load(); all != nil {
		return *all
	}
	return nil
}

// lendFiles reads which files there are and lets their columns count in the masking.
func (s *server) lendFiles() {
	if s.cfg.Files == nil {
		return
	}
	all, err := s.cfg.Files.List()
	if err != nil {
		s.cfg.Log.Warn("the files the user gave cannot be read", "error", err)
	}
	set, who := s.rulesNow()
	var conns []local.Connection
	if slices.ContainsFunc(all, func(f files.File) bool { return f.Origin != nil }) {
		conns, _ = s.usable()
	}
	all = slices.DeleteFunc(all, func(f files.File) bool {
		if set != nil && f.By != who.Person {
			return true
		}
		return f.Origin != nil && !slices.ContainsFunc(conns, func(c local.Connection) bool {
			return c.ID == f.Origin.Conn && set.May(who, c.ID, "rows", true, time.Now()).Allowed()
		})
	})
	s.lent.Store(&all)
	s.matches = slices.DeleteFunc(s.matches, func(m matched) bool {
		return !slices.ContainsFunc(all, func(f files.File) bool { return f.ID == m.file })
	})
	s.cfg.Masking = files.Masking(s.cfg.Masking, all)
}

// withFiles adds to what load gives a connection for each file, after the others.
func (s *server) withFiles(load func() (local.Data, error)) func() (local.Data, error) {
	return func() (local.Data, error) {
		data, err := load()
		if err != nil {
			return data, err
		}
		data.Connections = slices.Clone(data.Connections)
		for _, f := range s.given() {
			if c, ok := f.Connection(); ok {
				data.Connections = append(data.Connections, c)
			}
		}
		return data, nil
	}
}

// readsFile is what a call is about: a sheet of a file, with the columns made by comparisons.
type readsFile struct {
	f     files.File
	sheet files.Sheet
	at    int
	conn  *local.Connection
	made  []matched
}

// callFiles answers a call of the files tool.
func (s *server) callFiles(ctx context.Context, tools []tool, e *activity.Entry, args map[string]any) (any, error) {
	e.Action = filesList
	f, answer, err := s.fileOf(ctx, args)
	if answer != nil || err != nil {
		return answer, err
	}
	e.File = f.Name
	r, err := s.readsFile(f, args)
	if err != nil {
		return nil, err
	}
	e.Connection = r.conn.Name
	if f.Origin == nil {
		e.Connection = ""
	}
	where, refusal, err := s.fileWhere(r, args["where"])
	if refusal != nil || err != nil {
		return refusal, err
	}
	var said map[string]any
	if args["match"] != nil {
		e.Action = filesMatch
		var refusal any
		if said, refusal, err = s.matchFile(ctx, tools, e, r, args["match"]); refusal != nil || err != nil {
			return refusal, err
		}
	}
	switch {
	case args["save_as"] != nil:
		e.Action = filesSave
		return s.saveFile(r, where, args)
	case said != nil && args["where"] == nil && args["count_by"] == nil && args["fields"] == nil && args["rows"] == nil:
		return s.fileAnswer(r, said, masking.Report{}), nil
	case args["count_by"] != nil:
		e.Action = filesCount
		return s.countFile(r, where, args)
	case args["where"] != nil || args["fields"] != nil || args["rows"] != nil || args["after"] != nil:
		e.Action = filesRows
		return s.fileRows(r, where, args)
	}
	return s.describeFile(r)
}

// noFile is the answer to a path or a name that leads to no file the session may read. It is the same
// whether there is one or not.
const noFile = "There is no such file here. `files` without arguments lists the files you can read. The user can give one with: " +
	"incentru files add PATH. A `path` works only for a spreadsheet in the folder of a Spreadsheets connection."

// fileOf is the file the call names, or the answer when it names none.
func (s *server) fileOf(ctx context.Context, args map[string]any) (f files.File, answer any, err error) {
	name, _ := args["file"].(string)
	path, _ := args["path"].(string)
	switch {
	case strings.TrimSpace(path) != "":
		f, err = s.openFile(ctx, path)
		var said *files.InputError
		switch {
		case errors.Is(err, files.ErrNotFound):
			return f, textResult(noFile, true), nil
		case errors.As(err, &said):
			return f, textResult(said.Msg, true), nil
		}
		return f, nil, err
	case strings.TrimSpace(name) != "":
		all := s.given()
		i := slices.IndexFunc(all, func(f files.File) bool { return strings.EqualFold(f.Name, strings.TrimSpace(name)) })
		if i < 0 {
			return f, textResult(noFile, true), nil
		}
		return all[i], nil, nil
	}
	for _, k := range []string{"match", "where", "fields", "count_by", "save_as", "rows", "after", "sheet"} {
		if args[k] != nil {
			return f, nil, invalid("say which `file`")
		}
	}
	return f, s.listFiles(), nil
}

// openFile reads a spreadsheet from the folder of a connection, unless it is here as it is there.
func (s *server) openFile(ctx context.Context, path string) (files.File, error) {
	conns, err := s.usable()
	if err != nil {
		return files.File{}, err
	}
	set, who := s.rulesNow()
	for i := range conns {
		conn := &conns[i]
		c, _ := s.cfg.Registry.Get(conn.Connector)
		sheets, ok := c.(connector.Spreadsheet)
		if !ok || !set.May(who, conn.ID, "rows", true, time.Now()).Allowed() {
			continue
		}
		found, ok := sheets.Find(conn.Config, path)
		if !ok {
			continue
		}
		for _, f := range s.given() {
			o := f.Origin
			if o == nil || o.Conn != conn.ID || o.File != found.Name {
				continue
			}
			if o.Size == found.Size && o.Modified.Equal(found.Modified) {
				return f, nil
			}
			if err := s.cfg.Files.Remove(f.ID); err != nil {
				return files.File{}, err
			}
		}
		r, err := sheets.Open(conn.Config, found)
		if err != nil {
			return files.File{}, files.ErrNotFound
		}
		defer r.Close()
		f, err := s.cfg.Files.Add(ctx, found.Name, r, files.Options{By: who.Person,
			Origin: &files.Origin{Conn: conn.ID, File: found.Name, Size: found.Size, Modified: found.Modified}})
		if err != nil {
			return files.File{}, err
		}
		s.lendFiles()
		return f, nil
	}
	return files.File{}, files.ErrNotFound
}

// readsFile is the sheet of f the call names.
func (s *server) readsFile(f files.File, args map[string]any) (*readsFile, error) {
	name, _ := args["sheet"].(string)
	sheet, at, ok := f.Sheet(name)
	if !ok {
		var names []string
		for _, sh := range f.Sheets {
			names = append(names, sh.Name)
		}
		return nil, invalid("the file has no such sheet; its sheets are: %s", strings.Join(names, ", "))
	}
	r := &readsFile{f: f, sheet: sheet, at: at}
	for _, m := range s.matches {
		if m.file == f.ID && m.sheet == at {
			r.made = append(r.made, m)
		}
	}
	if c, ok := f.Connection(); ok {
		r.conn = &c
		return r, nil
	}
	data, err := s.cfg.Load()
	if err != nil {
		return nil, err
	}
	i := data.FindID(f.Origin.Conn)
	if i < 0 {
		return nil, invalid("the connection of the file is gone")
	}
	r.conn = &data.Connections[i]
	return r, nil
}

// column is where the column called name stands: made ones come after those of the file.
func (r *readsFile) column(name string) (int, error) {
	if i := r.sheet.Column(name); i >= 0 {
		return i, nil
	}
	for i, m := range r.made {
		if strings.EqualFold(m.name, strings.TrimSpace(name)) {
			return len(r.sheet.Columns) + i, nil
		}
	}
	return 0, invalid("the file has no such column; `files` with only `file` gives them")
}

// name is the name of the column at i, and its cell in the row that is at n in the sheet.
func (r *readsFile) name(i int) string {
	if i < len(r.sheet.Columns) {
		return r.sheet.Columns[i].Name
	}
	return r.made[i-len(r.sheet.Columns)].name
}

func (r *readsFile) cell(row files.Row, n, i int) string {
	if i < len(r.sheet.Columns) {
		return row.Cell(i)
	}
	return matchWords[r.made[i-len(r.sheet.Columns)].rows[n]]
}

func (r *readsFile) isMade(i int) bool { return i >= len(r.sheet.Columns) }

// rule is what the masking does with the column.
func (s *server) fileRule(r *readsFile, i int) string {
	if r.isMade(i) {
		return masking.Real
	}
	return s.cfg.Masking.Rule(r.sheet.Columns[i].Name, r.conn.ID)
}

// columnsOf reads a list of columns.
func (r *readsFile) columnsOf(v any) ([]int, error) {
	if v == nil {
		return nil, nil
	}
	list, ok := v.([]any)
	if !ok {
		return nil, invalid("fields is a list of column names")
	}
	var out []int
	for _, x := range list {
		name, _ := x.(string)
		i, err := r.column(name)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, i) {
			out = append(out, i)
		}
	}
	return out, nil
}

// all are the columns of the file, and with made those of the comparisons too.
func (r *readsFile) all(made bool) []int {
	n := len(r.sheet.Columns)
	if made {
		n += len(r.made)
	}
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// fileMasking are the settings for the rows of a file. What its values say is known from all of its
// rows, so nothing is learned from the few in an answer.
func (s *server) fileMasking() masking.Settings {
	ms := s.masking()
	ms.Schemas = masking.Unobserved(ms.Schemas)
	return ms
}

// copyRows are the columns cols of the rows, as an AI tool may read them, with the values t hides.
func (s *server) copyRows(r *readsFile, rows []files.Row, cols []int, t *masking.Table, ms masking.Settings) ([]any, masking.Report) {
	list := make([]any, len(rows))
	for i, row := range rows {
		m := make(map[string]any, len(cols))
		for _, c := range cols {
			if cell := row.Cell(c); !r.isMade(c) && cell != "" {
				m[r.sheet.Columns[c].Name] = cell
			}
		}
		list[i] = m
	}
	out, rep := masking.MaskReport(list, t, ms, r.conn.ID, "", 0)
	masked, _ := out.([]any)
	return masked, rep
}

// fileCond is a condition on a column of a file.
type fileCond struct {
	contract.OwnWhere
	col int
	// hidden says the AI tool gets the column's values as placeholders. A condition on it then only asks
	// whether a cell is empty, or is one of the values.
	hidden bool
	values []string
	looks  bool
}

// fileWhere reads the conditions. A condition that would tell the AI tool about a value it doesn't see
// is refused before anything is read, whatever the file holds.
func (s *server) fileWhere(r *readsFile, v any) ([]fileCond, any, error) {
	if v == nil {
		return nil, nil, nil
	}
	list, ok := v.([]any)
	if one, single := v.(map[string]any); single {
		list, ok = []any{one}, true
	}
	if !ok || len(list) > contract.MaxOwnWhere {
		return nil, nil, invalid("where is a list of at most %d conditions: {field, is, value}", contract.MaxOwnWhere)
	}
	var out []fileCond
	for _, x := range list {
		m, _ := plainNumbers(x).(map[string]any)
		field, _ := m["field"].(string)
		is, _ := m["is"].(string)
		w := contract.OwnWhere{Field: "value", Is: is, Value: m["value"]}
		// The column a comparison in this same call makes is not there yet.
		col, err := r.column(field)
		if err != nil {
			return nil, nil, err
		}
		c := fileCond{OwnWhere: w, col: col, looks: is == contract.WhereLooks || is == contract.WhereMailDomain}
		rule := s.fileRule(r, col)
		c.hidden = rule != masking.Real
		if err := w.Check(); err != nil && !(c.hidden && s.placeholders(r, w) != nil) {
			return nil, nil, invalid("%v", err)
		}
		if c.hidden && is != contract.WhereEmpty && is != contract.WhereNotEmpty && !(c.looks && rule == masking.Hints) {
			if c.values = s.placeholders(r, w); c.values == nil {
				return nil, refuse(sessions.WhyPlaceholder, fmt.Sprintf("Not run: you see the values of %s only as placeholders, so you can only ask whether they are empty, "+
					"or are one of the placeholders you got from this file. %s", r.name(col), showColumn(r, r.name(col)))), nil
			}
		}
		out = append(out, c)
	}
	return out, nil, nil
}

// showColumn says how the person lets the AI tool read a column.
func showColumn(r *readsFile, column string) string {
	if r.f.Origin != nil {
		return "The user can change that in the privacy settings of " + r.conn.Name + "."
	}
	return fmt.Sprintf("The user can show the column with: incentru files column %q %q --show", r.f.Name, column)
}

// placeholders are the values behind the placeholders the condition compares with, or nil when it
// compares in another way, or with a value this file didn't give.
func (s *server) placeholders(r *readsFile, w contract.OwnWhere) []string {
	if w.Is != contract.WhereIs && w.Is != contract.WhereIsNot {
		return nil
	}
	var out []string
	for _, v := range w.Values() {
		tok, _ := v.(string)
		real, ok := s.table.Map()[tok].(string)
		if !ok || !slices.Contains(s.table.From(tok), r.conn.ID) {
			return nil
		}
		out = append(out, tasks.FoldValue(real))
	}
	return out
}

// eachRow gives take the rows that meet the conditions, with where each stands in the sheet.
func (s *server) eachRow(r *readsFile, where []fileCond, take func(row files.Row, n int) error) error {
	var cols []int
	judged := false
	for i := range r.sheet.Columns {
		used := slices.ContainsFunc(where, func(c fileCond) bool {
			return c.col == i && (!c.hidden || c.looks) &&
				c.Is != contract.WhereEmpty && c.Is != contract.WhereNotEmpty
		})
		judged = judged || used
		// The values of the hidden columns are hidden in the others too.
		if used || s.fileRule(r, i) != masking.Real {
			cols = append(cols, i)
		}
	}
	ms, now, at := s.fileMasking(), time.Now(), 0
	ms.Summarizer, ms.MarkText = nil, false
	return s.cfg.Files.Rows(r.f, r.at, func(part []files.Row) error {
		var seen []any
		if judged {
			seen, _ = s.copyRows(r, part, cols, s.table.Fork(), ms)
		}
		for i, row := range part {
			n := at + i
			if !slices.ContainsFunc(where, func(c fileCond) bool { return !r.meets(c, row, n, seen, i, now) }) {
				if err := take(row, n); err != nil {
					return err
				}
			}
		}
		at += len(part)
		return nil
	})
}

func (r *readsFile) meets(c fileCond, row files.Row, n int, seen []any, i int, now time.Time) bool {
	cell := r.cell(row, n, c.col)
	switch {
	case c.Is == contract.WhereEmpty:
		return cell == ""
	case c.Is == contract.WhereNotEmpty:
		return cell != ""
	case c.values != nil:
		return slices.Contains(c.values, tasks.FoldValue(cell)) == (c.Is == contract.WhereIs)
	case r.isMade(c.col):
		return tasks.Meets(c.OwnWhere, cell, cell, now)
	}
	var is any
	if m, _ := seen[i].(map[string]any); cell != "" {
		is = m[r.name(c.col)]
	} else {
		is = ""
	}
	return tasks.Meets(c.OwnWhere, cell, is, now)
}

// fileAnswer is out, an answer about the file, with what masking sent of its texts.
func (s *server) fileAnswer(r *readsFile, out map[string]any, rep masking.Report) map[string]any {
	res := textResult(compactJSON(out), false)
	read := s.readFrom(r.conn)
	if r.f.Origin == nil {
		read.outside = true
	}
	read.conn, read.rep = r.f.Name, rep
	res[readKey] = read
	return res
}

// listFiles names the files the session may read.
func (s *server) listFiles() any {
	all := s.given()
	if len(all) == 0 {
		return textResult("The user has given no file yet. "+strings.TrimPrefix(noFile, "There is no such file here. `files` without arguments lists the files you can read. "), false)
	}
	var out []map[string]any
	for _, f := range all {
		m := map[string]any{"file": f.Name, "until": f.Expires.Local().Format("2006-01-02 15:04")}
		var sheets []map[string]any
		for _, sh := range f.Sheets {
			names := make([]string, len(sh.Columns))
			for i, c := range sh.Columns {
				names[i] = c.Name
			}
			sheets = append(sheets, map[string]any{"sheet": sh.Name, "rows": sh.Rows, "columns": names})
		}
		if len(sheets) == 1 {
			m["rows"], m["columns"] = sheets[0]["rows"], sheets[0]["columns"]
		} else {
			m["sheets"] = sheets
		}
		out = append(out, m)
	}
	return textResult(compactJSON(map[string]any{"files": out}), false)
}

var kindWords = map[string]string{"email": "email address", "phone": "phone number", "name": "name", "group": "group", "id": "id"}

// kind says what a column looks like, in words.
func (s *server) fileKind(r *readsFile, c files.Column) string {
	for _, d := range []struct{ found, word string }{{masking.DetectNationalID, "national identity number"}, {masking.DetectIBAN, "bank account number"},
		{masking.DetectSecret, "password, key or token"}} {
		if n := c.Profile.Found[d.found]; n > 0 && n*2 >= c.Profile.NonEmpty {
			return d.word
		}
	}
	if word := kindWords[s.cfg.Masking.Kind(c.Name, r.conn.ID)]; word != "" {
		return word
	}
	return cmp.Or(c.Looks, "text")
}

// describeFile says what each column of a sheet holds, and gives the first rows.
func (s *server) describeFile(r *readsFile) (any, error) {
	var cols []map[string]any
	for i, c := range r.sheet.Columns {
		m := map[string]any{"column": c.Name, "kind": s.fileKind(r, c), "different": c.Different}
		if c.Empty > 0 {
			m["empty"] = c.Empty
		}
		if s.fileRule(r, i) != masking.Real {
			m["hidden"] = true
		}
		cols = append(cols, m)
	}
	for _, m := range r.made {
		cols = append(cols, map[string]any{"column": m.name, "kind": "yes, no or unsure"})
	}
	out := map[string]any{"file": r.f.Name, "rows": r.sheet.Rows, "columns": cols}
	if len(r.f.Sheets) > 1 {
		var names []string
		for _, sh := range r.f.Sheets {
			names = append(names, sh.Name)
		}
		out["sheet"], out["sheets"] = r.sheet.Name, names
	}
	var first []files.Row
	var at []int
	if r.sheet.Rows > 0 {
		part, err := s.cfg.Files.Part(r.f, r.at, 0)
		if err != nil {
			return nil, err
		}
		first = part[:min(firstRows, len(part))]
		for i := range first {
			at = append(at, i)
		}
	}
	rows, rep := s.sendRows(r, first, at, r.all(true))
	out["first_rows"] = rows
	return s.fileAnswer(r, out, rep), nil
}

// sendRows are rows as the AI tool gets them, each with its number in the file and without its empty
// cells. at says where each stands in the sheet. The hidden columns are masked along with cols, so that
// a value they hide is hidden in a readable column too, also when only that one was asked for.
func (s *server) sendRows(r *readsFile, rows []files.Row, at []int, cols []int) ([]any, masking.Report) {
	var extra []int
	if slices.ContainsFunc(cols, func(c int) bool { return !r.isMade(c) && s.fileRule(r, c) == masking.Real }) {
		for c := range r.sheet.Columns {
			if !slices.Contains(cols, c) && s.fileRule(r, c) != masking.Real {
				extra = append(extra, c)
			}
		}
	}
	out, rep := s.copyRows(r, rows, slices.Concat(cols, extra), s.table, s.fileMasking())
	for _, c := range extra {
		maps.DeleteFunc(rep.Fields, func(name string, _ *masking.FieldTally) bool { return strings.EqualFold(name, r.name(c)) })
	}
	for i, x := range out {
		m, _ := x.(map[string]any)
		for _, c := range extra {
			delete(m, r.name(c))
		}
		for k, v := range m {
			m[k] = shortCell(v)
		}
		for _, c := range cols {
			if r.isMade(c) {
				if word := r.cell(rows[i], at[i], c); word != "" {
					m[r.name(c)] = word
				}
			}
		}
		if _, taken := m[rowKey]; !taken {
			m[rowKey] = rows[i].N
		}
	}
	if out == nil {
		out = []any{}
	}
	return out, rep
}

// shortCell cuts a long text.
func shortCell(v any) any {
	switch x := v.(type) {
	case string:
		if utf8.RuneCountInString(x) > maxCell {
			return cut(x, maxCell, "…")
		}
	case map[string]any:
		for k, y := range x {
			if text, ok := y.(string); ok {
				x[k] = shortCell(text)
			}
		}
	}
	return v
}

// fileRows gives some of the rows that meet the conditions, and how many do.
func (s *server) fileRows(r *readsFile, where []fileCond, args map[string]any) (any, error) {
	cols, err := r.columnsOf(args["fields"])
	if err != nil {
		return nil, err
	}
	if cols == nil {
		cols = r.all(true)
	}
	most := s.cfg.Rows
	if n, given, err := whole(args, "rows"); err != nil {
		return nil, err
	} else if given {
		most = min(n, max(maxRows, s.cfg.Rows))
	}
	after := -1
	if args["after"] != nil {
		n, ok := args["after"].(json.Number)
		i, err := n.Int64()
		if !ok || err != nil {
			return nil, invalid("after is the number of a row")
		}
		after = int(i)
	}
	var rows []files.Row
	var at []int
	count, more := 0, false
	err = s.eachRow(r, where, func(row files.Row, n int) error {
		count++
		switch {
		case row.N <= after:
		case len(rows) < most:
			rows, at = append(rows, row), append(at, n)
		default:
			more = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sent, rep := s.sendRows(r, rows, at, cols)
	out := map[string]any{"count": count, "rows": sent}
	if more {
		out["after"] = rows[len(rows)-1].N
	}
	return s.fileAnswer(r, out, rep), nil
}

// countFile counts the rows that meet the conditions by a column.
func (s *server) countFile(r *readsFile, where []fileCond, args map[string]any) (any, error) {
	name, _ := args["count_by"].(string)
	col, err := r.column(name)
	if err != nil {
		return nil, err
	}
	type group struct{ rows, first int }
	groups, seed, count := map[uint64]*group{}, maphash.MakeSeed(), 0
	err = s.eachRow(r, where, func(row files.Row, n int) error {
		count++
		h := maphash.String(seed, r.cell(row, n, col))
		if g := groups[h]; g != nil {
			g.rows++
		} else {
			groups[h] = &group{1, n}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	all := make([]*group, 0, len(groups))
	for _, g := range groups {
		all = append(all, g)
	}
	slices.SortFunc(all, func(a, b *group) int { return cmp.Or(b.rows-a.rows, a.first-b.first) })
	most := maxFileGroups
	if n, given, err := whole(args, "rows"); err != nil {
		return nil, err
	} else if given {
		most = min(n, maxFileGroups)
	}
	sent := all[:min(most, len(all))]
	rows, at := make([]files.Row, len(sent)), make([]int, len(sent))
	parts := map[int][]files.Row{}
	for i, g := range sent {
		p := g.first / files.PartRows
		if parts[p] == nil {
			if parts[p], err = s.cfg.Files.Part(r.f, r.at, p); err != nil {
				return nil, err
			}
		}
		rows[i], at[i] = parts[p][g.first%files.PartRows], g.first
	}
	masked, rep := s.sendRows(r, rows, at, []int{col})
	list := make([]map[string]any, len(sent))
	for i, x := range masked {
		m, _ := x.(map[string]any)
		v := m[r.name(col)]
		if v == nil {
			v = ""
		}
		list[i] = map[string]any{"value": v, "rows": sent[i].rows}
	}
	out := map[string]any{"count": count, "by": r.name(col), "groups": list}
	if left := len(all) - len(sent); left > 0 {
		out["more_groups"] = left
	}
	return s.fileAnswer(r, out, rep), nil
}

// saveFile keeps the rows that meet the conditions as a new file, with their real values.
func (s *server) saveFile(r *readsFile, where []fileCond, args map[string]any) (any, error) {
	name, _ := args["save_as"].(string)
	if strings.TrimSpace(name) == "" {
		return nil, invalid("save_as is a name for the new file")
	}
	if refusal := s.checkFileName(name); refusal != nil {
		return refusal, nil
	}
	cols, err := r.columnsOf(args["fields"])
	if err != nil {
		return nil, err
	}
	if cols == nil {
		cols = r.all(false)
	}
	_, who := s.rulesNow()
	made := files.Made{Name: name, Of: r.f, By: who.Person}
	for _, c := range cols {
		if r.isMade(c) {
			made.Columns = append(made.Columns, files.Column{Name: r.name(c), Result: true})
		} else {
			made.Columns = append(made.Columns, r.sheet.Columns[c])
		}
	}
	f, err := s.cfg.Files.Create(made, func(add func([]string) error) error {
		return s.eachRow(r, where, func(row files.Row, n int) error {
			cells := make([]string, len(cols))
			for i, c := range cols {
				cells[i] = r.cell(row, n, c)
			}
			return add(cells)
		})
	})
	var said *files.InputError
	if errors.As(err, &said) {
		return textResult(said.Msg, true), nil
	}
	if err != nil {
		return nil, err
	}
	s.lendFiles()
	return textResult(compactJSON(map[string]any{"saved": f.Name, "rows": f.Sheets[0].Rows,
		"for_the_user": fmt.Sprintf("incentru files save %q --to PATH", f.Name)}), false), nil
}

// checkFileName refuses a placeholder in the name of a file: names are not hidden.
func (s *server) checkFileName(name string) map[string]any {
	if len(masking.Tokens(name)) > 0 {
		return refuse(sessions.WhyPlaceholder, "Not run: the name of a file can't hold a placeholder.")
	}
	return nil
}

// matchFile looks up a column in a list a connection gives, and keeps what it finds as a column.
// Nothing of the file goes to the system: the whole list is read, and compared here.
func (s *server) matchFile(ctx context.Context, tools []tool, e *activity.Entry, r *readsFile, v any) (map[string]any, any, error) {
	m, _ := v.(map[string]any)
	word := func(k string) string { x, _ := m[k].(string); return strings.TrimSpace(x) }
	if word("column") == "" || word("connection") == "" || word("action") == "" || word("field") == "" {
		return nil, nil, invalid("match is {column, connection, action, input, list, field}: the column of the file, and the field of the list the action gives")
	}
	col, err := r.column(word("column"))
	if err != nil {
		return nil, nil, err
	}
	if r.isMade(col) {
		return nil, nil, invalid("give a column of the file itself")
	}
	i := slices.IndexFunc(tools, func(t tool) bool {
		return t.conn != nil && t.readOnly && t.blocked == "" && t.conn.Name == word("connection") && t.action.Key == word("action")
	})
	if i < 0 {
		return nil, nil, s.unknown("no connection %q has an action %q that only reads", word("connection"), word("action"))
	}
	t := tools[i]
	input, _ := m["input"].(map[string]any)
	if input == nil {
		input = map[string]any{}
	}
	if err := checkInput(t, input); err != nil {
		return nil, nil, err
	}
	if s.cfg.Tasks == nil {
		return nil, nil, errors.New("lists can't be compared here")
	}
	filled, refusal, carried, err := s.reveal(t.conn, input)
	if refusal != nil || err != nil {
		return nil, anyOf(refusal), err
	}
	e.Carried = carried
	in, _ := plainNumbers(filled).(map[string]any)

	// What the list has, by what the AI tool sees of it.
	type key struct {
		hash   uint64
		hidden bool
	}
	seed := maphash.MakeSeed()
	there := map[key]bool{} // and whether the file has it too
	ms := s.masking()
	ms.Summarizer, ms.MarkText = nil, false
	seen := func(out any) any {
		read, err := decode([]byte(compactJSON(out)))
		if err != nil {
			return nil
		}
		return plainNumbers(masking.Mask(read, s.table.Fork(), ms, t.conn.ID, "", 0))
	}
	things := 0
	err = s.cfg.Tasks.EachValue(ctx, tasks.ListOf{Conn: tasks.Conn{Connection: *t.conn, C: t.c}, Action: t.action.Key, Input: in,
		List: word("list"), Field: word("field")}, seen, func(values []tasks.ListValue) error {
		things++
		for _, v := range values {
			there[key{maphash.String(seed, v.Key), v.Hidden}] = false
		}
		return nil
	})
	reads := activity.Entry{Tool: s.client, Connection: t.conn.Name, Action: t.action.Key, OK: err == nil, Carried: carried}
	s.reach(&reads, t.conn, t.c, t.action.Key)
	s.log(reads)
	if err != nil {
		return nil, s.noMatch(t, err), nil
	}

	hidden := s.fileRule(r, col) != masking.Real
	res := matched{file: r.f.ID, sheet: r.at, rows: make([]byte, r.sheet.Rows)}
	var alone [2]bool // values of the file without a partner: readable ones, hidden ones
	lone := make([]bool, r.sheet.Rows)
	err = s.eachCell(r, col, hidden, func(n int, cell string, hid bool) {
		if cell == "" {
			return
		}
		k := key{maphash.String(seed, cell), hid}
		if _, ok := there[k]; ok {
			there[k], res.rows[n] = true, matchYes
			return
		}
		res.rows[n], lone[n] = matchNo, hid
		alone[btoi(hid)] = true
	})
	if err != nil {
		return nil, nil, err
	}
	// A value the AI tool doesn't see never counts as the same as one it reads: that would tell it a
	// guess is right. So a value without a partner is unsure when a value of the other kind has none.
	var left [2]bool
	for k, found := range there {
		left[btoi(k.hidden)] = left[btoi(k.hidden)] || !found
	}
	counts := map[byte]int{}
	for n, x := range res.rows {
		if x == matchNo && left[1-btoi(lone[n])] {
			x, res.rows[n] = matchUnsure, matchUnsure
		}
		counts[x]++
	}
	if counts[matchYes] == 0 && counts[matchNo] == 0 && counts[matchUnsure] > 0 {
		which, other := r.name(col), "the field in "+t.conn.Name
		if !hidden {
			which, other = other, which
		}
		return nil, refuse(sessions.WhyPlaceholder, fmt.Sprintf("Not compared: you see %s only as placeholders and can read %s, so the answer would tell you hidden values. %s",
			which, other, showColumn(r, r.name(col)))), nil
	}
	res.name = r.freeName("in " + t.conn.Name)
	s.matches = append(s.matches, res)
	if len(s.matches) > maxResults {
		s.matches = slices.Delete(s.matches, 0, 1)
	}
	r.made = append(r.made, res)
	out := map[string]any{"in": counts[matchYes], "not_in": counts[matchNo], "column": res.name, "list_has": things}
	if n := counts[matchUnsure]; n > 0 {
		out["unsure"] = n
	}
	if n := counts[matchNone]; n > 0 {
		out["empty"] = n
	}
	return out, nil, nil
}

func anyOf(m map[string]any) any {
	if m == nil {
		return nil
	}
	return m
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// freeName is name, or name with a number when the sheet has it already.
func (r *readsFile) freeName(name string) string {
	out := name
	for n := 2; ; n++ {
		if _, err := r.column(out); err != nil {
			return out
		}
		out = fmt.Sprintf("%s (%d)", name, n)
	}
}

// eachCell gives each cell of the column as it is compared, and whether the AI tool sees only a
// placeholder for it.
func (s *server) eachCell(r *readsFile, col int, hidden bool, take func(n int, cell string, hidden bool)) error {
	ms, at := s.fileMasking(), 0
	ms.Summarizer, ms.MarkText = nil, false
	cols := []int{col}
	for i := range r.sheet.Columns {
		if i != col && s.fileRule(r, i) != masking.Real {
			cols = append(cols, i)
		}
	}
	return s.cfg.Files.Rows(r.f, r.at, func(part []files.Row) error {
		var seen []any
		if !hidden {
			seen, _ = s.copyRows(r, part, cols, s.table.Fork(), ms)
		}
		for i, row := range part {
			cell, hid := row.Cell(col), hidden
			if !hidden && cell != "" {
				m, _ := seen[i].(map[string]any)
				hid = m[r.name(col)] != any(cell)
			}
			take(at+i, tasks.FoldValue(cell), hid)
		}
		at += len(part)
		return nil
	})
}

// noMatch says why a list could not be read. A system's own words can hold a value, so they are not
// among them.
func (s *server) noMatch(t tool, err error) any {
	var no tasks.NoFieldError
	switch {
	case errors.As(err, &no), errors.Is(err, tasks.ErrWhichList):
		return textResult("Not compared: "+err.Error()+".", true)
	}
	s.cfg.Log.Warn("a list to compare a file with cannot be read", "connection", t.conn.Name, "action", t.action.Key)
	return textResult(fmt.Sprintf("Not compared: %s of %s could not be read to its end, so nobody can say what is not in it. "+
		"Try an input that gives the whole list, or a shorter one.", t.action.Key, t.conn.Name), true)
}
