// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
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

// searcher is the searcher over what the person in ctx may see of every system, or nil with nothing indexed.
func (o *nodeOps) searcher(ctx context.Context) (*index.Searcher, *connector.Registry, error) {
	c, err := o.index()
	if err != nil || c == nil {
		return nil, nil, err
	}
	s, err := seenIndex(ctx, c, o.ruleSource(), o.allConns)
	if err != nil {
		return nil, nil, err
	}
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	return s, registry, err
}

// recent is searcher for somebody who is typing: while the change of a list is taken in, it is the
// searcher from before, and behind is true.
func (o *nodeOps) recent(ctx context.Context) (s *index.Searcher, registry *connector.Registry, behind bool, err error) {
	c, err := o.index()
	if err != nil || c == nil {
		return nil, nil, false, err
	}
	sees, err := seenKinds(ctx, o.ruleSource(), o.allConns)
	if err != nil {
		return nil, nil, false, err
	}
	if s, behind, err = c.Recent(sees); err != nil {
		return nil, nil, false, err
	}
	_, registry, err = nodeLocks(o.directory, o.locksFile, o.getenv)
	return s, registry, behind, err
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

// labelOf is kindLabel for things of kind that a list with the label label holds.
func labelOf(ctx context.Context, registry *connector.Registry, snap *index.Snapshot, kind, label string) string {
	if kind == index.KindPerson || kind == index.KindGroup || label == "" {
		return kindLabel(ctx, registry, snap, kind)
	}
	return moduleText(ctx, registry, snap, label)
}

// kindCounts are how many things of each kind the list of the system named system holds.
func kindCounts(ctx context.Context, registry *connector.Registry, s *index.Searcher, snap *index.Snapshot, system string) []client.KindCount {
	var out []client.KindCount
	words := findWords(ctx, registry)
	for _, k := range s.Kinds(system) {
		out = append(out, client.KindCount{Kind: k.Kind, Label: labelOf(ctx, registry, snap, k.Kind, k.Label), Count: k.Count,
			Query: s.KindQuery(words, k.Kind, k.Label, snap)})
	}
	return out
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

// webURL is raw when it is a web address, and "" otherwise: it comes from the system, so it may
// hold anything, and the Client makes it a link.
func webURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

// newIn says that a thing is not in snap's list yet, or nothing.
func newIn(snap *index.Snapshot, kind, entry, id string) []client.FindNew {
	made, ok := snap.New(kind, entry, id)
	if !ok {
		return nil
	}
	return []client.FindNew{{System: snap.ConnName, Made: made}}
}

func personItem(p *index.Person) client.FindItem {
	it := client.FindItem{Kind: index.KindPerson, ID: p.ID, Title: p.Name, Detail: p.Email, Systems: p.Systems()}
	for _, r := range p.Accounts {
		it.New = append(it.New, newIn(r.Snap, index.KindPerson, "", r.Account.ID)...)
	}
	return it
}

// foundPerson is a person as a search shows them.
func foundPerson(ctx context.Context, registry *connector.Registry, s *index.Searcher, p *index.Person) client.FindItem {
	it := personItem(p)
	it.About, it.Off, it.Seen = aboutPerson(ctx, registry, s, p), p.Off(), p.Seen()
	return it
}

func aboutPerson(ctx context.Context, registry *connector.Registry, s *index.Searcher, p *index.Person) []client.Fact {
	var out []client.Fact
	for _, f := range s.About(p) {
		out = append(out, client.Fact{Label: moduleText(ctx, registry, f.Snap, f.Label), Value: f.Text})
	}
	return out
}

func groupItem(snap *index.Snapshot, g *index.Group) client.FindItem {
	return client.FindItem{Kind: index.KindGroup, ID: g.ID, Ref: index.ThingRef(snap.Conn, index.KindGroup, g.ID),
		Title: cmp.Or(g.Name, g.ID), Detail: g.Email, URL: webURL(g.URL), System: snap.ConnName,
		New: newIn(snap, index.KindGroup, "", g.ID)}
}

func findItem(ctx context.Context, registry *connector.Registry, s *index.Searcher, h index.Hit) client.FindItem {
	var it client.FindItem
	switch {
	case h.Person != nil:
		it = foundPerson(ctx, registry, s, h.Person)
	case h.Group != nil:
		it = groupItem(h.Snap, h.Group)
	default:
		it = recordItem(ctx, registry, h.Snap, h.Record)
	}
	for _, f := range h.Differ {
		it.Facts = append(it.Facts, client.Fact{Label: moduleText(ctx, registry, f.Snap, f.Label), Value: f.Text})
	}
	return it
}

func recordItem(ctx context.Context, registry *connector.Registry, snap *index.Snapshot, r *index.Record) client.FindItem {
	it := client.FindItem{Kind: r.Kind, ID: r.ID, Ref: index.EntryRef(snap.Conn, r.Kind, r.Entry, r.ID), Title: cmp.Or(r.Title, r.ID),
		State: r.State, Open: r.Open, URL: webURL(r.URL), System: snap.ConnName, Updated: cmp.Or(r.Updated, r.Created),
		New: newIn(snap, r.Kind, r.Entry, r.ID)}
	if len(r.Facts) > 0 {
		it.Detail = moduleText(ctx, registry, snap, r.Facts[0].Label) + ": " + r.Facts[0].Value
	}
	return it
}

// filling says a system is listed for the first time, or is about to be.
func (o *nodeOps) filling() bool {
	c, err := o.index()
	if err != nil {
		return false
	}
	if c != nil {
		if all := c.Store.Statuses(); len(all) > 0 {
			for _, st := range all {
				if st.State == index.StateRefreshing && st.Last.IsZero() {
					return true
				}
			}
			return false
		}
	}
	conns, err := indexConns(o.directory, o.locksFile, o.getenv)()
	return err == nil && slices.ContainsFunc(conns, func(c index.Conn) bool { return c.Spec != nil && !c.Off })
}

// What a page of a person or a thing lists.
const (
	pageItems    = 5
	maxPageItems = 200
	pageNoticed  = 10
)

func (o *nodeOps) Person(ctx context.Context, id string, limit int, peek bool) (client.PersonView, error) {
	v, err := o.person(ctx, id, limit)
	if err == nil && !peek {
		o.noteOpened(ctx, index.Opened{ID: v.ID})
	}
	return v, err
}

func (o *nodeOps) person(ctx context.Context, id string, limit int) (client.PersonView, error) {
	s, registry, err := o.searcher(ctx)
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
			Email: a.Email, Login: a.Login, On: a.On(), Admin: a.AdminFlag(), Groups: s.People.AccountGroups(r),
			Roles: a.Roles, TwoStep: a.TwoStep, LastSignIn: a.LastSignIn, URL: webURL(a.URL), Facts: []client.Fact{}}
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
	v.Things = personThings(ctx, registry, s, p, limit)
	// Answers that can't be read join nobody, so there is nothing to take back.
	same, _ := o.joinedBy(p)
	v.Joined = len(same) > 0
	for _, m := range p.Maybe {
		if q := s.People.ByID[m]; q != nil {
			v.Maybe = append(v.Maybe, personItem(q))
		}
	}
	v.About, v.Namesakes = aboutPerson(ctx, registry, s, p), s.Namesakes(p)
	v.Noticed, err = o.noticed(ctx, time.Time{}, pageNoticed, func(_ index.Event, person string) bool { return person == p.ID })
	if err != nil {
		return client.PersonView{}, err
	}
	return v, nil
}

// personThings are the things that point at the person: by an address of theirs in any system,
// or by a login or id of their account in the thing's own system.
func personThings(ctx context.Context, registry *connector.Registry, s *index.Searcher, p *index.Person, limit int) []client.PersonThings {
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
	return pointing(ctx, registry, s.Snaps, limit, func(snap *index.Snapshot, l index.Link) bool {
		return l.Kind == index.KindPerson && slices.ContainsFunc(l.Values, func(v string) bool {
			v = strings.ToLower(strings.TrimSpace(v))
			return emails[v] || local[snap.Conn+"\x00"+v]
		})
	})
}

// pointing are the things with a link that match accepts, by system, kind and link, the newest
// first and at most limit of each.
func pointing(ctx context.Context, registry *connector.Registry, snaps []*index.Snapshot, limit int,
	match func(*index.Snapshot, index.Link) bool) []client.PersonThings {
	type key struct{ kind, link string }
	out := []client.PersonThings{}
	for _, snap := range snaps {
		found := map[key][]*index.Record{}
		var order []key
		for i := range snap.Records {
			r := &snap.Records[i]
			for _, l := range r.Links {
				if !match(snap, l) {
					continue
				}
				k := key{r.Kind, l.Label}
				if found[k] == nil {
					order = append(order, k)
				}
				if last := len(found[k]) - 1; last < 0 || found[k][last] != r {
					found[k] = append(found[k], r)
				}
			}
		}
		for _, k := range order {
			rs := found[k]
			g := client.PersonThings{System: snap.ConnName, Kind: k.kind, Label: kindLabel(ctx, registry, snap, k.kind),
				Link: moduleText(ctx, registry, snap, k.link), Count: len(rs), Items: []client.FindItem{}}
			for _, r := range rs {
				if r.Open != nil && *r.Open {
					g.Open++
				}
			}
			slices.SortStableFunc(rs, func(a, b *index.Record) int {
				return cmp.Or(b.Updated, b.Created).Compare(cmp.Or(a.Updated, a.Created))
			})
			for _, r := range rs[:min(len(rs), pageLimit(limit))] {
				g.Items = append(g.Items, recordItem(ctx, registry, snap, r))
			}
			out = append(out, g)
		}
	}
	return out
}

func pageLimit(limit int) int { return min(cmp.Or(limit, pageItems), maxPageItems) }

func (o *nodeOps) Thing(ctx context.Context, ref string, limit int, peek bool) (client.ThingView, error) {
	v, err := o.thing(ctx, ref, limit)
	if err == nil && !peek {
		o.noteOpened(ctx, index.Opened{Ref: ref})
	}
	return v, err
}

func (o *nodeOps) thing(ctx context.Context, ref string, limit int) (client.ThingView, error) {
	s, registry, err := o.searcher(ctx)
	if err != nil {
		return client.ThingView{}, err
	}
	var snap *index.Snapshot
	var g *index.Group
	var r *index.Record
	if s != nil {
		snap, g, r = s.Thing(ref)
	}
	if snap == nil {
		return client.ThingView{}, client.Problemf(http.StatusNotFound, "This is not in the list any more.")
	}
	v := client.ThingView{Ref: ref, System: snap.ConnName, Connector: snap.Connector, Facts: []client.Fact{}, Links: []client.ThingLink{}}
	var facts []index.Fact
	linked := map[string]bool{}
	if g != nil {
		v.Kind, v.ID, v.Title, v.Detail, v.URL = index.KindGroup, g.ID, cmp.Or(g.Name, g.ID), g.Email, webURL(g.URL)
		facts = g.Facts
		if l := memberLink(ctx, s, snap, g, limit); len(l.Items)+len(l.Values) > 0 {
			v.Links = append(v.Links, l)
		}
	} else {
		v.Kind, v.ID, v.Title, v.State, v.Open, v.URL = r.Kind, r.ID, cmp.Or(r.Title, r.ID), r.State, r.Open, webURL(r.URL)
		v.Created, v.Updated = r.Created, r.Updated
		facts = r.Facts
		for _, l := range r.Links {
			tl := thingLink(ctx, registry, s, snap, l, limit)
			if len(tl.Items) > 0 {
				linked[l.Label] = true
			}
			if len(tl.Items)+len(tl.Values) > 0 {
				v.Links = append(v.Links, tl)
			}
		}
	}
	v.Label = kindLabel(ctx, registry, snap, v.Kind)
	if r != nil && r.Entry != "" {
		v.Label = moduleText(ctx, registry, snap, snap.EntryLabel(r.Kind, r.Entry))
	}
	for _, f := range facts {
		if !linked[f.Label] {
			v.Facts = append(v.Facts, client.Fact{Label: moduleText(ctx, registry, snap, f.Label), Value: f.Value})
		}
	}
	v.Things = pointing(ctx, registry, []*index.Snapshot{snap}, limit, func(_ *index.Snapshot, l index.Link) bool {
		return l.Kind == v.Kind && slices.ContainsFunc(l.Values, func(x string) bool { return strings.TrimSpace(x) == v.ID })
	})
	v.Noticed, err = o.noticed(ctx, time.Time{}, pageNoticed, func(e index.Event, _ string) bool {
		return e.Conn == snap.Conn && e.Item.Kind == v.Kind && e.Item.ID == v.ID
	})
	return v, err
}

// thingLink is where one of a thing's links leads. Of the values that are nothing in the list,
// only email addresses are kept: a number would tell nobody anything.
func thingLink(ctx context.Context, registry *connector.Registry, s *index.Searcher, snap *index.Snapshot, l index.Link, limit int) client.ThingLink {
	var items []client.FindItem
	var values []string
	for i, value := range l.Values {
		if slices.Contains(l.Values[:i], value) {
			continue
		}
		value = strings.TrimSpace(value)
		if l.Kind == index.KindPerson {
			if p := s.PersonFor(snap, value); p != nil {
				if !slices.ContainsFunc(items, func(it client.FindItem) bool { return it.ID == p.ID }) {
					items = append(items, personItem(p))
				}
				continue
			}
		} else if _, g, r := s.Thing(cmp.Or(s.ThingByID(snap.Conn, l.Kind, value),
			index.ThingRef(snap.Conn, l.Kind, value))); g != nil {
			items = append(items, groupItem(snap, g))
			continue
		} else if r != nil {
			items = append(items, recordItem(ctx, registry, snap, r))
			continue
		}
		if strings.Contains(value, "@") {
			values = append(values, value)
		}
	}
	return cutLink(moduleText(ctx, registry, snap, l.Label), items, values, limit)
}

// memberLink is the group's members: those the group lists, and those whose account lists it.
func memberLink(ctx context.Context, s *index.Searcher, snap *index.Snapshot, g *index.Group, limit int) client.ThingLink {
	var items []client.FindItem
	var values []string
	seen := map[*index.Person]bool{}
	add := func(p *index.Person) {
		if !seen[p] {
			seen[p] = true
			items = append(items, personItem(p))
		}
	}
	for _, m := range g.Members {
		if p := s.PersonFor(snap, m); p != nil {
			add(p)
		} else if strings.Contains(m, "@") {
			values = append(values, strings.TrimSpace(m))
		}
	}
	name := cmp.Or(g.Name, g.Email, g.ID)
	for i := range snap.Accounts {
		a := &snap.Accounts[i]
		if slices.Contains(a.Groups, name) {
			if p := s.People.Of(snap.Conn, a.ID); p != nil {
				add(p)
			}
		}
	}
	slices.SortStableFunc(items, func(a, b client.FindItem) int { return cmp.Compare(index.Fold(a.Title), index.Fold(b.Title)) })
	return cutLink(i18n.Tc(ctx, "Members"), items, values, limit)
}

// cutLink keeps at most limit entries of a link and counts the others.
func cutLink(label string, items []client.FindItem, values []string, limit int) client.ThingLink {
	n := pageLimit(limit)
	l := client.ThingLink{Label: label, Items: []client.FindItem{}, Values: []string{}}
	l.Items = append(l.Items, items[:min(len(items), n)]...)
	l.Values = append(l.Values, values[:min(len(values), n-len(l.Items))]...)
	l.More = len(items) + len(values) - len(l.Items) - len(l.Values)
	return l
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
	s, _, err := o.searcher(ctx)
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
	s, _, err = o.searcher(ctx)
	if err != nil {
		return client.PersonView{}, err
	}
	return o.person(ctx, s.People.Of(first.Snap.Conn, first.Account.ID).ID, 0)
}

// joinedBy are the saved answers that two of the person's accounts are one person's.
func (o *nodeOps) joinedBy(p *index.Person) ([]index.Decision, error) {
	c, err := o.index()
	if err != nil || c == nil {
		return nil, err
	}
	all, err := c.Store.Decisions()
	if err != nil {
		return nil, err
	}
	theirs := map[string]bool{}
	for _, r := range p.Accounts {
		theirs[r.Key()] = true
	}
	var out []index.Decision
	for _, d := range all {
		if d.Same && theirs[d.A] && theirs[d.B] {
			out = append(out, d)
		}
	}
	return out, nil
}

func (o *nodeOps) SplitPerson(ctx context.Context, id string) (client.PersonView, error) {
	s, _, err := o.searcher(ctx)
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
	same, err := o.joinedBy(p)
	if err != nil {
		return client.PersonView{}, err
	}
	c, err := o.index()
	if err != nil {
		return client.PersonView{}, err
	}
	for _, d := range same {
		if err := c.Store.Decide(index.Decision{A: d.A, B: d.B, At: time.Now().UTC()}); err != nil {
			return client.PersonView{}, err
		}
	}
	first := p.Accounts[0]
	if s, _, err = o.searcher(ctx); err != nil {
		return client.PersonView{}, err
	}
	return o.person(ctx, s.People.Of(first.Snap.Conn, first.Account.ID).ID, 0)
}

func (o *nodeOps) IndexStatus(ctx context.Context) (client.IndexView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.IndexView{}, err
	}
	conns, err := o.seenConns(ctx)
	if err != nil {
		return client.IndexView{}, err
	}
	all := map[string]index.Status{}
	var searcher *index.Searcher
	var registry *connector.Registry
	if c, err := o.index(); err == nil && c != nil {
		all = c.Store.Statuses()
		searcher, registry, _ = o.searcher(ctx)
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
		sys := client.IndexSystem{System: c.Name, Connector: c.Connector, State: state, Words: indexWords(ctx, state, st, c.Limit),
			People: st.People, Groups: st.Groups, Things: st.Records, Fetched: st.Fetched,
			Limit: cmp.Or(c.Limit, index.DefaultLimit), Partial: st.Partial && st.Limit == c.Limit, Last: st.Last, Error: st.Error}
		if searcher != nil {
			snap := snapOf(searcher, c.ID)
			sys.Kinds = kindCounts(ctx, registry, searcher, snap, c.Name)
			if o.rulesInForce() != nil { // only what the person may see is counted
				sys.People, sys.Groups, sys.Things = 0, 0, 0
				for _, k := range sys.Kinds {
					switch k.Kind {
					case index.KindPerson:
						sys.People += k.Count
					case index.KindGroup:
						sys.Groups += k.Count
					default:
						sys.Things += k.Count
					}
				}
			}
		}
		var snap *index.Snapshot
		if searcher != nil {
			snap = snapOf(searcher, c.ID)
		}
		for _, u := range st.Unread {
			label := moduleText(ctx, registry, snap, u.Label)
			if u.Code == "not_found" {
				sys.Notes = append(sys.Notes, i18n.Tc(ctx, "The system has no %s.", label))
			} else {
				sys.Notes = append(sys.Notes, i18n.Tc(ctx, "incentru may not read %s in this system.", label))
			}
		}
		if c.Spec != nil && !c.Off {
			for _, l := range st.Lists {
				if !l.Short {
					continue
				}
				sys.Short = true
				note := i18n.Tc(ctx, "%s gave only %d under %s, and has more. The others can't be found here.", c.Name, l.Given, moduleText(ctx, registry, snap, l.Label))
				if c.Connector == "ldap" {
					note += " " + i18n.Tc(ctx, "Ask whoever manages the directory to let the account incentru signs in with read more entries at once. In OpenLDAP that is the size limit (olcSizeLimit, or olcLimits for one account).")
				}
				sys.Notes = append(sys.Notes, note)
			}
			for i := range c.Spec.Kinds {
				k := &c.Spec.Kinds[i]
				l := client.IndexList{Kind: k.Kind, Label: moduleText(ctx, registry, snap, k.Label)}
				if s := st.List(k); s != nil {
					l.Last = s.Read
				}
				if l.Last.IsZero() && slices.ContainsFunc(st.Unread, func(u index.UnreadKind) bool { return u.Kind == k.Kind && u.Label == k.Label }) {
					continue // a note says that incentru may not read it
				}
				if k.Interval() > 0 {
					l.EveryMinutes = int(index.ListEvery(k, time.Duration(v.EveryMinutes)*time.Minute) / time.Minute)
				}
				sys.Lists = append(sys.Lists, l)
			}
		}
		v.Systems = append(v.Systems, sys)
	}
	return v, nil
}

// indexWords says where a system's list stands. limit is the connection's limit as it is set now.
func indexWords(ctx context.Context, state string, st index.Status, limit int) string {
	switch state {
	case index.StateIdle:
		switch {
		case st.Limit != limit:
			return i18n.Tc(ctx, "The limit was changed: incentru looks through the system again.")
		case st.Partial:
			return i18n.Tc(ctx, "Up to date, up to the limit of things kept from this system.")
		case slices.ContainsFunc(st.Lists, func(l index.ListStatus) bool { return l.Short }):
			return i18n.Tc(ctx, "Up to date, but the system gave only a part of its list.")
		}
		return i18n.Tc(ctx, "Up to date.")
	case index.StateRefreshing:
		if st.Fetched > 0 {
			return i18n.Nc(ctx, st.Fetched, "Looking through the system: %d thing so far.", "Looking through the system: %d things so far.", st.Fetched)
		}
		return i18n.Tc(ctx, "Looking through the system.")
	case index.StateFailed:
		if kind := classifyFailure(0, st.Error); kind != "failed" {
			return problemSentence(ctx, kind)
		}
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
	return o.noticed(ctx, since, 0, func(_ index.Event, whose string) bool { return person == "" || whose == person })
}

// noticed are the newest changes since since that match accepts, at most limit of them unless it
// is 0. match gets the id of the person whose account changed, or "".
func (o *nodeOps) noticed(ctx context.Context, since time.Time, limit int, match func(e index.Event, person string) bool) ([]client.Noticed, error) {
	out := []client.Noticed{}
	c, err := o.index()
	if err != nil || c == nil {
		return out, err
	}
	s, registry, err := o.searcher(ctx)
	if err != nil {
		return out, err
	}
	events := c.Store.Events(since)
	for i := len(events) - 1; i >= 0 && (limit == 0 || len(out) < limit); i-- {
		e := events[i]
		n := client.Noticed{ID: e.ID, Time: e.Time, System: e.ConnName, Kind: e.Kind, ItemKind: e.Item.Kind,
			ItemID: e.Item.ID, ItemTitle: e.Item.Title, Fact: e.Fact, Before: e.Before, After: e.After,
			Added: e.Added, Removed: e.Removed}
		var snap *index.Snapshot
		if s != nil {
			snap = snapOf(s, e.Conn)
			if o.rulesInForce() != nil && (snap == nil || !snap.Shows(e.Item.Kind, e.Item.Entry, len(e.Added)+len(e.Removed) > 0)) {
				continue
			}
			if e.Item.Kind == index.KindPerson {
				if p := s.People.Of(e.Conn, e.Item.ID); p != nil {
					n.Person = p.ID
				}
			}
		}
		if n.Person == "" && e.Item.Kind != index.KindPerson && e.Kind != index.Removed {
			n.Ref = index.EntryRef(e.Conn, e.Item.Kind, e.Item.Entry, e.Item.ID)
		}
		if !match(e, n.Person) {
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
