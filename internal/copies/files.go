// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package copies

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

// MaxFile is the largest file Open reads.
const MaxFile = 20 << 20

// Labels are the words a file says about itself, in the reader's language.
type Labels struct {
	// Footer is the line at the foot of every page of a PDF.
	Footer string
	// Page writes a page number, such as "Page %d of %d".
	Page string
}

// File returns sheet as a file in format, with the copy's id in it where the format has room for
// one: none in a CSV file.
func File(format string, sheet *Sheet, id string, l Labels) ([]byte, error) {
	switch format {
	case CSV:
		return writeCSV(sheet)
	case XLSX:
		return writeXLSX(sheet, id)
	case PDF:
		return writePDF(sheet, id, l)
	}
	return nil, fmt.Errorf("unknown format %q", format)
}

// Type returns the media type of a file in format.
func Type(format string) string {
	switch format {
	case XLSX:
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case PDF:
		return "application/pdf"
	}
	return "text/csv; charset=utf-8"
}

// Hash returns the SHA-256 sum of b in hex.
func Hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// FileName returns a file name for a copy of what, made at made: "person-without-names-2026-01-31.csv".
// what and withoutNames are words, never a value from the copy.
func FileName(what, withoutNames, format string, made time.Time) string {
	return fmt.Sprintf("%s-%s-%s.%s", Slug(what), Slug(withoutNames), made.Format("2006-01-02"), format)
}

// Slug returns words for a file name: lower case, with a dash between words.
func Slug(s string) string {
	return strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

const bom = "\ufeff"

// writeCSV writes the sheet's sections one after another, each after its title, with an empty
// row between them.
func writeCSV(sheet *Sheet) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(bom)
	w := csv.NewWriter(&buf)
	for i, sec := range sheet.Sections {
		if i > 0 { // two empty cells: a reader skips a line with none
			if err := w.Write([]string{"", ""}); err != nil {
				return nil, err
			}
		}
		if len(sheet.Sections) > 1 && sec.Title != "" {
			if err := w.Write([]string{sec.Title}); err != nil {
				return nil, err
			}
		}
		if err := w.Write(sec.Columns); err != nil {
			return nil, err
		}
		if err := w.WriteAll(sec.Rows); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// readCSV reads a CSV file as sections: rows split at empty rows, and a row with one cell before
// the columns is the section's title. Commas and semicolons both separate cells.
func readCSV(b []byte) (*Sheet, error) {
	b = bytes.TrimPrefix(b, []byte(bom))
	first, _, _ := bytes.Cut(b, []byte("\n"))
	r := csv.NewReader(bytes.NewReader(b))
	if bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")) {
		r.Comma = ';'
	}
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	sheet := &Sheet{}
	var group [][]string
	flush := func() {
		if len(group) == 0 {
			return
		}
		sec := Section{}
		if len(group) > 1 && filled(group[0]) == 1 && len(group[0]) <= 1 {
			sec.Title = group[0][0]
			group = group[1:]
		}
		sec.Columns = group[0]
		sec.Rows = group[1:]
		sheet.Sections = append(sheet.Sections, sec)
		group = nil
	}
	for _, rec := range records {
		if filled(rec) == 0 {
			flush()
			continue
		}
		group = append(group, rec)
	}
	flush()
	return sheet, nil
}

func filled(row []string) int {
	n := 0
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			n++
		}
	}
	return n
}

// xlsxProp is the custom document property that holds a copy's id.
const xlsxProp = "incentru copy"

var badSheetName = regexp.MustCompile(`[\[\]:*?/\\]`)

// writeXLSX writes each section on a sheet of its own, its columns in bold.
func writeXLSX(sheet *Sheet, id string) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for i, sec := range sheet.Sections {
		name := strings.TrimSpace(badSheetName.ReplaceAllString(sec.Title, " "))
		if r := []rune(name); len(r) > 28 {
			name = string(r[:28])
		}
		if name == "" {
			name = "Sheet"
		}
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s %d", strings.TrimSuffix(name, fmt.Sprintf(" %d", n-1)), n)
		}
		used[strings.ToLower(name)] = true
		if i == 0 {
			if err := f.SetSheetName("Sheet1", name); err != nil {
				return nil, err
			}
		} else if _, err := f.NewSheet(name); err != nil {
			return nil, err
		}
		if err := f.SetSheetRow(name, "A1", &sec.Columns); err != nil {
			return nil, err
		}
		if err := f.SetRowStyle(name, 1, 1, bold); err != nil {
			return nil, err
		}
		for r, row := range sec.Rows {
			cell, _ := excelize.CoordinatesToCellName(1, r+2)
			if err := f.SetSheetRow(name, cell, &row); err != nil {
				return nil, err
			}
		}
		if len(sec.Columns) > 0 {
			last, _ := excelize.ColumnNumberToName(len(sec.Columns))
			_ = f.SetColWidth(name, "A", last, 22)
		}
	}
	if len(sheet.Sections) == 0 {
		_ = f.SetSheetName("Sheet1", "Sheet")
	}
	if err := f.SetDocProps(&excelize.DocProperties{Title: sheet.Title, Creator: "incentru"}); err != nil {
		return nil, err
	}
	if id != "" {
		if err := f.SetCustomProps(excelize.CustomProperty{Name: xlsxProp, Value: id}); err != nil {
			return nil, err
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// readXLSX reads every sheet of a workbook as a section, its first row as the columns, and the
// copy id the workbook holds, if any.
func readXLSX(b []byte) (*Sheet, string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	sheet := &Sheet{}
	if p, err := f.GetDocProps(); err == nil {
		sheet.Title = p.Title
	}
	for _, name := range f.GetSheetList() {
		rows, err := f.GetRows(name)
		if err != nil {
			return nil, "", err
		}
		sec := Section{Title: name}
		if len(rows) > 0 {
			sec.Columns, sec.Rows = rows[0], rows[1:]
		}
		sheet.Sections = append(sheet.Sections, sec)
	}
	id := ""
	if props, err := f.GetCustomProps(); err == nil {
		for _, p := range props {
			if p.Name == xlsxProp {
				id = fmt.Sprint(p.Value)
			}
		}
	}
	return sheet, id, nil
}

// errFormat is returned for a file that is no CSV, XLSX or PDF file.
var errFormat = errors.New("not a CSV, Excel or PDF file")
