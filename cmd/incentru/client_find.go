// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// findWords are the words a search in the Client's language knows, with the integrations' own.
func findWords(ctx context.Context, registry *connector.Registry) *index.Words {
	w := index.WordsIn(i18n.From(ctx))
	w.Text = func(snap *index.Snapshot, text string) string { return moduleText(ctx, registry, snap, text) }
	return w
}

func (o *nodeOps) Find(ctx context.Context, q string, kinds, systems []string, limit int, in client.FindFor) (client.FindResult, error) {
	res := client.FindResult{Groups: []client.FindGroup{}}
	res.Filling = o.filling()
	// With no words, a system's things are listed; with no system either, there is nothing to find.
	if strings.TrimSpace(q) == "" && len(systems) == 0 {
		return res, nil
	}
	work := doing.Work{Kind: doing.Search, Query: strings.TrimSpace(q)}
	if len(systems) == 1 {
		work.System = systems[0]
	}
	ctx, job := doing.Start(ctx, o.directory, work)
	defer job.End()
	// The tasks are listed while the systems' lists are opened.
	defs := make(chan []tasks.Def, 1)
	whole := in.Task == "" && len(kinds) == 0 && len(systems) == 0
	if whole {
		go func() { defs <- o.taskDefs(whileTyping(ctx)) }()
	}
	s, registry, behind, err := o.recent(ctx)
	res.Behind = behind
	if err != nil || s == nil {
		return res, err
	}
	opts := index.Options{Kinds: kinds, Systems: systems, List: true, Limit: min(cmp.Or(limit, 10), 50), From: in.From, SplitOther: true,
		Words: findWords(ctx, registry), Narrow: in.Task == ""}
	if in.Task != "" {
		e, err := o.taskEngine()
		if err != nil {
			return res, err
		}
		if opts.Only, err = e.Inside(ctx, in.Task, in.Input, in.Within); err != nil {
			return res, taskProblem(ctx, err)
		}
	}
	var asked []index.Doing
	if whole {
		asked, res.Tasks = findTasks(ctx, registry, s, <-defs, q, opts)
	}
	// "set a new password for nora" finds Nora, unless something is called just that.
	meant := len(asked) > 0 && asked[0].For.Total > 0
	opts.Exact = meant
	a := s.AskContext(ctx, q, opts)
	if doing.Stopped(ctx) {
		return res, stoppedProblem(ctx)
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	if meant && a.Total == 0 {
		a = asked[0].For
		res.Conditions = append(res.Conditions, client.FindCondition{From: asked[0].From, Without: asked[0].Rest,
			FindMeaning: client.FindMeaning{What: "task", Label: i18n.Tc(ctx, "Task"), Value: res.Tasks[0].Title, Key: asked[0].ID}})
	}
	res.Total, res.Closest = a.Total, a.Closest
	for _, c := range a.Conditions {
		fc := client.FindCondition{FindMeaning: meaning(ctx, registry, c.What, c.Label, c.Value, c.Snap), From: c.From, Without: c.Without}
		for _, x := range c.Others {
			fc.Others = append(fc.Others, meaning(ctx, registry, x.What, x.Label, x.Value, x.Snap))
		}
		res.Conditions = append(res.Conditions, fc)
	}
	for _, n := range a.Narrow {
		res.Narrow = append(res.Narrow, client.FindNarrow{FindMeaning: meaning(ctx, registry, n.What, n.Label, n.Value, n.Snap), Count: n.Count, Query: n.Query})
	}
	for _, h := range a.Rows {
		res.Rows = append(res.Rows, findItem(ctx, registry, s, h))
	}
	for _, g := range a.Groups {
		fg := client.FindGroup{Key: g.Key, Kind: g.Kind, Systems: g.Systems, Label: labelOf(ctx, registry, g.Hits[0].Snap, g.Kind, g.Label), More: g.More,
			Items: []client.FindItem{}, Query: s.WithKind(opts.Words, q, g.Kind, g.Label, g.Hits[0].Snap)}
		for _, h := range g.Hits {
			fg.Items = append(fg.Items, findItem(ctx, registry, s, h))
		}
		res.Groups = append(res.Groups, fg)
	}
	if a.Total == 0 {
		for _, sn := range s.Snaps {
			res.Lists = append(res.Lists, client.FindList{System: sn.ConnName, Read: sn.At})
		}
	}
	return res, nil
}

// taskDefs are the tasks, or none when they can't be listed: a search still finds the people and
// things then.
func (o *nodeOps) taskDefs(ctx context.Context) []tasks.Def {
	e, err := o.taskEngine()
	if err != nil {
		return nil
	}
	defs, err := e.List(ctx)
	if err != nil {
		return nil
	}
	return defs
}

// findTasks are the tasks among defs that q asks for, as the index gives them and as the Client
// shows them.
func findTasks(ctx context.Context, registry *connector.Registry, s *index.Searcher, defs []tasks.Def, q string, opts index.Options) ([]index.Doing, []client.FindTask) {
	covered := tasks.Covered(defs)
	byID := map[string]tasks.Def{}
	titles := map[string]string{}
	var list []index.Doable
	for _, d := range defs {
		v := taskSummary(ctx, d)
		// A task that is part of one for several systems is offered as that one.
		if v.Problem != "" || v.Written || covered[d.ID] != "" {
			continue
		}
		byID[d.ID], titles[d.ID] = d, v.Title
		list = append(list, index.Doable{ID: d.ID, Titles: []string{v.Title, d.Title}, Kinds: v.Picks})
	}
	asked := s.Doing(ctx, q, list, opts)
	var out []client.FindTask
	for _, x := range asked {
		ft := client.FindTask{ID: x.ID, Title: titles[x.ID], From: x.From}
		// The task takes things of one kind for an input: those of the first one it takes.
		for _, in := range byID[x.ID].Inputs {
			if ft.Input != "" || !contract.IsIndexKind(in.Type) || in.Apart() {
				continue
			}
			for _, h := range x.For.Rows {
				if h.Kind == in.Type {
					ft.Input = in.Key
					ft.For = append(ft.For, findItem(ctx, registry, s, h))
				}
			}
			for _, g := range x.For.Groups {
				if g.Kind == in.Type {
					ft.More += g.Total
				}
			}
			ft.More -= len(ft.For)
		}
		out = append(out, ft)
	}
	return asked, out
}

// meaning is what a piece of a search means, in the Client's language.
func meaning(ctx context.Context, registry *connector.Registry, what, label, value string, snap *index.Snapshot) client.FindMeaning {
	m := client.FindMeaning{What: what, Value: value}
	switch what {
	case index.WhatFact:
		m.Label = moduleText(ctx, registry, snap, label)
	case index.WhatGroup:
		m.Label = i18n.Tc(ctx, "Group")
	case index.WhatRole:
		m.Label = i18n.Tc(ctx, "Role")
	case index.WhatStatus:
		m.Label = i18n.Tc(ctx, "Status")
	case index.WhatSystem:
		m.Label = i18n.Tc(ctx, "System")
	case index.WhatName:
		m.Label = i18n.Tc(ctx, "Name")
	case index.WhatOf:
		m.Label = i18n.Tc(ctx, "Person")
	case index.WhatState:
		m.Label, m.Key, m.Value = i18n.Tc(ctx, "Status"), value, findStateWords(ctx, value)
	case index.WhatKind:
		m.Label, m.Key = i18n.Tc(ctx, "Kind"), value
		switch {
		case label != "":
			m.Value = moduleText(ctx, registry, snap, label)
		case value == index.KindPerson || value == index.KindGroup:
			m.Value = kindLabel(ctx, nil, nil, value)
		default:
			m.Value = kindWords(ctx, value)
		}
	}
	return m
}

// findStateWords is what a state a search knows is called.
func findStateWords(ctx context.Context, state string) string {
	switch state {
	case index.StateOffAccount:
		return i18n.Tc(ctx, "Turned off")
	case index.StateOnAccount:
		return i18n.Tc(ctx, "Turned on")
	case index.StateAdmin:
		return i18n.Tc(ctx, "Administrator")
	case index.StateOneStep:
		return i18n.Tc(ctx, "No second step")
	case index.StateStale:
		return i18n.Tc(ctx, "Not signed in for a year")
	case index.StateInGroups:
		return i18n.Tc(ctx, "In a group")
	case index.StateOpen:
		return i18n.Tc(ctx, "Still open")
	case index.StateClosed:
		return i18n.Tc(ctx, "Closed")
	}
	return state
}

func (o *nodeOps) FindStart(ctx context.Context) (client.FindStart, error) {
	v := client.FindStart{Systems: []client.FindSystem{}, Looks: []client.FindLook{}, Opened: []client.FindItem{}, Requests: []string{}, Filling: o.filling()}
	s, registry, behind, err := o.recent(ctx)
	v.Behind = behind
	if err != nil || s == nil {
		return v, err
	}
	for _, sn := range s.Snaps {
		v.Systems = append(v.Systems, client.FindSystem{FindList: client.FindList{System: sn.ConnName, Read: sn.At}, Connector: sn.Connector,
			Kinds: append([]client.KindCount{}, kindCounts(ctx, registry, s, sn, sn.ConnName)...)})
	}
	slices.SortStableFunc(v.Systems, func(a, b client.FindSystem) int {
		return cmp.Compare(strings.ToLower(a.System), strings.ToLower(b.System))
	})
	for _, l := range s.WorthALook(findWords(ctx, registry)) {
		if l.Count == 0 {
			continue
		}
		label := findStateWords(ctx, l.States[0])
		switch {
		case len(l.States) > 1:
			label = i18n.Tc(ctx, "Turned off and still in groups")
		case l.States[0] == index.StateAdmin:
			label = i18n.Tc(ctx, "Administrators")
		}
		v.Looks = append(v.Looks, client.FindLook{System: l.Snap.ConnName, Keys: l.States, Label: label, Count: l.Count, Query: l.Query})
	}
	v.Requests = append(v.Requests, o.requests(ctx, registry, s)...)
	c, err := o.index()
	if err != nil || c == nil {
		return v, err
	}
	// What was opened is a convenience: a list that can't be read shows none.
	opened, _ := c.Store.Opened(rules.From(ctx).Person)
	for _, x := range opened {
		if p := s.People.ByID[x.ID]; p != nil {
			v.Opened = append(v.Opened, personItem(p))
		} else if snap, g, r := s.Thing(x.Ref); snap != nil {
			v.Opened = append(v.Opened, findItem(ctx, registry, s, index.Hit{Snap: snap, Group: g, Record: r}))
		}
	}
	return v, nil
}

// maxRequests is how many searches the start of the search page offers.
const maxRequests = 5

// jobPassword is the job of the tasks that give somebody a new password.
const jobPassword = "set_password"

// requests are searches somebody could make, the last of which is a task for a person when a
// system offers one.
func (o *nodeOps) requests(ctx context.Context, registry *connector.Registry, s *index.Searcher) []string {
	words := findWords(ctx, registry)
	var do string
	name := s.FirstName()
	defs := o.taskDefs(whileTyping(ctx))
	covered := tasks.Covered(defs)
	for _, d := range defs {
		v := taskSummary(ctx, d)
		if name == "" || v.Job != jobPassword || v.Problem != "" || v.Written || covered[d.ID] != "" || !slices.Contains(v.Picks, index.KindPerson) {
			continue
		}
		q := i18n.Tc(ctx, "%s for %s", lowerFirst(v.Title), name)
		if asked, _ := findTasks(ctx, registry, s, defs, q, index.Options{Words: words, Limit: 1, Exact: true}); len(asked) > 0 && asked[0].For.Total > 0 {
			do = q
		}
		break
	}
	if do == "" {
		return s.Requests(words, maxRequests)
	}
	return append(s.Requests(words, maxRequests-1), do)
}

// lowerFirst writes a title as it stands within a sentence, unless it starts with an abbreviation.
func lowerFirst(title string) string {
	r := []rune(title)
	if len(r) > 1 && unicode.IsUpper(r[1]) || len(r) == 0 {
		return title
	}
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

// noteOpened keeps on this machine that the person in ctx opened a page. The page opens all the
// same when that does not work.
func (o *nodeOps) noteOpened(ctx context.Context, x index.Opened) {
	c, err := o.index()
	if err != nil || c == nil {
		return
	}
	x.At = time.Now()
	if err := c.Store.Open(rules.From(ctx).Person, x); err != nil && o.log != nil {
		o.log.Warn("could not note what was opened", "error", err)
	}
}
