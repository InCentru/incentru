// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"cmp"
	"context"
	"slices"
	"strings"
)

// Doable is something that can be done, such as a task.
type Doable struct {
	ID string
	// Titles are its title in each language a search may use.
	Titles []string
	// Kinds are the kinds of thing it is done to, none when it needs nothing picked.
	Kinds []string
}

// Doing is a Doable a search asks for, and what for.
type Doing struct {
	ID string
	// From are the words of the search that ask for it, and Rest those that say what for.
	From, Rest string
	// For is what Rest finds, among the kinds the Doable takes.
	For Answer
}

const (
	maxDoing = 5
	maxTries = 8 // the different things looked for to find out what a Doable is for
)

// Doing finds what q asks to do: "set a new password for nora" is the task that sets one, and
// Nora. The best comes first. It looks for nobody once ctx is done.
func (s *Searcher) Doing(ctx context.Context, q string, list []Doable, o Options) []Doing {
	r := s.read(q, o.Words)
	if len(r.fields) == 0 {
		return nil
	}
	// A word that already says who or what is looked for does not ask to do something.
	plain := make([]bool, len(r.fields))
	for _, i := range r.rest {
		plain[i] = true
	}
	type guess struct {
		at       int
		has      []bool // the fields that are words of the title
		n, words int
	}
	var guesses []guess
	for at, d := range list {
		best := guess{at: at}
		for _, title := range d.Titles {
			words := slices.DeleteFunc(strings.Fields(wordKeyOf(title)), o.Words.isSmall)
			g := guess{at: at, has: make([]bool, len(r.fields)), words: len(words)}
			asks := false
			met := make([]bool, len(words))
			for i, f := range r.fields {
				for w, word := range words {
					if !o.Words.isSmall(f.key) && !met[w] && alike(f.key, word) {
						met[w], g.has[i] = true, true
						g.n++
						asks = asks || plain[i]
						break
					}
				}
			}
			if g.n > 0 && (asks || g.n == g.words) && (g.n > best.n || (g.n == best.n && g.words < best.words)) {
				best = g
			}
		}
		if best.n > 0 {
			guesses = append(guesses, best)
		}
	}
	slices.SortStableFunc(guesses, func(a, b guess) int {
		return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.words, b.words))
	})
	answers := map[string]Answer{}
	find := func(rest string, kinds []string) (Answer, bool) {
		key := strings.Join(kinds, ",") + "\x00" + rest
		a, ok := answers[key]
		if !ok {
			if len(answers) == maxTries {
				return Answer{}, false
			}
			p := o
			p.Kinds, p.Narrow, p.Exact = kinds, false, true
			a = s.AskContext(ctx, rest, p)
			answers[key] = a
		}
		return a, a.Total > 0
	}
	var out []Doing
	for _, g := range guesses {
		if len(out) == maxDoing {
			break
		}
		d := list[g.at]
		var from, rest, after, between, before []string
		done, named := false, false
		first := slices.Index(g.has, true)
		last := len(g.has) - 1
		for !g.has[last] {
			last--
		}
		for i, f := range r.fields {
			if g.has[i] || (i > first && i < last && o.Words.isSmall(f.key)) {
				from = append(from, f.text)
				continue
			}
			named = named || !o.Words.isSmall(f.key)
			rest = append(rest, f.text)
			switch {
			case i > last:
				after = append(after, f.text)
			case i < first:
				before = append(before, f.text)
			default:
				between = append(between, f.text)
			}
		}
		x := Doing{ID: d.ID, From: strings.Join(from, " ")}
		if !named {
			out = append(out, x)
			continue
		}
		if len(d.Kinds) == 0 {
			continue
		}
		// "reset password for nora" has a word the title does not: who it is for stands after the
		// words of the title, between them or before them.
		tries := [][]string{rest, after, between, before}
		if len(before) > 1 {
			tries = append(tries, before[:len(before)-1], before[1:])
		}
		if len(after) > 1 {
			tries = append(tries, after[1:])
		}
		for _, words := range tries {
			if done || len(words) == 0 {
				continue
			}
			x.Rest = strings.Join(words, " ")
			x.For, done = find(x.Rest, d.Kinds)
		}
		if done {
			out = append(out, x)
		}
	}
	return out
}
