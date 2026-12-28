// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package access answers who has access to what: every person's accounts in every system side by
// side, who is an administrator, who signs in without a second step, and who left and can still
// get in. It reads the index only, and tells what a system does not say from a no.
package access

import (
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
)

// Filters pick people from the table.
const (
	// Admins are administrators in at least one system.
	Admins = "admins"
	// NoTwoStep sign in to at least one system without a second step.
	NoTwoStep = "no_two_step"
	// Unused have an account nobody signed in to for UnusedAfter.
	Unused = "unused"
	// OffElsewhere are turned off in one system and have an account that is not in another.
	OffElsewhere = "off_elsewhere"
	// NotInMain have an account, and none in the main list of people.
	NotInMain = "not_in_main"
	// Left left, by the main list of people, and still have an account elsewhere.
	Left = "left"
)

// Filters are the filters, in the order people see them.
var Filters = []string{Left, Admins, NoTwoStep, Unused, OffElsewhere, NotInMain}

// UnusedAfter is how long ago the last sign-in to an unused account is.
const UnusedAfter = 90 * 24 * time.Hour

// Why someone is taken to have left.
const (
	// LeftOff: their account in the main list is turned off.
	LeftOff = "off"
	// LeftRemoved: they were in the main list and are not any more.
	LeftRemoved = "removed"
	// LeftMissing: they were never seen in the main list, and have an address at one of the
	// domains its people have theirs at. It says no more than that.
	LeftMissing = "missing"
)

// System is a connection whose people the index lists.
type System struct {
	ID        string
	Name      string
	Connector string
	// Category is the module's category, such as directory or shop.
	Category string
	// People is how many accounts it has, and Own how many of them are not a customer's, a
	// subscriber's or a contact's.
	People, Own int
	// Unsaid is what the system tells of none of its accounts: SaysOn and the like. SaysOtherAdmins
	// takes the place of SaysAdmin when a group or a role makes some of them administrators.
	Unsaid []string
}

// What a system may tell of an account.
const (
	SaysOn    = "on"
	SaysAdmin = "admin"
	// SaysOtherAdmins is whether an account is an administrator's when no group or role makes it one.
	SaysOtherAdmins = "other_admins"
	SaysTwoStep     = "two_step"
	SaysLastSignIn  = "last_sign_in"
)

// unsaid is what the snapshot tells of none of its accounts.
func unsaid(s *index.Snapshot, groups *adminGroups) []string {
	byGroup := func(a index.Account) bool {
		_, by := groups.admin(&a)
		return by != ""
	}
	var out []string
	for _, x := range []struct {
		key  string
		says func(a *index.Account) bool
	}{
		{SaysOn, func(a *index.Account) bool { return a.On() != nil }},
		{SaysAdmin, func(a *index.Account) bool { return a.AdminFlag() != nil }},
		{SaysTwoStep, func(a *index.Account) bool { return a.TwoStep != nil }},
		{SaysLastSignIn, func(a *index.Account) bool { return !a.LastSignIn.IsZero() }},
	} {
		if !slices.ContainsFunc(s.Accounts, func(a index.Account) bool { return x.says(&a) }) {
			if x.key == SaysAdmin && slices.ContainsFunc(s.Accounts, byGroup) {
				x.key = SaysOtherAdmins
			}
			out = append(out, x.key)
		}
	}
	return out
}

// PeopleSystem says a system of the category is where an organisation keeps its own people, so
// it may be the main list of them.
func PeopleSystem(category string) bool {
	switch strings.ToLower(category) {
	case "directory", "identity", "hr":
		return true
	}
	return false
}

// PickMain is the id of the main list of people among systems: the one chosen, or the only one
// where an organisation keeps its people. It is "" when the person has to choose, and while the
// one chosen lists nobody: another list never takes its place by itself.
func PickMain(chosen string, systems []System) string {
	if chosen != "" {
		if slices.ContainsFunc(systems, func(s System) bool { return s.ID == chosen }) {
			return chosen
		}
		return ""
	}
	only := ""
	for _, s := range systems {
		if PeopleSystem(s.Category) {
			if only != "" {
				only = "-"
			} else {
				only = s.ID
			}
		}
	}
	if only == "-" {
		return ""
	}
	return only
}

// Cell is one account of a person.
type Cell struct {
	index.Ref
	// On and Admin are nil when the system does not say.
	On, Admin *bool
	// AdminBy is the group or the role that makes the account an administrator's, or "" when
	// the system says so itself.
	AdminBy string
	// Outside says the account is a customer's, a subscriber's or a contact's.
	Outside bool
	// Left says the person left, by the row's Left, and the account still works or may.
	Left bool
	// Fine says the person using incentru said the account may stay as it is.
	Fine bool
}

// usable says the account works, or may: the system does not say.
func (c *Cell) usable() bool { return c.On == nil || *c.On }

// Row is one person.
type Row struct {
	Person *index.Person
	Cells  []Cell
	// Left is why the person is taken to have left (LeftOff...), or "".
	Left string
	// LeftAt is when they were seen gone from the main list, for LeftRemoved.
	LeftAt time.Time
	// Domain is the domain of their address, for LeftMissing.
	Domain string
	// InMain says they have an account in the main list.
	InMain bool

	text string
}

// Table is everyone's access.
type Table struct {
	// Systems are the systems with people, the main list first.
	Systems []System
	// Main is the main list of people, or nil when the person has to choose; Chosen says they
	// did.
	Main   *System
	Chosen bool
	// Whole says the main list was read to its end. Until then nobody is said to be missing
	// from it.
	Whole bool
	Rows  []*Row
}

// Build puts the table together. systems are the connections as they are now: those with no
// people are left out. same are the answers to whether two accounts are one person's.
func Build(people *index.People, snaps []*index.Snapshot, systems []System, kept *index.Access, same []index.Decision) *Table {
	t := &Table{}
	if people == nil {
		return t
	}
	if kept == nil {
		kept = &index.Access{}
	}
	bySnap := map[string]*index.Snapshot{}
	for _, s := range snaps {
		bySnap[s.Conn] = s
	}
	category := map[string]string{}
	admins := map[string]*adminGroups{}
	for _, s := range systems {
		if snap := bySnap[s.ID]; snap != nil && len(snap.Accounts) > 0 {
			groups := findAdminGroups(snap)
			admins[s.ID] = groups
			s.People, s.Unsaid = len(snap.Accounts), unsaid(snap, groups)
			t.Systems = append(t.Systems, s)
			category[s.ID] = s.Category
		}
	}
	mainID := PickMain(kept.Main, t.Systems)
	var main *index.Snapshot
	if i := slices.IndexFunc(t.Systems, func(s System) bool { return s.ID == mainID }); i >= 0 {
		m := t.Systems[i]
		t.Systems = slices.Insert(slices.Delete(t.Systems, i, i+1), 0, m)
		t.Main, t.Chosen, main = &m, kept.Main == mainID, bySnap[mainID]
		t.Whole = main.PeopleWhole()
	}
	fine := map[string]string{}
	for _, f := range kept.Fine {
		fine[f.Account] = f.Reason
	}
	left := newLeavers(main, t.Whole, category[mainID], kept.Gone, same)
	own := map[string]int{}
	t.Rows = make([]*Row, 0, len(people.List))
	for _, p := range people.List {
		r := &Row{Person: p, Cells: make([]Cell, 0, len(p.Accounts))}
		var text strings.Builder
		text.WriteString(p.Name)
		for _, ref := range p.Accounts {
			c, known := category[ref.Snap.Conn]
			if !known {
				continue
			}
			a := ref.Account
			cell := Cell{Ref: ref, On: a.On(), Outside: ref.Snap.IsOutside(a, c)}
			cell.Admin, cell.AdminBy = admins[ref.Snap.Conn].admin(a)
			if cell.Admin != nil && *cell.Admin {
				cell.Outside = false
			}
			if !cell.Outside {
				own[ref.Snap.Conn]++
			}
			r.Cells = append(r.Cells, cell)
			r.InMain = r.InMain || ref.Snap == main
			text.WriteString("\n" + a.Name + "\n" + a.Login + "\n" + strings.Join(a.AllEmails(), "\n"))
		}
		if len(r.Cells) == 0 {
			continue
		}
		r.text = index.Fold(text.String())
		if main != nil {
			left.mark(r, fine)
		}
		t.Rows = append(t.Rows, r)
	}
	for i := range t.Systems {
		t.Systems[i].Own = own[t.Systems[i].ID]
	}
	return t
}

// adminGroups are a system's groups that give administrator rights.
type adminGroups struct {
	// byMember is the name of such a group by its members' emails, logins and ids, lower-case;
	// byName by the group's own name and id.
	byMember, byName map[string]string
	// other are the groups the system lists that give no such rights, by name and id.
	other map[string]bool
	names map[string]bool
}

func findAdminGroups(s *index.Snapshot) *adminGroups {
	g := &adminGroups{byMember: map[string]string{}, byName: map[string]string{}, other: map[string]bool{}, names: map[string]bool{}}
	for i := range s.Groups {
		x := &s.Groups[i]
		name := x.Name
		if name == "" {
			name = x.ID
		}
		if !x.Admin && !connector.AdminName(name) {
			g.other[strings.ToLower(name)], g.other[strings.ToLower(x.ID)] = true, true
			continue
		}
		g.byName[strings.ToLower(name)], g.byName[strings.ToLower(x.ID)] = name, name
		for _, m := range x.Members {
			if m = strings.ToLower(strings.TrimSpace(m)); m != "" && g.byMember[m] == "" {
				g.byMember[m] = name
			}
		}
	}
	return g
}

// adminName is connector.AdminName, worked out once for each name.
func (g *adminGroups) adminName(name string) bool {
	yes, ok := g.names[name]
	if !ok {
		yes = connector.AdminName(name)
		g.names[name] = yes
	}
	return yes
}

// admin is whether the account is an administrator's, nil when the system does not say, and the
// group or role that makes it one.
func (g *adminGroups) admin(a *index.Account) (*bool, string) {
	yes := true
	if a.Admin {
		return &yes, ""
	}
	if len(g.byMember) > 0 {
		for _, k := range append(a.AllEmails(), strings.ToLower(a.ID), strings.ToLower(a.Login)) {
			if by := g.byMember[k]; k != "" && by != "" {
				return &yes, by
			}
		}
	}
	for _, n := range a.Groups {
		k := strings.ToLower(n)
		if by := g.byName[k]; by != "" {
			return &yes, by
		}
		if !g.other[k] && g.adminName(n) {
			return &yes, n
		}
	}
	for _, r := range a.Roles {
		if g.adminName(r) {
			return &yes, r
		}
	}
	return a.AdminFlag(), ""
}
