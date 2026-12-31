// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

const (
	pairsFile = "pairs"
	pairsName = "incentru-index-pairs"
	// maxPairs is how many answers are kept; the oldest go first.
	maxPairs = 5000
)

// What a Pair is about.
const (
	// PairDetail says whether two facts are the same detail, such as Department in one system and
	// Team in another.
	PairDetail = "detail"
	// PairValue says that two values of one detail mean the same, such as Finance in one system
	// and Finance & Admin in another.
	PairValue = "value"
	// PairThing says whether two groups or records are the same thing.
	PairThing = "thing"
)

// Pair is a person's answer about what is the same in two systems. The order of its ends says
// nothing.
type Pair struct {
	What string `json:"what"`
	// Kind is the kind of thing whose details they are, for PairDetail and PairValue.
	Kind string    `json:"kind,omitempty"`
	A    PairEnd   `json:"a"`
	B    PairEnd   `json:"b"`
	Same bool      `json:"same"`
	At   time.Time `json:"at"`
}

// PairEnd is one side of a Pair, in the connection Conn: the fact labelled Label for PairDetail,
// its value Value for PairValue, or the thing with the EntryRef Thing.
type PairEnd struct {
	Conn  string `json:"conn"`
	Label string `json:"label,omitempty"`
	Value string `json:"value,omitempty"`
	Thing string `json:"thing,omitempty"`
}

// ID names the answer by what it is about, whichever way round its ends are.
func (p Pair) ID() string {
	end := func(e PairEnd) string {
		return strings.Join([]string{e.Conn, e.Label, plainText(e.Value), e.Thing}, "\x00")
	}
	ends := []string{end(p.A), end(p.B)}
	slices.Sort(ends)
	sum := sha256.Sum256([]byte(strings.Join([]string{p.What, p.Kind, ends[0], ends[1]}, "\x01")))
	return hex.EncodeToString(sum[:])[:16]
}

func (e PairEnd) is(o PairEnd) bool {
	return e.Conn == o.Conn && e.Label == o.Label && e.Thing == o.Thing && plainText(e.Value) == plainText(o.Value)
}

// check refuses a pair that says nothing.
func (p Pair) check() error {
	full := func(e PairEnd) bool {
		switch p.What {
		case PairDetail:
			return e.Label != "" && e.Value == "" && e.Thing == ""
		case PairValue:
			return e.Label != "" && strings.TrimSpace(e.Value) != "" && e.Thing == ""
		case PairThing:
			return e.Label == "" && e.Value == "" && e.Thing != ""
		}
		return false
	}
	if !full(p.A) || !full(p.B) || p.A.Conn == "" || p.B.Conn == "" || p.A.Conn == p.B.Conn {
		return errors.New("a pair names one thing in each of two systems")
	}
	return nil
}

// Pairs are a person's answers about what is the same.
type Pairs []Pair

// say returns the answer about the ends a and b, and whether there is one.
func (ps Pairs) say(what, kind string, a, b PairEnd) (same, ok bool) {
	for _, p := range ps {
		if p.What == what && (what == PairThing || p.Kind == kind) && ((p.A.is(a) && p.B.is(b)) || (p.A.is(b) && p.B.is(a))) {
			return p.Same, true
		}
	}
	return false, false
}

// other is what the value of the end from is called at the fact of the end to, as a person said,
// or "" when nobody did.
func (ps Pairs) other(kind string, from, to PairEnd) string {
	for _, p := range ps {
		if p.What != PairValue || p.Kind != kind || !p.Same {
			continue
		}
		for _, x := range [][2]PairEnd{{p.A, p.B}, {p.B, p.A}} {
			if x[0].is(from) && x[1].Conn == to.Conn && x[1].Label == to.Label {
				return x[1].Value
			}
		}
	}
	return ""
}

// Pairs reads the saved answers about what is the same.
func (s *Store) Pairs() (Pairs, error) {
	b, err := os.ReadFile(filepath.Join(s.dir(), pairsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out Pairs
	err = s.open(pairsName, b, &out)
	return out, err
}

// SetPair saves an answer in place of an earlier one about the same two, and ForgetPair takes the
// answer about them back.
func (s *Store) SetPair(p Pair) error { return s.changePair(p, true) }

// ForgetPair takes back the answer about p's two ends.
func (s *Store) ForgetPair(p Pair) error { return s.changePair(p, false) }

func (s *Store) changePair(p Pair, keep bool) error {
	if err := p.check(); err != nil {
		return err
	}
	return s.updatePairs(func(all Pairs) Pairs {
		all = slices.DeleteFunc(all, func(x Pair) bool {
			_, ok := Pairs{x}.say(p.What, p.Kind, p.A, p.B)
			return ok
		})
		if keep {
			all = append(all, p)
		}
		return all[max(0, len(all)-maxPairs):]
	})
}

func (s *Store) updatePairs(f func(Pairs) Pairs) error {
	if err := s.ensure(); err != nil {
		return err
	}
	unlock, err := fileutil.Lock(filepath.Join(s.dir(), pairsFile+".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	all, err := s.Pairs()
	if err != nil {
		return err
	}
	b, err := s.seal(pairsName, f(all))
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), pairsFile, b, 0o600)
}

// dropPairs drops the answers about connections that are gone.
func (s *Store) dropPairs(gone func(conn string) bool) error {
	all, err := s.Pairs()
	about := func(p Pair) bool { return gone(p.A.Conn) || gone(p.B.Conn) }
	if err != nil || !slices.ContainsFunc(all, about) {
		return err
	}
	return s.updatePairs(func(all Pairs) Pairs { return slices.DeleteFunc(all, about) })
}
