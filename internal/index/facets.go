// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"slices"
	"strings"
	"time"
)

// What a Value is.
const (
	WhatFact   = "fact"
	WhatGroup  = "group"
	WhatRole   = "role"
	WhatStatus = "status" // a thing's state, as its system names it
	WhatSystem = "system"
)

// maxValue is the longest value, in bytes, that a search knows.
const maxValue = 120

// Value is something the systems say of several entries: the value of a fact, a group or a role
// people have, a thing's state, or the system they are in.
type Value struct {
	What string
	// Label is the fact's label, as the integration wrote it, and Snap a system that has it.
	Label string
	Snap  *Snapshot
	Text  string

	key   string // the folded words of Text
	count int    // how many accounts, groups and records have it
}

// part is what one system says of an entry: an account of a person, or the group or record.
type part struct {
	snap *Snapshot
	sys  int32   // the value of the system
	vals []int32 // sys included
	bits uint8
	seen int64 // when the account last signed in, or 0
}

// The bits of a part: the states its system says it is in.
const (
	bitOff uint8 = 1 << iota
	bitOn
	bitAdmin
	bitOneStep
	bitGrouped
	bitOpen
	bitClosed
)

var stateBits = map[string]uint8{StateOffAccount: bitOff, StateOnAccount: bitOn, StateAdmin: bitAdmin, StateOneStep: bitOneStep,
	StateInGroups: bitGrouped, StateOpen: bitOpen, StateClosed: bitClosed}

type rawValue struct{ what, label, text string }

// facets are the values of all entries.
type facets struct {
	vals  []Value
	byKey map[string][]int32
	keys  []string // of byKey, sorted
	raw   map[rawValue]int32
	same  map[rawValue]int32 // by folded label and text
	tells map[string]bool    // the labels of the facts that say where people belong, folded
}

// id is the number of a value, which is added when it is new, or -1 for one nobody types.
func (f *facets) id(what, label, text string, snap *Snapshot) int32 {
	r := rawValue{what, label, text}
	if id, ok := f.raw[r]; ok {
		return id
	}
	id := int32(-1)
	if key := wordKeyOf(text); key != "" && len(text) <= maxValue {
		folded := rawValue{what, wordKeyOf(label), key}
		var ok bool
		if id, ok = f.same[folded]; !ok {
			id = int32(len(f.vals))
			f.vals = append(f.vals, Value{What: what, Label: label, Snap: snap, Text: strings.TrimSpace(text), key: key})
			f.same[folded] = id
			f.byKey[key] = append(f.byKey[key], id)
		}
	}
	f.raw[r] = id
	return id
}

func (f *facets) add(p *part, what, label, text string) {
	if id := f.id(what, label, text, p.snap); id >= 0 && !slices.Contains(p.vals, id) {
		p.vals = append(p.vals, id)
		f.vals[id].count++
	}
}

func (f *facets) facts(p *part, facts []Fact) {
	for _, x := range facts {
		f.add(p, WhatFact, x.Label, x.Value)
	}
}

// facet fills in the values of every entry.
func (s *Searcher) facet() {
	f := &s.facets
	f.byKey, f.raw, f.same = map[string][]int32{}, map[rawValue]int32{}, map[rawValue]int32{}
	names := map[*Snapshot]map[string]string{} // the groups' names, by lower-case id
	for _, sn := range s.Snaps {
		m := map[string]string{}
		for i := range sn.Groups {
			g := &sn.Groups[i]
			m[strings.ToLower(g.ID)] = cmpOr(g.Name, g.Email, g.ID)
		}
		names[sn] = m
	}
	start := func(sn *Snapshot) part {
		p := part{snap: sn}
		p.sys = f.id(WhatSystem, "", sn.ConnName, sn)
		if p.sys >= 0 {
			p.vals = append(p.vals, p.sys)
			f.vals[p.sys].count++
		}
		return p
	}
	for i := range s.entries {
		en := &s.entries[i]
		switch {
		case en.person != nil:
			for _, r := range en.person.Accounts {
				a, p := r.Account, start(r.Snap)
				if !contains(a.NotKnown, "off") {
					p.bits |= bitOn
					if a.Off {
						p.bits ^= bitOn | bitOff
					}
				}
				if a.Admin && !contains(a.NotKnown, "admin") {
					p.bits |= bitAdmin
				}
				if a.TwoStep != nil && !*a.TwoStep {
					p.bits |= bitOneStep
				}
				if !a.LastSignIn.IsZero() {
					p.seen = a.LastSignIn.Unix()
					en.seen = max(en.seen, p.seen)
				}
				for _, g := range a.Groups {
					f.add(&p, WhatGroup, "", cmpOr(names[r.Snap][strings.ToLower(g)], g))
					p.bits |= bitGrouped
				}
				for _, g := range en.person.Groups[r.Snap.Conn] {
					f.add(&p, WhatGroup, "", g)
					p.bits |= bitGrouped
				}
				for _, x := range a.Roles {
					f.add(&p, WhatRole, "", x)
				}
				f.facts(&p, a.Facts)
				en.parts = append(en.parts, p)
			}
		case en.group != nil:
			p := start(en.snap)
			f.add(&p, WhatGroup, "", cmpOr(en.group.Name, en.group.Email, en.group.ID))
			f.facts(&p, en.group.Facts)
			en.parts = []part{p}
		case en.record != nil:
			p := start(en.snap)
			f.add(&p, WhatStatus, "", en.record.State)
			if en.record.Open != nil {
				if *en.record.Open {
					p.bits |= bitOpen
				} else {
					p.bits |= bitClosed
				}
			}
			f.facts(&p, en.record.Facts)
			en.parts = []part{p}
		}
	}
	f.keys = make([]string, 0, len(f.byKey))
	for k := range f.byKey {
		f.keys = append(f.keys, k)
	}
	slices.Sort(f.keys)
	f.raw, f.same = nil, nil
	f.tell()
}

// yearAgo is the time before which a last sign-in is long ago.
func yearAgo(now time.Time) int64 { return now.AddDate(-1, 0, 0).Unix() }
