// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// The app gives a person only what the rules about who may do what (package rules) allow them. The
// guard in front of the routes says who asks and closes what only a manager may do; the methods here
// leave out what belongs to systems and to people the asker may not see.

var _ client.Ruler = (*nodeOps)(nil)

func (o *nodeOps) ruleSource() *rules.Source {
	o.rulesOnce.Do(func() { o.rules = rules.NewSource(o.directory) })
	return o.rules
}

// rulesInForce are the rules, or nil without any.
func (o *nodeOps) rulesInForce() *rules.Set { return o.ruleSource().Current() }

// Who says who is behind a request: the person a paired app belongs to, or else the person of this
// computer.
func (o *nodeOps) Who(ctx context.Context) (context.Context, client.Rights) {
	set := o.rulesInForce()
	if set == nil {
		return rules.As(ctx, ""), client.Rights{}
	}
	person := set.Here()
	if app, ok := pairing.AppFrom(ctx); ok {
		person = set.App(app.Fingerprint)
	}
	ctx = rules.As(ctx, person)
	return ctx, client.Rights{Rules: true, Broken: set.Broken() != nil, Person: person, Name: set.Name(contract.RuleWho{Person: person}),
		Manages: o.manages(ctx), Here: person != "" && person == set.Here()}
}

// manages reports whether the person in ctx may change what this machine has.
func (o *nodeOps) manages(ctx context.Context) bool { return o.ruleSource().Manages(rules.From(ctx)) }

// sees reports whether the person in ctx may know of the connection with the id.
func (o *nodeOps) sees(ctx context.Context, conn string) bool {
	return o.rulesInForce().Sees(rules.From(ctx), conn, time.Now())
}

// seenData is what somebody may see of the machine's connections and settings. It is not the
// store's own type, so that it can't be saved: that would delete what was left out.
type seenData struct{ data local.Data }

// seen is the store's data with the connections the person in ctx may know of. Who manages the
// machine sees them all.
func (o *nodeOps) seen(ctx context.Context) (seenData, error) {
	_, data, err := o.open()
	if err != nil {
		return seenData{}, err
	}
	if o.rulesInForce() != nil && !o.manages(ctx) {
		data.Connections = slices.DeleteFunc(slices.Clone(data.Connections), func(c local.Connection) bool { return !o.sees(ctx, c.ID) })
	}
	return seenData{data}, nil
}

// seenConns are the connections the index reads that the person in ctx may know of.
func (o *nodeOps) seenConns(ctx context.Context) ([]index.Conn, error) {
	conns, err := indexConns(o.directory, o.locksFile, o.getenv)()
	if err != nil || o.rulesInForce() == nil || o.manages(ctx) {
		return conns, err
	}
	return slices.DeleteFunc(slices.Clone(conns), func(c index.Conn) bool { return !o.sees(ctx, c.ID) }), nil
}

// allConns are all connections with their integrations, to ask the rules about them.
func (o *nodeOps) allConns() ([]tasks.Conn, error) {
	store, err := local.Open(o.directory)
	if err != nil {
		return nil, err
	}
	return taskConns(store, o.directory, o.locksFile, o.getenv, nil)
}

// mine reports whether something who asked for is for the person in ctx. What was kept before it was
// known who asked is for who manages the machine.
func (o *nodeOps) mine(ctx context.Context, who rules.Caller) bool {
	set := o.rulesInForce()
	if set == nil || rules.From(ctx).Machine {
		return true
	}
	if who = set.Asker(who); who == (rules.Caller{}) || who.Machine {
		return o.manages(ctx)
	}
	return who == rules.From(ctx)
}

// viewFor is the view of c for the person in ctx: how it is set up is for who manages the machine.
func (o *nodeOps) viewFor(ctx context.Context, c local.Connection, ic importContext) client.ConnectionView {
	v := view(c, ic)
	if o.rulesInForce() != nil && !o.manages(ctx) {
		v.Config = map[string]any{}
	}
	return v
}

// actionViews leaves out of the actions of connection c those the person in ctx may not use.
func (o *nodeOps) actionViews(ctx context.Context, c local.Connection, conn connector.Connector, all []client.ActionView) []client.ActionView {
	set := o.rulesInForce()
	if set == nil {
		return all
	}
	out := []client.ActionView{}
	for _, a := range all {
		for _, x := range conn.Manifest().Actions {
			if a.Key == x.Key || len(a.Key) > len(x.Key) && a.Key[:len(x.Key)+1] == x.Key+" " {
				if set.May(rules.From(ctx), c.ID, x.Key, a.Kind == "read", time.Now()).Allowed() {
					out = append(out, a)
				}
				break
			}
		}
	}
	return out
}

// seenActivity leaves out the entries of other people on systems the person in ctx may not see, and
// those that name no system. Who manages the machine sees them all.
func (o *nodeOps) seenActivity(ctx context.Context, all []activity.Entry) ([]activity.Entry, error) {
	set := o.rulesInForce()
	if set == nil || o.manages(ctx) {
		return all, nil
	}
	seen, err := o.seen(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, c := range seen.data.Connections {
		names[c.Name] = true
	}
	who := rules.From(ctx).Person
	out := slices.DeleteFunc(slices.Clone(all), func(e activity.Entry) bool {
		if e.RefusedBy == activity.RefusedByRules {
			return true // it can name a system that is kept from them
		}
		if e.Connection != "" {
			return !names[e.Connection]
		}
		return e.Person != who
	})
	for i := range out { // values can come from a system that is kept from them
		var carried []activity.Carry
		for _, c := range out[i].Carried {
			c.From = slices.DeleteFunc(slices.Clone(c.From), func(name string) bool { return !names[name] })
			if len(c.From) > 0 {
				carried = append(carried, c)
			}
		}
		out[i].Carried = carried
	}
	return out, nil
}

// noSystem is the answer about a system that isn't there, or that the person may not know of.
func noSystem(name string) error {
	return client.Problemf(http.StatusNotFound, "There is no system called %q.", name)
}

// isHere reports whether it is the person of this computer who asks.
func (o *nodeOps) isHere(ctx context.Context) bool {
	set := o.rulesInForce()
	return set == nil || set.Here() != "" && rules.From(ctx).Person == set.Here()
}

// sharesRun reports whether the run is for the person in ctx: theirs, on systems they may still see.
func (o *nodeOps) sharesRun(ctx context.Context, r *tasks.Run) bool {
	if o.rulesInForce() == nil {
		return true
	}
	return o.mine(ctx, r.By.Who) && (o.manages(ctx) ||
		!slices.ContainsFunc(r.Plan.Uses, func(u tasks.Use) bool { return !o.sees(ctx, u.Conn) }))
}

// myRun is tasks.ErrNotFound for a run that isn't for the person in ctx.
func (o *nodeOps) myRun(ctx context.Context, e *tasks.Engine, id string) error {
	if o.rulesInForce() == nil {
		return nil
	}
	r, err := e.Get(id)
	if err == nil && !o.sharesRun(ctx, r) {
		err = tasks.ErrNotFound
	}
	return err
}

// myList is the list id, or tasks.ErrNotFound when it is somebody else's.
func (o *nodeOps) myList(ctx context.Context, e *tasks.Engine, id string) (*tasks.RowList, error) {
	l, err := e.GetList(id)
	if err == nil && !o.mine(ctx, l.By.Who) {
		return nil, tasks.ErrNotFound
	}
	return l, err
}

// myBlock is tasks.ErrNotFound for the things of somebody else's plan or run.
func (o *nodeOps) myBlock(ctx context.Context, e *tasks.Engine, block string) error {
	if o.rulesInForce() == nil {
		return nil
	}
	who, err := e.WhoseThings(block)
	if err == nil && !o.mine(ctx, who) {
		err = tasks.ErrNotFound
	}
	return err
}

// myRoutine is the routine id, or routines.ErrNotFound when it is somebody else's.
func (o *nodeOps) myRoutine(ctx context.Context, e *routines.Engine, id string) (routines.Item, error) {
	it, err := e.Get(id)
	if err == nil && !o.mine(ctx, it.Owner) {
		return routines.Item{}, routines.ErrNotFound
	}
	return it, err
}

// myRoutineRun is the run id of a routine of the person in ctx.
func (o *nodeOps) myRoutineRun(ctx context.Context, e *routines.Engine, id string) (*routines.Run, error) {
	r, err := e.Run(id)
	if err == nil && !o.mine(ctx, e.Owner(r.Routine)) {
		return nil, routines.ErrNotFound
	}
	return r, err
}

// notTheirs refuses to save over a routine that is somebody else's.
func (o *nodeOps) notTheirs(ctx context.Context, e *routines.Engine, in client.RoutineSave) error {
	if o.rulesInForce() == nil {
		return nil
	}
	items, err := e.List()
	if err != nil {
		return err
	}
	for _, it := range items {
		switch {
		case o.mine(ctx, it.Owner):
		case in.Ready != "" && it.Ready == in.Ready:
			return client.Problemf(http.StatusConflict, "Somebody else has turned this routine on already.")
		case in.Ready == "" && in.Routine != nil && in.Routine.ID != "" && it.ID == in.Routine.ID:
			return routines.ErrNotFound
		}
	}
	return nil
}

// sharesChange reports whether the person in ctx may see the change c: who asked for it and who
// decides on it. One that nobody is known to have asked for is for who manages the machine.
func (o *nodeOps) sharesChange(ctx context.Context, c approval.Change) bool {
	set, who := o.rulesInForce(), rules.From(ctx).Person
	switch {
	case set == nil:
		return true
	case c.Asker == "" && o.manages(ctx):
		return true
	}
	return who != "" && (c.MayDecide(set, who) || slices.Contains(c.OKs(), who))
}

// valuesFor are the locks in force for showing c to the person in ctx. Who asked for a change on a
// system they may not see gets it without its real values.
func (o *nodeOps) valuesFor(ctx context.Context, c approval.Change, inForce locks.Locks) locks.Locks {
	set, who := o.rulesInForce(), rules.From(ctx).Person
	if set == nil || c.Connection == "" || o.manages(ctx) || slices.Contains(c.OKs(), who) ||
		slices.ContainsFunc(c.Needs, func(n approval.Need) bool { return set.MayOK(who, c.Asker, n.Need) }) {
		return inForce
	}
	if seen, err := o.seen(ctx); err != nil || seen.data.Find(c.Connection) < 0 {
		inForce.NoReveal = true
	}
	return inForce
}

// waitsFor names the people and groups whose OK the run waits for.
func (o *nodeOps) waitsFor(r *tasks.Run) string {
	set := o.rulesInForce()
	var out []string
	for _, n := range r.Plan.Needs {
		for _, who := range n.By {
			if name := set.Name(who); name != "" && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return strings.Join(out, ", ")
}
