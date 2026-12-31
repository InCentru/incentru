// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
)

// Side is one thing in one system: an account, a group or a record.
type Side struct {
	Snap    *Snapshot
	Account *Account
	Group   *Group
	Record  *Record
}

func (s Side) kind() (kind, entry string) {
	switch {
	case s.Account != nil:
		return KindPerson, ""
	case s.Group != nil:
		return KindGroup, ""
	}
	return s.Record.Kind, s.Record.Entry
}

// ID is the thing's id in its system.
func (s Side) ID() string {
	switch {
	case s.Account != nil:
		return s.Account.ID
	case s.Group != nil:
		return s.Group.ID
	}
	return s.Record.ID
}

// Ref names the side without saying anything about it.
func (s Side) Ref() string {
	kind, entry := s.kind()
	return EntryRef(s.Snap.Conn, kind, entry, s.ID())
}

// Title is what the system calls the thing.
func (s Side) Title() string {
	switch {
	case s.Account != nil:
		return cmpOr(s.Account.Name, s.Account.Email, s.Account.Login, s.Account.ID)
	case s.Group != nil:
		return cmpOr(s.Group.Name, s.Group.Email, s.Group.ID)
	}
	return cmpOr(s.Record.Title, s.Record.ID)
}

func (s Side) facts() []Fact {
	switch {
	case s.Account != nil:
		return s.Account.Facts
	case s.Group != nil:
		return s.Group.Facts
	}
	return s.Record.Facts
}

// Kept is what the snapshot keeps of the thing beside what it shows.
func (s Side) Kept() Kept {
	switch {
	case s.Account != nil:
		return s.Account.Kept
	case s.Group != nil:
		return s.Group.Kept
	}
	return s.Record.Kept
}

// Updated is when the thing was last changed, zero when that is not known.
func (s Side) Updated() time.Time {
	switch {
	case s.Account != nil:
		return s.Account.Updated
	case s.Group != nil:
		return s.Group.Updated
	}
	return s.Record.Updated
}

// The states of a Line.
const (
	LineSame      = "same"
	LineDifferent = "different"
	// LineOnlyIn is a detail some systems have and others say is empty, or a group the person is
	// in only in some of them.
	LineOnlyIn = "only_in"
	// LineNotKnown is a detail fewer than two systems tell.
	LineNotKnown = "not_known"
)

// The states of a LineValue.
const (
	ValueKnown    = "known"
	ValueEmpty    = "empty"
	ValueNotKnown = "not_known"
	// ValueIn, ValueOut and ValueNoGroup are a group's: the person is in it, is not in it, or the
	// system has no such group.
	ValueIn      = "in"
	ValueOut     = "out"
	ValueNoGroup = "no_group"
)

// The standard details that are compared, by Line.Detail. A fact's detail is its word, or its
// label with FactPrefix before it, and a group's is GroupPrefix and a ref of it.
const (
	DetailName  = "name"
	DetailEmail = "email"
	DetailLogin = "login"
	FactPrefix  = "fact:"
	GroupPrefix = "group:"
)

// Line is one detail of a thing in the systems that have such a detail.
type Line struct {
	// Detail names the line among the others.
	Detail string
	// Label is what the first system that has the detail calls it, in English, or the group's name. It is ""
	// for the standard details.
	Label  string
	State  string
	Values []LineValue
}

// IsGroup says the line is about being in a group.
func (l *Line) IsGroup() bool { return strings.HasPrefix(l.Detail, GroupPrefix) }

// Of is the value of the side, or nil when its system has no such detail.
func (l *Line) Of(side int) *LineValue {
	for i := range l.Values {
		if l.Values[i].Side == side {
			return &l.Values[i]
		}
	}
	return nil
}

// LineValue is what one side says of a detail.
type LineValue struct {
	Side  int // in Comparison.Sides
	State string
	Text  string
	// Label is what the system calls the fact, in English; "" for a standard detail.
	Label string
	// Set says how the system changes the detail, nil when the integration does not.
	Set *contract.IndexSet
	// Group is the group of the line in the side's system.
	Group *Group

	emails []string
}

// The states of a SystemState.
const (
	Found    = "found"
	NotFound = "not_found"
	NotKnown = "not_known"
)

// SystemState is how a system stands with the compared thing.
type SystemState struct {
	Snap  *Snapshot
	Found string
	// Side is the place in Comparison.Sides, -1 unless it is found.
	Side int
}

// Comparison is what the systems say of one person or thing.
type Comparison struct {
	Kind    string
	Sides   []Side
	Systems []SystemState
	Lines   []Line
	// Alone are the facts only one of the systems has, so they are on no line. A person may say that
	// two of them are the same detail.
	Alone []LineValue
}

// Several says that the thing is in more than one system.
func (c *Comparison) Several() bool {
	return slices.ContainsFunc(c.Sides, func(s Side) bool { return s.Snap != c.Sides[0].Snap })
}

// Differs says that some detail is not the same everywhere.
func (c *Comparison) Differs() bool {
	return slices.ContainsFunc(c.Lines, func(l Line) bool { return l.State == LineDifferent || l.State == LineOnlyIn })
}

// Line is the line of the detail, or nil.
func (c *Comparison) Line(detail string) *Line {
	for i := range c.Lines {
		if c.Lines[i].Detail == detail {
			return &c.Lines[i]
		}
	}
	return nil
}

// Comparer compares what the systems say of one person or thing.
type Comparer struct {
	Searcher *Searcher
	Pairs    Pairs
	// Module is the integration a snapshot was read with, or nil when it is not known.
	Module func(*Snapshot) *contract.Module
}

func (c *Comparer) module(s *Snapshot) *contract.Module {
	if c.Module == nil {
		return nil
	}
	return c.Module(s)
}

// IndexEntry is the entry of the module's index that lists the things of kind and entry, as
// Record.Entry gives it, or nil.
func IndexEntry(m *contract.Module, kind, entry string) *contract.IndexKind {
	if m == nil || m.Index == nil {
		return nil
	}
	for i := range m.Index.Kinds {
		if m.Index.Kinds[i].Kind == kind && entryOf(m.Index.Kinds, i) == entry {
			return &m.Index.Kinds[i]
		}
	}
	return nil
}

// Entry is the entry of the integration's index that lists the side.
func (c *Comparer) Entry(s Side) *contract.IndexKind {
	kind, entry := s.kind()
	return IndexEntry(c.module(s.Snap), kind, entry)
}

// Person compares the person's accounts.
func (c *Comparer) Person(p *Person) *Comparison {
	out := &Comparison{Kind: KindPerson}
	outside := false
	for _, r := range p.Accounts {
		out.Sides = append(out.Sides, Side{Snap: r.Snap, Account: r.Account})
		outside = outside || r.Snap.IsOutside(r.Account, c.category(r.Snap))
	}
	for _, s := range c.Searcher.Snaps {
		if n := out.found(s); n > 0 || !s.Shows(KindPerson, "", false) || !s.lists(KindPerson, "") {
			continue
		}
		if !outside && c.onlyOutside(s) {
			continue
		}
		state := NotKnown
		if s.PeopleWhole() {
			state = NotFound
		}
		out.Systems = append(out.Systems, SystemState{Snap: s, Found: state, Side: -1})
	}
	foundFirst(out)
	c.lines(out)
	c.groupLines(out)
	return out
}

// foundFirst puts the systems that have the thing before the others.
func foundFirst(out *Comparison) {
	slices.SortStableFunc(out.Systems, func(a, b SystemState) int { return cmp.Compare(min(b.Side, 0), min(a.Side, 0)) })
}

func (c *Comparer) category(s *Snapshot) string {
	if m := c.module(s); m != nil {
		return m.Category
	}
	return ""
}

func (c *Comparer) onlyOutside(s *Snapshot) bool {
	category := c.category(s)
	return len(s.Accounts) > 0 && !slices.ContainsFunc(s.Accounts, func(a Account) bool { return !s.IsOutside(&a, category) })
}

// found adds the sides in s to the systems, and returns how many there are.
func (c *Comparison) found(s *Snapshot) int {
	n := 0
	for i := range c.Sides {
		if c.Sides[i].Snap == s {
			c.Systems = append(c.Systems, SystemState{Snap: s, Found: Found, Side: i})
			n++
		}
	}
	return n
}

// Thing compares the group or record with the same thing in the other systems: a group has the
// same email address or name there, a record the same key, or a person said so.
func (c *Comparer) Thing(snap *Snapshot, g *Group, r *Record) *Comparison {
	first := Side{Snap: snap, Group: g, Record: r}
	kind, _ := first.kind()
	out := &Comparison{Kind: kind, Sides: []Side{first}}
	names := map[*Snapshot]*groupNames{}
	for _, s := range c.Searcher.Snaps {
		if s == snap {
			continue
		}
		if g != nil {
			if o := c.sameGroup(names, snap, g, s); o != nil {
				out.Sides = append(out.Sides, Side{Snap: s, Group: o})
			}
		} else if o := c.sameRecord(first, s); o != nil {
			out.Sides = append(out.Sides, Side{Snap: s, Record: o})
		}
	}
	for _, s := range c.Searcher.Snaps {
		if out.found(s) > 0 || !c.couldHold(first, s) {
			continue
		}
		state := NotKnown
		if s.listWhole(kind) {
			state = NotFound
		}
		out.Systems = append(out.Systems, SystemState{Snap: s, Found: state, Side: -1})
	}
	foundFirst(out)
	c.lines(out)
	return out
}

// One is the comparison of the one person that matched or, when nobody did, of the one
// thing, which may have matched in each of its systems. It is nil when more than one matched.
func (c *Comparer) One(matched []Hit) *Comparison {
	if len(matched) == 0 {
		return nil
	}
	people := map[*Person]bool{}
	for _, h := range matched {
		if h.Person == nil {
			continue
		}
		// The person as the systems compared here know them, who may have been found among fewer.
		for _, p := range c.Searcher.People.List {
			if slices.ContainsFunc(p.Accounts, func(a Ref) bool {
				return slices.ContainsFunc(h.Person.Accounts, func(b Ref) bool {
					return a.Snap.Conn == b.Snap.Conn && a.Account.ID == b.Account.ID
				})
			}) {
				people[p] = true
			}
		}
	}
	if len(people) > 1 {
		return nil
	}
	for p := range people {
		return c.Person(p)
	}
	ref := func(h Hit) string { return Side{Snap: h.Snap, Group: h.Group, Record: h.Record}.Ref() }
	snap, g, r := c.Searcher.Thing(ref(matched[0]))
	if snap == nil {
		return nil
	}
	out := c.Thing(snap, g, r)
	for _, h := range matched {
		if !slices.ContainsFunc(out.Sides, func(s Side) bool { return s.Ref() == ref(h) }) {
			return nil
		}
	}
	return out
}

// couldHold says that a thing like side would be seen as the same in s if it were there.
func (c *Comparer) couldHold(side Side, s *Snapshot) bool {
	if side.Group != nil {
		return s.lists(KindGroup, "") && s.Shows(KindGroup, "", false)
	}
	m := c.module(s)
	if side.Record.Key == "" || m == nil || m.Index == nil {
		return false
	}
	for i := range m.Index.Kinds {
		k, entry := &m.Index.Kinds[i], entryOf(m.Index.Kinds, i)
		if k.Kind == side.Record.Kind && k.Fields["key"] != "" && s.lists(k.Kind, entry) && s.Shows(k.Kind, entry, false) {
			return true
		}
	}
	return false
}

// listWhole says that the snapshot holds everything of kind the system has.
func (s *Snapshot) listWhole(kind string) bool {
	return !s.LastFull.IsZero() && !s.Partial && !s.short(kind) &&
		!slices.ContainsFunc(s.Entries, func(e SnapshotEntry) bool { return e.Kind == kind && e.Unread != "" })
}

func (c *Comparer) sameRecord(side Side, s *Snapshot) *Record {
	a, key := PairEnd{Conn: side.Snap.Conn, Thing: side.Ref()}, plainText(side.Record.Key)
	var same []*Record
	for i := range s.Records {
		r := &s.Records[i]
		if r.Kind != side.Record.Kind {
			continue
		}
		said, ok := false, false
		if len(c.Pairs) > 0 {
			said, ok = c.Pairs.say(PairThing, "", a, PairEnd{Conn: s.Conn, Thing: EntryRef(s.Conn, r.Kind, r.Entry, r.ID)})
		}
		switch {
		case ok && said:
			return r
		case !ok && key != "" && plainText(r.Key) == key:
			same = append(same, r)
		}
	}
	if len(same) != 1 {
		return nil // a key that is there twice names nothing
	}
	return same[0]
}

// groupNames are a snapshot's groups by address and by name.
type groupNames struct{ email, name map[string][]*Group }

func namesIn(all map[*Snapshot]*groupNames, s *Snapshot) *groupNames {
	if n := all[s]; n != nil {
		return n
	}
	n := &groupNames{map[string][]*Group{}, map[string][]*Group{}}
	for i := range s.Groups {
		g := &s.Groups[i]
		if e := plainText(g.Email); e != "" {
			n.email[e] = append(n.email[e], g)
		}
		if t := plainText(g.Name); t != "" {
			n.name[t] = append(n.name[t], g)
		}
	}
	all[s] = n
	return n
}

// sameGroup is the group of s that is the same as g of from, or nil: the one a person said, the
// one with g's address, or the one with g's name when that name is there once in each system.
func (c *Comparer) sameGroup(names map[*Snapshot]*groupNames, from *Snapshot, g *Group, s *Snapshot) *Group {
	a := PairEnd{Conn: from.Conn, Thing: ThingRef(from.Conn, KindGroup, g.ID)}
	say := func(o *Group) (bool, bool) {
		return c.Pairs.say(PairThing, "", a, PairEnd{Conn: s.Conn, Thing: ThingRef(s.Conn, KindGroup, o.ID)})
	}
	if len(c.Pairs) > 0 {
		for i := range s.Groups {
			if same, ok := say(&s.Groups[i]); ok && same {
				return &s.Groups[i]
			}
		}
	}
	here, there := namesIn(names, from), namesIn(names, s)
	for _, by := range [][2][]*Group{
		{here.email[plainText(g.Email)], there.email[plainText(g.Email)]},
		{here.name[plainText(g.Name)], there.name[plainText(g.Name)]},
	} {
		if len(by[0]) == 1 && len(by[1]) == 1 {
			if _, ok := say(by[1][0]); !ok {
				return by[1][0]
			}
		}
	}
	return nil
}

// plainText is s without what does not count when two values are compared: case, accents and
// the space around and between its words.
func plainText(s string) string { return strings.Join(strings.Fields(Fold(s)), " ") }

// sameName says that two people's names are the same words in any order, such as Ann Example and
// Example, Ann.
func sameName(a, b string) bool {
	x, y := pieces(Fold(a)), pieces(Fold(b))
	slices.Sort(x)
	slices.Sort(y)
	return len(x) > 0 && slices.Equal(x, y)
}

// ownDetails are the labels of facts about how a thing stands in one system, which say nothing
// about another.
var ownDetails = []string{"status", "state", "role", "roles", "email", "email address"}

// lines adds the lines of the standard details and the facts.
func (c *Comparer) lines(out *Comparison) {
	if !out.Several() {
		return
	}
	std := func(detail, field string, text func(Side) string) {
		l := Line{Detail: detail}
		for i, s := range out.Sides {
			v := LineValue{Side: i, State: ValueNotKnown, Text: strings.TrimSpace(text(s))}
			if v.Text != "" {
				v.State = ValueKnown
			}
			if e := c.Entry(s); e != nil {
				if e.Fields[field] == "" {
					continue
				}
				if set, ok := e.Set[field]; ok {
					v.Set = &set
				}
			}
			if s.Account != nil && detail == DetailEmail {
				v.emails = s.Account.AllEmails()
			}
			l.Values = append(l.Values, v)
		}
		c.settle(out, l)
	}
	std(DetailName, "title", func(s Side) string {
		switch {
		case s.Account != nil:
			return s.Account.Name
		case s.Group != nil:
			return s.Group.Name
		}
		return s.Record.Title
	})
	if out.Kind == KindPerson || out.Kind == KindGroup {
		std(DetailEmail, "email", func(s Side) string {
			if s.Account != nil {
				return s.Account.Email
			}
			return s.Group.Email
		})
	}
	if out.Kind == KindPerson {
		c.loginLine(out)
	}
	c.factLines(out)
}

// loginMarks are left out when logins are compared: some systems allow only some of them, and make
// ann.example into ann-example.
var loginMarks = strings.NewReplacer(".", "", "-", "", "_", "")

// loginLine compares the logins that are written alike: an address says nothing about a short
// login, nor the other way round.
func (c *Comparer) loginLine(out *Comparison) {
	var short, address Line
	for i, s := range out.Sides {
		text := strings.TrimSpace(s.Account.Login)
		if text == "" {
			continue
		}
		v := LineValue{Side: i, State: ValueKnown, Text: text}
		if e := c.Entry(s); e != nil {
			if set, ok := e.Set["login"]; ok {
				v.Set = &set
			}
		}
		if strings.Contains(text, "@") {
			address.Values = append(address.Values, v)
		} else {
			short.Values = append(short.Values, v)
		}
	}
	l := short
	if len(address.Values) > len(short.Values) {
		l = address
	}
	l.Detail = DetailLogin
	c.settle(out, l)
}

// declared are the facts the side's system has, whether it says something of this thing or not.
func (c *Comparer) declared(s Side) []contract.IndexFact {
	if e := c.Entry(s); e != nil {
		return e.Facts
	}
	var out []contract.IndexFact
	for _, f := range s.facts() {
		out = append(out, contract.IndexFact{Label: f.Label})
	}
	return out
}

type sideFact struct {
	side int
	contract.IndexFact
}

// factLines puts the facts that are the same detail on one line.
func (c *Comparer) factLines(out *Comparison) {
	var all [][]sideFact
	end := func(f sideFact) PairEnd { return PairEnd{Conn: out.Sides[f.side].Snap.Conn, Label: f.Label} }
	own := func(f sideFact) bool {
		return f.Detail == contract.NoDetail || (f.Detail == "" && slices.Contains(ownDetails, plainText(f.Label)))
	}
	alike := func(a, b sideFact) bool {
		if own(a) || own(b) {
			return false
		}
		if a.Detail != "" && b.Detail != "" {
			return a.Detail == b.Detail
		}
		return plainText(a.Label) == plainText(b.Label)
	}
	// place finds the line of a fact: a person's answer comes first, and one that two facts are
	// not the same keeps them apart whatever their labels say.
	place := func(f sideFact) int {
		found := -1
		for i, facts := range all {
			said, no, like := false, false, false
			for _, g := range facts {
				if g.side == f.side {
					no = true
					break
				}
				if same, ok := c.Pairs.say(PairDetail, out.Kind, end(f), end(g)); ok {
					said, no = said || same, no || !same
				}
				like = like || alike(f, g)
			}
			switch {
			case no:
			case said:
				return i
			case like && found < 0:
				found = i
			}
		}
		return found
	}
	for i, s := range out.Sides {
		for _, d := range c.declared(s) {
			f := sideFact{i, d}
			if at := place(f); at >= 0 {
				all[at] = append(all[at], f)
			} else {
				all = append(all, []sideFact{f})
			}
		}
	}
	for _, facts := range all {
		if len(facts) < 2 {
			f := facts[0]
			out.Alone = append(out.Alone, LineValue{Side: f.side, State: ValueNotKnown, Text: FactValue(out.Sides[f.side].facts(), f.Label), Label: f.Label})
			if v := &out.Alone[len(out.Alone)-1]; v.Text != "" {
				v.State = ValueKnown
			}
			continue
		}
		l := Line{Detail: FactPrefix + plainText(facts[0].Label), Label: facts[0].Label}
		for _, f := range facts {
			if f.Detail != "" && f.Detail != contract.NoDetail {
				l.Detail = f.Detail
				break
			}
		}
		if out.Line(l.Detail) != nil {
			l.Detail = FactPrefix + plainText(facts[0].Label) + "@" + out.Sides[facts[0].side].Snap.Conn
		}
		for _, f := range facts {
			s := out.Sides[f.side]
			v := LineValue{Side: f.side, State: ValueNotKnown, Text: FactValue(s.facts(), f.Label), Label: f.Label, Set: f.Set}
			switch {
			case v.Text != "":
				v.State = ValueKnown
			case contains(s.Kept().Empty, f.Label) && s.saidOfOthers(f.Label):
				v.State = ValueEmpty
			}
			l.Values = append(l.Values, v)
		}
		c.settle(out, l)
	}
}

// saidOfOthers says that the system gives the fact for another thing like this one. A system may
// leave out what incentru may not read, which looks as if it were empty for everybody.
func (s Side) saidOfOthers(label string) bool {
	has := func(facts []Fact) bool { return FactValue(facts, label) != "" }
	switch {
	case s.Account != nil:
		return slices.ContainsFunc(s.Snap.Accounts, func(a Account) bool { return has(a.Facts) })
	case s.Group != nil:
		return slices.ContainsFunc(s.Snap.Groups, func(g Group) bool { return has(g.Facts) })
	}
	return slices.ContainsFunc(s.Snap.Records, func(r Record) bool {
		return r.Kind == s.Record.Kind && r.Entry == s.Record.Entry && has(r.Facts)
	})
}

// settle adds the line with its state, unless it is about fewer than two systems' detail or
// nobody says anything of it. A system with more than one account of the person says the same as
// another when one of them does: the accounts of one system are not compared with each other.
func (c *Comparer) settle(out *Comparison, l Line) {
	bySystem := map[*Snapshot][]*LineValue{}
	var order []*Snapshot
	for i := range l.Values {
		s := out.Sides[l.Values[i].Side].Snap
		if bySystem[s] == nil {
			order = append(order, s)
		}
		bySystem[s] = append(bySystem[s], &l.Values[i])
	}
	if len(order) < 2 {
		return
	}
	var known [][]*LineValue
	empty := 0
	for _, s := range order {
		var has []*LineValue
		said := false
		for _, v := range bySystem[s] {
			switch v.State {
			case ValueKnown:
				has = append(has, v)
			case ValueEmpty:
				said = true
			}
		}
		if len(has) > 0 {
			known = append(known, has)
		} else if said {
			empty++
		}
	}
	if len(known) == 0 {
		return
	}
	l.State = LineSame
	for i, a := range known {
		for _, b := range known[:i] {
			if !slices.ContainsFunc(a, func(x *LineValue) bool {
				return slices.ContainsFunc(b, func(y *LineValue) bool { return c.sameValue(out, l.Detail, x, y) })
			}) {
				l.State = LineDifferent
			}
		}
	}
	switch {
	case len(known)+empty < 2:
		l.State = LineNotKnown
	case l.State == LineSame && empty > 0:
		l.State = LineOnlyIn
	}
	out.Lines = append(out.Lines, l)
}

func (c *Comparer) sameValue(out *Comparison, detail string, a, b *LineValue) bool {
	if plainText(a.Text) == plainText(b.Text) {
		return true
	}
	switch detail {
	case DetailName:
		return out.Kind == KindPerson && sameName(a.Text, b.Text)
	case DetailLogin:
		return loginMarks.Replace(plainText(a.Text)) == loginMarks.Replace(plainText(b.Text))
	case DetailEmail:
		return slices.Contains(a.emails, strings.ToLower(b.Text)) && slices.Contains(b.emails, strings.ToLower(a.Text))
	}
	if a.Label == "" || b.Label == "" {
		return false
	}
	same, ok := c.Pairs.say(PairValue, out.Kind, out.valueEnd(a), out.valueEnd(b))
	return ok && same
}

// Said are the saved answers that count in the comparison.
func (c *Comparer) Said(out *Comparison) Pairs {
	things := map[string]bool{}
	for _, s := range out.Sides {
		if s.Account == nil {
			things[s.Ref()] = true
		}
	}
	for _, l := range out.Lines {
		for _, v := range l.Values {
			if v.Group != nil {
				things[ThingRef(out.Sides[v.Side].Snap.Conn, KindGroup, v.Group.ID)] = true
			}
		}
	}
	has := func(e PairEnd, value bool) bool {
		return slices.ContainsFunc(out.Sides, func(s Side) bool {
			return s.Snap.Conn == e.Conn && slices.ContainsFunc(c.declared(s), func(f contract.IndexFact) bool { return f.Label == e.Label }) &&
				(!value || plainText(FactValue(s.facts(), e.Label)) == plainText(e.Value))
		})
	}
	var said Pairs
	for _, p := range c.Pairs {
		switch {
		case p.What == PairThing && (things[p.A.Thing] || things[p.B.Thing]),
			p.What == PairDetail && p.Kind == out.Kind && has(p.A, false) && has(p.B, false),
			p.What == PairValue && p.Kind == out.Kind && has(p.A, true) && has(p.B, true):
			said = append(said, p)
		}
	}
	return said
}

// MeanTheSame are the answers that say the different values of the line mean the same.
func (c *Comparison) MeanTheSame(l *Line) Pairs {
	var out Pairs
	for i := range l.Values {
		for j := range l.Values[:i] {
			a, b := &l.Values[j], &l.Values[i]
			p := Pair{What: PairValue, Kind: c.Kind, A: c.valueEnd(a), B: c.valueEnd(b), Same: true}
			if a.State == ValueKnown && b.State == ValueKnown && plainText(a.Text) != plainText(b.Text) && p.check() == nil {
				out = append(out, p)
			}
		}
	}
	return out
}

// Apart are the answers that say the fact the side has on the line is not the detail the other
// systems' are, or, for a group, not the same group.
func (c *Comparison) Apart(l *Line, side int) Pairs {
	var out Pairs
	odd := l.Of(side)
	if odd == nil {
		return nil
	}
	end := func(v *LineValue) PairEnd {
		conn := c.Sides[v.Side].Snap.Conn
		if v.Group != nil {
			return PairEnd{Conn: conn, Thing: ThingRef(conn, KindGroup, v.Group.ID)}
		}
		return PairEnd{Conn: conn, Label: v.Label}
	}
	for i := range l.Values {
		p := Pair{What: PairDetail, Kind: c.Kind, A: end(odd), B: end(&l.Values[i])}
		if l.IsGroup() {
			p.What, p.Kind = PairThing, ""
		}
		if i != slices.IndexFunc(l.Values, func(v LineValue) bool { return v.Side == side }) && p.check() == nil {
			out = append(out, p)
		}
	}
	return out
}

func (c *Comparison) valueEnd(v *LineValue) PairEnd {
	return PairEnd{Conn: c.Sides[v.Side].Snap.Conn, Label: v.Label, Value: v.Text}
}

// Translate is the value from as the system of to writes it: what a person said it is called
// there, or else the same text.
func (c *Comparer) Translate(out *Comparison, from, to *LineValue) string {
	if from.Label != "" && to.Label != "" && from.Text != "" {
		if t := c.Pairs.other(out.Kind, out.valueEnd(from), PairEnd{Conn: out.Sides[to.Side].Snap.Conn, Label: to.Label}); t != "" {
			return t
		}
	}
	return from.Text
}

// groupLines adds a line for each group the person is in somewhere that another of their systems
// has too.
func (c *Comparer) groupLines(out *Comparison) {
	if !out.Several() {
		return
	}
	names := map[*Snapshot]*groupNames{}
	type at struct {
		side int
		g    *Group
	}
	done := map[at]bool{}
	var lines []Line
	for i, s := range out.Sides {
		for gi := range s.Snap.Groups {
			g := &s.Snap.Groups[gi]
			if done[at{i, g}] || !s.memberOf(g) {
				continue
			}
			l := Line{Detail: GroupPrefix + ThingRef(s.Snap.Conn, KindGroup, g.ID), Label: cmpOr(g.Name, g.Email, g.ID), State: LineSame}
			states := map[*Snapshot]string{} // of the systems that have the group
			for j, o := range out.Sides {
				v := LineValue{Side: j, State: ValueNoGroup, Group: g}
				if o.Snap != s.Snap {
					v.Group = c.sameGroup(names, s.Snap, g, o.Snap)
				}
				if v.Group != nil {
					done[at{j, v.Group}] = true
					v.Text = cmpOr(v.Group.Name, v.Group.Email, v.Group.ID)
					switch {
					case o.memberOf(v.Group):
						v.State = ValueIn
					case o.Snap.GroupsWhole() && o.Snap.Shows(KindGroup, "", true):
						v.State = ValueOut
					default:
						v.State = ValueNotKnown
					}
					if states[o.Snap] != ValueIn {
						states[o.Snap] = v.State
					}
				}
				l.Values = append(l.Values, v)
			}
			if len(states) < 2 {
				continue
			}
			in := 0
			for _, state := range states {
				switch state {
				case ValueIn:
					in++
				case ValueOut:
					l.State = LineOnlyIn
				}
			}
			if in < 2 && l.State != LineOnlyIn {
				l.State = LineNotKnown
			}
			lines = append(lines, l)
		}
	}
	slices.SortStableFunc(lines, func(a, b Line) int { return cmp.Compare(Fold(a.Label), Fold(b.Label)) })
	out.Lines = append(out.Lines, lines...)
}

// memberOf says that the account lists the group, or the group the account.
func (s Side) memberOf(g *Group) bool {
	a := s.Account
	for _, name := range a.Groups {
		if strings.EqualFold(name, g.ID) || (g.Name != "" && strings.EqualFold(name, g.Name)) || (g.Email != "" && strings.EqualFold(name, g.Email)) {
			return true
		}
	}
	return slices.ContainsFunc(g.Members, func(m string) bool {
		m = strings.ToLower(strings.TrimSpace(m))
		return m != "" && (m == strings.ToLower(a.ID) || m == strings.ToLower(a.Login) || slices.Contains(a.AllEmails(), m))
	})
}
