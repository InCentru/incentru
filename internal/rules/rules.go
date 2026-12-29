// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package rules answers who may do what in which system, from the rules document an
// organisation's administrators signed (contract.RulesDocument).
//
// A nil *Set means no rules are in force: everything is open, as on a machine one person uses.
// Every other answer that can't be given is a no.
package rules

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
)

// Refusal is what somebody reads who asks for something the rules don't allow. It is the same
// for what is forbidden and for what doesn't exist, so it never tells that a system is there.
const Refusal = "There is no such system or action that you may use here. The people who look after incentru decide who may do what."

// Set is the rules in force on this machine.
type Set struct {
	doc *contract.RulesDocument
	// node is this machine's id in the organisation, or "".
	node    string
	people  map[string]*contract.RulePerson
	systems map[string]*contract.RuleSystem
	// broken is why the rules can't be read; everything is refused then.
	broken error
}

func newSet(doc *contract.RulesDocument, node string) *Set {
	s := &Set{doc: doc, node: node, people: map[string]*contract.RulePerson{}, systems: map[string]*contract.RuleSystem{}}
	for i := range doc.People {
		s.people[doc.People[i].ID] = &doc.People[i]
	}
	for i := range doc.Systems {
		s.systems[doc.Systems[i].ID] = &doc.Systems[i]
	}
	return s
}

// Why an answer is no, for the activity log.
const (
	WhyBroken  = "the rules can't be read"
	WhyNobody  = "the rules don't name who asked"
	WhySystem  = "no rule gives this person the system"
	WhyAction  = "no rule gives this person the action"
	WhyChanges = "this person may only look"
	WhyItself  = "incentru changes nothing on its own"
	WhyOK      = "nobody who may give the OK has given it"
	WhySearch  = "no rule gives this person all actions of the system, which a search needs"
)

// Need is whose OK a change waits for: any one of them is enough.
type Need struct {
	// Self says the person who asks gives it.
	Self bool `json:"self,omitempty"`
	// By are the people and groups who may give it. A group never counts for the person who asks.
	By []contract.RuleWho `json:"by,omitempty"`
}

// Equal reports whether the same people may meet n and o.
func (n Need) Equal(o Need) bool { return n.Self == o.Self && slices.Equal(n.By, o.By) }

// Answer is what the rules say about one action for one person.
type Answer struct {
	// Level is LevelNothing when the action is not allowed. For a call that only reads it is
	// LevelLook, and for one that changes something LevelAsk or LevelChange.
	Level contract.RuleLevel
	// Need is whose OK a change with LevelAsk waits for.
	Need Need
	// Why is why the action is not allowed.
	Why string
}

// Allowed reports whether the action may run, if need be after an OK.
func (a Answer) Allowed() bool { return a.Level.Rank() > 0 }

// Asks reports whether the action waits for an OK.
func (a Answer) Asks() bool { return a.Level == contract.LevelAsk }

func no(why string) Answer { return Answer{Level: contract.LevelNothing, Why: why} }

// open is the answer where no rule narrows anything.
func open(reads bool) Answer {
	if reads {
		return Answer{Level: contract.LevelLook}
	}
	return Answer{Level: contract.LevelChange}
}

// May answers whether c may run action on system at now. reads says that this call only reads,
// as the installed integration has it.
func (s *Set) May(c Caller, system, action string, reads bool, now time.Time) Answer {
	if s == nil || c.Machine {
		return open(reads)
	}
	if s.broken != nil {
		return no(WhyBroken)
	}
	if c.Itself {
		if !reads {
			return no(WhyItself)
		}
		return open(true)
	}
	if s.people[c.Person] == nil {
		return no(WhyNobody)
	}
	if s.own(c, system) {
		return open(reads)
	}
	sys := s.systems[system]
	if sys == nil {
		return no(WhySystem)
	}
	does, known := sys.Actions[action]
	if does == contract.DoesLook && !reads {
		// It changes something now, which the rules' author couldn't know.
		known = false
	}
	why, level, need := WhySystem, contract.LevelNothing, Need{}
	for r := range s.counting(c, system, now) {
		given := r.Level
		switch {
		case !known && !reads:
			why = WhyAction
			continue
		case !known:
			given = contract.LevelLook
		case r.Actions != nil && !slices.Contains(r.Actions, action):
			why = WhyAction
			continue
		}
		if !reads && given.Rank() < contract.LevelAsk.Rank() {
			why = WhyChanges
			continue
		}
		if given == contract.LevelAsk {
			need = need.or(r)
		}
		if given.Rank() > level.Rank() {
			level = given
		}
	}
	switch {
	case level == contract.LevelNothing:
		return no(why)
	case reads:
		return open(true)
	case level == contract.LevelAsk:
		return Answer{Level: level, Need: need}
	}
	return Answer{Level: level}
}

// or adds the people who give the OK of r.
func (n Need) or(r contract.Rule) Need {
	if r.OK == nil {
		n.Self = true
		return n
	}
	n.By = slices.Concat(n.By, r.OK)
	slices.SortFunc(n.By, func(a, b contract.RuleWho) int {
		return cmp.Or(cmp.Compare(a.Person, b.Person), cmp.Compare(a.Group, b.Group))
	})
	n.By = slices.Compact(n.By)
	return n
}

// counting yields the rules for c about system that hold at now and give something.
func (s *Set) counting(c Caller, system string, now time.Time) func(yield func(contract.Rule) bool) {
	return func(yield func(contract.Rule) bool) {
		for _, r := range s.doc.Rules {
			if r.System != system || r.Level == contract.LevelNothing || !s.is(c.Person, r.Who) {
				continue
			}
			if r.Until != nil && !now.Before(*r.Until) {
				continue
			}
			if !yield(r) {
				return
			}
		}
	}
}

// is reports whether person is who, or is in that group.
func (s *Set) is(person string, who contract.RuleWho) bool {
	p := s.people[person]
	if p == nil {
		return false
	}
	return who.Person == person || (who.Group != "" && slices.Contains(p.Groups, who.Group))
}

// own reports whether system is c's own: one the rules don't name, on a computer of that person.
func (s *Set) own(c Caller, system string) bool {
	p := s.people[c.Person]
	return system != "" && s.systems[system] == nil && p != nil && s.node != "" && slices.Contains(p.Nodes, s.node)
}

// Sees reports whether c may know of system. It also covers testing the connection and listing
// what it offers.
func (s *Set) Sees(c Caller, system string, now time.Time) bool {
	if s == nil || c.Machine {
		return true
	}
	if s.broken != nil {
		return false
	}
	if c.Itself || s.own(c, system) {
		return true
	}
	for range s.counting(c, system, now) {
		return true
	}
	return false
}

// Searches reports whether c may search everything in system: a search is no action, so only a
// rule about all actions gives it.
func (s *Set) Searches(c Caller, system string, now time.Time) bool {
	if s == nil || c.Machine {
		return true
	}
	if s.broken != nil {
		return false
	}
	if c.Itself || s.own(c, system) {
		return true
	}
	for r := range s.counting(c, system, now) {
		if r.Actions == nil {
			return true
		}
	}
	return false
}

// SeesKind reports whether c may see the things of system that action lists.
func (s *Set) SeesKind(c Caller, system, action string, now time.Time) bool {
	return s.May(c, system, action, true, now).Allowed()
}

// Kinds returns which lists of the index entries in m, the installed integration of system, c may
// see, and false when c may not know of the system. Nil is all of them.
func (s *Set) Kinds(c Caller, system string, m *contract.Module, now time.Time) (index.Kinds, bool) {
	if !s.Sees(c, system, now) {
		return nil, false
	}
	if s == nil || c.Machine || c.Itself || s.own(c, system) {
		return nil, true
	}
	out := index.Kinds{}
	if m == nil || m.Index == nil {
		return out, true
	}
	for _, k := range m.Index.Kinds {
		if !s.SeesKind(c, system, k.Action, now) {
			continue
		}
		out[index.KindKey(k.Kind, k.Label)] = true
		if k.Kind == "group" && (k.Members == nil || s.SeesKind(c, system, k.Members.Action, now)) {
			out[index.MembersKey] = true
		}
	}
	return out, true
}

// Fields returns the fields of system whose values an AI tool of c may see. all is true where the
// rules say nothing about it: the machine's own settings decide alone.
func (s *Set) Fields(c Caller, system string, now time.Time) (fields []string, all bool) {
	if s == nil || c.Machine {
		return nil, true
	}
	if s.broken != nil {
		return nil, false
	}
	if s.own(c, system) {
		return nil, true
	}
	for r := range s.counting(c, system, now) {
		fields = append(fields, r.Fields...)
	}
	slices.Sort(fields)
	return slices.Compact(fields), false
}

// MayOK reports whether decider may give the OK that a change asker wants to make needs.
func (s *Set) MayOK(decider, asker string, need Need) bool {
	if s == nil {
		return true
	}
	if s.broken != nil || s.people[decider] == nil || s.people[asker] == nil {
		return false
	}
	if decider == asker && need.Self {
		return true
	}
	return slices.ContainsFunc(need.By, func(w contract.RuleWho) bool {
		if w.Person != "" {
			return w.Person == decider
		}
		return decider != asker && s.is(decider, w)
	})
}

// HasOK reports whether one of the people who gave their OK in ctx may give the one need asks for.
func (s *Set) HasOK(ctx context.Context, need Need) bool {
	asker := From(ctx).Person
	return slices.ContainsFunc(okFrom(ctx), func(p string) bool { return s.MayOK(p, asker, need) })
}

// Asker is the caller for work c asked for, now or earlier: c itself, or the person whose own
// computer this is when it isn't known who asked.
func (s *Set) Asker(c Caller) Caller {
	if c == (Caller{}) {
		c.Person = s.Here()
	}
	return c
}

// Here returns the person whose own computer this is, or "".
func (s *Set) Here() string {
	if s == nil || s.broken != nil || s.node == "" {
		return ""
	}
	return s.person(func(p *contract.RulePerson) bool { return slices.Contains(p.Nodes, s.node) })
}

// App returns the person the paired app with this key fingerprint belongs to, or "".
func (s *Set) App(fingerprint string) string {
	if s == nil || s.broken != nil || fingerprint == "" {
		return ""
	}
	return s.person(func(p *contract.RulePerson) bool { return slices.Contains(p.Apps, fingerprint) })
}

func (s *Set) person(is func(*contract.RulePerson) bool) string {
	for i := range s.doc.People {
		if is(&s.doc.People[i]) {
			return s.doc.People[i].ID
		}
	}
	return ""
}

// Name returns the name of a person or a group, or "" for one the rules don't have.
func (s *Set) Name(who contract.RuleWho) string {
	if s == nil || s.broken != nil {
		return ""
	}
	if p := s.people[who.Person]; p != nil {
		return p.Name
	}
	for _, g := range s.doc.Groups {
		if g.ID == who.Group {
			return g.Name
		}
	}
	return ""
}

// Broken returns why the rules can't be read, or nil.
func (s *Set) Broken() error {
	if s == nil {
		return nil
	}
	return s.broken
}
