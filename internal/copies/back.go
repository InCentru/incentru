// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package copies

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/InCentru/incentru/internal/masking"
)

// looseRE matches a stand-in as people and chat tools rewrite it: in any case, with spaces moved
// or dropped, or with its brackets escaped as Markdown does. It never matches without brackets.
var looseRE = regexp.MustCompile(`(?i)\\?\[\s*(email|phone|name|group|id|value|text)\s*(\d+)(?:\s*part\s*(\d+))?\s*\\?\]`)

// Normal returns a stand-in as a copy writes it, such as "[name 1]", for one as matched.
func normal(m []string) string {
	tok := fmt.Sprintf("[%s %s", strings.ToLower(m[1]), m[2])
	if m[3] != "" {
		tok += " part " + m[3]
	}
	return tok + "]"
}

// Stands returns the stand-ins text holds, written as a copy writes them, each once.
func Stands(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range looseRE.FindAllStringSubmatch(text, -1) {
		if tok := normal(m); !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	return out
}

// NamesBack returns text with each stand-in of table put back as what it stands for. filled
// counts the stand-ins put back; unknown lists the ones the table does not hold, each once.
func NamesBack(text string, table map[string]any) (out string, filled int, unknown []string) {
	seen := map[string]bool{}
	out = looseRE.ReplaceAllStringFunc(text, func(m string) string {
		tok := normal(looseRE.FindStringSubmatch(m))
		if v, ok := table[tok]; ok {
			filled++
			return fmt.Sprint(v)
		}
		if !seen[tok] {
			seen[tok] = true
			unknown = append(unknown, tok)
		}
		return m
	})
	return out, filled, unknown
}

// SheetBack returns sheet with the stand-ins of table put back in every cell.
func SheetBack(sheet *Sheet, table map[string]any) (out *Sheet, filled int, unknown []string) {
	seen := map[string]bool{}
	back := func(s string) string {
		got, n, u := NamesBack(s, table)
		filled += n
		for _, tok := range u {
			if !seen[tok] {
				seen[tok] = true
				unknown = append(unknown, tok)
			}
		}
		return got
	}
	out = &Sheet{Title: back(sheet.Title)}
	for _, sec := range sheet.Sections {
		ns := Section{Title: back(sec.Title)}
		for _, c := range sec.Columns {
			ns.Columns = append(ns.Columns, back(c))
		}
		for _, row := range sec.Rows {
			nr := make([]string, len(row))
			for i, c := range row {
				nr[i] = back(c)
			}
			ns.Rows = append(ns.Rows, nr)
		}
		out.Sections = append(out.Sections, ns)
	}
	return out, filled, unknown
}

// texts returns every text of sheet.
func (s *Sheet) texts() []string {
	out := []string{s.Title}
	for _, sec := range s.Sections {
		out = append(out, sec.Title)
		out = append(out, sec.Columns...)
		for _, row := range sec.Rows {
			out = append(out, row...)
		}
	}
	return out
}

// Replaced counts the stand-ins of each kind the sheet holds.
func (s *Sheet) Replaced() map[string]int { return Count(s.texts()...) }

// TableOf returns a table holding the stand-ins of c.
func TableOf(c *Copy) *masking.Table {
	t := masking.NewTable()
	if len(c.Table) > 0 {
		if parsed, err := masking.ParseTable(mustJSON(c.Table)); err == nil {
			t = parsed
		}
	}
	return t
}
