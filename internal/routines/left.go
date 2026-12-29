// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"errors"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/index"
)

// LeftAccess is the watch incentru has of its own over all indexed systems: people who left, by
// the main list of people, and still have an account in another system.
const LeftAccess = "left_access"

var leftAccess = contract.Watch{Key: LeftAccess, Title: "Someone who left still has access", Topic: "left_with_access",
	Says: "People who left and still have an account in {system}: {count}", Fix: "someone_leaving"}

// errNotWhole says a watch found what it could, but a list it needs was not read to its end.
var errNotWhole = errors.New("the main list of people was not read to its end")

// peopleSystems are the connections whose lists hold people.
func (e *Engine) peopleSystems(ctx context.Context, st *index.Store) []access.System {
	statuses := st.Statuses()
	var out []access.System
	sees := func(string) (index.Kinds, bool) { return nil, true }
	if e.cfg.Tasks != nil {
		sees = e.cfg.Tasks.Kinds(ctx)
	}
	for _, c := range e.conns(ctx) {
		m := c.Module()
		if kinds, ok := sees(c.ID); !ok || !kinds.Has(index.KindPerson) {
			continue
		}
		if s := statuses[c.ID]; m != nil && s.People > 0 && s.State != index.StateOff {
			out = append(out, access.System{ID: c.ID, Name: c.Name, Connector: m.Key, Category: m.Category, People: s.People})
		}
	}
	return out
}

// knowsWhoLeft says there is a main list of people, and another system with people to compare
// with it.
func (e *Engine) knowsWhoLeft(ctx context.Context) bool {
	if e.cfg.Index == nil {
		return false
	}
	st := e.cfg.Index()
	if st == nil {
		return false
	}
	systems := e.peopleSystems(ctx, st)
	if len(systems) < 2 {
		return false
	}
	kept, err := st.Access()
	return err == nil && access.PickMain(kept.Main, systems) != ""
}

// whoLeft finds the accounts of people who left, a finding for each system.
func (e *Engine) whoLeft(ctx context.Context, w watch, v *indexView) ([]found, error) {
	if v.st == nil {
		return nil, errors.New("there is no list of people yet")
	}
	systems := e.peopleSystems(ctx, v.st)
	kept, err := v.st.Access()
	if err != nil {
		return nil, err
	}
	same, err := v.st.Decisions()
	if err != nil {
		return nil, err
	}
	var snaps []*index.Snapshot
	missing := false
	for _, s := range systems {
		if snap := v.snap(s.ID); snap != nil {
			snaps = append(snaps, snap)
		} else {
			missing = true
		}
	}
	t := access.Build(index.LinkPeople(snaps, same), snaps, systems, kept, same)
	if t.Main == nil {
		return nil, errNotWhole
	}
	per := map[string]*found{}
	for _, r := range t.Rows {
		for i := range r.Cells {
			c := &r.Cells[i]
			if !c.Left || c.Fine {
				continue
			}
			f := per[c.Snap.Conn]
			if f == nil {
				f = &found{Finding: Finding{System: c.Snap.ConnName, Conn: c.Snap.Conn}}
				per[c.Snap.Conn] = f
			}
			f.items = append(f.items, map[string]any{"kind": index.KindPerson, "id": c.Account.ID, "title": r.Person.Name,
				"email": r.Person.Email, "login": c.Account.Login, "system": c.Snap.ConnName, "facts": map[string]any{}})
			f.keys = append(f.keys, c.Key())
		}
	}
	var out []found
	for _, s := range t.Systems {
		if f := per[s.ID]; f != nil {
			out = append(out, e.finish(w, *f))
		}
	}
	if missing || !t.Whole {
		return out, errNotWhole
	}
	return out, nil
}
