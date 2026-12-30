// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/masking"
)

// names are the people a report names in its People section: someone who left may no longer be
// in the index, so they are added to the people a copy replaces.
func (r *Report) names() []string {
	var out []string
	for _, s := range r.Sections {
		if s.Conn != "" || s.Family != "people" {
			continue
		}
		for _, l := range s.Lists {
			for _, row := range l.Rows {
				if len(row) > 0 {
					out = append(out, row[0])
				}
			}
		}
	}
	return out
}

// Masked is the page with people's details replaced by stand-ins such as [name 1], and the copy
// that can put them back on this computer: the names, email addresses and logins of the people
// in known and of those the page names, and every detail shaped like an email address, a phone
// number or an IBAN. The copy has no format or file yet.
func (r *Report) Masked(lang string, known []copies.Word, now time.Time) (*Report, *copies.Copy) {
	words := append([]copies.Word(nil), known...)
	seen := map[string]bool{}
	person := 0
	for _, w := range words {
		seen[strings.ToLower(w.Text)] = true
		person = max(person, w.Person)
	}
	for _, n := range r.names() {
		n = strings.TrimSpace(n)
		if utf8.RuneCountInString(n) >= 3 && !seen[strings.ToLower(n)] {
			seen[strings.ToLower(n)] = true
			person++
			kind := "name"
			if strings.Contains(n, "@") {
				kind = "email"
			}
			words = append(words, copies.Word{Text: n, Person: person, Kind: kind})
		}
	}
	sc := copies.NewScanner(words)
	tab := masking.NewTable()
	m := r.Gathered().Clone()
	m.Cells(func(s string) string { return sc.Scan(s, tab) })
	sheet := m.Sheet(lang)
	c := &copies.Copy{ID: copies.NewID(), Made: now, Title: sheet.Title, Kind: copies.KindPage,
		Table: tab.Map(), Sheet: sheet, Replaced: sheet.Replaced()}
	return m, c
}

// Sheet is the page as tables, for a PDF or a spreadsheet: per section its figures in the period
// and the period before, then one table per list.
func (r *Report) Sheet(lang string) *copies.Sheet {
	period := PeriodWords(lang, r.Period)
	sh := &copies.Sheet{Title: r.Heading(lang) + ", " + period}
	for _, s := range r.Sections {
		title := s.Title
		tr := func(t string) string { return t }
		if s.Conn == "" {
			title = i18n.T(lang, s.Title)
			tr = func(t string) string { return i18n.T(lang, t) }
		}
		cols := []string{i18n.T(lang, "What"), period}
		if r.Before.From != "" {
			cols = append(cols, PeriodWords(lang, r.Before), i18n.T(lang, "Change"))
		}
		figs := copies.Section{Title: title, Columns: cols, Rows: [][]string{}}
		if s.Problem != nil {
			figs.Rows = append(figs.Rows, fill([]string{s.Problem.In(lang, nil)}, len(cols)))
		}
		for _, line := range s.Says {
			figs.Rows = append(figs.Rows, fill([]string{line}, len(cols)))
		}
		for _, f := range s.Figures {
			label := tr(f.Label)
			if f.Group != "" {
				label = tr(f.Group) + ", " + label
			}
			row := []string{label, f.Value}
			if r.Before.From != "" {
				row = append(row, f.Was, changeWords(lang, f.Change))
			}
			figs.Rows = append(figs.Rows, row)
		}
		if len(figs.Rows) > 0 {
			sh.Sections = append(sh.Sections, figs)
		}
		for _, l := range s.Lists {
			sec := copies.Section{Title: title + ": " + tr(l.Label), Columns: make([]string, len(l.Columns)), Rows: [][]string{}}
			for i, c := range l.Columns {
				sec.Columns[i] = tr(c)
			}
			if len(sec.Columns) == 0 {
				sec.Columns = []string{tr(l.Label)}
			}
			sec.Rows = append(sec.Rows, l.Cells(lang)...)
			if len(l.Rows) == 0 {
				sec.Rows = append(sec.Rows, fill([]string{i18n.T(lang, "Nothing in this period")}, len(sec.Columns)))
			}
			if w := l.moreWords(lang); w != "" {
				sec.Rows = append(sec.Rows, fill([]string{w}, len(sec.Columns)))
			}
			sh.Sections = append(sh.Sections, sec)
		}
	}
	return sh
}

func fill(row []string, n int) []string {
	for len(row) < n {
		row = append(row, "")
	}
	return row
}
