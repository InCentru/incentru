// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The kinds people and groups are; every other kind is a Record's.
const (
	KindPerson = "person"
	KindGroup  = "group"
	// KindOther is the kind of things that fit no other; only their label says what they are.
	KindOther = "other"
)

// Searcher finds people, groups and records by any word of their names, emails, logins, titles
// and ids: by the start of a word, or with a typo when nothing starts that way.
type Searcher struct {
	People  *People
	Snaps   []*Snapshot
	entries []entry
	tokens  []string
	posts   [][]int32
	lookups lookups
}

type entry struct {
	key    string // the folded title, for sorting
	kind   string
	person *Person
	snap   *Snapshot
	group  *Group
	record *Record
}

// label is the connector's name for the entry's kind, or for a record the label of the index
// entry it came from.
func (en entry) label() string {
	switch {
	case en.snap == nil:
		return ""
	case en.record != nil:
		return en.snap.EntryLabel(en.kind, en.record.Entry)
	}
	return en.snap.Labels[en.kind]
}

// NewSearcher indexes the snapshots' entries, with people joined as LinkPeople does.
func NewSearcher(snaps []*Snapshot, decisions []Decision) *Searcher {
	s := &Searcher{People: LinkPeople(snaps, decisions), Snaps: snaps}
	byToken := map[string][]int32{}
	add := func(e entry, texts ...string) {
		n := int32(len(s.entries))
		e.key = Fold(Hit{Person: e.person, Group: e.group, Record: e.record}.title())
		s.entries = append(s.entries, e)
		for _, t := range texts {
			for _, tok := range tokens(t) {
				if p := byToken[tok]; len(p) == 0 || p[len(p)-1] != n {
					byToken[tok] = append(p, n)
				}
			}
		}
	}
	for _, p := range s.People.List {
		var texts []string
		for _, r := range p.Accounts {
			a := r.Account
			texts = append(texts, a.Name, a.Login, a.ID)
			texts = append(texts, a.AllEmails()...)
		}
		add(entry{kind: KindPerson, person: p}, texts...)
	}
	for _, sn := range snaps {
		for i := range sn.Groups {
			g := &sn.Groups[i]
			add(entry{kind: KindGroup, snap: sn, group: g}, g.Name, g.Email, g.ID)
		}
		for i := range sn.Records {
			r := &sn.Records[i]
			add(entry{kind: r.Kind, snap: sn, record: r}, r.Title, r.ID)
		}
	}
	s.tokens = slices.Sorted(maps.Keys(byToken))
	s.posts = make([][]int32, len(s.tokens))
	for i, t := range s.tokens {
		s.posts[i] = byToken[t]
	}
	return s
}

// Options narrow a search.
type Options struct {
	// Kinds are the kinds wanted (person, group, order...); none means all.
	Kinds []string
	// Limit is the most hits per group; 0 means 10.
	Limit int
	// SplitOther gives things of kind "other" a group for each label, such as coupons and
	// shared mailboxes.
	SplitOther bool
	// Systems are the names of the connections wanted; none means all. A person is wanted when
	// one of their accounts is in one of them.
	Systems []string
	// List makes a search with no words list every entry wanted, by title.
	List bool
	// Only, when set, leaves out the groups and the things it says no to. One of the two is set.
	// People stay in.
	Only func(snap *Snapshot, g *Group, r *Record) bool
}

// Hit is one result.
type Hit struct {
	Kind   string
	Person *Person
	Snap   *Snapshot
	Group  *Group
	Record *Record
	score  int
	key    string
}

// ResultGroup is the hits of one kind, from every system.
type ResultGroup struct {
	// Key tells the groups apart: the kind, with the label after it when SplitOther split it or
	// the module lists the kind more than once.
	Key   string
	Kind  string
	Label string
	Hits  []Hit
	// More is how many more hits the group has past the limit.
	More int
	// Systems are the names of the connections with hits, those past the limit included; a
	// person's are in none.
	Systems []string
}

// Search finds the entries that match every word of q.
func (s *Searcher) Search(q string, o Options) []ResultGroup {
	return s.SearchContext(context.Background(), q, o)
}

// SearchContext lets a person stop a search while it goes through a large list.
func (s *Searcher) SearchContext(ctx context.Context, q string, o Options) []ResultGroup {

	words := strings.Fields(Fold(q))
	if (len(words) == 0 && !o.List) || len(s.entries) == 0 {
		return nil
	}
	var expanded []string
	for _, w := range words {
		if !s.hasPrefix(w) {
			if ps := pieces(w); len(ps) != 1 || ps[0] != w {
				expanded = append(expanded, ps...)
				continue
			}
		}
		expanded = append(expanded, w)
	}
	if len(expanded) == 0 && !o.List {
		return nil
	}
	if len(expanded) > 8 {
		expanded = expanded[:8]
	}
	cnt := make([]uint8, len(s.entries))
	score := make([]int32, len(s.entries))
	for wi, w := range expanded {
		s.match(ctx, w, func(post []int32, q int32) {
			for _, e := range post {
				if cnt[e] == uint8(wi) {
					cnt[e]++
					score[e] += q
				}
			}
		})
	}
	want := func(kind string) bool { return len(o.Kinds) == 0 || slices.Contains(o.Kinds, kind) }
	limit := cmp.Or(o.Limit, 10)
	better := func(a, b Hit) bool { return a.score > b.score || (a.score == b.score && a.key < b.key) }
	var groups []ResultGroup
	find := func(en entry) *ResultGroup {
		key := en.kind
		if (o.SplitOther && key == KindOther) || (en.record != nil && en.record.Entry != "") {
			key += ":" + en.label()
		}
		for i := range groups {
			if groups[i].Key == key {
				return &groups[i]
			}
		}
		g := ResultGroup{Key: key, Kind: en.kind}
		g.Label = en.label()
		groups = append(groups, g)
		return &groups[len(groups)-1]
	}
	for e, c := range cnt {
		if e%512 == 0 && ctx.Err() != nil {
			return nil
		}

		if int(c) != len(expanded) {
			continue
		}
		en := s.entries[e]
		if !want(en.kind) || !s.inSystems(en, o.Systems) {
			continue
		}
		if o.Only != nil && en.person == nil && !o.Only(en.snap, en.group, en.record) {
			continue
		}
		h := Hit{en.kind, en.person, en.snap, en.group, en.record, int(score[e]), en.key}
		g := find(en)
		if en.snap != nil && !slices.Contains(g.Systems, en.snap.ConnName) {
			g.Systems = append(g.Systems, en.snap.ConnName)
		}
		// Keep the best hits only, in order: most hits are passed over at the first comparison.
		if len(g.Hits) == limit {
			g.More++
			if !better(h, g.Hits[limit-1]) {
				continue
			}
			g.Hits = g.Hits[:limit-1]
		}
		i := len(g.Hits)
		for i > 0 && better(h, g.Hits[i-1]) {
			i--
		}
		g.Hits = slices.Insert(g.Hits, i, h)
	}
	order := func(kind string) int {
		switch kind {
		case KindPerson:
			return 0
		case KindGroup:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(groups, func(a, b ResultGroup) int {
		if c := cmp.Compare(order(a.Kind), order(b.Kind)); c != 0 {
			return c
		}
		return cmp.Compare(b.Hits[0].score, a.Hits[0].score)
	})
	return groups
}

// inSystems tells whether the entry belongs to one of systems, or systems is empty.
func (s *Searcher) inSystems(en entry, systems []string) bool {
	if len(systems) == 0 {
		return true
	}
	if en.person != nil {
		for _, r := range en.person.Accounts {
			if slices.Contains(systems, r.Snap.ConnName) {
				return true
			}
		}
		return false
	}
	return en.snap != nil && slices.Contains(systems, en.snap.ConnName)
}

// KindCount is how many entries of one kind a system holds.
type KindCount struct {
	Kind string
	// Label is the connector's name for the kind; a kind the module lists more than once has one
	// count per label.
	Label string
	Count int
}

// Kinds counts the entries of each kind in the connection named system: people first, then groups,
// then the rest by count.
func (s *Searcher) Kinds(system string) []KindCount {
	var out []KindCount
	add := func(kind, label string) {
		for i := range out {
			if out[i].Kind == kind && out[i].Label == label {
				out[i].Count++
				return
			}
		}
		out = append(out, KindCount{Kind: kind, Label: label, Count: 1})
	}
	for _, en := range s.entries {
		if !s.inSystems(en, []string{system}) {
			continue
		}
		add(en.kind, en.label())
	}
	rank := func(k string) int {
		switch k {
		case KindPerson:
			return 0
		case KindGroup:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b KindCount) int {
		return cmp.Or(cmp.Compare(rank(a.Kind), rank(b.Kind)), cmp.Compare(b.Count, a.Count))
	})
	return out
}

func (h Hit) title() string {
	switch {
	case h.Person != nil:
		return h.Person.Name
	case h.Group != nil:
		return h.Group.Name
	case h.Record != nil:
		return h.Record.Title
	}
	return ""
}

func (s *Searcher) hasPrefix(w string) bool {
	i := sort.SearchStrings(s.tokens, w)
	return i < len(s.tokens) && strings.HasPrefix(s.tokens[i], w)
}

// match calls f with the postings of the tokens w matches and how well: 3 for the whole token,
// 2 for its start, 1 for a token within a typo or two.
func (s *Searcher) match(ctx context.Context, w string, f func([]int32, int32)) {
	i := sort.SearchStrings(s.tokens, w)
	found := false
	for j := i; j < len(s.tokens) && strings.HasPrefix(s.tokens[j], w); j++ {
		if j%512 == 0 && ctx.Err() != nil {
			return
		}

		q := int32(2)
		if s.tokens[j] == w {
			q = 3
		}
		f(s.posts[j], q)
		found = true
	}
	n := utf8.RuneCountInString(w)
	if found || n < 4 {
		return
	}
	k := 1
	if n >= 8 {
		k = 2
	}
	prev := ""
	for j, t := range s.tokens {
		if j%512 == 0 && ctx.Err() != nil {
			return
		}

		if len(t) < len(w)-k {
			continue
		}
		if len(t) <= len(w)+k && within(w, t, k) {
			f(s.posts[j], 1)
			continue
		}
		if len(t) > len(w) {
			p := t[:len(w)]
			if p == prev {
				continue
			}
			prev = p
			if within(w, p, k) {
				// Every token with this start matches; they follow one another.
				for x := j; x < len(s.tokens) && strings.HasPrefix(s.tokens[x], p); x++ {
					f(s.posts[x], 1)
				}
			}
		}
	}
}

// within reports whether a and b are at most k edits apart, counting a swap of two neighbours
// as one edit.
func within(a, b string, k int) bool {
	if a == b {
		return true
	}
	la, lb := len(a), len(b)
	if la-lb > k || lb-la > k {
		return false
	}
	var rows [3][32]int
	if lb >= 32 {
		return false
	}
	prev2, prev, cur := &rows[0], &rows[1], &rows[2]
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		best := cur[0]
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			v := min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				v = min(v, prev2[j-2]+1)
			}
			cur[j] = v
			best = min(best, v)
		}
		if best > k {
			return false
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[lb] <= k
}

// tokens are the words a text is found by: the whole text when it is one word (such as an
// email address or an id), and each run of letters and digits in it.
func tokens(text string) []string {
	f := Fold(strings.TrimSpace(text))
	if f == "" {
		return nil
	}
	var out []string
	if len(f) <= 64 && !strings.ContainsAny(f, " \t\n") {
		out = append(out, f)
	}
	for _, p := range pieces(f) {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func pieces(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

var foldExtra = strings.NewReplacer("ß", "ss", "ł", "l", "ø", "o", "đ", "d", "æ", "ae", "œ", "oe", "ı", "i")

// Fold lower-cases s and removes accents, so "Ștefan" and "stefan" are the same word.
func Fold(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToLower(s)
	}
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return foldExtra.Replace(b.String())
}
