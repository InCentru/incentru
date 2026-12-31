// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"context"
	"errors"
	"slices"

	"github.com/InCentru/incentru/internal/connector"
)

// ErrNoFind says that a system cannot be asked for one thing: only its whole list can be read.
var ErrNoFind = errors.New("index: the system cannot be asked for one thing")

// ErrGone says that a system did not name a thing when it was asked for it.
var ErrGone = errors.New("index: the system did not find it")

// Again asks c's system for the thing as it is now. Nothing is stored.
func (r *Refresher) Again(ctx context.Context, c Conn, side Side) (Side, error) {
	kind, entry := side.kind()
	if c.Spec == nil {
		return side, ErrNoFind
	}
	i := 0
	for i < len(c.Spec.Kinds) && (c.Spec.Kinds[i].Kind != kind || entryOf(c.Spec.Kinds, i) != entry) {
		i++
	}
	// Another action than the one that lists them may leave out what the list tells.
	if i == len(c.Spec.Kinds) || c.Spec.Kinds[i].FindAction() != c.Spec.Kinds[i].Action {
		return side, ErrNoFind
	}
	k := &c.Spec.Kinds[i]
	read := func(ctx context.Context, action string, input map[string]any) (map[string]any, error) {
		return r.Read(ctx, c, action, input)
	}
	rows, err := connector.FindIndex(ctx, k, c.Config, side.Title(), read)
	if err != nil {
		return side, err
	}
	rows = slices.DeleteFunc(rows, func(row connector.IndexRow) bool { return text(row.Fields["id"]) != side.ID() })
	if len(rows) == 0 {
		return side, ErrGone
	}
	now := Snapshot{}
	add(&now, k, entry, rows[:1], false, nil)
	out := Side{Snap: side.Snap}
	switch {
	case len(now.Accounts) > 0:
		out.Account = &now.Accounts[0]
	case len(now.Groups) > 0:
		out.Group = &now.Groups[0]
		if k.Members != nil {
			g := out.Group
			if g.Members, err = connector.ListMembers(ctx, k.Members, c.Config,
				map[string]any{"id": g.ID, "title": g.Name, "email": g.Email}, read); err != nil {
				return side, err
			}
		}
	case len(now.Records) > 0:
		out.Record = &now.Records[0]
	default:
		return side, ErrGone
	}
	return out, nil
}

// Renewed compares the same things as old, with what fresh says of some of them in place of what the
// lists do. The things in fresh are those of old or groups of its systems.
func (c *Comparer) Renewed(old *Comparison, fresh []Side) *Comparison {
	copies := map[*Snapshot]*Snapshot{}
	for _, f := range fresh {
		s := copies[f.Snap]
		if s == nil {
			one := *f.Snap
			one.Accounts, one.Groups, one.Records = slices.Clone(one.Accounts), slices.Clone(one.Groups), slices.Clone(one.Records)
			s = &one
			copies[f.Snap] = s
		}
		switch {
		case f.Account != nil:
			if i := slices.IndexFunc(s.Accounts, func(a Account) bool { return a.ID == f.Account.ID }); i >= 0 {
				s.Accounts[i] = *f.Account
			}
		case f.Group != nil:
			if i := slices.IndexFunc(s.Groups, func(g Group) bool { return g.ID == f.Group.ID }); i >= 0 {
				s.Groups[i] = *f.Group
			}
		case f.Record != nil:
			if i := slices.IndexFunc(s.Records, func(r Record) bool {
				return r.ID == f.Record.ID && r.Kind == f.Record.Kind && r.Entry == f.Record.Entry
			}); i >= 0 {
				s.Records[i] = *f.Record
			}
		}
	}
	next := *c
	next.Searcher = &Searcher{People: c.Searcher.People}
	for _, s := range c.Searcher.Snaps {
		if copies[s] == nil {
			copies[s] = s
		}
		next.Searcher.Snaps = append(next.Searcher.Snaps, copies[s])
	}
	sides := make([]Side, len(old.Sides))
	for i, side := range old.Sides {
		sides[i] = side.in(copies[side.Snap])
	}
	if old.Kind == KindPerson {
		p := &Person{}
		for _, side := range sides {
			p.Accounts = append(p.Accounts, Ref{Snap: side.Snap, Account: side.Account})
		}
		return next.Person(p)
	}
	return next.Thing(sides[0].Snap, sides[0].Group, sides[0].Record)
}

// in is the same thing in another copy of its snapshot.
func (s Side) in(snap *Snapshot) Side {
	out := Side{Snap: snap}
	switch {
	case s.Account != nil:
		out.Account = &snap.Accounts[slices.IndexFunc(snap.Accounts, func(a Account) bool { return a.ID == s.Account.ID })]
	case s.Group != nil:
		out.Group = &snap.Groups[slices.IndexFunc(snap.Groups, func(g Group) bool { return g.ID == s.Group.ID })]
	default:
		out.Record = &snap.Records[slices.IndexFunc(snap.Records, func(r Record) bool {
			return r.ID == s.Record.ID && r.Kind == s.Record.Kind && r.Entry == s.Record.Entry
		})]
	}
	return out
}

// Same says that two values of the line mean the same, as the line's state does.
func (c *Comparer) Same(out *Comparison, l *Line, a, b *LineValue) bool {
	return c.sameValue(out, l.Detail, a, b)
}
