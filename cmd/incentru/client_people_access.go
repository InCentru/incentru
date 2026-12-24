// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// accessKey is what a table of who has access was worked out from.
type accessKey struct {
	searcher *index.Searcher
	kept     time.Time
	systems  string
}

// Rows of the access table a page holds.
const (
	accessRows    = 100
	maxAccessRows = 1000
)

func accessSystems(conns []index.Conn) []access.System {
	var out []access.System
	for _, c := range conns {
		if !c.Off {
			out = append(out, access.System{ID: c.ID, Name: c.Name, Connector: c.Connector, Category: c.Category})
		}
	}
	return out
}

func buildAccess(st *index.Store, s *index.Searcher, systems []access.System) (*access.Table, error) {
	kept, err := st.Access()
	if err != nil {
		return nil, err
	}
	same, err := st.Decisions()
	if err != nil {
		return nil, err
	}
	return access.Build(s.People, s.Snaps, systems, kept, same), nil
}

// accessTable is who has access to what, or nil when nothing was ever indexed on this machine.
func (o *nodeOps) accessTable() (*access.Table, *index.Cache, *index.Searcher, error) {
	c, err := o.index()
	if err != nil || c == nil {
		return nil, nil, nil, err
	}
	s, err := c.Searcher(nil)
	if err != nil {
		return nil, nil, nil, err
	}
	conns, err := indexConns(o.directory, o.locksFile, o.getenv)()
	if err != nil {
		return nil, nil, nil, err
	}
	systems := accessSystems(conns)
	key := accessKey{s, c.Store.AccessStamp(), fmt.Sprint(systems)}
	o.indexMu.Lock()
	defer o.indexMu.Unlock()
	if o.access == nil || o.accessKey != key {
		t, err := buildAccess(c.Store, s, systems)
		if err != nil {
			return nil, nil, nil, err
		}
		o.access, o.accessKey = t, key
	}
	return o.access, c, s, nil
}

// leftWords say why someone is taken to have left, and no more than incentru knows.
func leftWords(ctx context.Context, r *access.Row, main string) string {
	switch r.Left {
	case access.LeftOff:
		return i18n.Tc(ctx, "Turned off in %s", main)
	case access.LeftRemoved:
		return i18n.Tc(ctx, "No longer in %s, seen on %s", main, r.LeftAt.Local().Format(time.DateOnly))
	case access.LeftMissing:
		return i18n.Tc(ctx, "Not in %s, but has an address at %s", main, r.Domain)
	}
	return ""
}

func (o *nodeOps) PeopleAccess(ctx context.Context, q client.PeopleAccessQuery) (client.PeopleAccessView, error) {
	v := client.PeopleAccessView{Systems: []client.PeopleSystem{}, Filters: []client.AccessFilter{}, Rows: []client.AccessRow{},
		NotSaid: []client.AccessNotSaid{}, Fine: []client.AccessFine{}}
	if q.Filter != "" && !slices.Contains(access.Filters, q.Filter) {
		return v, client.Problemf(http.StatusBadRequest, "There is no filter %q.", q.Filter)
	}
	t, c, s, err := o.accessTable()
	if err != nil || t == nil {
		return v, err
	}
	for _, x := range c.Store.Statuses() {
		v.Filling = v.Filling || x.State == index.StateRefreshing && x.Last.IsZero()
	}
	var only []string
	for _, x := range t.Systems {
		v.Systems = append(v.Systems, client.PeopleSystem{System: x.Name, Connector: x.Connector, People: x.People, Own: x.Own})
		if slices.Contains(q.Systems, x.Name) {
			only = append(only, x.ID)
		}
	}
	if len(q.Systems) > 0 && len(only) == 0 {
		return v, client.Problemf(http.StatusNotFound, "There is no list of people from %s.", strings.Join(q.Systems, ", "))
	}
	main := ""
	if t.Main != nil {
		main = t.Main.Name
		v.Main = &client.MainList{System: main, Chosen: t.Chosen, Whole: t.Whole}
	}
	p := t.Find(access.Query{Text: q.Text, Filter: q.Filter, Systems: only, Outside: q.Outside, Offset: max(q.Offset, 0),
		Limit: min(cmp.Or(max(q.Limit, 0), accessRows), maxAccessRows), Now: time.Now()})
	v.Total, v.Everyone = p.Total, p.Counts[""]
	for _, f := range access.Filters {
		v.Filters = append(v.Filters, client.AccessFilter{Key: f, Count: p.Counts[f], Ready: t.Ready(f),
			Known: p.Said[f] || f == access.Left})
	}
	for _, n := range p.NotSaid {
		v.NotSaid = append(v.NotSaid, client.AccessNotSaid{System: n.System, Count: n.Count, Of: n.Of})
	}
	inMain := func(id string) *index.Person {
		if t.Main == nil {
			return nil
		}
		m := s.People.ByID[id]
		if m == nil || !slices.ContainsFunc(m.Accounts, func(r index.Ref) bool { return r.Snap.Conn == t.Main.ID }) {
			return nil
		}
		return m
	}
	for _, r := range p.Rows {
		row := client.AccessRow{ID: r.Person.ID, Name: r.Person.Name, Email: r.Person.Email, Left: r.Left,
			Words: leftWords(ctx, r, main), Cells: []client.AccessCell{}}
		for i := range r.Cells {
			c := &r.Cells[i]
			if c.Outside && !q.Outside {
				continue
			}
			row.Cells = append(row.Cells, client.AccessCell{System: c.Snap.ConnName, Account: c.Key(), Login: cmp.Or(c.Account.Login, c.Account.Email),
				On: c.On, Admin: c.Admin, AdminBy: c.AdminBy, TwoStep: c.Account.TwoStep, LastSignIn: c.Account.LastSignIn,
				Outside: c.Outside, Left: c.Left, Fine: c.Fine})
		}
		if r.Left == access.LeftMissing {
			for _, id := range r.Person.Maybe {
				if m := inMain(id); m != nil {
					row.Maybe = append(row.Maybe, personItem(m))
				}
			}
		}
		v.Rows = append(v.Rows, row)
	}
	for _, r := range t.Fine() {
		for i := range r.Cells {
			if c := &r.Cells[i]; c.Fine {
				v.Fine = append(v.Fine, client.AccessFine{Account: c.Key(), System: c.Snap.ConnName, Person: r.Person.ID,
					Name: r.Person.Name, Words: leftWords(ctx, r, main)})
			}
		}
	}
	return v, nil
}

func (o *nodeOps) SetMainList(_ context.Context, system string) error {
	t, c, _, err := o.accessTable()
	if err != nil {
		return err
	}
	if t != nil && system == "" {
		return c.Store.SetMain("")
	}
	if t != nil {
		for _, s := range t.Systems {
			if s.Name == system {
				return c.Store.SetMain(s.ID)
			}
		}
	}
	return client.Problemf(http.StatusNotFound, "There is no list of people from %s.", system)
}

func (o *nodeOps) SetAccessFine(_ context.Context, edit client.AccessFineEdit) error {
	t, c, _, err := o.accessTable()
	if err != nil {
		return err
	}
	if t != nil && !edit.Fine {
		return c.Store.SetFine(edit.Account, "", false, time.Now().UTC())
	}
	if t != nil {
		for _, r := range t.Rows {
			for i := range r.Cells {
				if x := &r.Cells[i]; x.Left && x.Key() == edit.Account && r.Left == edit.Reason {
					return c.Store.SetFine(edit.Account, edit.Reason, true, time.Now().UTC())
				}
			}
		}
	}
	return client.Problemf(http.StatusNotFound, "This account is not in the list any more.")
}
