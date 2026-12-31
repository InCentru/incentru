// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"crypto/sha256"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/values"
)

// A block is a step that runs several steps for each thing in a list. Every thing is planned
// before anything changes, and becomes a small run of its own, kept in a file of its own: so what
// was shown is what runs, a run can stop between two things and go on later, also in another
// process, and one thing can be undone. Memory holds only the index: a line for each thing.

// Things is what a plan holds of a block.
type Things struct {
	// ID names the folder with the things. That of a block inside another one starts with the
	// folder of the outer block.
	ID string `json:"id"`
	// Of is how many things the list has, and Counts how many of them are in each state.
	Of int `json:"of"`
	// NotPicked is how many more there are that the person did not choose.
	NotPicked int `json:"not_picked,omitempty"`
	// Same is how many more there are that are as they were the last time.
	Same   int            `json:"same,omitempty"`
	Counts map[string]int `json:"counts,omitempty"`
	// Changes is how many changes will be made, or were, and Conns the connections they are in.
	Changes int      `json:"changes,omitempty"`
	Conns   []string `json:"conns,omitempty"`
	// Held is how many messages were left for a person's OK.
	Held int `json:"held,omitempty"`
	// Digest stands for all that the things will change, in their order.
	Digest string `json:"digest,omitempty"`
	// LeftOut is how many of the things a person left out after the check, and Base the digest from
	// before that.
	LeftOut int    `json:"left_out,omitempty"`
	Base    string `json:"base,omitempty"`
	// Kinds are the changes by their kind, Touched how many of the things have a change of each kind,
	// and Read how many things the list had as it was read, before a step or a condition chose some,
	// where From is what that list is called.
	Kinds   Kinds    `json:"kinds,omitzero"`
	Touched Kinds    `json:"touched,omitzero"`
	Read    int      `json:"read,omitempty"`
	From    i18n.Msg `json:"from,omitzero"`
	// Source is the step or table the list came from.
	Source string `json:"source,omitempty"`
	// AtOnce is how many things run at the same time.
	AtOnce int `json:"at_once,omitempty"`
	// Undo says whether what was changed, or before the run what will be, can be undone: see
	// ListRow.Undo.
	Undo string `json:"undo,omitempty"`

	// inner are the steps of the first thing, for a sample.
	inner []*System
	// hides says something one of the things was given is hidden from the AI tool, and view stands for
	// what it sees of all of them.
	hides bool
	view  [sha256.Size]byte
	// waits stands for the values the things have for what waits for a step. Digest does not count them.
	waits [sha256.Size]byte
}

// Thing is the line of the index about one thing.
type Thing struct {
	N    int    `json:"n"`
	Name string `json:"name"`
	// Shared says several things have its name in the copy of whoever asked for the plan. It goes by
	// that copy alone, because the id beside a name would otherwise confirm a guess at a hidden one.
	Shared bool `json:"shared,omitempty"`
	// Row is the number of its row in the table it comes from, when that is another one.
	Row   int    `json:"row,omitempty"`
	State string `json:"state"`
	// Why says why the thing cannot be done, was left out or failed; Text is the system's own
	// words about it.
	Why  *i18n.Msg `json:"why,omitempty"`
	Text string    `json:"text,omitempty"`
	Undo string    `json:"undo,omitempty"`
	// Same is the number of the thing it is the same as, so that it was not done itself, and Unmet
	// says it was left out by the conditions of the steps alone.
	Same  int  `json:"same,omitempty"`
	Unmet bool `json:"unmet,omitempty"`
	// Changes is how many changes it makes, or made.
	Changes int `json:"changes,omitempty"`
	// Held is how many messages it left for a person's OK.
	Held int `json:"held,omitempty"`
	// Kinds are those changes by their kind.
	Kinds Kinds `json:"kinds,omitzero"`
	// Left is set while a person leaves the thing out.
	Left *leftThing `json:"left,omitempty"`
}

// The states of a thing. The first ones are those of the check.
const (
	ThingWillMake   = "will_make"
	ThingWillChange = "will_change"
	// ThingWrong cannot be done: Why says why. It never runs.
	ThingWrong   = "wrong"
	ThingRunning = "running"
	ThingUndoing = "undoing"
	ThingUndone  = "undone"
	// ThingNotRun was not reached before the run ended.
	ThingNotRun = "not_run"

	ThingMade    = contract.EndedMade
	ThingChanged = contract.EndedChanged
	ThingAlready = contract.EndedAlready
	ThingRead    = contract.EndedRead
	ThingLeftOut = contract.EndedLeftOut
	ThingFailed  = contract.EndedFailed
	ThingCheck   = contract.EndedCheck
	ThingHeld    = contract.EndedHeld
	ThingUnsure  = contract.EndedUnsure
)

// ThingStates are the states in the order a person reads them: problems first.
var ThingStates = []string{ThingWrong, ThingFailed, ThingCheck, ThingUnsure, ThingRunning, ThingUndoing, ThingWillMake, ThingWillChange, ThingHeld, ThingMade, ThingChanged,
	ThingUndone, ThingNotRun, ThingLeftOut, ThingAlready, ThingRead}

// ThingStateMsg says a state in words.
func ThingStateMsg(state string) i18n.Msg {
	switch state {
	case ThingWillMake:
		return i18n.F("Will be made")
	case ThingWillChange:
		return i18n.F("Will change")
	case ThingWrong:
		return i18n.F("Can't be done")
	case ThingRunning:
		return i18n.F("In hand")
	case ThingUndoing:
		return i18n.F("Being undone")
	case ThingUndone:
		return i18n.F("Undone")
	case ThingNotRun:
		return i18n.F("Not reached")
	case ThingMade:
		return i18n.F("Made")
	case ThingChanged:
		return i18n.F("Changed")
	case ThingAlready:
		return i18n.F("Already so")
	case ThingLeftOut:
		return i18n.F("Nothing to do")
	case ThingFailed:
		return i18n.F("Failed")
	case ThingCheck:
		return i18n.F("Check it yourself")
	case ThingHeld:
		return i18n.F("Kept for your OK")
	case ThingUnsure:
		return i18n.F("Not sure")
	}
	return i18n.F("Read")
}

// todo says the thing still has to run.
func (t Thing) todo() bool {
	return t.State == ThingWillMake || t.State == ThingWillChange || t.State == ThingRunning
}

// ended is what the block says of the thing to later steps.
func (t Thing) ended() string {
	switch t.State {
	case ThingWrong:
		return ThingFailed
	case ThingNotRun, ThingUndone, ThingWillMake, ThingWillChange:
		return ThingLeftOut
	case ThingRunning, ThingUndoing:
		return ThingCheck
	}
	return t.State
}

// tally works out the counts of a block from its index.
func (b *Things) tally(all []Thing) {
	b.Counts, b.Changes, b.Kinds, b.Touched = map[string]int{}, 0, Kinds{}, Kinds{}
	b.Held = 0
	can, not := false, false
	for _, t := range all {
		b.Counts[t.State]++
		b.Changes += t.Changes
		b.Held += t.Held
		b.Kinds.add(t.Kinds)
		b.Touched.add(t.Kinds.once())
		can = can || t.Undo == "yes" || t.Undo == "part"
		not = not || t.Undo == "no" || t.Undo == "part"
	}
	b.Undo = undoWord(can, not)
}

func undoWord(can, not bool) string {
	switch {
	case can && not:
		return "part"
	case can:
		return "yes"
	case not:
		return "no"
	}
	return ""
}

// Words say how many of the things are in each state.
func (b *Things) Words() []i18n.Msg {
	var out []i18n.Msg
	for _, s := range ThingStates {
		if n := b.Counts[s]; n > 0 {
			out = append(out, i18n.F("%s: %s", ThingStateMsg(s), i18n.V(plainText(float64(n)))))
		}
	}
	if b.Same > 0 {
		out = append(out, sameMsg(b.Same))
	}
	if b.NotPicked > 0 {
		out = append(out, i18n.F("Not chosen: %s", i18n.V(plainText(float64(b.NotPicked)))))
	}
	return out
}

// ThingsMsg says in one line what a block does to its things.
func ThingsMsg(s *System) i18n.Msg {
	words := s.Things.Words()
	m := i18n.F("%s: nothing", blockTitle)
	for i, w := range words {
		if i == 0 {
			m = i18n.F("%s. %s", blockTitle, w)
		} else {
			m = i18n.F("%s, %s", m, w)
		}
	}
	return m
}

// plainWhys are the reasons that hold no value a system gave.
var plainWhys = []string{"There is nothing for %s.", "There are several values of %s, and only one can be used here.",
	"The same as number %s, so it is done once.",
	"The model said it was not sure.", "The model's answer did not fit, also when it was asked again.",
	"There is nothing for the model to look at.", "There is more to look at than a model is given at once.",
	"Several rows have the same %s, so it is not clear which one counts.", "Nothing came from %s.", "A value from %s may not be used in %s.",
	"incentru stopped while this step ran: check it in %s.", "incentru stopped while this was undone: check it in %s."}

// PlainWhy says a reason a thing was not done holds only names of systems, actions and details.
func PlainWhy(m i18n.Msg) bool { return slices.Contains(plainWhys, m.Key) }

// unmet says every step that is left out is so by its own conditions.
func (p *Plan) unmet() bool {
	return !slices.ContainsFunc(p.Systems, func(s *System) bool { return s.Off || s.LeftOut != nil && !s.unmet })
}

// Blocks are the systems of the plan that are blocks.
func (p *Plan) Blocks() []*System {
	var out []*System
	for _, s := range p.Systems {
		if s.Things != nil {
			out = append(out, s)
		}
	}
	return out
}

// HasBlock says the task has a block.
func (d Def) HasBlock() bool {
	return slices.ContainsFunc(d.Stages, func(st Stage) bool { return st.Block != nil })
}

// AllStages are what reads the task's tables and then its stages, those of a block after the
// block's own.
func (d Def) AllStages() []Stage {
	var out []Stage
	for _, t := range d.Tables {
		if t.Source != nil {
			out = append(out, *t.Source)
		}
	}
	return append(out, allStages(d.Stages)...)
}

func allStages(stages []Stage) []Stage {
	var out []Stage
	for _, st := range stages {
		out = append(out, st)
		out = append(out, allStages(st.Block)...)
	}
	return out
}

// inside is what the plan of one thing knows of where it is.
type inside struct {
	outer scope
	// key is the key of the block and each the list it goes through, and folder that of its things.
	key    string
	each   *contract.OwnEach
	folder string
	// n is the number of the thing, once it has one.
	n    int
	item both
}

// scopeWith is what a step of the plan can work with, step being the plan's own steps.
func (p *Plan) scopeWith(step func(key string) *System) scope {
	if p.in == nil {
		return scope{p: p, step: step}
	}
	outer := p.in.outer
	hands := map[string]*both{p.in.key: &p.in.item}
	for k, x := range outer.hands {
		hands[k] = x
	}
	return scope{p: p, item: &p.in.item, hands: hands, step: func(key string) *System {
		if s := step(key); s != nil {
			return s
		}
		return outer.step(key)
	}}
}

// inner is the plan of one thing of the block s of p, still without steps.
func (p *Plan) inner(sc scope, s *System, item both) *Plan {
	t := &Plan{ID: p.ID, Task: p.Task, Title: p.Title, Created: p.Created, Expires: p.Expires, Version2: true, BySeen: p.BySeen, ByCarry: p.ByCarry}
	t.adopt(p, sc, s, item)
	return t
}

// adopt gives the plan of a thing of the block s what is not kept with it.
func (p *Plan) adopt(from *Plan, sc scope, s *System, item both) {
	p.BySeen, p.ByCarry = from.BySeen, from.ByCarry
	p.Inputs, p.Kinds, p.by, p.req, p.prepare = from.Inputs, from.Kinds, from.by, from.req, from.prepare
	p.seen, p.carry, p.worked, p.form, p.budget, p.store = from.seen, from.carry, from.worked, from.form, from.budget, from.store
	p.asks = from.asks
	p.open, p.changing = from.open, from.changing
	p.in = &inside{outer: sc, key: s.Stage, each: &s.Each.OwnEach, item: item}
}

// spend counts n more things of the run, and reports whether they are within its limit.
func (p *Plan) spend(n int) bool {
	if p.budget == nil {
		p.budget = &atomic.Int64{}
	}
	return p.budget.Add(int64(n)) <= contract.MaxOwnRun
}

// rowName is what a person calls a row whose table has the id column at the path id: its name, login
// or address, or else its id. Other fields, such as a job title, are often the same in several rows.
func rowName(v any, id string) string {
	ref := idIn(v, id)
	if ref == "" {
		return thingName(v)
	}
	row := v
	if i := strings.LastIndex(id, "."); i >= 0 {
		row = firstAt(v, id[:i]) // a comparison puts the row inside a pair
	}
	m, _ := row.(map[string]any)
	return cmp.Or(namedBy(m, ownNames), ref)
}

// idIn is what the row has in the id column of its table.
func idIn(v any, id string) string {
	if id == "" {
		return ""
	}
	if x := firstAt(v, id); scalar(x) && !empty(x) {
		return cutText(plainText(x), 80)
	}
	return ""
}

// withRowID is the name of a row with its id beside it, for a name that several rows have.
func withRowID(name, ref string) string {
	if ref == "" || ref == name {
		return name
	}
	return name + " (" + ref + ")"
}

// thingName is what a person calls a thing of a list.
func thingName(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return cutText(plainText(v), 80)
	}
	if inner, ok := m[contract.BlockItem].(map[string]any); ok {
		return thingName(inner)
	}
	if first, ok := m[contract.SideFirst].(map[string]any); ok && m[contract.SideSecond] != nil {
		return thingName(first) // two rows a comparison found to belong together
	}
	if x := m["key"]; m["items"] != nil && m["count"] != nil && scalar(x) && !empty(x) {
		return cutText(plainText(x), 80) // a group of things is called what they share
	}
	if name := namedBy(m, thingNames); name != "" {
		return name
	}
	// A row of a spreadsheet has its cells one level down.
	for _, k := range sortedKeys(m) {
		if inner, ok := m[k].(map[string]any); ok {
			if name := namedBy(inner, thingNames); name != "" {
				return name
			}
		}
	}
	return namedBy(m, sortedKeys(m))
}

// ownNames are the fields that hold a name, a login or an address, the best one first.
var ownNames = []string{"name", "display_name", "displayname", "login", "username", "email", "mail"}

// thingNames are the fields that name a thing, the best one first.
var thingNames = append(slices.Clone(ownNames), "title", "subject", "id")

// namedBy is the first of the fields that has a plain value.
func namedBy(m map[string]any, keys []string) string {
	for _, k := range keys {
		for _, have := range sortedKeys(m) {
			if x := m[have]; strings.EqualFold(k, have) && scalar(x) && !empty(x) {
				return cutText(plainText(x), 80)
			}
		}
	}
	return ""
}

// uses says a detail, a condition or a list of the step, or of the steps inside it, takes what the
// step with the key gave.
func uses(s contract.OwnStep, key string) bool {
	reads := func(v contract.OwnValue) bool {
		return slices.ContainsFunc(v.Reads(), func(r values.Named) bool { return r.Path[0] == values.NameSteps && r.Path[1] == key })
	}
	for _, v := range s.Details() {
		if reads(v) {
			return true
		}
	}
	if slices.ContainsFunc(s.If, func(c contract.OwnCondition) bool { return reads(c.Source()) }) {
		return true
	}
	if l := s.List; l != nil && slices.ContainsFunc(l.Lists(), func(x contract.OwnSide) bool { return x.Step == key || x.Table == key }) {
		return true
	}
	return s.Each != nil && (s.Each.Step == key || s.Each.Table == key || slices.ContainsFunc(s.Each.Steps, func(x contract.OwnStep) bool { return uses(x, key) }))
}
