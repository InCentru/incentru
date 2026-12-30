// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"

	"github.com/InCentru/incentru/internal/masking"
)

// Limits on what one spreadsheet read takes in.
const (
	tableMaxFile = 50 << 20
	tableMaxRows = 100_000
	tableMaxCell = 2 << 10
)

// Table is one sheet of a spreadsheet: its column names, from the first row that is not empty, and
// the rows after it. When the first row holds data, that row is one of Rows and the columns are
// called by their letters. Numbers holds each row's own number in the spreadsheet, since empty rows
// are left out.
type Table struct {
	Name    string
	Columns []string
	Rows    [][]string
	Numbers []int
	// NoHeader is true when the first row holds data.
	NoHeader bool
	// Cut is true when the sheet had more rows than are read.
	Cut bool
	// Raw, from ReadTables on an Excel workbook, are the rows' numbers as they are stored rather
	// than as they are shown: a date is its serial number, in the 1904 date system when Date1904
	// is set. A cell that holds text is "", and a row may be shorter than the one in Rows.
	Raw      [][]string
	Date1904 bool
}

// tableKind is the kind of spreadsheet a file name says: "csv", "xlsx", or "" for anything else.
func tableKind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".csv", ".tsv":
		return "csv"
	case ".xlsx", ".xlsm":
		return "xlsx"
	}
	return ""
}

// errOldSpreadsheet is what reading an older or other spreadsheet format says.
func errOldSpreadsheet(name string) error {
	return invalidf("%s is in a format incentru doesn't read: open it and save it as .xlsx or .csv", filepath.Base(name))
}

// isSpreadsheetName says whether a file name is one incentru reads or recognises as a
// spreadsheet. Lock files and hidden files are not.
func isSpreadsheetName(name string) bool {
	base := filepath.Base(name)
	if strings.HasPrefix(base, ".") || strings.HasPrefix(base, "~$") {
		return false
	}
	switch strings.ToLower(filepath.Ext(base)) {
	case ".csv", ".tsv", ".xlsx", ".xlsm", ".xls", ".ods":
		return true
	}
	return false
}

// maxUnzipped is how large the workbook ReadTables takes may be once it is unpacked.
const maxUnzipped = 256 << 20

// ReadTables reads a spreadsheet's bytes as sheets, with every cell in full and the numbers of an
// Excel workbook as they are stored too. name gives the format by its extension. Nothing is
// written to disk.
func ReadTables(name string, b []byte) ([]Table, error) {
	return tablesOf(name, b, tableRead{full: true})
}

// readTables reads a spreadsheet's bytes as sheets, long cells cut. name gives the format by its
// extension, and data says which first rows hold data.
func readTables(name string, b []byte, data firstRow) ([]Table, error) {
	return tablesOf(name, b, tableRead{data: data})
}

// tableRead says how a spreadsheet is read: full is as ReadTables does. Without data, every first
// row gives the names of the columns.
type tableRead struct {
	full bool
	data firstRow
}

// firstRow says whether the first row of a sheet that is not empty holds data instead of the names
// of the columns. The names of columns are never masked, so such a row must not become them.
type firstRow func(sheet string, cells []string) bool

// headless is the rule for the first rows of file, read through the connection conn. A row holds
// data when one of its cells is a value no column is named by, such as an email address, or when
// the connection's no_headings names the file or the sheet.
func headless(conn map[string]any, file string) firstRow {
	fold := func(s string) string {
		s = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), `\`, "/")
		return strings.TrimPrefix(strings.TrimPrefix(s, "./"), "/")
	}
	// A file's name may have a comma in it, so a line counts as a whole too.
	named := columnList(conn["no_headings"])
	if s, ok := conn["no_headings"].(string); ok {
		named = append(named, strings.Split(s, "\n")...)
	}
	file = fold(file)
	base := path.Base(file)
	return func(sheet string, cells []string) bool {
		sheet = fold(sheet)
		for _, n := range named {
			if n = fold(n); n == "" {
				continue
			}
			for _, is := range []string{file, base, sheet, file + "/" + sheet, base + "/" + sheet} {
				if ok, _ := path.Match(n, is); ok || n == is {
					return true
				}
			}
		}
		return slices.ContainsFunc(cells, masking.IsValue)
	}
}

func tablesOf(name string, b []byte, how tableRead) ([]Table, error) {
	if len(b) > tableMaxFile {
		return nil, invalidf("%s is larger than %s, which is more than incentru reads", filepath.Base(name), sizeText(tableMaxFile))
	}
	switch tableKind(name) {
	case "csv":
		t, err := readCSVTable(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)), b, how)
		if err != nil {
			return nil, invalidf("%s can't be read as CSV: %v", filepath.Base(name), err)
		}
		return []Table{t}, nil
	case "xlsx":
		ts, err := readXLSXTables(b, how)
		if err != nil {
			return nil, invalidf("%s can't be read as an Excel workbook: %v", filepath.Base(name), err)
		}
		return ts, nil
	}
	return nil, errOldSpreadsheet(name)
}

// readCSVTable reads CSV text as the sheet called name: a UTF-8 byte order mark is dropped, text that
// is not UTF-8 is read as Windows-1252, and the separator (comma, semicolon or tab) is the one the
// first lines use most.
func readCSVTable(name string, b []byte, how tableRead) (Table, error) {
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	if !utf8.Valid(b) {
		d, err := charmap.Windows1252.NewDecoder().Bytes(b)
		if err != nil {
			return Table{}, err
		}
		b = d
	}
	r := csv.NewReader(bytes.NewReader(b))
	r.Comma = sniffSeparator(b)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	t := Table{Name: name}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Table{}, err
		}
		line, _ := r.FieldPos(0)
		if !t.add(rec, line, how) {
			break
		}
	}
	return t, nil
}

func sniffSeparator(b []byte) rune {
	head := string(b[:min(len(b), 8<<10)])
	lines := strings.SplitN(head, "\n", 6)
	if len(lines) > 5 {
		lines = lines[:5]
	}
	best, most := ',', 0
	for _, sep := range []rune{',', ';', '\t'} {
		n := 0
		for _, l := range lines {
			n += strings.Count(l, string(sep))
		}
		if n > most {
			best, most = sep, n
		}
	}
	return best
}

// readXLSXTables reads every visible sheet of a workbook, its cells as they are shown.
func readXLSXTables(b []byte, how tableRead) ([]Table, error) {
	var opts excelize.Options
	if how.full {
		// A sheet over the second limit would be unpacked to a file: with both the same, a workbook
		// is read in memory or not at all.
		opts.UnzipSizeLimit, opts.UnzipXMLSizeLimit = maxUnzipped, maxUnzipped
	}
	f, err := excelize.OpenReader(bytes.NewReader(b), opts)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Table
	for _, name := range f.GetSheetList() {
		if visible, err := f.GetSheetVisible(name); err == nil && !visible {
			continue
		}
		rows, err := f.Rows(name)
		if err != nil {
			return nil, err
		}
		t := Table{Name: name}
		n := 0
		for rows.Next() {
			n++
			rec, err := rows.Columns()
			if err != nil {
				rows.Close()
				return nil, err
			}
			if !t.add(rec, n, how) {
				break
			}
		}
		rows.Close()
		if how.full {
			if err := t.readRaw(f); err != nil {
				return nil, err
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// readRaw fills in the table's numbers as its sheet stores them.
func (t *Table) readRaw(f *excelize.File) error {
	if props, err := f.GetWorkbookProps(); err == nil && props.Date1904 != nil {
		t.Date1904 = *props.Date1904
	}
	rows, err := f.Rows(t.Name)
	if err != nil {
		return err
	}
	t.Raw = make([][]string, len(t.Rows))
	n, at := 0, 0
	for at < len(t.Rows) && rows.Next() {
		n++
		rec, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			rows.Close()
			return err
		}
		if n == t.Numbers[at] {
			t.Raw[at] = rec
			at++
		}
	}
	rows.Close()
	for i, rec := range t.Raw {
		for c, raw := range rec {
			if _, err := strconv.ParseFloat(raw, 64); err != nil {
				rec[c] = ""
				continue
			}
			if raw != cellAt(t.Rows[i], c) || !strings.Contains(raw, ".") {
				continue
			}
			// "1.234" is one number as a number and, in many countries, another one as text.
			cell, _ := excelize.CoordinatesToCellName(c+1, t.Numbers[i])
			if kind, err := f.GetCellType(t.Name, cell); err != nil || kind != excelize.CellTypeUnset && kind != excelize.CellTypeNumber {
				rec[c] = ""
			}
		}
	}
	return nil
}

// add takes in one row with its number. The first row that is not empty gives the columns, unless it
// holds data; an empty row is skipped. It returns false once the sheet holds as many rows as are read.
func (t *Table) add(rec []string, number int, how tableRead) bool {
	empty := true
	for i, c := range rec {
		c = strings.TrimSpace(c)
		if len(c) > tableMaxCell && !how.full {
			c = strings.ToValidUTF8(c[:tableMaxCell], "") + "…"
		}
		rec[i] = c
		empty = empty && c == ""
	}
	if empty {
		return true
	}
	if t.Columns == nil {
		if how.data == nil || !how.data(t.Name, rec) {
			t.Columns = columnNames(rec)
			return true
		}
		t.Columns, t.NoHeader = columnNames(make([]string, len(rec))), true
	}
	if len(t.Rows) >= tableMaxRows {
		t.Cut = true
		return false
	}
	for len(t.Columns) < len(rec) { // a cell past the header row's end gets its column's letter
		letter, _ := excelize.ColumnNumberToName(len(t.Columns) + 1)
		t.Columns = append(t.Columns, "Column "+letter)
	}
	t.Rows = append(t.Rows, rec)
	t.Numbers = append(t.Numbers, number)
	return true
}

// columnNames names columns from a header row: a blank one is "Column C" by its letter, and a name
// used before gets " (2)", " (3)" and so on.
func columnNames(header []string) []string {
	out := make([]string, len(header))
	used := map[string]int{}
	for i, h := range header {
		if h == "" {
			letter, _ := excelize.ColumnNumberToName(i + 1)
			h = "Column " + letter
		}
		key := strings.ToLower(h)
		used[key]++
		if n := used[key]; n > 1 {
			h = fmt.Sprintf("%s (%d)", h, n)
		}
		out[i] = h
	}
	return out
}

// record is a row as column name to cell; cells past the row's end are empty.
func (t Table) record(i int) map[string]any {
	m := make(map[string]any, len(t.Columns))
	row := t.Rows[i]
	for c, name := range t.Columns {
		v := ""
		if c < len(row) {
			v = row[c]
		}
		m[name] = v
	}
	return m
}

// column finds a column whose folded name is one of names, or -1.
func (t Table) column(names ...string) int {
	for _, want := range names {
		for i, c := range t.Columns {
			if foldName(c) == want {
				return i
			}
		}
	}
	return -1
}

// foldName is a column name lower-cased, with dashes, underscores and repeated spaces as one space.
func foldName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("_", " ", "-", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// cellAt is the row's cell in column c, or "".
func cellAt(row []string, c int) string {
	if c < 0 || c >= len(row) {
		return ""
	}
	return row[c]
}

// WriteTable writes sheets as a spreadsheet in format, "csv" or "xlsx", as writeTable does. In a
// workbook, text that is a number as it is written, such as 12.5 but not 007, becomes one.
func WriteTable(format string, sheets []Table) ([]byte, error) {
	return tableBytes(format, sheets, func(v string) any {
		// A longer number is most likely a code or a phone number, which would be shown as 4.07E+11.
		if n, err := strconv.ParseFloat(v, 64); err == nil && len(v) <= 11 && strconv.FormatFloat(n, 'f', -1, 64) == v {
			return n
		}
		return v
	})
}

// writeTable writes sheets as a spreadsheet in format, "csv" or "xlsx". A CSV file holds the first
// sheet only and starts with a byte order mark, so spreadsheet programs read accents right.
func writeTable(format string, sheets []Table) ([]byte, error) {
	return tableBytes(format, sheets, func(v string) any { return v })
}

func tableBytes(format string, sheets []Table, value func(string) any) ([]byte, error) {
	if format == "csv" {
		var buf bytes.Buffer
		buf.WriteString("\ufeff")
		w := csv.NewWriter(&buf)
		if len(sheets) > 0 {
			_ = w.Write(sheets[0].Columns)
			_ = w.WriteAll(sheets[0].Rows)
		}
		w.Flush()
		return buf.Bytes(), w.Error()
	}
	f := excelize.NewFile()
	defer f.Close()
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for i, s := range sheets {
		name := strings.TrimSpace(strings.NewReplacer("[", " ", "]", " ", ":", " ", "*", " ", "?", " ", "/", " ", "\\", " ").Replace(s.Name))
		if r := []rune(name); len(r) > 28 {
			name = string(r[:28])
		}
		if name == "" {
			name = "Sheet"
		}
		base := name
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s %d", base, n)
		}
		used[strings.ToLower(name)] = true
		if i == 0 {
			if err := f.SetSheetName("Sheet1", name); err != nil {
				return nil, err
			}
		} else if _, err := f.NewSheet(name); err != nil {
			return nil, err
		}
		cols := s.Columns
		if err := f.SetSheetRow(name, "A1", &cols); err != nil {
			return nil, err
		}
		_ = f.SetRowStyle(name, 1, 1, bold)
		for r, row := range s.Rows {
			at, _ := excelize.CoordinatesToCellName(1, r+2)
			vals := make([]any, len(row))
			for c, v := range row {
				vals[c] = value(v)
			}
			if err := f.SetSheetRow(name, at, &vals); err != nil {
				return nil, err
			}
		}
		if len(cols) > 0 {
			last, _ := excelize.ColumnNumberToName(len(cols))
			_ = f.SetColWidth(name, "A", last, 20)
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sizeText is a number of bytes as people read it: "512 bytes", "4.2 KB", "2.1 GB".
func sizeText(n int64) string {
	if n < 1000 {
		if n == 1 {
			return "1 byte"
		}
		return fmt.Sprintf("%d bytes", n)
	}
	v := float64(n)
	for _, unit := range []string{"KB", "MB", "GB", "TB"} {
		v /= 1000
		if v < 1000 || unit == "TB" {
			if v < 10 {
				return strings.Replace(fmt.Sprintf("%.1f %s", v, unit), ".0 ", " ", 1)
			}
			return fmt.Sprintf("%.0f %s", v, unit)
		}
	}
	return ""
}
