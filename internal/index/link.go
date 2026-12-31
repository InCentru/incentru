// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
)

// Ref is an account in its snapshot.
type Ref struct {
	Snap    *Snapshot
	Account *Account
}

// Key is the account's AccountKey.
func (r Ref) Key() string { return AccountKey(r.Snap.Conn, r.Account.ID) }

// Person is one person's accounts across the systems. Accounts are joined when they share an
// email address (in any case), or a login when they have no different address. A name alone
// never joins accounts: people whose names match become Maybe candidates instead.
type Person struct {
	ID       string
	Name     string
	Email    string
	Accounts []Ref
	// Maybe are the ids of people with the same name, who may be this person.
	Maybe []string
	// Groups are the person's groups, by connection id, as listed by the groups' members.
	Groups map[string][]string
}

// Systems are the names of the connections the person has accounts in.
func (p *Person) Systems() []string {
	var out []string
	for _, r := range p.Accounts {
		if !slices.Contains(out, r.Snap.ConnName) {
			out = append(out, r.Snap.ConnName)
		}
	}
	return out
}

// People are the persons the snapshots hold.
type People struct {
	List      []*Person
	ByID      map[string]*Person
	byAccount map[string]*Person
}

// Of returns the person who has the account conn/id.
func (p *People) Of(conn, id string) *Person { return p.byAccount[AccountKey(conn, id)] }

// LinkPeople joins the snapshots' accounts into people, following the saved decisions.
func LinkPeople(snaps []*Snapshot, decisions []Decision) *People {
	var refs []Ref
	for _, s := range snaps {
		for i := range s.Accounts {
			refs = append(refs, Ref{s, &s.Accounts[i]})
		}
	}
	slices.SortStableFunc(refs, func(a, b Ref) int { return strings.Compare(a.Key(), b.Key()) })
	u := newUnion(len(refs))
	emails := make([][]string, len(refs)) // per root
	byKey := map[string]int{}
	byEmail := map[string]int{}
	for i, r := range refs {
		byKey[r.Key()] = i
		emails[i] = r.Account.AllEmails()
		for _, e := range emails[i] {
			if j, ok := byEmail[e]; ok {
				u.join(i, j, emails)
			} else {
				byEmail[e] = i
			}
		}
	}
	byLogin := map[string][]int{}
	for i, r := range refs {
		if l := strings.ToLower(strings.TrimSpace(r.Account.Login)); l != "" {
			byLogin[l] = append(byLogin[l], i)
		}
	}
	for _, l := range slices.Sorted(maps.Keys(byLogin)) {
		ids := byLogin[l]
		for _, j := range ids[1:] {
			a, b := u.find(ids[0]), u.find(j)
			if a != b && (len(emails[a]) == 0 || len(emails[b]) == 0 || sameSet(emails[a], emails[b])) {
				u.join(a, b, emails)
			}
		}
	}
	notSame := map[[2]string]bool{}
	for _, d := range decisions {
		i, ok1 := byKey[d.A]
		j, ok2 := byKey[d.B]
		if !ok1 || !ok2 {
			continue
		}
		if d.Same {
			u.join(i, j, emails)
		} else {
			notSame[[2]string{d.A, d.B}] = true
			notSame[[2]string{d.B, d.A}] = true
		}
	}

	out := &People{ByID: map[string]*Person{}, byAccount: map[string]*Person{}}
	byRoot := map[int]*Person{}
	for i, r := range refs {
		root := u.find(i)
		p := byRoot[root]
		if p == nil {
			p = &Person{}
			byRoot[root] = p
			out.List = append(out.List, p)
		}
		p.Accounts = append(p.Accounts, r)
		out.byAccount[r.Key()] = p
	}
	for _, p := range out.List {
		p.ID, p.Email = personID(p.Accounts)
		for _, r := range p.Accounts {
			if p.Name == "" {
				p.Name = strings.TrimSpace(r.Account.Name)
			}
		}
		if p.Name == "" {
			p.Name = cmpOr(p.Email, p.Accounts[0].Account.Login, p.Accounts[0].Account.ID)
		}
		out.ByID[p.ID] = p
	}
	// People with the same name may be the same person, unless someone said they are not, they have
	// accounts in the same system, or so many have the name that it says nothing.
	byName := map[string][]*Person{}
	for _, p := range out.List {
		for _, r := range p.Accounts {
			if n := Fold(r.Account.Name); len(strings.Fields(n)) >= 2 {
				n = strings.Join(strings.Fields(n), " ")
				if !slices.Contains(byName[n], p) {
					byName[n] = append(byName[n], p)
				}
			}
		}
	}
	for _, ps := range byName {
		for _, a := range ps {
			var maybe []string
			for _, b := range ps {
				if a != b && !slices.Contains(a.Maybe, b.ID) && !together(a, b) && !decided(a, b, notSame) {
					maybe = append(maybe, b.ID)
				}
			}
			if len(maybe) <= maxMaybe {
				a.Maybe = append(a.Maybe, maybe...)
			}
		}
	}
	addGroups(snaps, out)
	slices.SortFunc(out.List, func(a, b *Person) int { return strings.Compare(Fold(a.Name), Fold(b.Name)) })
	return out
}

// maxMaybe is how many people elsewhere can have a name before it stops being a sign that one of
// them is the same person.
const maxMaybe = 3

// together says that both people have an account in one system, which has them as two.
func together(a, b *Person) bool {
	return slices.ContainsFunc(a.Accounts, func(x Ref) bool {
		return slices.ContainsFunc(b.Accounts, func(y Ref) bool { return x.Snap.Conn == y.Snap.Conn })
	})
}

func decided(a, b *Person, notSame map[[2]string]bool) bool {
	for _, x := range a.Accounts {
		for _, y := range b.Accounts {
			if notSame[[2]string{x.Key(), y.Key()}] {
				return true
			}
		}
	}
	return false
}

// addGroups gives each person the groups that list one of their accounts as a member, by the
// member's email, login, id or name in the same connection.
func addGroups(snaps []*Snapshot, people *People) {
	for _, s := range snaps {
		if len(s.Groups) == 0 {
			continue
		}
		who := map[string]*Person{}
		for i := range s.Accounts {
			a := &s.Accounts[i]
			p := people.Of(s.Conn, a.ID)
			for _, k := range append(a.AllEmails(), strings.ToLower(a.ID), strings.ToLower(a.Login)) {
				if k != "" {
					who[k] = p
				}
			}
		}
		for _, g := range s.Groups {
			for _, m := range g.Members {
				p := who[strings.ToLower(strings.TrimSpace(m))]
				if p == nil {
					continue
				}
				if p.Groups == nil {
					p.Groups = map[string][]string{}
				}
				name := cmpOr(g.Name, g.Email, g.ID)
				if !slices.Contains(p.Groups[s.Conn], name) {
					p.Groups[s.Conn] = append(p.Groups[s.Conn], name)
				}
			}
		}
	}
}

// AccountGroups are the account's groups: those the system lists on the account, and those
// that list it as a member.
func (p *People) AccountGroups(r Ref) []string {
	out := slices.Clone(r.Account.Groups)
	if per := p.Of(r.Snap.Conn, r.Account.ID); per != nil {
		for _, g := range per.Groups[r.Snap.Conn] {
			if !slices.Contains(out, g) {
				out = append(out, g)
			}
		}
	}
	return out
}

// personID is a stable id for a person: from their lowest email address, or else their lowest
// login, or else their first account; and the address it used.
func personID(refs []Ref) (string, string) {
	var emails, logins, accts []string
	for _, r := range refs {
		emails = append(emails, r.Account.AllEmails()...)
		if l := strings.ToLower(strings.TrimSpace(r.Account.Login)); l != "" {
			logins = append(logins, l)
		}
		accts = append(accts, r.Key())
	}
	slices.Sort(emails)
	slices.Sort(logins)
	slices.Sort(accts)
	seed, email := "", ""
	switch {
	case len(emails) > 0:
		seed, email = emails[0], emails[0]
	case len(logins) > 0:
		seed = "login:" + logins[0]
	default:
		seed = "acct:" + accts[0]
	}
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])[:16], email
}

type union struct{ parent []int }

func newUnion(n int) *union {
	u := &union{parent: make([]int, n)}
	for i := range u.parent {
		u.parent[i] = i
	}
	return u
}

func (u *union) find(i int) int {
	for u.parent[i] != i {
		u.parent[i] = u.parent[u.parent[i]]
		i = u.parent[i]
	}
	return i
}

// join merges the sets of i and j, and their email lists, which are kept by root.
func (u *union) join(i, j int, emails [][]string) {
	a, b := u.find(i), u.find(j)
	if a == b {
		return
	}
	if b < a {
		a, b = b, a
	}
	u.parent[b] = a
	for _, e := range emails[b] {
		if !slices.Contains(emails[a], e) {
			emails[a] = append(emails[a], e)
		}
	}
	emails[b] = nil
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		if !slices.Contains(b, x) {
			return false
		}
	}
	return true
}

func cmpOr(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
