// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package access

import (
	"strings"

	"github.com/InCentru/incentru/internal/index"
)

// leavers tells who left, by the main list of people.
type leavers struct {
	main *index.Snapshot
	// whole says the main list was read to its end, so someone who is not in it is not there.
	whole bool
	// domains are those the people of the main list have their addresses at.
	domains map[string]bool
	// gone are the people who were in the main list, by address and by login. byAccount are
	// those someone said are the same person as an account elsewhere.
	byEmail, byLogin, byAccount map[string]*index.GonePerson
}

func newLeavers(main *index.Snapshot, whole bool, category string, gone []index.GonePerson, same []index.Decision) *leavers {
	l := &leavers{main: main, whole: whole, domains: map[string]bool{},
		byEmail: map[string]*index.GonePerson{}, byLogin: map[string]*index.GonePerson{},
		byAccount: map[string]*index.GonePerson{}}
	if main == nil || !whole {
		return l
	}
	counts := map[string]int{}
	total, most := 0, 0
	ids, emails, logins := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i := range main.Accounts {
		a := &main.Accounts[i]
		ids[a.ID] = true
		if a.Login != "" {
			logins[strings.ToLower(a.Login)] = true
		}
		all := a.AllEmails()
		for _, e := range all {
			emails[e] = true
		}
		if main.IsOutside(a, category) {
			continue
		}
		seen := ""
		for _, e := range all {
			if d := index.OwnDomain(e); d != "" && d != seen {
				seen = d
				counts[d]++
				total++
				most = max(most, counts[d])
			}
		}
	}
	// One guest's domain is not the organisation's: a domain counts when it is the most common
	// one, or several people have it.
	for d, n := range counts {
		if n == most || n >= 2 && n*100 >= total {
			l.domains[d] = true
		}
	}
	answers := map[string][]string{}
	for _, d := range same {
		if d.Same {
			answers[d.A], answers[d.B] = append(answers[d.A], d.B), append(answers[d.B], d.A)
		}
	}
	for i := range gone {
		g := &gone[i]
		if g.Conn != main.Conn || ids[g.ID] || g.Login != "" && logins[strings.ToLower(g.Login)] {
			continue // back, or moved to another place in the list
		}
		back := false
		for _, e := range g.Emails {
			back = back || emails[e]
		}
		if back {
			continue
		}
		for _, k := range answers[index.AccountKey(g.Conn, g.ID)] {
			l.byAccount[k] = g
		}
		for _, e := range g.Emails {
			l.byEmail[e] = g
		}
		if g.Login != "" {
			l.byLogin[strings.ToLower(g.Login)] = g
		}
	}
	return l
}

// mark says on the row whether the person left, and which of their accounts still work.
func (l *leavers) mark(r *Row, fine map[string]string) {
	inMain, on, usable := false, false, false
	for i := range r.Cells {
		c := &r.Cells[i]
		if c.Snap == l.main {
			inMain = true
			on = on || c.usable()
		} else if c.usable() && !c.Outside {
			usable = true
		}
	}
	if !usable || on {
		return
	}
	switch {
	case inMain:
		r.Left = LeftOff
	case !l.whole:
		return
	default:
		if g := l.gone(r); g != nil {
			r.Left, r.LeftAt = LeftRemoved, g.At
		} else if d := l.ownDomain(r); d != "" {
			r.Left, r.Domain = LeftMissing, d
		} else {
			return
		}
	}
	for i := range r.Cells {
		if c := &r.Cells[i]; c.Snap != l.main && c.usable() && !c.Outside {
			c.Left, c.Fine = true, fine[c.Key()] == r.Left
		}
	}
}

// gone is the person's account that is no longer in the main list: the one someone said is
// theirs, one with an address of theirs, or one with their login when one of the two has no
// address.
func (l *leavers) gone(r *Row) *index.GonePerson {
	addresses := false
	for i := range r.Cells {
		if r.Cells[i].Outside {
			continue
		}
		if g := l.byAccount[r.Cells[i].Key()]; g != nil {
			return g
		}
		for _, e := range r.Cells[i].Account.AllEmails() {
			addresses = true
			if g := l.byEmail[e]; g != nil {
				return g
			}
		}
	}
	for i := range r.Cells {
		c := &r.Cells[i]
		if c.Outside || c.Account.Login == "" {
			continue
		}
		if g := l.byLogin[strings.ToLower(c.Account.Login)]; g != nil && (!addresses || len(g.Emails) == 0) {
			return g
		}
	}
	return nil
}

func (l *leavers) ownDomain(r *Row) string {
	for i := range r.Cells {
		if r.Cells[i].Outside {
			continue
		}
		for _, e := range r.Cells[i].Account.AllEmails() {
			if d := index.OwnDomain(e); l.domains[d] {
				return d
			}
		}
	}
	return ""
}
