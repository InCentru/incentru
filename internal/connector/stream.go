// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"
)

// Streamer is a connector that can give the whole of a long list in parts, reading each one only
// when the one before it was taken. The limits of the action's input do not count then: a list
// that is given in parts is given whole, or the call fails.
type Streamer interface {
	// Stream runs a call that only reads. each gets the parts in order, each of the shape of the
	// action's output; its error ends the call. It returns false, and has done nothing, when the
	// action is not one it gives in parts.
	Stream(ctx context.Context, call Call, each func(part map[string]any) error) (bool, error)
}

// StreamRows is how many rows a part has.
const StreamRows = 500

// StoredKey is the field of a row of a spreadsheet given in parts that has the numbers of its
// cells as an Excel workbook stores them, by column, and Date1904Key says on the part that its
// dates count from 1904.
const (
	StoredKey   = "stored"
	Date1904Key = "date1904"
)

// sqlStreamTime is how long reading one query in parts may take.
const sqlStreamTime = 5 * time.Minute

// Stream gives the rows of a query from one read of it.
func (s SQL) Stream(ctx context.Context, call Call, each func(map[string]any) error) (bool, error) {
	if call.Action != "query" {
		return false, nil
	}
	t, err := s.openFor(call.Connection, sqlStreamTime)
	if err != nil {
		return true, err
	}
	defer t.Close()
	return true, t.read(ctx, call.Input, func(rows *sql.Rows) error {
		columns, err := rows.Columns()
		if err != nil {
			return sqlFailure("query", err)
		}
		cols := make([]any, len(columns))
		for i, c := range columns {
			cols[i] = c
		}
		first := true
		for {
			out, _, more, err := readRows(rows, StreamRows, 0)
			if err != nil {
				return sqlFailure("query", err)
			}
			if len(out) == 0 && !first {
				return nil
			}
			first = false
			if err := each(map[string]any{"rows": out, "columns": cols, "row_count": len(out), "truncated": false}); err != nil {
				return err
			}
			if !more {
				return nil
			}
		}
	})
}

// Stream gives the rows of a sheet as they are read.
func (s Spreadsheet) Stream(ctx context.Context, call Call, each func(map[string]any) error) (bool, error) {
	if call.Action != "rows" {
		return false, nil
	}
	pl, err := s.place(call.Connection)
	if err != nil {
		return true, err
	}
	f, err := pl.pick(call.Input)
	if err != nil {
		return true, err
	}
	h, err := pl.open(f)
	if err != nil {
		return true, err
	}
	defer h.Close()
	return true, streamTable(ctx, f.Name, h, call.Input, pl.firstRow(f), func(part map[string]any) error {
		part["file"] = f.Name
		return each(part)
	})
}

// StreamTable reads the sheet of a spreadsheet the input names, by its "sheet", in parts of the
// shape of the spreadsheet's rows action. The input's columns, match and search count as they do
// there, and its offset and limit do not. name gives the format by its extension.
func StreamTable(ctx context.Context, name string, r io.Reader, in map[string]any, each func(part map[string]any) error) error {
	return streamTable(ctx, name, r, in, nil, each)
}

// streamTable is StreamTable, where data says which first rows hold data.
func streamTable(ctx context.Context, name string, r io.Reader, in map[string]any, data firstRow, each func(part map[string]any) error) error {
	g := &tableParts{in: in, each: each, data: data, search: strings.ToLower(strings.TrimSpace(str(in["search"])))}
	g.match, _ = in["match"].(map[string]any)
	take := func(rec, raw []string, number int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return g.row(rec, raw, number)
	}
	limited := &sizeReader{r: r, left: tableMaxFile, name: name}
	var err error
	switch tableKind(name) {
	case "csv":
		g.sheet = strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
		err = streamCSV(limited, take)
	case "xlsx":
		err = g.streamXLSX(limited, take)
	default:
		return errOldSpreadsheet(name)
	}
	var e *Error
	switch {
	case errors.As(err, &e) || errors.Is(err, errTaken) || ctx.Err() != nil:
		return err
	case err != nil:
		return invalidf("%s can't be read: %v", filepath.Base(name), err)
	}
	return g.flush(true)
}

// errTaken wraps an error of whoever takes the parts, which says nothing about the spreadsheet.
var errTaken = errors.New("the rows could not be taken")

type takenError struct{ err error }

func (e *takenError) Error() string        { return e.err.Error() }
func (e *takenError) Unwrap() error        { return e.err }
func (e *takenError) Is(target error) bool { return target == errTaken }

// sizeReader fails once more than left bytes were read.
type sizeReader struct {
	r    io.Reader
	left int64
	name string
}

func (s *sizeReader) Read(b []byte) (int, error) {
	n, err := s.r.Read(b)
	if s.left -= int64(n); s.left < 0 {
		return 0, invalidf("%s is larger than %s, which is more than incentru reads", filepath.Base(s.name), sizeText(tableMaxFile))
	}
	return n, err
}

// tableParts puts rows together into parts.
type tableParts struct {
	in       map[string]any
	each     func(map[string]any) error
	match    map[string]any
	search   string
	sheet    string
	date1904 bool
	// data, when set, says which first rows hold data and no names of columns.
	data firstRow
	// closes says a sheet always ends with a part without "more", an empty one if need be.
	closes bool

	// t has the columns so far and the row in hand.
	t    Table
	rows []any
	sent bool
	n    int
}

func (g *tableParts) row(rec, raw []string, number int) error {
	g.t.Name = g.sheet
	if !g.t.add(rec, number, tableRead{full: true, data: g.data}) || len(g.t.Rows) == 0 {
		return nil
	}
	values := g.t.record(0)
	row := g.t.Rows[0]
	g.t.Rows, g.t.Numbers = g.t.Rows[:0], g.t.Numbers[:0]
	if !rowMatches(values, g.match, g.search) {
		return nil
	}
	var stored map[string]any
	for c, x := range raw {
		if x != "" && c < len(row) && c < len(g.t.Columns) {
			if stored == nil {
				stored = map[string]any{}
			}
			stored[g.t.Columns[c]] = x
		}
	}
	keep := keptColumns(g.t.Columns, g.in)
	if len(keep) < len(g.t.Columns) {
		kept := map[string]any{}
		for _, c := range keep {
			kept[c] = values[c]
		}
		values = kept
	}
	out := map[string]any{"row": number, "values": values}
	if stored != nil {
		out[StoredKey] = stored
	}
	g.rows = append(g.rows, out)
	if g.n++; len(g.rows) >= StreamRows {
		return g.flush(false)
	}
	return nil
}

func (g *tableParts) flush(last bool) error {
	if len(g.rows) == 0 && (!last || g.sent && !g.closes) {
		return nil
	}
	keep := keptColumns(g.t.Columns, g.in)
	cols := make([]any, len(keep))
	for i, c := range keep {
		cols[i] = c
	}
	part := map[string]any{"sheet": g.sheet, "columns": cols, "rows": orEmpty(g.rows), "total": g.n, "more": !last}
	if g.date1904 {
		part[Date1904Key] = true
	}
	g.rows, g.sent = nil, true
	if err := g.each(part); err != nil {
		return &takenError{err}
	}
	return nil
}

func streamCSV(r io.Reader, take func(rec, raw []string, number int) error) error {
	b := bufio.NewReaderSize(&textReader{r: bufio.NewReader(r)}, 16<<10)
	if head, _ := b.Peek(3); string(head) == "\ufeff" {
		_, _ = b.Discard(3)
	}
	head, err := b.Peek(8 << 10)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	c := csv.NewReader(b)
	c.Comma, c.FieldsPerRecord, c.LazyQuotes = sniffSeparator(head), -1, true
	for {
		rec, err := c.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		line, _ := c.FieldPos(0)
		if err := take(rec, nil, line); err != nil {
			return err
		}
	}
}

// textReader gives text as UTF-8. The first character that is not plain ASCII says whether the text
// is UTF-8 or Windows-1252, and a later byte that is not UTF-8 is read as Windows-1252 alone.
type textReader struct {
	r    *bufio.Reader
	old  bool
	knew bool
	left []byte
	err  error
}

func (t *textReader) Read(p []byte) (int, error) {
	if len(t.left) == 0 {
		if t.err != nil {
			return 0, t.err
		}
		t.fill()
	}
	n := copy(p, t.left)
	t.left = t.left[n:]
	if n == 0 && t.err != nil {
		return 0, t.err
	}
	return n, nil
}

func (t *textReader) fill() {
	out := make([]byte, 0, 4<<10)
	for len(out) < 4<<10-utf8.UTFMax {
		b, err := t.r.ReadByte()
		if err != nil {
			t.err = err
			break
		}
		if b < utf8.RuneSelf {
			out = append(out, b)
			continue
		}
		_ = t.r.UnreadByte()
		next, _ := t.r.Peek(utf8.UTFMax)
		r, size := utf8.DecodeRune(next)
		valid := r != utf8.RuneError || size > 1
		if !t.knew {
			t.knew, t.old = true, !valid
		}
		if valid && !t.old {
			out = append(out, next[:size]...)
			_, _ = t.r.Discard(size)
			continue
		}
		out = utf8.AppendRune(out, charmap.Windows1252.DecodeByte(b))
		_, _ = t.r.Discard(1)
	}
	t.left = out
}

// eitherNumber is a number that is another one where the point stands between thousands.
var eitherNumber = regexp.MustCompile(`^-?\d{1,3}\.\d{3}$`)

func visibleSheets(f *excelize.File) []Table {
	var out []Table
	for _, name := range f.GetSheetList() {
		if visible, err := f.GetSheetVisible(name); err != nil || visible {
			out = append(out, Table{Name: name})
		}
	}
	return out
}

// SheetNames are the sheets of an Excel workbook, or nothing for a spreadsheet in another format, which
// has only one. name gives the format by its extension.
func SheetNames(name string, r io.Reader) ([]string, error) {
	if tableKind(name) != "xlsx" {
		return nil, nil
	}
	f, err := excelize.OpenReader(r, excelize.Options{UnzipSizeLimit: maxUnzipped, UnzipXMLSizeLimit: maxUnzipped})
	if err != nil {
		return nil, invalidf("%s can't be read: %v", filepath.Base(name), err)
	}
	defer f.Close()
	var out []string
	for _, t := range visibleSheets(f) {
		out = append(out, t.Name)
	}
	return out, nil
}

func (g *tableParts) streamXLSX(r io.Reader, take func(rec, raw []string, number int) error) error {
	// With both limits the same, a workbook is read in memory or not at all, never from a file.
	f, err := excelize.OpenReader(r, excelize.Options{UnzipSizeLimit: maxUnzipped, UnzipXMLSizeLimit: maxUnzipped})
	if err != nil {
		return err
	}
	defer f.Close()
	t, err := pickSheet(visibleSheets(f), str(g.in["sheet"]))
	if err != nil {
		return err
	}
	return g.streamSheet(f, t.Name, take)
}

// streamSheet gives the rows of one sheet of the workbook.
func (g *tableParts) streamSheet(f *excelize.File, name string, take func(rec, raw []string, number int) error) error {
	g.sheet = name
	if props, err := f.GetWorkbookProps(); err == nil && props.Date1904 != nil {
		g.date1904 = *props.Date1904
	}
	rows, err := f.Rows(name)
	if err != nil {
		return err
	}
	defer rows.Close()
	kept, err := f.Rows(name) // the same rows, with the numbers as they are stored
	if err != nil {
		return err
	}
	defer kept.Close()
	for n := 1; rows.Next() && kept.Next(); n++ {
		rec, err := rows.Columns()
		if err != nil {
			return err
		}
		raw, err := kept.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return err
		}
		for c, x := range raw {
			if _, err := strconv.ParseFloat(x, 64); err != nil {
				raw[c] = ""
				continue
			}
			if x == cellAt(rec, c) && eitherNumber.MatchString(x) {
				cell, _ := excelize.CoordinatesToCellName(c+1, n)
				if kind, err := f.GetCellType(name, cell); err != nil || kind != excelize.CellTypeUnset && kind != excelize.CellTypeNumber {
					raw[c] = "" // it is text
				}
			}
		}
		if err := take(rec, raw, n); err != nil {
			return err
		}
	}
	return errors.Join(rows.Error(), kept.Error())
}

// SheetOptions say how StreamSheets reads a file.
type SheetOptions struct {
	// MaxUnzipped is the most an Excel workbook may take once unpacked; 0 is as much as any other
	// spreadsheet incentru reads.
	MaxUnzipped int64
	// NoHeader, when set, is asked about the first row of each sheet. When it holds data instead of
	// the names of the columns, it is given as a row, and the columns are called by their letters.
	NoHeader func(first []string) bool
}

// StreamSheets is StreamTable for every visible sheet of the file, one after the other: each part
// says which sheet it is of. A sheet without rows gives one part.
func StreamSheets(ctx context.Context, name string, r io.Reader, o SheetOptions, each func(part map[string]any) error) error {
	var data firstRow
	if o.NoHeader != nil {
		data = func(_ string, first []string) bool { return o.NoHeader(first) }
	}
	parts := func(sheet string) *tableParts {
		return &tableParts{in: map[string]any{}, each: each, sheet: sheet, data: data, closes: true}
	}
	taker := func(g *tableParts) func(rec, raw []string, number int) error {
		return func(rec, raw []string, number int) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return g.row(rec, raw, number)
		}
	}
	limited := &sizeReader{r: r, left: tableMaxFile, name: name}
	read := func() error {
		switch tableKind(name) {
		case "csv":
			g := parts(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)))
			if err := streamCSV(limited, taker(g)); err != nil {
				return err
			}
			return g.flush(true)
		case "xlsx":
			most := int64(maxUnzipped)
			if o.MaxUnzipped > 0 {
				most = min(most, o.MaxUnzipped)
			}
			f, err := excelize.OpenReader(limited, excelize.Options{UnzipSizeLimit: most, UnzipXMLSizeLimit: most})
			if err != nil {
				return err
			}
			defer f.Close()
			for _, t := range visibleSheets(f) {
				g := parts(t.Name)
				if err := g.streamSheet(f, t.Name, taker(g)); err != nil {
					return err
				}
				if err := g.flush(true); err != nil {
					return err
				}
			}
			return nil
		}
		return errOldSpreadsheet(name)
	}
	err := read()
	var e *Error
	if err == nil || errors.As(err, &e) || errors.Is(err, errTaken) || ctx.Err() != nil {
		return err
	}
	return invalidf("%s can't be read: %v", filepath.Base(name), err)
}

// PlainReader reads a text file as UTF-8, whether it is written in UTF-8 or Windows-1252, and leaves
// out the mark some programs put at its start.
func PlainReader(r io.Reader) *bufio.Reader {
	b := bufio.NewReaderSize(&textReader{r: bufio.NewReader(r)}, 64<<10)
	if head, _ := b.Peek(3); string(head) == "\ufeff" {
		_, _ = b.Discard(3)
	}
	return b
}
