// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package access

import (
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/index"
)

// Query picks rows of the table.
type Query struct {
	// Text is words of a name, an address or a login, all of which must be there.
	Text string
	// Filter is one of Filters, or "" for everyone.
	Filter string
	// Systems are the ids of the systems looked at; none means all.
	Systems []string
	// Outside takes in customers, subscribers and contacts too.
	Outside bool
	Offset  int
	// Limit is the most rows given; 0 means all.
	Limit int
	Now   time.Time
}

// Page is what a query finds.
type Page struct {
	Rows []*Row
	// Total is how many rows match, and Counts how many each filter would, whatever the text.
	// Everyone is under "".
	Total  int
	Counts map[string]int
	// Said are the filters some account answers. The count of another one means nothing: no
	// system says what it asks.
	Said map[string]bool
	// NotSaid are the systems that do not say, of some accounts, what the filter asks.
	NotSaid []NotSaid
}

// NotSaid is a system that does not say something of Count of its Of accounts.
type NotSaid struct {
	System    string
	Count, Of int
}

// Ready says the filter can be used: two of them need the main list of people, and one needs it
// whole.
func (t *Table) Ready(filter string) bool {
	switch filter {
	case Left:
		return t.Main != nil
	case NotInMain:
		return t.Main != nil && t.Whole
	}
	return true
}

// Find gives the rows q asks for.
func (t *Table) Find(q Query) Page {
	p := Page{Counts: map[string]int{}, Said: map[string]bool{}}
	words := strings.Fields(index.Fold(q.Text))
	said := map[string]*NotSaid{}
	for _, s := range t.Systems {
		if len(q.Systems) == 0 || slices.Contains(q.Systems, s.ID) {
			said[s.ID] = &NotSaid{System: s.Name}
		}
	}
	unusedSince := q.Now.Add(-UnusedAfter)
	for _, r := range t.Rows {
		seen := false
		offSomewhere := r.offSomewhere()
		hits := make([]bool, len(Filters))
		for i := range r.Cells {
			c := &r.Cells[i]
			n := said[c.Snap.Conn]
			if n == nil || c.Outside && !q.Outside {
				continue
			}
			seen = true
			if !c.usable() {
				continue
			}
			for j, f := range Filters {
				hits[j] = hits[j] || t.hit(f, r, c, offSomewhere, unusedSince)
			}
			for _, f := range Filters {
				if !p.Said[f] && c.says(f) {
					p.Said[f] = true
				}
			}
			n.Of++
			if !c.says(q.Filter) {
				n.Count++
			}
		}
		if !seen {
			continue
		}
		p.Counts[""]++
		wanted := q.Filter == ""
		for i, hit := range hits {
			if hit {
				p.Counts[Filters[i]]++
				wanted = wanted || Filters[i] == q.Filter
			}
		}
		if !wanted || !r.matches(words) {
			continue
		}
		if p.Total >= q.Offset && (q.Limit == 0 || len(p.Rows) < q.Limit) {
			p.Rows = append(p.Rows, r)
		}
		p.Total++
	}
	for _, s := range t.Systems {
		if n := said[s.ID]; n != nil && n.Count > 0 {
			p.NotSaid = append(p.NotSaid, *n)
		}
	}
	return p
}

// offSomewhere says one of the person's accounts is turned off.
func (r *Row) offSomewhere() bool {
	return slices.ContainsFunc(r.Cells, func(c Cell) bool { return !c.Outside && !c.usable() })
}

// Found says the account is one that puts its person under the filter.
func (t *Table) Found(filter string, r *Row, c *Cell, now time.Time) bool {
	return filter != "" && c.usable() && t.hit(filter, r, c, r.offSomewhere(), now.Add(-UnusedAfter))
}

// hit says the account, which works or may, is one the filter looks for.
func (t *Table) hit(filter string, r *Row, c *Cell, offSomewhere bool, unusedSince time.Time) bool {
	a := c.Account
	switch filter {
	case Admins:
		return c.Admin != nil && *c.Admin
	case NoTwoStep:
		return a.TwoStep != nil && !*a.TwoStep
	case Unused:
		return !a.LastSignIn.IsZero() && a.LastSignIn.Before(unusedSince)
	case OffElsewhere:
		return !c.Outside && offSomewhere
	case NotInMain:
		return !c.Outside && !r.InMain && t.Ready(NotInMain)
	case Left:
		return c.Left && !c.Fine
	}
	return true
}

// says tells whether the system says of the account what the filter asks.
func (c *Cell) says(filter string) bool {
	switch filter {
	case Admins:
		return c.Admin != nil
	case NoTwoStep:
		return c.Account.TwoStep != nil
	case Unused:
		return !c.Account.LastSignIn.IsZero()
	case OffElsewhere, Left:
		return c.On != nil
	}
	return true
}

func (r *Row) matches(words []string) bool {
	for _, w := range words {
		if !strings.Contains(r.text, w) {
			return false
		}
	}
	return true
}

// Fine are the rows with an account the person said is fine as it is, though its owner left.
func (t *Table) Fine() []*Row {
	var out []*Row
	for _, r := range t.Rows {
		if slices.ContainsFunc(r.Cells, func(c Cell) bool { return c.Fine }) {
			out = append(out, r)
		}
	}
	return out
}
