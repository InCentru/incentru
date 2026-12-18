// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package copies

import (
	"cmp"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/InCentru/incentru/internal/masking"
)

// Masker makes the cells of one copy: every value with the same stand-ins.
type Masker struct {
	Settings masking.Settings
	Scanner  *Scanner
	Table    *masking.Table
	Report   masking.Report
	// Yes and No are how a cell writes true and false: "yes" and "no" when empty.
	Yes, No string
}

// NewMasker returns a masker with a new table, under s made strict for a copy (masking.Settings
// Copy): no person's detail is written as it is.
func NewMasker(s masking.Settings, sc *Scanner) *Masker {
	s.Copy = true
	s.LeftOut = LeftOut
	s.Summarizer = nil
	s.MarkText = false
	return &Masker{Settings: s, Scanner: sc, Table: masking.NewTable()}
}

// Record masks rec, a record read from connection conn, and returns each field as text.
func (m *Masker) Record(rec map[string]any, conn string) map[string]string {
	out, rep := masking.MaskReport(rec, m.Table, m.Settings, conn, "", 0)
	m.Report.Add(rep)
	masked, _ := out.(map[string]any)
	cells := make(map[string]string, len(masked))
	for k, v := range masked {
		if b, ok := v.(bool); ok {
			cells[k] = cmp.Or(map[bool]string{true: m.Yes, false: m.No}[b], Cell(b))
			continue
		}
		cells[k] = m.Text(Cell(v))
	}
	return cells
}

// Text returns text with the details the scanner finds replaced.
func (m *Masker) Text(text string) string { return m.Scanner.Scan(text, m.Table) }

// Map returns the table as stored with a copy.
func (m *Masker) Map() map[string]any { return m.Table.Map() }

// LeftOutFields returns the fields left out of at least one record, sorted.
func (m *Masker) LeftOutFields() []string {
	var out []string
	for f, ft := range m.Report.Fields {
		if ft.LeftOut > 0 {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

// KeptFields returns the fields written as they are in at least one record and never replaced or
// left out, sorted.
func (m *Masker) KeptFields() []string {
	var out []string
	for f, ft := range m.Report.Fields {
		if ft.Shown > 0 && ft.Hidden == 0 && ft.LeftOut == 0 && ft.NamesHidden == 0 {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

// TextsWithNames counts the free texts written with the names in them replaced.
func (m *Masker) TextsWithNames() int {
	n := 0
	for _, ft := range m.Report.Fields {
		n += ft.NamesHidden
	}
	return n
}

// Cell returns a value as the text of a cell: a list as its items joined by ", ".
func Cell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "yes"
		}
		return "no"
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			if s := Cell(e); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case []string:
		return strings.Join(x, ", ")
	case map[string]any:
		if t, ok := x[masking.UntrustedKey].(string); ok && len(x) == 1 {
			return t
		}
		return string(mustJSON(x))
	}
	return fmt.Sprint(v)
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}
