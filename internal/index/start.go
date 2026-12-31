// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

// Look is how many accounts of a system are in states worth a look.
type Look struct {
	Snap *Snapshot
	// States are the states the accounts are in, all of them at once.
	States []string
	Count  int
	// Query is the search that finds them.
	Query string
}

// looks are the states worth a look, and what a system has to say of its accounts, of any of the
// bits in each, for a count of them to mean something.
var looks = []struct {
	states []string
	needs  []uint8
}{
	{[]string{StateOffAccount, StateInGroups}, []uint8{bitOff | bitOn, bitGrouped}},
	{[]string{StateAdmin}, nil},
	{[]string{StateOneStep}, nil},
	{[]string{StateStale}, nil},
}

// WorthALook counts, for each system, the accounts in states worth a look. A system that does
// not say whether an account is in such a state has no count of it.
func (s *Searcher) WorthALook(w *Words) []Look {
	type tally struct {
		bits          uint8 // what the system says of any account
		admins, stale bool  // the system tells who is an administrator, and when somebody signed in
		steps         bool  // and who signs in with a second step
		counts        [4]int
	}
	old := yearAgo(time.Now())
	per := map[*Snapshot]*tally{}
	for i := range s.entries {
		en := &s.entries[i]
		if en.person == nil {
			continue
		}
		// A person counts once in each system, as they are one row of a search.
		type sums struct {
			hit  [4]bool
			seen int64
		}
		mine := map[*Snapshot]*sums{}
		for n := range en.parts {
			x := &en.parts[n]
			t := per[x.snap]
			if t == nil {
				t = &tally{}
				per[x.snap] = t
			}
			a := en.person.Accounts[n].Account
			t.bits |= x.bits
			t.admins = t.admins || !contains(a.NotKnown, "admin")
			t.steps = t.steps || a.TwoStep != nil
			t.stale = t.stale || x.seen != 0
			m := mine[x.snap]
			if m == nil {
				m = &sums{}
				mine[x.snap] = m
			}
			m.seen = max(m.seen, x.seen)
			for l, look := range looks {
				if look.states[0] == StateStale {
					continue
				}
				var want uint8
				for _, st := range look.states {
					want |= stateBits[st]
				}
				m.hit[l] = m.hit[l] || x.bits&want == want
			}
		}
		for sn, m := range mine {
			m.hit[3] = m.seen != 0 && m.seen < old
			for l, hit := range m.hit {
				if hit {
					per[sn].counts[l]++
				}
			}
		}
	}
	var out []Look
	for _, sn := range s.Snaps {
		t := per[sn]
		if t == nil {
			continue
		}
		for l, look := range looks {
			says := [4]bool{true, t.admins, t.steps, t.stale}[l]
			for _, need := range look.needs {
				says = says && t.bits&need != 0
			}
			if !says {
				continue
			}
			q := w.Say(KindPerson)
			for _, st := range look.states {
				q += " " + w.Say(st)
			}
			out = append(out, Look{Snap: sn, States: look.states, Count: t.counts[l], Query: q + " " + w.Say(WhatSystem) + ": " + sn.ConnName})
		}
	}
	return out
}

// openedFile keeps what was opened lately, sealed like the rest of the index.
const (
	openedFile = "opened"
	openedName = "incentru-index-opened"
	maxOpened  = 20
	// sameOpening is how soon opening the same page again is not worth writing down.
	sameOpening = time.Minute
)

// Opened is a page somebody opened: of the person ID, or of the group or thing Ref. It holds no
// names: both are hashes.
type Opened struct {
	ID  string    `json:"id,omitempty"`
	Ref string    `json:"ref,omitempty"`
	At  time.Time `json:"at"`
}

// Opened are the pages who opened lately, the last one first.
func (s *Store) Opened(who string) ([]Opened, error) {
	all, err := s.opened()
	return all[who], err
}

func (s *Store) opened() (map[string][]Opened, error) {
	b, err := os.ReadFile(filepath.Join(s.dir(), openedFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out map[string][]Opened
	return out, s.open(openedName, b, &out)
}

// Open notes that who opened a page.
func (s *Store) Open(who string, o Opened) error {
	if err := s.ensure(); err != nil {
		return err
	}
	unlock, err := fileutil.Lock(filepath.Join(s.dir(), openedFile+".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	all, err := s.opened()
	if err != nil || all == nil {
		all = map[string][]Opened{} // a list that can't be read starts again
	}
	list := all[who]
	same := func(x Opened) bool { return x.ID == o.ID && x.Ref == o.Ref }
	if len(list) > 0 && same(list[0]) && o.At.Sub(list[0].At) < sameOpening {
		return nil
	}
	list = append([]Opened{o}, slices.DeleteFunc(list, same)...)
	all[who] = list[:min(len(list), maxOpened)]
	b, err := s.seal(openedName, all)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), openedFile, b, 0o600)
}
