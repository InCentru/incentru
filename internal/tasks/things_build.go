// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/values"
)

// What a step gives, by when it is known. The person sees every change of a block before anything
// changes, so a change in a block may use only what is known at the check, and what a change just
// before it gives, such as the id of what it made, which is shown as coming from there.
type known int

const (
	knownNow known = iota
	// fromChange comes from one change: it is there once the change was made.
	fromChange
	// knownLate was read, or put together, after a change: nobody can say at the check what it is.
	knownLate
)

// blockTitle is what a person calls a step that goes through a list, in a form any language can be made from.
var blockTitle = i18n.F("For each one in a list")

// blockStage builds a step that goes through a list, with the steps it runs for each thing.
func (b *ownBuild) blockStage(ctx context.Context, st Stage, s contract.OwnStep) (Stage, *i18n.Msg) {
	st.Def = Def{Title: blockTitle.English()}
	each := *s.Each
	if each.Steps = s.Block(); len(s.Each.Steps) == 0 && s.Action == "" {
		each.Steps = nil // of a draft
	}
	st.Each, st.Block = &each, []Stage{}
	item := st.ListThing(each.Step, each.Table, each.List)
	if item == nil {
		problem := noListMsg(b, cmp.Or(each.Step, each.Table), each.List)
		if b.broken(s.Key) {
			problem = nil // said already
		}
		if problem = b.trouble(s.Key, "each", problem); problem != nil {
			return st, problem
		}
		item = &Shape{Open: true}
	}
	for i, w := range each.Where {
		if problem := b.trouble(s.Key, wherePart(i), hasFields(item, []string{w.Field})); problem != nil {
			return st, problem
		}
	}
	st.facts = st.factsOf(item)
	in := sees{steps: maps.Clone(st.sees.steps), item: item}
	in.steps[st.Key] = &Shape{Fields: map[string]*Shape{contract.BlockItem: item}}
	outer := b.known
	b.known = maps.Clone(outer)
	defer func() { b.known = outer }()
	gives := map[string]*Shape{}
	inner := &builder{changed: map[string]bool{}, block: true}
	for _, x := range each.Steps {
		y, problem := b.stage2(ctx, x, in)
		if problem == nil {
			problem = b.trouble(x.Key, "", b.when(inner, &y))
		}
		if problem != nil {
			return st, problem
		}
		in.steps[x.Key], gives[x.Key] = y.Gives, y.Gives
		st.Block = append(st.Block, y)
		b.inner = append(b.inner, y)
	}
	st.Gives = blockShape(item, gives)
	st.Gives.Label = blockTitle
	return st, nil
}

// builder is what when keeps of the steps before one, at one level of the task.
type builder struct {
	changed map[string]bool // connections a step before changes something in
	block   bool
}

// when works out when what the stage gives is known, and refuses a change in a block that could not
// be shown before it is made.
func (b *ownBuild) when(at *builder, st *Stage) *i18n.Msg {
	latest := knownNow
	for _, v := range st.Input {
		for _, r := range v.Reads() {
			if r.Path[0] == values.NameSteps {
				latest = max(latest, b.known[r.Path[1]])
			}
		}
	}
	if st.Model != nil {
		for _, c := range st.If {
			for _, r := range c.Source().Reads() {
				if r.Path[0] == values.NameSteps {
					latest = max(latest, b.known[r.Path[1]])
				}
			}
		}
		if latest != knownNow {
			return note(i18n.F("It asks about what is only known after a change, so you could not see the answer before anything changes. Ask before the change."))
		}
	}
	lists := []string{}
	if l := st.List; l != nil {
		for _, x := range l.Lists() {
			lists = append(lists, x.Step)
		}
	}
	if st.Each != nil {
		lists = append(lists, st.Each.Step)
	}
	for _, k := range lists {
		latest = max(latest, b.known[k])
	}
	changes := st.changes() || len(st.Def.Parts) > 0 && st.Def.Changes()
	gives := latest
	switch {
	case st.Block != nil && changes:
		if latest != knownNow {
			return note(i18n.F("It changes something for each one in a list that is only known after another change, so you could not see what it does first. Put the steps in the same list instead, or read the list before the change."))
		}
		gives = knownLate
	case changes:
		if at.block && latest == knownLate {
			return note(i18n.F("It uses what is only read after another change, so you could not see what it does first. Read it before the change."))
		}
		gives = fromChange
	case latest != knownNow || slices.ContainsFunc(st.Def.Systems(), func(c string) bool { return at.changed[c] }):
		gives = knownLate
	}
	if changes {
		for _, x := range append(allStages(st.Block), *st) {
			if len(x.Def.Parts) > 0 && x.Def.Changes() {
				for _, c := range x.Def.Systems() {
					at.changed[c] = true
				}
			}
		}
	}
	b.known[st.Key] = gives
	return nil
}
