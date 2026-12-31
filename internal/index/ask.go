// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"cmp"
	"context"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// What a Condition can be besides what a Value is.
const (
	WhatState = "state" // one of the states, such as StateOffAccount
	WhatKind  = "kind"
	WhatName  = "name"   // part of a name, an address, a login or an id
	WhatOf    = "person" // things that belong to a person
)

const (
	maxFields  = 16 // the words of a search that are read
	maxSpan    = 8  // the words of a value
	maxLabel   = 6  // the words that say what a value is
	maxNarrow  = 9
	perLabel   = 3    // the values of one fact among those that narrow a result
	maxOwners  = 1000 // the people whose things a search lists at once
	maxOthers  = 5
	maxPartial = 200 // the values one part of a value can mean
)

// Condition is one thing a search asks for, as it was understood.
type Condition struct {
	What string
	// Label is the label of the fact, and Snap a system that has it. For a kind it is the
	// integration's name for it, or "" for all things of the kind.
	Label string
	Snap  *Snapshot
	// Value is the value as the system writes it, the kind, the state, or the typed part of a name.
	Value string
	// From is the piece of the search it was read from, and Without the search with that piece
	// taken out.
	From, Without string
	// Others are what else the piece means: whatever fits one of the meanings is found.
	Others []Condition
}

// Narrow is a value that some of the results have.
type Narrow struct {
	What  string
	Label string
	Snap  *Snapshot
	Value string
	Count int
	// Query is the search with the value added.
	Query string
}

// Answer is what a search found.
type Answer struct {
	Conditions []Condition
	// Total counts everything that fits, Rows are the best of it in order, of every kind, and
	// Groups the best of each kind.
	Total  int
	Rows   []Hit
	Groups []ResultGroup
	Narrow []Narrow
	// Closest says that nothing fits, and the rows are those with the closest names.
	Closest bool
}

// field is a word of the search, as it was typed.
type field struct{ text, key string }

type kindSel struct {
	kind, label string
	snap        *Snapshot
}

// claim is a piece of the search, the fields from from up to to, that was understood.
type claim struct {
	from, to int
	vals     []int32
	kinds    []kindSel
	states   []string
	// left and right are how many fields before and after it say what it is, such as "group".
	left, right int
}

func (c *claim) labelled() bool  { return c.left+c.right > 0 }
func (c *claim) onlyKind() bool  { return len(c.kinds) > 0 && len(c.vals)+len(c.states) == 0 }
func (c *claim) onlyState() bool { return len(c.states) > 0 && len(c.vals)+len(c.kinds) == 0 }

// reading is a search taken apart.
type reading struct {
	fields []field
	claims []*claim
	rest   []int  // the fields that are part of a name
	small  []bool // the fields that were dropped
}

// key is the fields from i up to j as they are compared.
func (r *reading) key(i, j int) string {
	keys := make([]string, 0, j-i)
	for _, f := range r.fields[i:j] {
		keys = append(keys, f.key)
	}
	return strings.Join(keys, " ")
}

func (r *reading) typed(i, j int) string {
	texts := make([]string, 0, j-i)
	for _, f := range r.fields[i:j] {
		texts = append(texts, f.text)
	}
	return strings.Join(texts, " ")
}

// without is the search with the fields from i up to j taken out, and the small words before them.
func (r *reading) without(i, j int) string {
	for i > 0 && r.small[i-1] {
		i--
	}
	return strings.TrimSpace(r.typed(0, i) + " " + r.typed(j, len(r.fields)))
}

// fieldsOf are the words of q. Punctuation by itself is none.
func fieldsOf(q string) []field {
	var out []field
	for _, t := range strings.Fields(q) {
		if k := wordKeyOf(t); k != "" {
			if out = append(out, field{t, k}); len(out) == maxFields {
				break
			}
		}
	}
	return out
}

// read understands q: the longest pieces first, and in each the values of the systems, their
// kinds and the states. What is left is part of a name.
func (s *Searcher) read(q string, w *Words) *reading {
	r := &reading{fields: fieldsOf(q)}
	n := len(r.fields)
	r.small = make([]bool, n)
	taken := make([]*claim, n)
	kinds := s.kindWords(w)
	claimed := func(from, to int) bool {
		return slices.ContainsFunc(taken[from:to], func(c *claim) bool { return c != nil })
	}
	// "Office: Berlin" says outright what is meant.
	for i := 1; i < n; i++ {
		if !strings.HasSuffix(r.fields[i-1].text, ":") {
			continue
		}
	said:
		for size := min(n-i, maxSpan); size > 0; size-- {
			vals := s.facets.byKey[r.key(i, i+size)]
			for before := min(i, maxLabel); before > 0 && len(vals) > 0 && !claimed(i-before, i+size); before-- {
				if fit := s.labelled(r.key(i-before, i), vals, w); len(fit) > 0 {
					c := &claim{from: i, to: i + size, left: before, vals: fit}
					for x := i - before; x < i+size; x++ {
						taken[x] = c
					}
					r.claims = append(r.claims, c)
					break said
				}
			}
		}
	}
	for size := min(n, maxSpan); size > 0; size-- {
		for i := 0; i+size <= n; i++ {
			if claimed(i, i+size) {
				continue
			}
			key := r.key(i, i+size)
			if size == 1 && (n > 1 && w.isSmall(key) || utf8.RuneCountInString(key) < 2) && !s.saidBefore(r, i, w) {
				continue
			}
			c := s.meaning(key, w, kinds)
			if c == nil {
				continue
			}
			c.from, c.to = i, i+size
			for x := i; x < i+size; x++ {
				taken[x] = c
			}
			r.claims = append(r.claims, c)
		}
	}
	slices.SortFunc(r.claims, func(a, b *claim) int { return cmp.Compare(a.from, b.from) })
	for _, c := range r.claims {
		if len(c.vals) > 0 && !c.labelled() {
			s.takeLabel(r, c, taken, w)
		}
	}
	r.claims = slices.DeleteFunc(r.claims, func(c *claim) bool { return !slices.Contains(taken, c) })
	named := len(r.claims) > 0
	for i, f := range r.fields {
		if taken[i] == nil && !w.isSmall(f.key) {
			r.rest = append(r.rest, i)
			named = true
		}
	}
	for i, f := range r.fields {
		switch {
		case taken[i] != nil || !w.isSmall(f.key):
		case named:
			r.small[i] = true
		default: // nothing but small words: they are what is looked for
			r.rest = append(r.rest, i)
		}
	}
	return r
}

// kindWords are the words for the kinds the systems have, as their integrations name them and in
// general.
func (s *Searcher) kindWords(w *Words) map[string][]kindSel {
	out := map[string][]kindSel{}
	add := func(key string, k kindSel) {
		if key != "" && !slices.ContainsFunc(out[key], func(x kindSel) bool { return x.kind == k.kind && (x.label == k.label || x.label == "") }) {
			out[key] = append(out[key], k)
		}
	}
	has := map[string]bool{}
	for _, k := range s.kinds {
		has[k.kind] = true
	}
	if w != nil {
		for key, kinds := range w.kinds {
			for _, k := range kinds {
				if has[k] {
					add(key, kindSel{kind: k})
				}
			}
		}
	}
	for _, k := range s.kinds {
		if k.kind == KindPerson || k.kind == KindGroup {
			k.label = "" // people and groups are listed as one, whatever a system calls them
			add(wordKeyOf(s.kindLabel(k.kind, k.snap)), k)
			add(wordKeyOf(w.text(k.snap, s.kindLabel(k.kind, k.snap))), k)
			continue
		}
		add(wordKeyOf(k.label), k)
		add(wordKeyOf(w.text(k.snap, k.label)), k)
	}
	return out
}

func (s *Searcher) kindLabel(kind string, snap *Snapshot) string { return snap.Labels[kind] }

// meaning is all that key means, or nil. When nothing is written just so, a word with another
// ending is the same one, unless somebody is called what was typed.
func (s *Searcher) meaning(key string, w *Words, kinds map[string][]kindSel) *claim {
	c := &claim{vals: s.facets.byKey[key], kinds: kinds[key]}
	if w != nil {
		c.states = w.states[key]
	}
	if len(c.vals)+len(c.kinds)+len(c.states) > 0 {
		return c
	}
	last := key[strings.LastIndexByte(key, ' ')+1:]
	if utf8.RuneCountInString(last) < 4 || hasDigit(last) || (last == key && s.isName(key)) {
		return nil
	}
	f := &s.facets
	for cut := 1; cut <= 2 && len(last)-cut >= 4; cut++ {
		c.vals = append(c.vals, f.byKey[key[:len(key)-cut]]...)
	}
	for i := sort.SearchStrings(f.keys, key); i < len(f.keys) && strings.HasPrefix(f.keys[i], key); i++ {
		if len(f.keys[i])-len(key) <= 2 && !strings.Contains(f.keys[i][len(key):], " ") {
			c.vals = append(c.vals, f.byKey[f.keys[i]]...)
		}
	}
	for k, sel := range kinds {
		if alike(k, key) {
			c.kinds = append(c.kinds, sel...)
		}
	}
	slices.SortFunc(c.kinds, func(a, b kindSel) int { return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.label, b.label)) })
	if len(c.vals)+len(c.kinds) == 0 {
		return nil
	}
	return c
}

// isName says that a person has the word in their name.
func (s *Searcher) isName(word string) bool {
	i, ok := slices.BinarySearch(s.tokens, word)
	return ok && s.names[i]
}

// labelFits says whether the value v is what key calls it: the label of its fact, or a word for
// a group, a role, a state or a system.
func (s *Searcher) labelFits(key string, v *Value, w *Words) bool {
	if v.What == WhatFact {
		return key == wordKeyOf(v.Label) || key == wordKeyOf(w.text(v.Snap, v.Label))
	}
	return w != nil && slices.Contains(w.labels[key], v.What)
}

// labelled are those of vals that are what key calls them.
func (s *Searcher) labelled(key string, vals []int32, w *Words) []int32 {
	var out []int32
	for _, id := range vals {
		if s.labelFits(key, &s.facets.vals[id], w) {
			out = append(out, id)
		}
	}
	return out
}

// saidBefore says that the field before i says what the field i is, so that even a small word or
// a letter is a value, as in "grade a".
func (s *Searcher) saidBefore(r *reading, i int, w *Words) bool {
	vals := s.facets.byKey[r.fields[i].key]
	for size := 1; size <= min(i, maxLabel); size++ {
		if len(s.labelled(r.key(i-size, i), vals, w)) > 0 {
			return true
		}
	}
	return false
}

// takeLabel finds the words before or after the claim that say what its value is, and keeps only
// the values that are that.
func (s *Searcher) takeLabel(r *reading, c *claim, taken []*claim, w *Words) {
	// A word for a kind can be the label: it is "group" in "group Staff".
	try := func(from, to int) bool {
		for _, t := range taken[from:to] {
			if t != nil && (t == c || !t.onlyKind() || t.from < from || t.to > to) {
				return false
			}
		}
		vals := s.labelled(r.key(from, to), c.vals, w)
		if len(vals) == 0 {
			return false
		}
		c.vals, c.kinds, c.states = vals, nil, nil
		for i := from; i < to; i++ {
			taken[i] = c
		}
		return true
	}
	// A small word may stand between, as in "department of finance".
	for gap := 0; gap <= 1; gap++ {
		if gap == 1 && (c.from == 0 || taken[c.from-1] != nil || !w.isSmall(r.fields[c.from-1].key)) {
			break
		}
		for size := min(c.from-gap, maxLabel); size > 0; size-- {
			if try(c.from-gap-size, c.from-gap) {
				c.left = size + gap
				if gap == 1 {
					taken[c.from-1] = c
				}
				return
			}
		}
	}
	for size := min(len(r.fields)-c.to, maxLabel); size > 0; size-- {
		if try(c.to, c.to+size) {
			c.right = size
			return
		}
	}
}

// clause is a condition ready to be tested: an entry fits when anything in it does.
type clause struct {
	vals    []bool // by the number of the value
	kinds   []kindSel
	bits    uint8
	stale   bool
	names   []bool // the entries whose name has the words
	of      *owners
	oneFact string // the label, when the clause is about one fact
}

// owners are the people whose things are looked for.
type owners struct {
	list   []*Person
	links  map[string]bool // what a link to one of them can say: addresses, and logins and ids by connection
	groups map[rawValue]bool
}

// plan is the clauses of a search.
type plan struct {
	clauses []*clause
	account uint8  // what one account has to be, all at once
	stale   bool   // not signed in for a year
	scope   []bool // the systems asked for, by the number of the value; nil means all
	whole   []bool // the entries with every typed word in their name
	now     int64
}

// plan makes the clauses of the reading. rest is the entries that fit the part of a name, nil
// when no word is left.
func (s *Searcher) plan(ctx context.Context, r *reading, rest []bool, now time.Time) *plan {
	p := &plan{now: yearAgo(now)}
	things := slices.ContainsFunc(r.claims, func(c *claim) bool {
		return c.onlyKind() && slices.ContainsFunc(c.kinds, func(k kindSel) bool { return k.kind != KindPerson })
	})
	var kinds *clause
	facts := map[string]*clause{}
	for _, c := range r.claims {
		switch {
		case c.onlyKind():
			// "tickets and orders" asks for either.
			if kinds == nil {
				kinds = &clause{}
				p.clauses = append(p.clauses, kinds)
			}
			kinds.kinds = append(kinds.kinds, c.kinds...)
			continue
		case c.onlyState() && !slices.Contains(c.states, StateOpen) && !slices.Contains(c.states, StateClosed) && len(c.states) == 1:
			if c.states[0] == StateStale {
				p.stale = true
			} else {
				p.account |= stateBits[c.states[0]]
			}
			continue
		}
		cl := &clause{vals: make([]bool, len(s.facets.vals)), kinds: c.kinds}
		label, one, systems := "", len(c.vals) > 0, len(c.vals) > 0
		for i, id := range c.vals {
			v := &s.facets.vals[id]
			cl.vals[id] = true
			l := v.What + "\x00" + wordKeyOf(v.Label)
			one = one && (i == 0 || l == label) && v.What != WhatGroup && v.What != WhatRole
			systems = systems && v.What == WhatSystem
			label = l
		}
		for _, st := range c.states {
			cl.bits |= stateBits[st]
			cl.stale = cl.stale || st == StateStale
		}
		if !c.labelled() {
			words := strings.Fields(r.key(c.from, c.to))
			cl.names = s.titled(ctx, words)
			if things {
				cl.of = s.owners(cl.names)
			}
		}
		if systems {
			if p.scope == nil {
				p.scope = make([]bool, len(s.facets.vals))
			}
			for _, id := range c.vals {
				p.scope[id] = true
			}
		}
		// Two values of one fact are either: nobody works in two offices.
		if old := facts[label]; one && old != nil {
			old.join(cl)
			continue
		}
		if one {
			cl.oneFact = label
			facts[label] = cl
		}
		p.clauses = append(p.clauses, cl)
	}
	if rest != nil {
		cl := &clause{names: rest}
		if things {
			cl.of = s.owners(rest)
		}
		p.clauses = append(p.clauses, cl)
	}
	return p
}

func (c *clause) join(d *clause) {
	for i, on := range d.vals {
		c.vals[i] = c.vals[i] || on
	}
	c.kinds = append(slices.Clone(c.kinds), d.kinds...)
	c.bits |= d.bits
	c.stale = c.stale || d.stale
	switch {
	case c.names == nil:
		c.names = d.names
	case d.names != nil:
		for i, on := range d.names {
			c.names[i] = c.names[i] || on
		}
	}
	if c.of == nil {
		c.of = d.of
	}
}

// owners are the people among entries, or nil when there are none or too many.
func (s *Searcher) owners(entries []bool) *owners {
	o := &owners{links: map[string]bool{}, groups: map[rawValue]bool{}}
	for e, ok := range entries {
		p := s.entries[e].person
		if !ok || p == nil {
			continue
		}
		if len(o.list) == maxOwners {
			return nil
		}
		o.list = append(o.list, p)
		for _, r := range p.Accounts {
			for _, m := range r.Account.AllEmails() {
				o.links[m] = true
			}
			for _, k := range []string{r.Account.ID, r.Account.Login} {
				if k = strings.ToLower(strings.TrimSpace(k)); k != "" {
					o.links[r.Snap.Conn+"\x00"+k] = true
				}
			}
			for _, g := range s.People.AccountGroups(r) {
				o.groups[rawValue{what: r.Snap.Conn, text: strings.ToLower(g)}] = true
			}
		}
	}
	if len(o.list) == 0 {
		return nil
	}
	return o
}

// have says that the group or record belongs to one of the people.
func (o *owners) have(en *entry) bool {
	switch {
	case en.group != nil:
		for _, name := range []string{cmpOr(en.group.Name, en.group.Email, en.group.ID), en.group.ID} {
			if o.groups[rawValue{what: en.snap.Conn, text: strings.ToLower(name)}] {
				return true
			}
		}
	case en.record != nil:
		for _, l := range en.record.Links {
			if l.Kind != KindPerson {
				continue
			}
			for _, v := range l.Values {
				v = strings.ToLower(strings.TrimSpace(v))
				if o.links[v] || o.links[en.snap.Conn+"\x00"+v] {
					return true
				}
			}
		}
	}
	return false
}

func (p *plan) inScope(x *part) bool { return p.scope == nil || (x.sys >= 0 && p.scope[x.sys]) }

// fits says whether the entry e fits every condition.
func (p *plan) fits(s *Searcher, e int) bool {
	if p.whole != nil && p.whole[e] {
		return true
	}
	en := &s.entries[e]
	if p.account != 0 || p.stale {
		var seen int64
		ok := p.account == 0
		for i := range en.parts {
			if x := &en.parts[i]; p.inScope(x) {
				ok = ok || x.bits&p.account == p.account
				seen = max(seen, x.seen)
			}
		}
		if !ok || (p.stale && (seen == 0 || seen >= p.now)) {
			return false
		}
	}
	for _, c := range p.clauses {
		if !p.meets(en, e, c) {
			return false
		}
	}
	return true
}

func (p *plan) meets(en *entry, e int, c *clause) bool {
	if c.names != nil && c.names[e] {
		return true
	}
	for _, k := range c.kinds {
		if k.kind == en.kind && (k.label == "" || k.label == en.label()) {
			return true
		}
	}
	var seen int64
	for i := range en.parts {
		x := &en.parts[i]
		if !p.inScope(x) {
			continue
		}
		seen = max(seen, x.seen)
		if x.bits&c.bits != 0 {
			return true
		}
		if c.vals != nil {
			for _, id := range x.vals {
				if c.vals[id] {
					return true
				}
			}
		}
	}
	return (c.stale && seen != 0 && seen < p.now) || (c.of != nil && c.of.have(en))
}

// having are the entries that have every word, in any of their names, addresses, logins and ids.
// With typos, a word one or two letters off counts too. best tells how well each entry fits.
func (s *Searcher) having(ctx context.Context, words []string, typos bool) (fits []bool, best []int32) {
	cnt := make([]uint8, len(s.entries))
	fits, best = make([]bool, len(s.entries)), make([]int32, len(s.entries))
	for wi, w := range words {
		k := 0
		if n := utf8.RuneCountInString(w); typos && n >= 8 {
			k = 2
		} else if typos && (n >= 4 || (n == 3 && len(words) > 1)) {
			k = 1
		}
		some := false
		s.match(ctx, w, k, func(post []int32, q int32) {
			for _, e := range post {
				if cnt[e] == uint8(wi) {
					cnt[e]++
					best[e] += q
					some = true
				}
			}
		})
		if !some {
			return fits, best
		}
	}
	for e, c := range cnt {
		fits[e] = int(c) == len(words)
	}
	return fits, best
}

// titled are the entries whose name has a word that starts with each of words.
func (s *Searcher) titled(ctx context.Context, words []string) []bool {
	fits, _ := s.having(ctx, words, false)
	for e, ok := range fits {
		if ok {
			fits[e] = hasWords(s.entries[e].name, words)
		}
	}
	return fits
}

func hasWords(name string, words []string) bool {
	for _, w := range words {
		if !hasWord(name, w) {
			return false
		}
	}
	return true
}

// hasWord says that a word of name starts with w.
func hasWord(name, w string) bool {
	for at := 0; ; at++ {
		i := strings.Index(name[at:], w)
		if i < 0 {
			return false
		}
		if at += i; at == 0 || name[at-1] == ' ' {
			return true
		}
	}
}

// hasDigit says that a word is a number, a date or a code, which has no other endings.
func hasDigit(word string) bool { return strings.ContainsFunc(word, unicode.IsDigit) }

func hasWholeWords(text string, words []string) bool {
	has := strings.Fields(text)
	return !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(has, w) })
}

// split are the words of the fields at, each whole when something is called so, such as an
// address, and in its parts otherwise.
func (s *Searcher) split(r *reading, at []int) []string {
	var out []string
	for _, i := range at {
		if w := Fold(r.fields[i].text); s.hasPrefix(w) {
			out = append(out, w)
			continue
		}
		out = append(out, strings.Fields(r.fields[i].key)...)
	}
	return out
}

// partial makes claims of the words left that are a part of a value, such as "finance" of
// "Finance and legal", or the start of one that is still being typed. With typos, of those that
// are a value but for a letter. all takes the words that are part of a name too, and whole only
// whole words, as Options.WholeWords says.
func (s *Searcher) partial(r *reading, all, typos, whole bool) *reading {
	out := *r
	out.claims, out.rest = slices.Clone(r.claims), nil
	f := &s.facets
	claimOf := func(from, to int) *claim {
		key := r.key(from, to)
		words := strings.Fields(key)
		c := &claim{from: from, to: to}
		if whole && (typos || hasDigit(key)) {
			return c
		}
		for id := range f.vals {
			v := &f.vals[id]
			if whole && !hasWholeWords(v.key, words) {
				continue
			}
			if (typos && within(key, v.key, 1)) || (!typos && hasWords(v.key, words)) {
				c.vals = append(c.vals, int32(id))
			}
		}
		slices.SortStableFunc(c.vals, func(a, b int32) int { return cmp.Compare(f.vals[b].count, f.vals[a].count) })
		c.vals = c.vals[:min(len(c.vals), maxPartial)]
		return c
	}
	for n := 0; n < len(r.rest); {
		// Several words side by side may be the parts of one value.
		i, end := r.rest[n], n+1
		for end < len(r.rest) && r.rest[end] == r.rest[end-1]+1 {
			end++
		}
		if all && end > n+1 {
			if c := claimOf(i, r.rest[end-1]+1); len(c.vals) > 0 {
				out.claims = append(out.claims, c)
				n = end
				continue
			}
		}
		n++
		key := r.fields[i].key
		named := !all && !typos && s.hasPrefix(Fold(r.fields[i].text))
		if named || utf8.RuneCountInString(key) < 2 || (typos && len(key) < 5) {
			out.rest = append(out.rest, i)
			continue
		}
		if c := claimOf(i, i+1); len(c.vals) > 0 {
			out.claims = append(out.claims, c)
		} else {
			out.rest = append(out.rest, i)
		}
	}
	if len(out.claims) == len(r.claims) {
		return nil
	}
	slices.SortFunc(out.claims, func(a, b *claim) int { return cmp.Compare(a.from, b.from) })
	return &out
}

// Ask finds what q asks for: the values, kinds and states it names, and the names its other words
// are part of.
func (s *Searcher) Ask(q string, o Options) Answer {
	return s.AskContext(context.Background(), q, o)
}

// AskContext is Ask for a search that can be stopped while it goes through large lists. It finds
// nothing once ctx is done.
func (s *Searcher) AskContext(ctx context.Context, q string, o Options) Answer {
	now := time.Now()
	r := s.read(q, o.Words)
	if (len(r.fields) == 0 && !o.List) || len(s.entries) == 0 {
		return Answer{}
	}
	run := func(r *reading, typos bool) ([]int32, []int32, *plan) {
		var rest []bool
		var best []int32
		if len(r.rest) > 0 {
			rest, best = s.having(ctx, s.split(r, r.rest), typos)
		}
		p := s.plan(ctx, r, rest, now)
		if !typos && len(r.claims) > 0 {
			p.whole = s.titled(ctx, strings.Fields(r.key(0, len(r.fields))))
		}
		return s.fitting(ctx, p, o), best, p
	}
	found, best, p := run(r, false)
	closest := false
	if len(found) == 0 && len(r.rest) > 0 {
		again := func(next *reading, typos bool) bool {
			if next == nil || len(found) > 0 || ctx.Err() != nil {
				return false
			}
			f, b, np := run(next, typos)
			if len(f) == 0 {
				return false
			}
			r, found, best, p = next, f, b, np
			return true
		}
		again(s.partial(r, false, false, o.WholeWords), false)
		again(s.partial(r, true, false, o.WholeWords), false)
		if !o.Exact {
			closest = again(r, true)
			again(s.partial(r, true, true, o.WholeWords), false)
		}
		if len(found) == 0 && len(r.claims) > 0 && !o.Exact {
			// The words of the conditions may be a name too.
			names := &reading{fields: r.fields, small: r.small}
			for i := range r.fields {
				if !r.small[i] {
					names.rest = append(names.rest, i)
				}
			}
			closest = again(names, true)
		}
	}
	if ctx.Err() != nil {
		return Answer{}
	}
	a := Answer{Closest: closest, Conditions: s.conditions(r, p, o.Words)}
	if !closest {
		a.Total = len(found)
		best = nil
	}
	s.collect(&a, r, found, best, o)
	if o.Narrow && a.Total > 1 {
		a.Narrow = s.narrow(q, r, p, found, o.Words)
	}
	return a
}

// fitting are the entries that fit the plan and the options.
func (s *Searcher) fitting(ctx context.Context, p *plan, o Options) []int32 {
	var out []int32
	for e := range s.entries {
		if e%512 == 0 && ctx.Err() != nil {
			return nil
		}
		if !p.fits(s, e) {
			continue
		}
		en := &s.entries[e]
		if len(o.Kinds) > 0 && !slices.Contains(o.Kinds, en.kind) || !s.inSystems(en, o.Systems) {
			continue
		}
		if o.Only != nil && en.person == nil && !o.Only(en.snap, en.group, en.record) {
			continue
		}
		out = append(out, int32(e))
	}
	return out
}

// conditions are what the reading understood, in the order it was typed.
func (s *Searcher) conditions(r *reading, p *plan, w *Words) []Condition {
	var out []Condition
	for _, c := range r.claims {
		from, to := c.from-c.left, c.to+c.right
		var all []Condition
		seen := map[string]bool{}
		add := func(x Condition) {
			if k := x.What + "\x00" + x.Label + "\x00" + x.Value; !seen[k] {
				seen[k] = true
				all = append(all, x)
			}
		}
		for _, k := range c.kinds {
			add(Condition{What: WhatKind, Label: k.label, Snap: k.snap, Value: k.kind})
		}
		for _, st := range c.states {
			add(Condition{What: WhatState, Value: st})
		}
		vals := slices.Clone(c.vals)
		slices.SortStableFunc(vals, func(a, b int32) int { return cmp.Compare(s.facets.vals[b].count, s.facets.vals[a].count) })
		for _, id := range vals {
			v := &s.facets.vals[id]
			add(Condition{What: v.What, Label: v.Label, Snap: v.Snap, Value: v.Text})
		}
		x := all[0]
		x.From, x.Without = r.typed(from, to), r.without(from, to)
		x.Others = all[1:min(len(all), maxOthers+1)]
		out = append(out, x)
	}
	if len(r.rest) == 0 {
		return out
	}
	// The words of a name are one condition for each run of them.
	of := (*owners)(nil)
	if n := len(p.clauses); n > 0 {
		of = p.clauses[n-1].of
	}
	for i := 0; i < len(r.rest); {
		j := i + 1
		for j < len(r.rest) && r.rest[j] == r.rest[j-1]+1 {
			j++
		}
		from, to := r.rest[i], r.rest[j-1]+1
		x := Condition{What: WhatName, Value: r.typed(from, to), From: r.typed(from, to), Without: r.without(from, to)}
		if of != nil {
			x.What = WhatOf
			if len(of.list) == 1 && i == 0 && j == len(r.rest) {
				x.Value = of.list[0].Name
			}
		}
		out = append(out, x)
		i = j
	}
	return out
}

// place is where an entry stands among the results: the lower the better.
type place struct {
	best int32 // how well a close name fits, 0 when the names fit
	tier int8
	kind int8
	seen int64
	key  string
}

func (a place) before(b place) bool {
	return cmp.Or(cmp.Compare(b.best, a.best), cmp.Compare(a.tier, b.tier), cmp.Compare(a.kind, b.kind),
		cmp.Compare(b.seen, a.seen), strings.Compare(a.key, b.key)) < 0
}

// The tiers of a result: its name is what was typed, a group or thing starts so, a person does,
// the words are in its name, they are in its address or its values.
const (
	tierExact int8 = iota
	tierThing
	tierPerson
	tierWords
	tierOther
)

func kindOrder(kind string) int8 {
	switch kind {
	case KindPerson:
		return 0
	case KindGroup:
		return 1
	}
	return 2
}

// collect puts the best of found into the answer, in order.
func (s *Searcher) collect(a *Answer, r *reading, found []int32, best []int32, o Options) {
	limit := max(o.From, 0) + cmp.Or(o.Limit, 10)
	whole := r.key(0, len(r.fields))
	// The words that can be a name: not those for a kind or a state, nor the small ones.
	var named []string
	for i, f := range r.fields {
		in := slices.IndexFunc(r.claims, func(c *claim) bool { return i >= c.from-c.left && i < c.to+c.right })
		if in >= 0 {
			c := r.claims[in]
			if i < c.from || i >= c.to || (len(c.vals) == 0 && (c.onlyKind() || c.onlyState())) {
				continue
			}
		} else if r.small[i] {
			continue
		}
		named = append(named, f.key)
	}
	name := strings.Join(named, " ")
	words := strings.Fields(name)
	at := func(e int32) place {
		en := &s.entries[e]
		pl := place{tier: tierOther, kind: kindOrder(en.kind), seen: en.seen, key: en.key}
		if best != nil {
			pl.best = best[e]
		}
		switch {
		case whole == "":
			pl.seen = 0 // a plain list goes by the alphabet
		case en.name == whole || (name != "" && en.name == name):
			// A group or a thing called so stands before the people.
			if pl.tier = tierExact; en.person == nil {
				pl.kind -= 3
			}
		case strings.HasPrefix(en.name, whole) || (name != "" && strings.HasPrefix(en.name, name)):
			if pl.tier = tierThing; en.person != nil {
				pl.tier = tierPerson
			}
		case name != "" && hasWords(en.name, words):
			pl.tier = tierWords
		}
		return pl
	}
	type ranked struct {
		place
		entry int32
	}
	type list struct {
		best []ranked
		full bool // the first limit of best are in order, and what comes after the last of them is out
	}
	cut := func(l *list) {
		slices.SortStableFunc(l.best, func(a, b ranked) int {
			switch {
			case a.before(b.place):
				return -1
			case b.before(a.place):
				return 1
			}
			return 0
		})
		if len(l.best) >= limit {
			l.best, l.full = l.best[:limit], true
		}
	}
	// put keeps the best only: most are passed over at the first comparison.
	put := func(l *list, e int32, pl place) {
		if l.full && !pl.before(l.best[limit-1].place) {
			return
		}
		if l.best = append(l.best, ranked{pl, e}); len(l.best) >= 2*limit+50 {
			cut(l)
		}
	}
	hits := func(l *list) []Hit {
		cut(l)
		best := l.best[min(max(o.From, 0), len(l.best)):]
		out := make([]Hit, len(best))
		for i, x := range best {
			en := &s.entries[x.entry]
			out[i] = Hit{Kind: en.kind, Person: en.person, Snap: en.snap, Group: en.group, Record: en.record, entry: x.entry}
		}
		return out
	}
	var rows list
	var groups []ResultGroup
	var lists []*list
	index := map[string]int{}
	for _, e := range found {
		en := &s.entries[e]
		key := en.kind
		if (o.SplitOther && key == KindOther) || (en.record != nil && en.record.Entry != "") {
			key += ":" + en.label()
		}
		g, ok := index[key]
		if !ok {
			g = len(groups)
			index[key] = g
			groups = append(groups, ResultGroup{Key: key, Kind: en.kind, Label: en.label()})
			lists = append(lists, &list{})
		}
		if en.snap != nil && !slices.Contains(groups[g].Systems, en.snap.ConnName) {
			groups[g].Systems = append(groups[g].Systems, en.snap.ConnName)
		}
		groups[g].Total++
		pl := at(e)
		put(lists[g], e, pl)
		put(&rows, e, pl)
	}
	order := make([]int, len(groups))
	for i := range groups {
		order[i] = i
		groups[i].Hits = hits(lists[i])
		groups[i].More = groups[i].Total - len(lists[i].best)
		s.tellApart(groups[i].Hits)
	}
	slices.SortStableFunc(order, func(a, b int) int {
		x, y := lists[a].best[0].place, lists[b].best[0].place
		switch {
		case x.before(y):
			return -1
		case y.before(x):
			return 1
		}
		return 0
	})
	for _, i := range order {
		if len(groups[i].Hits) > 0 {
			a.Groups = append(a.Groups, groups[i])
		}
	}
	a.Rows = hits(&rows)
	s.tellApart(a.Rows)
}

// tellApart gives each of the hits with the same name the two facts in which they differ.
func (s *Searcher) tellApart(hits []Hit) {
	same := map[string][]int{}
	for i, h := range hits {
		if n := s.entries[h.entry].name; n != "" {
			k := h.Kind + "\x00" + n
			same[k] = append(same[k], i)
		}
	}
	type fact struct {
		label   string
		by      map[int]int32 // the value, by the hit
		texts   map[int32]bool
		repeats bool // other entries have its values too, so they say more than a number does
	}
	for _, at := range same {
		if len(at) < 2 {
			continue
		}
		var facts []*fact
		for _, i := range at {
			for _, p := range s.entries[hits[i].entry].parts {
				for _, id := range p.vals {
					v := &s.facets.vals[id]
					if v.What != WhatFact {
						continue
					}
					n := slices.IndexFunc(facts, func(f *fact) bool { return f.label == v.Label })
					if n < 0 {
						n = len(facts)
						facts = append(facts, &fact{label: v.Label, by: map[int]int32{}, texts: map[int32]bool{}})
					}
					f := facts[n]
					if _, ok := f.by[i]; !ok {
						f.by[i] = id
						f.texts[id] = true
						f.repeats = f.repeats || v.count > 1
					}
				}
			}
		}
		facts = slices.DeleteFunc(facts, func(f *fact) bool { return len(f.texts) < 2 && len(f.by) == len(at) })
		slices.SortStableFunc(facts, func(a, b *fact) int {
			if a.repeats != b.repeats {
				if a.repeats {
					return -1
				}
				return 1
			}
			return cmp.Or(cmp.Compare(len(b.texts), len(a.texts)), cmp.Compare(len(b.by), len(a.by)))
		})
		for _, f := range facts[:min(len(facts), 2)] {
			for _, i := range at {
				if id, ok := f.by[i]; ok {
					hits[i].Differ = append(hits[i].Differ, s.facets.vals[id])
				}
			}
		}
	}
}

// in says that the entry is in the system with the value sys.
func (en *entry) in(sys int32) bool {
	return slices.ContainsFunc(en.parts, func(x part) bool { return x.sys == sys })
}

// narrow are the values that make the result smaller: first the states that need attention, then
// the values that split it best.
func (s *Searcher) narrow(q string, r *reading, p *plan, found []int32, w *Words) []Narrow {
	q = strings.TrimSpace(q)
	var out []Narrow
	asked := map[string]bool{} // the facts and states the search is about already
	for _, c := range r.claims {
		for _, st := range c.states {
			asked[st] = true
		}
		for _, id := range c.vals {
			if v := &s.facets.vals[id]; v.What != WhatGroup && v.What != WhatRole {
				asked[v.What+"\x00"+wordKeyOf(v.Label)] = true
			}
		}
	}
	counts := make([]int32, len(s.facets.vals))
	last := make([]int32, len(s.facets.vals)) // the entry a value was last counted for, so that each counts once
	var states [3]int
	attention := [3]string{StateOffAccount, StateAdmin, StateOneStep}
	for n, e := range found {
		var bits uint8
		for i := range s.entries[e].parts {
			x := &s.entries[e].parts[i]
			if !p.inScope(x) {
				continue
			}
			if x.bits&p.account == p.account {
				bits |= x.bits
			}
			for _, id := range x.vals {
				if last[id] != int32(n)+1 {
					last[id] = int32(n) + 1
					counts[id]++
				}
			}
		}
		for i, st := range attention {
			if bits&stateBits[st] != 0 {
				states[i]++
			}
		}
	}
	for i, st := range attention {
		if say := w.Say(st); say != "" && !asked[st] && states[i] > 0 && states[i] < len(found) {
			out = append(out, Narrow{What: WhatState, Value: st, Count: states[i], Query: q + " " + say})
		}
	}
	for _, c := range r.claims {
		for _, id := range c.vals {
			counts[id] = 0
		}
	}
	type split struct {
		id    int32
		score int64
	}
	var best []split
	for id, n := range counts {
		v := &s.facets.vals[id]
		// A value of one entry of many tells nothing: it is a number or a name of its own.
		if n == 0 || int(n) == len(found) || (n == 1 && len(found) > 3) || asked[v.What+"\x00"+wordKeyOf(v.Label)] {
			continue
		}
		best = append(best, split{int32(id), int64(n) * int64(len(found)-int(n))})
	}
	slices.SortFunc(best, func(a, b split) int { return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.id, b.id)) })
	per := map[string]int{}
	type told struct {
		key   string
		count int
	}
	once := map[told]bool{} // a department and its group say the same
	for _, b := range best {
		if len(out) == maxNarrow {
			break
		}
		v := s.facets.vals[b.id]
		label := v.What + "\x00" + wordKeyOf(v.Label)
		if per[label] == perLabel {
			continue
		}
		if len(strings.Fields(v.key)) > maxSpan {
			continue
		}
		n := int(counts[b.id])
		if v.What == WhatSystem {
			// What else is asked for has to be true in that system.
			only := *p
			only.scope = make([]bool, len(s.facets.vals))
			only.scope[b.id] = true
			n = 0
			for _, e := range found {
				if s.entries[e].in(b.id) && only.fits(s, int(e)) {
					n++
				}
			}
			if n == 0 {
				continue
			}
		}
		if once[told{v.key, n}] {
			continue
		}
		once[told{v.key, n}] = true
		per[label]++
		say := w.Say(v.What)
		if v.What == WhatFact {
			say = w.text(v.Snap, v.Label)
		}
		if wordKeyOf(say) != "" {
			say += ": "
		}
		out = append(out, Narrow{What: v.What, Label: v.Label, Snap: v.Snap, Value: v.Text, Count: n,
			Query: strings.TrimSpace(q + " " + say + v.Text)})
	}
	return out
}
