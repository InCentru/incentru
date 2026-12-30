// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"slices"
	"strconv"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// Braked says which rule a plan is over, and by how much.
type Braked struct {
	Step string           `json:"step,omitempty"`
	Rule contract.OwnStop `json:"rule"`
	// N is how many things the change counts for, of the Read of its list when the rule is about a
	// share or when only one list has such changes; List is what that list is called.
	N    int      `json:"n"`
	Read int      `json:"read,omitempty"`
	List i18n.Msg `json:"list,omitzero"`
	// Last is how many there were the last time, when there was one.
	Last *int `json:"last,omitempty"`
	// Unknown says nobody can count the changes before the task runs, or say of what kind they are.
	Unknown bool `json:"unknown,omitempty"`
	// Msg says all of it, and Short without the name of the list.
	Msg   i18n.Msg `json:"msg"`
	Short i18n.Msg `json:"short"`
}

// BrakeError is what Start and Ask give for a plan that would change too much, unless a person let
// it go on (By.Released).
type BrakeError struct{ Msg i18n.Msg }

func (e *BrakeError) Error() string { return e.Msg.English() }

// hides says a change that can be of any kind may be one of this kind without being counted as one:
// it counts as changed.
func hides(kind string) bool { return kind != "" && kind != contract.KindChanged }

// takesAway says a kind takes something away.
func takesAway(kind string) bool {
	return kind == contract.KindTurnedOff || kind == contract.KindRemoved
}

// brake is the first of the rules the plan breaks, or nil.
func (p *Plan) brake(rules []contract.OwnStop, last *Counts) *Braked {
	all := p.AllKinds()
	for _, r := range rules {
		var b *Braked
		if r.MoreThanPercent != nil {
			b = p.overShare(r)
		} else {
			b = p.overNumber(r, all)
		}
		if b == nil {
			continue
		}
		if last != nil {
			n := last.Kinds.of(r.Of)
			b.Last = &n
		}
		b.words()
		return b
	}
	return nil
}

func (p *Plan) overNumber(r contract.OwnStop, all Kinds) *Braked {
	n, most := all.of(r.Of), *r.MoreThan
	b := &Braked{Rule: r, N: n}
	switch {
	case len(all.Open) > 0 && (r.Of == "" || slices.Contains(all.Open, r.Of)):
		b.Unknown = true
		return b
	case n > most:
	case hides(r.Of) && n+all.Unsure > most:
		b.N, b.Unknown = n+all.Unsure, true
		return b
	default:
		return nil
	}
	// The list is named when all of them are in it.
	for _, s := range p.Systems {
		if s.Off || s.LeftOut != nil {
			continue
		}
		t := s.listCounts()
		if t != nil && t.Kinds.of(r.Of) == n && t.Touched.of(r.Of) == n {
			b.Step = s.Stage
			b.Read, b.List = t.Read, t.From
		}
	}
	return b
}

// listCounts includes a single action repeated for each item in a supplied
// version 1 file. Its denominator is the source before filtering.
func (s *System) listCounts() *Things {
	if s.Things != nil || s.Each == nil || s.Each.Read == 0 {
		return s.Things
	}
	k := (&Plan{Systems: []*System{s}}).kinds()
	return &Things{Read: s.Each.Read, From: i18n.M(s.Each.Title), Kinds: k, Touched: k}
}

// overShare judges each list by itself.
func (p *Plan) overShare(r contract.OwnStop) *Braked {
	for _, s := range p.Systems {
		if s.Off || s.LeftOut != nil {
			continue
		}
		t := s.listCounts()
		if t == nil {
			continue
		}
		n, read := t.Touched.of(r.Of), max(t.Read, 1)
		over := func(n int) bool { return n*100 > *r.MoreThanPercent*read }
		b := &Braked{Rule: r, N: n, Read: t.Read, List: t.From, Step: s.Stage}
		switch {
		case over(n):
			return b
		case hides(r.Of) && over(n+t.Touched.Unsure):
			b.N, b.Unknown = n+t.Touched.Unsure, true
			return b
		}
	}
	return nil
}

// Plain is Msg without what the list is called.
func (b *Braked) Plain() i18n.Msg {
	m := i18n.F("%s %s", b.Short, mostMsg(b.Rule))
	if b.Last != nil && !b.Unknown {
		m = i18n.F("%s %s", m, i18n.F("Last time it was %s.", i18n.V(strconv.Itoa(*b.Last))))
	}
	return m
}

func (b *Braked) words() {
	n, of := i18n.V(strconv.Itoa(b.N)), i18n.V(strconv.Itoa(b.Read))
	var short, long i18n.Msg
	switch {
	case b.Unknown:
		short = i18n.F("It is not known before the task runs how much it would take away.")
		if !takesAway(b.Rule.Of) {
			short = i18n.F("It is not known before the task runs how much it would change.")
		}
		long = short
	case b.Rule.Of == contract.KindMade:
		short, long = i18n.F("%s would be made.", n), i18n.F("%s would be made, from %s in %s.", n, of, b.List)
	case b.Rule.Of == contract.KindChanged:
		short, long = i18n.F("%s would be changed.", n), i18n.F("%s of %s in %s would be changed.", n, of, b.List)
	case b.Rule.Of == contract.KindTurnedOff:
		short, long = i18n.F("%s would be turned off.", n), i18n.F("%s of %s in %s would be turned off.", n, of, b.List)
	case b.Rule.Of == contract.KindRemoved:
		short, long = i18n.F("%s would be removed.", n), i18n.F("%s of %s in %s would be removed.", n, of, b.List)
	default:
		short, long = i18n.F("%s would be made, changed or taken away.", n), i18n.F("%s of %s in %s would be made, changed or taken away.", n, of, b.List)
	}
	if b.Read == 0 {
		long = short
	}
	b.Short, b.Msg = short, i18n.F("%s %s", long, mostMsg(b.Rule))
	if b.Last != nil && !b.Unknown {
		b.Msg = i18n.F("%s %s", b.Msg, i18n.F("Last time it was %s.", i18n.V(strconv.Itoa(*b.Last))))
	}
}

func mostMsg(r contract.OwnStop) i18n.Msg {
	if r.MoreThanPercent != nil {
		return i18n.F("At most %s of the list is allowed.", i18n.V(strconv.Itoa(*r.MoreThanPercent)+"%"))
	}
	return i18n.F("At most %s are allowed.", i18n.V(strconv.Itoa(*r.MoreThan)))
}

// StopWords say a rule in words.
func StopWords(r contract.OwnStop) i18n.Msg {
	n := ""
	if r.MoreThanPercent != nil {
		n = strconv.Itoa(*r.MoreThanPercent) + "%"
	} else {
		n = strconv.Itoa(*r.MoreThan)
	}
	switch r.Of {
	case contract.KindMade:
		return i18n.F("Stops when more than %s would be made", i18n.V(n))
	case contract.KindChanged:
		return i18n.F("Stops when more than %s would be changed", i18n.V(n))
	case contract.KindTurnedOff:
		return i18n.F("Stops when more than %s would be turned off", i18n.V(n))
	case contract.KindRemoved:
		return i18n.F("Stops when more than %s would be removed", i18n.V(n))
	}
	return i18n.F("Stops when more than %s would be made, changed or taken away", i18n.V(n))
}
