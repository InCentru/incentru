// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"slices"

	"github.com/InCentru/incentru/internal/i18n"
)

// manySites is how many websites a page shows as one table rather than each in a section.
const manySites = 4

// siteEvents is how many rows a list of many websites together shows.
const siteEvents = 50

// Heading is the page's title, with the client it is for.
func (r *Report) Heading(lang string) string {
	title := i18n.T(lang, r.Title)
	if r.Client != "" {
		return r.Client + ": " + title
	}
	return title
}

// Cells are the list's rows as they are read, each value with the one from the period before
// when it differs.
func (l *List) Cells(lang string) [][]string {
	out := cloneRows(l.Rows)
	for i, was := range l.Was {
		for j, w := range was {
			if i < len(out) && j < len(out[i]) && w != "" && w != out[i][j] {
				out[i][j] = i18n.T(lang, "%s (was %s)", out[i][j], w)
			}
		}
	}
	return out
}

// Gathered is the page with its websites as one section, once there are many: a table with a row
// for each, and their lists as one, each row with its website. A website that could not be read
// keeps its own section, which says why.
func (r *Report) Gathered() *Report {
	site := func(s *Section) bool {
		return s.Conn != "" && s.Connector == "website" && s.Family == "website" && s.Problem == nil
	}
	n := 0
	for _, s := range r.Sections {
		if site(s) {
			n++
		}
	}
	if n < manySites {
		return r
	}
	name := i18n.F("Website").Key
	table := &List{Label: i18n.F("Each website").Key, Columns: []string{name}, Rows: [][]string{}, Was: [][]string{}, Named: true}
	all := &Section{Connector: "website", Family: "website", Title: i18n.F("Websites").Key, Lists: []*List{table}}
	column := map[string]int{}
	for _, s := range r.Sections {
		if !site(s) {
			continue
		}
		all.Says = append(all.Says, saidBy(s.Title, s.Says)...)
		for _, f := range s.Figures {
			if _, ok := column[f.Group+"\x00"+f.Label]; !ok {
				column[f.Group+"\x00"+f.Label] = len(table.Columns)
				table.Columns = append(table.Columns, f.Label)
			}
		}
	}
	c := *r
	c.Sections = nil
	for _, s := range r.Sections {
		if !site(s) {
			c.Sections = append(c.Sections, s)
			continue
		}
		if len(table.Rows) == 0 {
			c.Sections = append(c.Sections, all)
		}
		row, was := make([]string, len(table.Columns)), make([]string, len(table.Columns))
		row[0] = s.Title
		for _, f := range s.Figures {
			i := column[f.Group+"\x00"+f.Label]
			row[i], was[i] = f.Value, f.Was
		}
		table.Rows, table.Was = append(table.Rows, row), append(table.Was, was)
		for _, l := range s.Lists {
			i := slices.IndexFunc(all.Lists, func(x *List) bool {
				return x != table && x.Label == l.Label && slices.Equal(x.Columns[1:], l.Columns)
			})
			if i < 0 {
				i = len(all.Lists)
				all.Lists = append(all.Lists, &List{Label: l.Label, Columns: append([]string{name}, l.Columns...), Rows: [][]string{}, Named: true})
			}
			x := all.Lists[i]
			for _, row := range l.Rows {
				if len(x.Rows) < siteEvents {
					x.Rows = append(x.Rows, append([]string{s.Title}, row...))
				} else {
					x.More++
				}
			}
			x.More += l.More
			x.Cut = x.Cut || l.Cut
		}
	}
	return &c
}
