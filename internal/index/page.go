// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/i18n"
)

const (
	maxAbout = 4  // the facts of a person a row has room for
	fewKinds = 40 // so few different values say something, even when hardly any repeats
	longName = 40 // the longest value, in bytes, a row or a request shows
)

// tell finds the facts of accounts whose values say where somebody belongs, such as a department,
// an office or a job title, by their folded label. A number, an address, a yes or a no does not,
// and neither does a text that is different for everybody.
func (f *facets) tell() {
	type tally struct{ values, says, count int }
	per := map[string]*tally{}
	for i := range f.vals {
		v := &f.vals[i]
		if v.What != WhatFact {
			continue
		}
		k := wordKeyOf(v.Label)
		t := per[k]
		if t == nil {
			t = &tally{}
			per[k] = t
		}
		t.values++
		t.count += v.count
		if sayable(v) {
			t.says++
		}
	}
	f.tells = map[string]bool{}
	for k, t := range per {
		if t.says*2 > t.values && (t.values <= fewKinds || t.count >= 2*t.values) {
			f.tells[k] = true
		}
	}
}

// sayable says that a value is a short text in words.
func sayable(v *Value) bool {
	if len(v.Text) > longName || strings.ContainsAny(v.Text, "@/\\\n") {
		return false
	}
	letters, digits := 0, 0
	for _, r := range v.Text {
		switch {
		case unicode.IsLetter(r):
			letters++
		case unicode.IsDigit(r):
			digits++
		}
	}
	return letters > digits && !yesNo[v.key]
}

var yesNo = map[string]bool{"yes": true, "no": true, "true": true, "false": true}

// About are up to four facts that say where the person belongs, each label once, in the order the
// systems list them.
func (s *Searcher) About(p *Person) []Value {
	i, ok := s.byPerson[p.ID]
	if !ok {
		return nil
	}
	var out []Value
	for _, x := range s.entries[i].parts {
		for _, id := range x.vals {
			v := &s.facets.vals[id]
			if v.What != WhatFact || !sayable(v) || !s.facets.tells[wordKeyOf(v.Label)] {
				continue
			}
			if slices.ContainsFunc(out, func(o Value) bool { return o.key == v.key || wordKeyOf(o.Label) == wordKeyOf(v.Label) }) {
				continue
			}
			if out = append(out, *v); len(out) == maxAbout {
				return out
			}
		}
	}
	return out
}

// Seen is when the person last signed in anywhere, or the zero time when no system says.
func (p *Person) Seen() time.Time {
	var at time.Time
	for _, r := range p.Accounts {
		if r.Account.LastSignIn.After(at) {
			at = r.Account.LastSignIn
		}
	}
	return at
}

// Off are the names of the connections whose accounts of the person are all turned off.
func (p *Person) Off() []string {
	on := map[string]bool{}
	for _, r := range p.Accounts {
		on[r.Snap.ConnName] = on[r.Snap.ConnName] || !r.Account.Off || contains(r.Account.NotKnown, "off")
	}
	var out []string
	for _, name := range p.Systems() {
		if !on[name] {
			out = append(out, name)
		}
	}
	return out
}

// Namesakes counts the other people with the person's name.
func (s *Searcher) Namesakes(p *Person) int {
	i, ok := s.byPerson[p.ID]
	if !ok || s.entries[i].name == "" {
		return 0
	}
	n := 0
	for e := range s.entries {
		if e != i && s.entries[e].person != nil && s.entries[e].name == s.entries[i].name {
			n++
		}
	}
	return n
}

// kindNames are the ways to write things of a kind in a search, the best one first: as their
// integration calls them, and the search's own words.
func (s *Searcher) kindNames(w *Words, kind, label string, snap *Snapshot) []string {
	if w == nil {
		return nil
	}
	if kind != KindPerson && kind != KindGroup && label != "" {
		return append([]string{w.text(snap, label), label}, w.kind[kind]...)
	}
	return w.kind[kind]
}

// kindWord is the best way to write a kind that means nothing else in this search, or "". A
// department may be called People, for example.
func (s *Searcher) kindWord(w *Words, kind, label string, snap *Snapshot) string {
	for _, word := range s.kindNames(w, kind, label, snap) {
		if s.onlyKind(w, word, kind, "") {
			return word
		}
	}
	return ""
}

// onlyKind says that q asks for things of the kind and for nothing else, besides the system named
// in system when it is not "".
func (s *Searcher) onlyKind(w *Words, q, kind, system string) bool {
	r := s.read(q, w)
	if len(r.rest) > 0 {
		return false
	}
	var isKind, isSystem bool
	for _, c := range r.claims {
		switch {
		case !isKind && len(c.kinds) > 0 && len(c.states)+len(c.vals) == 0 && slices.ContainsFunc(c.kinds, func(k kindSel) bool { return k.kind == kind }):
			isKind = true
		case !isSystem && system != "" && len(c.kinds)+len(c.states) == 0 && len(c.vals) == 1 &&
			s.facets.vals[c.vals[0]].What == WhatSystem && s.facets.vals[c.vals[0]].Text == system:
			isSystem = true
		default:
			return false
		}
	}
	return isKind && isSystem == (system != "")
}

// KindQuery is the search that lists what the system of snap has of a kind, or "" when it can't be
// said in words.
func (s *Searcher) KindQuery(w *Words, kind, label string, snap *Snapshot) string {
	word := s.kindWord(w, kind, label, snap)
	if word == "" {
		return ""
	}
	if w.phrases != nil {
		if q := w.phrases.in(word, snap.ConnName); s.onlyKind(w, q, kind, snap.ConnName) {
			return q
		}
	}
	if q := word + " " + w.Say(WhatSystem) + ": " + snap.ConnName; s.onlyKind(w, q, kind, snap.ConnName) {
		return q
	}
	return ""
}

// WithKind is the search q for things of one kind only, or "" when it can't be said in words.
func (s *Searcher) WithKind(w *Words, q, kind, label string, snap *Snapshot) string {
	word := s.kindWord(w, kind, label, snap)
	if word == "" {
		return ""
	}
	return strings.TrimSpace(q) + " " + word
}

// places are words in the label of a fact that says what somebody is in.
var places = map[string]bool{"department": true, "office": true, "city": true, "location": true, "country": true, "team": true,
	"division": true, "unit": true, "site": true, "branch": true, "region": true, "building": true, "company": true}

// FirstName is the first word of a name that many people have, or "" when nobody has one of two
// words.
func (s *Searcher) FirstName() string {
	counts := map[string]int{}
	best := ""
	for i := range s.entries {
		p := s.entries[i].person
		if p == nil {
			continue
		}
		if f := strings.Fields(p.Name); len(f) > 1 && utf8.RuneCountInString(f[0]) > 2 && !strings.ContainsAny(f[0], ".,@") {
			counts[f[0]]++
			if best == "" || counts[f[0]] > counts[best] {
				best = f[0]
			}
		}
	}
	return best
}

// phrases are whole searches in one language, with the values put in.
type phrases struct {
	adminsOneStep, admins, oneStep, stale string

	in                                    func(what, where string) string
	offIn, staleIn, whoIn, peopleIn, open func(string) string
}

func phrasesIn(lang string) *phrases {
	return &phrases{
		adminsOneStep: i18n.T(lang, "administrators without a second step"),
		admins:        i18n.T(lang, "who is an administrator"),
		oneStep:       i18n.T(lang, "people without a second step"),
		stale:         i18n.T(lang, "people not signed in for a year"),
		in:            func(what, where string) string { return i18n.T(lang, "%s in %s", what, where) },
		offIn:         func(x string) string { return i18n.T(lang, "who is turned off in %s", x) },
		staleIn:       func(x string) string { return i18n.T(lang, "%s not signed in for a year", x) },
		whoIn:         func(x string) string { return i18n.T(lang, "who is in %s", x) },
		peopleIn:      func(x string) string { return i18n.T(lang, "people in %s", x) },
		open:          func(x string) string { return i18n.T(lang, "open %s", x) },
	}
}

// Requests are up to n searches as somebody would say them, made of what the systems hold, each of
// which finds something.
func (s *Searcher) Requests(w *Words, n int) []string {
	if w == nil || w.phrases == nil {
		return nil
	}
	// The facts that say where people belong, those most people have first, with their values by count.
	type fact struct {
		label string
		count int
		vals  []*Value
	}
	var facts []*fact
	by := map[string]*fact{}
	people := make([]int, len(s.facets.vals))
	bits := uint8(0)
	stale := false
	old := yearAgo(time.Now())
	for i := range s.entries {
		en := &s.entries[i]
		if en.person == nil {
			continue
		}
		stale = stale || en.seen != 0 && en.seen < old
		for _, x := range en.parts {
			bits |= x.bits
			for _, id := range x.vals {
				people[id]++
			}
		}
	}
	var group *Value
	most := 0
	for id := range s.facets.vals {
		v := &s.facets.vals[id]
		if people[id] == 0 || !sayable(v) || len(strings.Fields(v.key)) > 3 {
			continue
		}
		if v.What == WhatGroup && people[id] > most {
			group, most = v, people[id]
		}
		k := wordKeyOf(v.Label)
		if v.What != WhatFact || !s.facets.tells[k] {
			continue
		}
		f := by[k]
		if f == nil {
			f = &fact{label: k}
			by[k] = f
			facts = append(facts, f)
		}
		f.count += people[id]
		f.vals = append(f.vals, v)
	}
	at := map[*Value]int{}
	for id := range s.facets.vals {
		at[&s.facets.vals[id]] = people[id]
	}
	for _, f := range facts {
		slices.SortStableFunc(f.vals, func(a, b *Value) int { return cmp.Or(cmp.Compare(at[b], at[a]), cmp.Compare(a.key, b.key)) })
	}
	// The fact with the fewest values splits people into the largest parts.
	slices.SortStableFunc(facts, func(a, b *fact) int {
		return cmp.Or(cmp.Compare(b.count, a.count), cmp.Compare(len(a.vals), len(b.vals)))
	})

	p := w.phrases
	// One is "in" a department or an office, but not in a job title or a kind of contract.
	var place, other *fact
	for _, f := range facts {
		if isPlace := slices.ContainsFunc(strings.Fields(f.label), func(x string) bool { return places[x] }); isPlace && place == nil {
			place = f
		} else if !isPlace && other == nil {
			other = f
		}
	}
	var tries [][]string // of each only the first that finds something is taken
	if place != nil && other != nil {
		var t []string
		for _, a := range place.vals[:min(3, len(place.vals))] {
			for _, b := range other.vals[:min(3, len(other.vals))] {
				t = append(t, p.in(b.Text, a.Text))
			}
		}
		tries = append(tries, t)
	}
	where := func(k int) []string { // places to look in, starting with the k-th value
		var out []string
		if place != nil {
			for i := range min(4, len(place.vals)) {
				out = append(out, place.vals[(i+k)%len(place.vals)].Text)
			}
		}
		for _, sn := range s.Snaps {
			out = append(out, sn.ConnName)
		}
		return out[:min(5, len(out))]
	}
	each := func(phrase func(string) string, places []string) []string {
		var out []string
		for _, x := range places {
			out = append(out, phrase(x))
		}
		return out
	}
	if bits&bitOff != 0 {
		tries = append(tries, each(p.offIn, where(1)))
	}
	if bits&bitAdmin != 0 {
		tries = append(tries, []string{p.adminsOneStep, p.admins})
	}
	if stale {
		tries = append(tries, append(each(p.staleIn, where(0)), p.stale))
	}
	if group != nil {
		tries = append(tries, []string{p.whoIn(group.Text)})
	}
	if place != nil {
		tries = append(tries, each(p.peopleIn, where(2)))
	}
	if bits&bitOneStep != 0 {
		tries = append(tries, []string{p.oneStep})
	}
	for _, k := range s.kinds {
		if k.kind != KindPerson && k.kind != KindGroup {
			if word := s.kindWord(w, k.kind, k.label, k.snap); word != "" {
				tries = append(tries, []string{p.open(word), word})
			}
		}
	}
	var out []string
	for _, t := range tries {
		if len(out) == n {
			break
		}
		for _, q := range t {
			if a := s.Ask(q, Options{Words: w, Limit: 1, Exact: true}); a.Total > 0 && !slices.Contains(out, q) {
				out = append(out, q)
				break
			}
		}
	}
	return out
}
