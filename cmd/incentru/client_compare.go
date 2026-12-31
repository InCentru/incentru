// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/tasks"
)

// compared is a comparison with what it was made of.
type compared struct {
	*index.Comparison
	*index.Comparer
	registry *connector.Registry
	store    *index.Store
}

// comparer is what compares the systems the person in ctx may see.
func (o *nodeOps) comparer(ctx context.Context) (*compared, error) {
	s, registry, err := o.searcher(ctx)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, client.Problemf(http.StatusNotFound, "This is not in the list any more.")
	}
	c, err := o.index()
	if err != nil {
		return nil, err
	}
	store, err := local.Open(o.directory)
	if err != nil {
		return nil, err
	}
	data, err := store.Load()
	if err != nil {
		return nil, err
	}
	pairs, err := c.Store.Pairs()
	if err != nil {
		return nil, err
	}
	return &compared{registry: registry, store: c.Store,
		Comparer: &index.Comparer{Searcher: s, Pairs: pairs, Module: tasks.SnapModules(registry, data.Connections)}}, nil
}

// compare compares what the systems the person in ctx may see say of about.
func (o *nodeOps) compare(ctx context.Context, about client.ComparedOf) (*compared, error) {
	out, err := o.comparer(ctx)
	if err != nil {
		return nil, err
	}
	if about.Person != "" {
		p := out.Searcher.People.ByID[about.Person]
		if p == nil {
			return nil, client.Problemf(http.StatusNotFound, "This person is not in the list any more.")
		}
		out.Comparison = out.Person(p)
		return out, nil
	}
	snap, g, r := out.Searcher.Thing(about.Thing)
	if snap == nil {
		return nil, client.Problemf(http.StatusNotFound, "This is not in the list any more.")
	}
	out.Comparison = out.Thing(snap, g, r)
	return out, nil
}

func (o *nodeOps) Compare(ctx context.Context, about client.ComparedOf) (client.CompareView, error) {
	c, err := o.compare(ctx, about)
	if err != nil {
		return client.CompareView{}, err
	}
	v := c.view(ctx)
	if engine, err := o.taskEngine(); err == nil {
		c.canChange(ctx, engine, &v)
	}
	return v, nil
}

// canChange puts on the view what incentru can change in each system, and what else writes it.
func (c *compared) canChange(ctx context.Context, engine *tasks.Engine, v *client.CompareView) {
	d, err := engine.Def(ctx, tasks.UpToDate)
	if err != nil {
		return
	}
	writers := engine.Writers(ctx, "")
	said := func(ms []i18n.Msg, side index.Side) (out []string) {
		for _, m := range ms {
			out = append(out, m.In(i18n.From(ctx), func(s string) string { return moduleText(ctx, c.registry, side.Snap, s) }))
		}
		return out
	}
	for i := range v.Lines {
		l := &c.Lines[i]
		for j := range l.Values {
			x, side, value := l.Values[j], c.Sides[l.Values[j].Side], &v.Lines[i].Values[j]
			k := slices.IndexFunc(d.Parts, func(p tasks.Part) bool { return p.Conn.ID == side.Snap.Conn })
			if k < 0 {
				continue
			}
			value.Can = tasks.CanMatch(d.Parts[k].Conn, l, &x)
			if l.State == index.LineSame {
				continue
			}
			if !l.IsGroup() {
				value.Writers = said(writers.Detail(side.Snap.Conn, side.ID(), tasks.DetailLabel(l, &x)), side)
			} else if x.Group != nil {
				value.Writers = said(writers.Group(side.Snap.Conn, side.ID(), x.Group.ID), side)
			}
			if value.Can {
				v.Task = tasks.UpToDate
			}
		}
	}
}

// comparedLabel is what people call a standard detail, or "".
func comparedLabel(ctx context.Context, detail string) string {
	switch detail {
	case index.DetailName:
		return i18n.Tc(ctx, "Name")
	case index.DetailEmail:
		return i18n.Tc(ctx, "Email")
	case index.DetailLogin:
		return i18n.Tc(ctx, "Login")
	}
	return ""
}

func (c *compared) view(ctx context.Context) client.CompareView {
	v := client.CompareView{Kind: c.Kind, Several: c.Several(), Systems: []client.ComparedSystem{}, Lines: []client.ComparedLine{},
		Alone: []client.ComparedValue{}, Said: []client.SaidPair{}}
	statuses := c.store.Statuses()
	for _, st := range c.Systems {
		s := client.ComparedSystem{System: st.Snap.ConnName, Connector: st.Snap.Connector, Found: st.Found, ReadAt: st.Snap.At}
		entry := ""
		if st.Side >= 0 {
			side := c.Sides[st.Side]
			s.Reading = readingAgain(st.Snap.Conn, st.Snap.At)
			s.Side, s.Title, s.Updated, s.URL = side.Ref(), side.Title(), side.Updated(), sideURL(side)
			if side.Account != nil {
				s.On = side.Account.On()
			}
			if from := side.Kept().SyncedFrom; from != nil {
				s.SyncedFrom = *from
			}
			if side.Record != nil {
				entry = side.Record.Entry
			}
		}
		if k := index.IndexEntry(c.Module(st.Snap), c.Kind, entry); k != nil {
			status := statuses[st.Snap.Conn]
			if l := status.List(k); l != nil && !l.Read.IsZero() {
				s.ReadAt = l.Read
			}
		}
		v.Systems = append(v.Systems, s)
	}
	for i := range c.Lines {
		l := &c.Lines[i]
		first := c.Sides[l.Values[0].Side].Snap
		label := comparedLabel(ctx, l.Detail)
		if label == "" && !l.IsGroup() {
			label = moduleText(ctx, c.registry, first, l.Label)
		}
		line := client.ComparedLine{Detail: l.Detail, Label: cmp.Or(label, l.Label), Group: l.IsGroup(), State: l.State}
		for _, x := range l.Values {
			line.Values = append(line.Values, c.value(ctx, x))
		}
		v.Lines = append(v.Lines, line)
	}
	for _, x := range c.Alone {
		v.Alone = append(v.Alone, c.value(ctx, x))
	}
	for _, p := range c.Said(c.Comparison) {
		v.Said = append(v.Said, client.SaidPair{ID: p.ID(), Text: c.said(ctx, p)})
	}
	return v
}

func (c *compared) value(ctx context.Context, x index.LineValue) client.ComparedValue {
	side := c.Sides[x.Side]
	v := client.ComparedValue{Side: side.Ref(), System: side.Snap.ConnName, State: x.State, Text: x.Text, Fact: x.Label}
	if x.Label != "" {
		v.Label = moduleText(ctx, c.registry, side.Snap, x.Label)
	}
	return v
}

func sideURL(s index.Side) string {
	switch {
	case s.Account != nil:
		return webURL(s.Account.URL)
	case s.Group != nil:
		return webURL(s.Group.URL)
	}
	return webURL(s.Record.URL)
}

// said is a saved answer as a sentence.
func (c *compared) said(ctx context.Context, p index.Pair) string {
	of := func(e index.PairEnd) (string, string) {
		i := slices.IndexFunc(c.Searcher.Snaps, func(s *index.Snapshot) bool { return s.Conn == e.Conn })
		if i < 0 {
			return e.Conn, e.Label
		}
		snap, what := c.Searcher.Snaps[i], ""
		switch p.What {
		case index.PairDetail:
			what = moduleText(ctx, c.registry, snap, e.Label)
		case index.PairValue:
			what = e.Value
		default:
			if s, g, r := c.Searcher.Thing(e.Thing); s != nil {
				what = index.Side{Snap: s, Group: g, Record: r}.Title()
			}
		}
		return snap.ConnName, what
	}
	inA, a := of(p.A)
	inB, b := of(p.B)
	if p.Same {
		return i18n.Tc(ctx, "“%s” in %s is the same as “%s” in %s.", a, inA, b, inB)
	}
	return i18n.Tc(ctx, "“%s” in %s is not the same as “%s” in %s.", a, inA, b, inB)
}

// SetPair saves an answer about what is the same, or takes one back.
func (o *nodeOps) SetPair(ctx context.Context, edit client.PairEdit) (client.CompareView, error) {
	c, err := o.compare(ctx, edit.ComparedOf)
	if err != nil {
		return client.CompareView{}, err
	}
	pairs, forget := c.answers(edit)
	if len(pairs) == 0 {
		return client.CompareView{}, client.Problemf(http.StatusConflict, "This has changed in the meantime. Look at it again.")
	}
	now := time.Now().UTC()
	for _, p := range pairs {
		p.At = now
		change := c.store.SetPair
		if forget {
			change = c.store.ForgetPair
		}
		if err := change(p); err != nil {
			return client.CompareView{}, err
		}
	}
	return o.Compare(ctx, edit.ComparedOf)
}

// answers are the answers edit gives, none when it is about something that is not there, and
// whether they are to be taken back.
func (c *compared) answers(edit client.PairEdit) (pairs index.Pairs, forget bool) {
	side := func(ref string) int {
		return slices.IndexFunc(c.Sides, func(s index.Side) bool { return s.Ref() == ref })
	}
	switch edit.What {
	case "forget":
		for _, p := range c.Said(c.Comparison) {
			if p.ID() == edit.ID {
				return index.Pairs{p}, true
			}
		}
	case "value":
		if l := c.Line(edit.Line); l != nil {
			return c.MeanTheSame(l), false
		}
	case "apart":
		if l := c.Line(edit.Line); l != nil {
			return c.Apart(l, side(edit.Side)), false
		}
	case "detail":
		if edit.A == nil || edit.B == nil {
			return nil, false
		}
		a, b := side(edit.A.Side), side(edit.B.Side)
		if a < 0 || b < 0 || c.Sides[a].Snap == c.Sides[b].Snap || !c.has(a, edit.A.Fact) || !c.has(b, edit.B.Fact) {
			return nil, false
		}
		return index.Pairs{{What: index.PairDetail, Kind: c.Kind, Same: true,
			A: index.PairEnd{Conn: c.Sides[a].Snap.Conn, Label: edit.A.Fact}, B: index.PairEnd{Conn: c.Sides[b].Snap.Conn, Label: edit.B.Fact}}}, false
	case "thing":
		snap, g, r := c.Searcher.Thing(edit.Other)
		if snap == nil || len(c.Sides) == 0 || c.Kind == index.KindPerson || snap == c.Sides[0].Snap {
			return nil, false
		}
		other := index.Side{Snap: snap, Group: g, Record: r}
		if (g != nil) != (c.Sides[0].Group != nil) || (r != nil && r.Kind != c.Kind) {
			return nil, false
		}
		return index.Pairs{{What: index.PairThing, Same: true, A: index.PairEnd{Conn: c.Sides[0].Snap.Conn, Thing: c.Sides[0].Ref()},
			B: index.PairEnd{Conn: snap.Conn, Thing: other.Ref()}}}, false
	}
	return nil, false
}

// has says that the side has the fact labelled label, on a line or alone.
func (c *compared) has(side int, label string) bool {
	is := func(v index.LineValue) bool { return v.Side == side && v.Label == label }
	return label != "" && (slices.ContainsFunc(c.Alone, is) || slices.ContainsFunc(c.Lines, func(l index.Line) bool { return slices.ContainsFunc(l.Values, is) }))
}
