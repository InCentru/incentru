// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

// indexRefreshTime bounds a refresh the Client starts.
const indexRefreshTime = 30 * time.Minute

// index returns the index's cache, or nil when nothing was ever indexed on this machine.
func (o *nodeOps) index() (*index.Cache, error) {
	o.indexMu.Lock()
	defer o.indexMu.Unlock()
	if o.indexCache != nil {
		return o.indexCache, nil
	}
	store, err := local.Open(o.directory)
	if err != nil || !store.HasKey() {
		return nil, err
	}
	st, err := openIndex(o.directory)
	if err != nil {
		return nil, err
	}
	o.indexCache = &index.Cache{Store: st}
	return o.indexCache, nil
}

// searcher is the searcher over every system, or nil with nothing indexed.
func (o *nodeOps) searcher() (*index.Searcher, *connector.Registry, error) {
	c, err := o.index()
	if err != nil || c == nil {
		return nil, nil, err
	}
	s, err := c.Searcher(nil)
	if err != nil {
		return nil, nil, err
	}
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	return s, registry, err
}

// kindLabel is what people call the things of kind in snap's system, in the Client's language.
func kindLabel(ctx context.Context, registry *connector.Registry, snap *index.Snapshot, kind string) string {
	switch kind {
	case index.KindPerson:
		return i18n.Tc(ctx, "People")
	case index.KindGroup:
		return i18n.Tc(ctx, "Groups")
	}
	label := kind
	if snap != nil {
		label = cmp.Or(snap.Labels[kind], kind)
	}
	return moduleText(ctx, registry, snap, label)
}

// moduleText translates a text the connector's module wrote, such as a fact's label.
func moduleText(ctx context.Context, registry *connector.Registry, snap *index.Snapshot, text string) string {
	if registry != nil && snap != nil {
		if m := registry.Module(snap.Connector); m != nil {
			if t := m.T(i18n.From(ctx), text); t != text {
				return t
			}
		}
	}
	return i18n.Tc(ctx, text)
}

func findItem(ctx context.Context, registry *connector.Registry, h index.Hit) client.FindItem {
	switch {
	case h.Person != nil:
		p := h.Person
		return client.FindItem{Kind: index.KindPerson, ID: p.ID, Title: p.Name, Detail: p.Email, Systems: p.Systems()}
	case h.Group != nil:
		g := h.Group
		return client.FindItem{Kind: index.KindGroup, ID: g.ID, Title: cmp.Or(g.Name, g.ID), Detail: g.Email,
			URL: g.URL, System: h.Snap.ConnName}
	}
	return recordItem(ctx, registry, h.Snap, h.Record)
}

func recordItem(ctx context.Context, registry *connector.Registry, snap *index.Snapshot, r *index.Record) client.FindItem {
	it := client.FindItem{Kind: r.Kind, ID: r.ID, Title: cmp.Or(r.Title, r.ID), State: r.State, Open: r.Open, URL: r.URL,
		System: snap.ConnName, Updated: cmp.Or(r.Updated, r.Created)}
	if len(r.Facts) > 0 {
		it.Detail = moduleText(ctx, registry, snap, r.Facts[0].Label) + ": " + r.Facts[0].Value
	}
	return it
}

func (o *nodeOps) Find(ctx context.Context, q string, kinds []string, limit int) (client.FindResult, error) {
	res := client.FindResult{Groups: []client.FindGroup{}}
	if c, err := o.index(); err == nil && c != nil {
		for _, st := range c.Store.Statuses() {
			if st.State == index.StateRefreshing && st.Last.IsZero() {
				res.Filling = true
			}
		}
	}
	if strings.TrimSpace(q) == "" {
		return res, nil
	}
	s, registry, err := o.searcher()
	if err != nil || s == nil {
		return res, err
	}
	for _, g := range s.Search(q, index.Options{Kinds: kinds, Limit: min(cmp.Or(limit, 10), 50)}) {
		fg := client.FindGroup{Kind: g.Kind, Label: kindLabel(ctx, registry, g.Hits[0].Snap, g.Kind), More: g.More,
			Items: []client.FindItem{}}
		for _, h := range g.Hits {
			fg.Items = append(fg.Items, findItem(ctx, registry, h))
		}
		res.Groups = append(res.Groups, fg)
	}
	return res, nil
}

func (o *nodeOps) Person(ctx context.Context, id string) (client.PersonView, error) {
	s, registry, err := o.searcher()
	if err != nil {
		return client.PersonView{}, err
	}
	var p *index.Person
	if s != nil {
		p = s.People.ByID[id]
	}
	if p == nil {
		return client.PersonView{}, client.Problemf(http.StatusNotFound, "This person is not in the list any more.")
	}
	v := client.PersonView{ID: p.ID, Name: p.Name, Email: p.Email, Accounts: []client.PersonAccount{},
		Things: []client.PersonThings{}, Maybe: []client.FindItem{}, Noticed: []client.Noticed{}}
	for _, r := range p.Accounts {
		a := r.Account
		pa := client.PersonAccount{System: r.Snap.ConnName, Connector: r.Snap.Connector, ID: a.ID, Name: a.Name,
			Email: a.Email, Login: a.Login, On: !a.Off, Admin: a.Admin, Groups: s.People.AccountGroups(r),
			Roles: a.Roles, TwoStep: a.TwoStep, LastSignIn: a.LastSignIn, URL: a.URL, Facts: []client.Fact{}}
		if pa.Groups == nil {
			pa.Groups = []string{}
		}
		if pa.Roles == nil {
			pa.Roles = []string{}
		}
		for _, f := range a.Facts {
			pa.Facts = append(pa.Facts, client.Fact{Label: moduleText(ctx, registry, r.Snap, f.Label), Value: f.Value})
		}
		v.Accounts = append(v.Accounts, pa)
	}
	v.Things = personThings(ctx, registry, s, p)
	for _, m := range p.Maybe {
		if q := s.People.ByID[m]; q != nil {
			v.Maybe = append(v.Maybe, client.FindItem{Kind: index.KindPerson, ID: q.ID, Title: q.Name, Detail: q.Email,
				Systems: q.Systems()})
		}
	}
	if v.Noticed, err = o.Noticed(ctx, time.Time{}, p.ID); err != nil {
		return client.PersonView{}, err
	}
	return v, nil
}

// personThings are the things that point at the person: by an address of theirs in any system,
// or by a login or id of their account in the thing's own system.
func personThings(ctx context.Context, registry *connector.Registry, s *index.Searcher, p *index.Person) []client.PersonThings {
	emails := map[string]bool{}
	local := map[string]bool{} // conn + "\x00" + lower-case login or id
	for _, r := range p.Accounts {
		for _, e := range r.Account.AllEmails() {
			emails[e] = true
		}
		for _, k := range []string{r.Account.Login, r.Account.ID} {
			if k != "" {
				local[r.Snap.Conn+"\x00"+strings.ToLower(k)] = true
			}
		}
	}
	type key struct{ conn, kind, link string }
	groups := map[key]*client.PersonThings{}
	var order []key
	items := map[key][]*index.Record{}
	for _, snap := range s.Snaps {
		for i := range snap.Records {
			r := &snap.Records[i]
			for _, l := range r.Links {
				if l.Kind != index.KindPerson || !slices.ContainsFunc(l.Values, func(v string) bool {
					v = strings.ToLower(strings.TrimSpace(v))
					return emails[v] || local[snap.Conn+"\x00"+v]
				}) {
					continue
				}
				k := key{snap.Conn, r.Kind, l.Label}
				g := groups[k]
				if g == nil {
					g = &client.PersonThings{System: snap.ConnName, Kind: r.Kind, Label: kindLabel(ctx, registry, snap, r.Kind),
						Link: moduleText(ctx, registry, snap, l.Label), Items: []client.FindItem{}}
					groups[k] = g
					order = append(order, k)
				}
				g.Count++
				if r.Open != nil && *r.Open {
					g.Open++
				}
				items[k] = append(items[k], r)
			}
		}
	}
	var out []client.PersonThings
	for _, k := range order {
		g := groups[k]
		rs := items[k]
		slices.SortStableFunc(rs, func(a, b *index.Record) int {
			return cmp.Or(b.Updated, b.Created).Compare(cmp.Or(a.Updated, a.Created))
		})
		snap := snapOf(s, k.conn)
		for _, r := range rs[:min(len(rs), 5)] {
			g.Items = append(g.Items, recordItem(ctx, registry, snap, r))
		}
		out = append(out, *g)
	}
	if out == nil {
		out = []client.PersonThings{}
	}
	return out
}

func snapOf(s *index.Searcher, conn string) *index.Snapshot {
	for _, sn := range s.Snaps {
		if sn.Conn == conn {
			return sn
		}
	}
	return nil
}

func (o *nodeOps) SamePerson(ctx context.Context, id, other string, same bool) (client.PersonView, error) {
	s, _, err := o.searcher()
	if err != nil {
		return client.PersonView{}, err
	}
	var a, b *index.Person
	if s != nil {
		a, b = s.People.ByID[id], s.People.ByID[other]
	}
	if a == nil || b == nil || a == b {
		return client.PersonView{}, client.Problemf(http.StatusNotFound, "This person is not in the list any more.")
	}
	first := a.Accounts[0]
	c, _ := o.index()
	if err := c.Store.Decide(index.Decision{A: first.Key(), B: b.Accounts[0].Key(), Same: same, At: time.Now().UTC()}); err != nil {
		return client.PersonView{}, err
	}
	s, _, err = o.searcher()
	if err != nil {
		return client.PersonView{}, err
	}
	return o.Person(ctx, s.People.Of(first.Snap.Conn, first.Account.ID).ID)
}

func (o *nodeOps) IndexStatus(ctx context.Context) (client.IndexView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.IndexView{}, err
	}
	conns, err := indexConns(o.directory, o.locksFile, o.getenv)()
	if err != nil {
		return client.IndexView{}, err
	}
	all := map[string]index.Status{}
	if c, err := o.index(); err == nil && c != nil {
		all = c.Store.Statuses()
	}
	v := client.IndexView{Systems: []client.IndexSystem{},
		EveryMinutes: cmp.Or(data.Settings.IndexEveryMinutes, int(index.DefaultEvery/time.Minute))}
	for _, c := range conns {
		st, seen := all[c.ID]
		state := st.State
		switch {
		case c.Off:
			state = index.StateOff
		case c.Spec == nil:
			state = index.StateUnsupported
		case !seen:
			state = "waiting"
		}
		sys := client.IndexSystem{System: c.Name, Connector: c.Connector, State: state, Words: indexWords(ctx, state, st),
			People: st.People, Groups: st.Groups, Things: st.Records, Fetched: st.Fetched,
			Limit: cmp.Or(c.Limit, index.DefaultLimit), Partial: st.Partial, Last: st.Last, Error: st.Error}
		v.Systems = append(v.Systems, sys)
	}
	return v, nil
}

func indexWords(ctx context.Context, state string, st index.Status) string {
	switch state {
	case index.StateIdle:
		if st.Partial {
			return i18n.Tc(ctx, "Up to date, up to the limit of things kept from this system.")
		}
		return i18n.Tc(ctx, "Up to date.")
	case index.StateRefreshing:
		if st.Fetched > 0 {
			return i18n.Nc(ctx, st.Fetched, "Looking through the system: %d thing so far.", "Looking through the system: %d things so far.", st.Fetched)
		}
		return i18n.Tc(ctx, "Looking through the system.")
	case index.StateFailed:
		return i18n.Tc(ctx, "The system could not be looked through. incentru will try again.")
	case index.StateOff:
		return i18n.Tc(ctx, "Turned off: nothing is kept from this system.")
	case index.StateUnsupported:
		return i18n.Tc(ctx, "incentru cannot list what is in this kind of system yet.")
	}
	return i18n.Tc(ctx, "Not looked through yet.")
}

func (o *nodeOps) RefreshIndex(ctx context.Context, system string) (client.IndexView, error) {
	if system != "" {
		if _, data, err := o.open(); err != nil {
			return client.IndexView{}, err
		} else if data.Find(system) < 0 {
			return client.IndexView{}, client.Problemf(http.StatusNotFound, "There is no system called %q.", system)
		}
	}
	r, err := newRefresher(o.directory, o.locksFile, o.getenv, o.log)
	if err != nil {
		return client.IndexView{}, err
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), indexRefreshTime)
		defer cancel()
		if err := r.Refresh(ctx, system); err != nil && o.log != nil {
			o.log.Debug("the index was not refreshed", "error", err)
		}
	}()
	return o.IndexStatus(ctx)
}

func (o *nodeOps) SetIndex(ctx context.Context, system string, edit client.IndexEdit) (client.IndexView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.IndexView{}, err
	}
	i := data.Find(system)
	if i < 0 {
		return client.IndexView{}, client.Problemf(http.StatusNotFound, "There is no system called %q.", system)
	}
	c := &data.Connections[i]
	if c.Index == nil {
		c.Index = &local.IndexSettings{}
	}
	if edit.Limit != nil {
		if *edit.Limit < 0 || *edit.Limit > 1_000_000 {
			return client.IndexView{}, client.Problemf(http.StatusBadRequest, "Choose a limit from 0 to 1,000,000; 0 keeps the usual one.")
		}
		c.Index.Limit = *edit.Limit
	}
	if edit.Off != nil {
		c.Index.Off = *edit.Off
	}
	if err := store.Save(data); err != nil {
		return client.IndexView{}, err
	}
	if c.Index.Off {
		if ic, err := o.index(); err == nil && ic != nil {
			_ = ic.Store.Remove(c.ID)
		}
	}
	return o.IndexStatus(ctx)
}

func (o *nodeOps) Noticed(ctx context.Context, since time.Time, person string) ([]client.Noticed, error) {
	out := []client.Noticed{}
	c, err := o.index()
	if err != nil || c == nil {
		return out, err
	}
	s, registry, err := o.searcher()
	if err != nil {
		return out, err
	}
	events := c.Store.Events(since)
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		n := client.Noticed{ID: e.ID, Time: e.Time, System: e.ConnName, Kind: e.Kind, ItemKind: e.Item.Kind,
			ItemID: e.Item.ID, ItemTitle: e.Item.Title, Fact: e.Fact, Before: e.Before, After: e.After,
			Added: e.Added, Removed: e.Removed}
		var snap *index.Snapshot
		if s != nil {
			snap = snapOf(s, e.Conn)
			if e.Item.Kind == index.KindPerson {
				if p := s.People.Of(e.Conn, e.Item.ID); p != nil {
					n.Person = p.ID
				}
			}
		}
		if person != "" && n.Person != person {
			continue
		}
		if n.Fact != "" {
			n.Fact = moduleText(ctx, registry, snap, n.Fact)
		}
		n.Words = noticedWords(ctx, n)
		out = append(out, n)
	}
	return out, nil
}

// noticedWords says what happened in one sentence.
func noticedWords(ctx context.Context, n client.Noticed) string {
	what := cmp.Or(n.ItemTitle, n.ItemID)
	switch n.Kind {
	case index.Added:
		return i18n.Tc(ctx, "%s was added in %s.", what, n.System)
	case index.Removed:
		return i18n.Tc(ctx, "%s was removed from %s.", what, n.System)
	case index.TurnedOff:
		return i18n.Tc(ctx, "The account of %s in %s was turned off.", what, n.System)
	case index.TurnedOn:
		return i18n.Tc(ctx, "The account of %s in %s was turned on.", what, n.System)
	case index.AdminGiven:
		return i18n.Tc(ctx, "%s was made an administrator in %s.", what, n.System)
	case index.AdminTaken:
		return i18n.Tc(ctx, "%s is no longer an administrator in %s.", what, n.System)
	case index.GroupsChanged:
		return i18n.Tc(ctx, "The groups of %s in %s changed.", what, n.System)
	case index.RolesChanged:
		return i18n.Tc(ctx, "The roles of %s in %s changed.", what, n.System)
	case index.StateChanged:
		return i18n.Tc(ctx, "%s in %s went from %q to %q.", what, n.System, n.Before, n.After)
	case index.FactChanged:
		switch {
		case n.Before == "":
			return i18n.Tc(ctx, "%s of %s in %s is now %q.", n.Fact, what, n.System, n.After)
		case n.After == "":
			return i18n.Tc(ctx, "%s of %s in %s was cleared.", n.Fact, what, n.System)
		}
		return i18n.Tc(ctx, "%s of %s in %s went from %q to %q.", n.Fact, what, n.System, n.Before, n.After)
	}
	return i18n.Tc(ctx, "Something changed in %s.", n.System)
}
