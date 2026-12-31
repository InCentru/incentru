// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/values"
)

// A comparison finds which rows two lists have in common. What it says is missing from a list can
// be removed by a later step, so a row it is not sure of is set apart, together with the one of the
// other list it seems to belong to: neither is then in a list a step can go through.

// The reasons a row is set apart. They are also the titles of what a person is shown.
var (
	apartNothing = i18n.F("Set apart: nothing to compare by")
	apartSeveral = i18n.F("Set apart: several values to compare by")
	apartTwice   = i18n.F("Set apart: more than one row with the same value")
	apartUnread  = i18n.F("Set apart: could not be read")
	apartFact    = i18n.F("Set apart: a value to compare is not known")
	apartHidden  = i18n.F("Set apart: hidden from the AI tool in only one of the lists")
	apartOther   = i18n.F("Set apart: the row of the other list was set apart")
)

var sideWords = [2]string{contract.SideFirst, contract.SideSecond}

// comparison is one run of a list step that compares two lists.
type comparison struct {
	s     *System
	sc    scope
	sides [2]*comparedSide
	// want are the match values a person chose, or nil for all.
	want map[string]bool
	// alike says both sides match by one value with the same fixed text around it. Only then does
	// a match say no more of a hidden value than that two values are equal.
	alike bool
	// big says the lists it makes are kept tables.
	big   bool
	lists map[string]*comparedList
	// groups are the rows set apart, by reason.
	groups  []*apartGroup
	nApart  int
	apart   []both
	reasons map[string]*apartGroup
}

type apartGroup struct {
	why  i18n.Msg
	n    int
	rows [][]string
}

// comparedSide is one of the two lists.
type comparedSide struct {
	contract.OwnSide
	word string
	name i18n.Msg
	id   string
	rows rowSet
	by   []string
	f    *values.Formula
	// keys are the match values of each row, at is the row of each match value, and bad are the match
	// values that cannot be compared.
	keys [][]matchKey
	at   map[matchKey]int
	bad  map[matchKey]bool
	why  map[int]apartWhy
	// lack is how many rows have no match value.
	lack int
	// lost is what may be missing from the list because of the steps before.
	lost lost
	// unseen is how many rows have a hidden match value that could be one the other list has readable.
	unseen int
	n      int // the rows that count: all, or those a person chose
}

type apartWhy struct {
	group i18n.Msg
	why   i18n.Msg
}

// comparedList is a list the comparison gives.
type comparedList struct {
	n     int
	first []both
	w     *tableWriter
}

// compare works out the step's comparison. Lists made from a table go into tables of their own, and
// the output then has the first rows of each.
func (s *System) compare(e *Engine, sc scope) (both, error) {
	s.warn, s.differs = nil, 0
	c := &comparison{s: s, sc: sc, lists: map[string]*comparedList{}, reasons: map[string]*apartGroup{}}
	for i, x := range s.List.Lists() {
		side := &comparedSide{OwnSide: x, word: sideWords[i], name: sc.listName(x.Step, x.Table), at: map[matchKey]int{}, bad: map[matchKey]bool{}, why: map[int]apartWhy{}}
		var err error
		if side.rows, err = sc.things(x.Step, x.Table, x.List); err != nil {
			return both{}, err
		}
		side.id = sc.rowID(x.Step, x.Table, x.List)
		if sc.p.in != nil {
			// Each thing of a block compares again, so no table is kept for it.
			all, err := inMemory(side.rows)
			if err != nil {
				return both{}, err
			}
			side.rows = memRows(all)
		}
		if _, small := side.rows.(memRows); !small {
			c.big = true
		}
		by, formula := s.List.MatchOf(x)
		if side.by = splitPath(by); formula != "" {
			if side.f, err = values.ParseFormula(formula); err != nil {
				return both{}, err
			}
		}
		c.sides[i] = side
	}
	first, second := c.sides[0], c.sides[1]
	c.alike = values.SameMatch(first.f, second.f)
	if first.rows.Len() == 0 && second.rows.Len() > 0 && sc.p.changing {
		// An empty answer is more often a broken one, and here it would make everything look too much.
		return both{}, whyNot(i18n.F("%s gave nothing to compare with, so everything in %s would seem to be too much.", first.name, second.name))
	}
	for _, side := range c.sides {
		var err error
		if side.lost, err = sc.wholeFor(side.Step, side.Table, side.List); err != nil {
			return both{}, err
		}
		if err := c.index(e, side); err != nil {
			return both{}, err
		}
	}
	c.unseen()
	c.holes()
	if err := c.choose(); err != nil {
		return both{}, err
	}
	for _, name := range contract.ListsCompared {
		c.lists[name] = &comparedList{}
		if c.big {
			c.lists[name].w = newTable(sc.p.open.files, tableHead{})
		}
	}
	err := c.sort()
	if err == nil {
		err = c.keep()
	}
	if err != nil {
		for _, l := range c.lists {
			if l.w != nil {
				l.w.drop()
			}
		}
		return both{}, err
	}
	return c.out(), nil
}

// listName is what a person calls the list of a step or of a table.
func (sc scope) listName(step, table string) i18n.Msg {
	if table != "" {
		if _, t, err := sc.p.tableOf(table); err == nil {
			return i18n.V(t.Label)
		}
		return i18n.V(table)
	}
	if src := sc.source(step); src != nil {
		return i18n.M(src.StageTitle)
	}
	return i18n.F("The list")
}

// index finds what each row of the side is matched by, and sets apart those that cannot be matched
// for sure.
func (c *comparison) index(e *Engine, side *comparedSide) error {
	side.keys = make([][]matchKey, side.rows.Len())
	return eachRow(side.rows, func(i int, x rowOf) error {
		keys, failed, err := c.matchOf(e, side, x.both)
		if err != nil {
			return err
		}
		side.keys[i] = keys
		switch {
		case len(keys) == 0 && x.why != nil:
			// What the row stands for would look as if it were not there.
			return whyNot(rowMsg(x.n, *x.why))
		case len(keys) == 0:
			side.lack++
			side.why[i] = apartWhy{apartNothing, apartNothing}
			if failed != nil {
				side.why[i] = apartWhy{apartNothing, *failed}
			}
		case x.why != nil:
			side.why[i] = apartWhy{apartUnread, *x.why}
		case len(keys) > 1:
			side.why[i] = apartWhy{apartSeveral, apartSeveral}
		}
		for _, k := range keys {
			other, twice := side.at[k]
			if twice {
				for _, j := range []int{other, i} {
					if _, set := side.why[j]; !set {
						side.why[j] = apartWhy{apartTwice, apartTwice}
					}
				}
			} else {
				side.at[k] = i
			}
			if _, set := side.why[i]; twice || set {
				side.bad[k] = true
			}
		}
		return nil
	})
}

// matchOf are the different values the row is matched by, as they are compared. failed says why a
// formula gave none. What a formula gives is hidden when anything it read is.
func (c *comparison) matchOf(e *Engine, side *comparedSide, x both) (keys []matchKey, failed *i18n.Msg, err error) {
	add := func(k matchKey) {
		if k.text != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if side.f == nil {
		for _, v := range bothAt(x, side.by) {
			add(keyOf(v))
		}
		return keys, nil, nil
	}
	hidden := false
	for _, r := range side.f.Refs {
		if r.Path[0] != values.NameItem || r.Size {
			continue
		}
		found := bothAt(x, r.Path[1:])
		if slices.ContainsFunc(found, both.hides) {
			if hidden = true; !c.alike {
				return nil, nil, whyNot(apartMsg())
			}
		}
		if !slices.ContainsFunc(found, func(v both) bool { return !empty(v.real) }) {
			// "uid=" alone would match every other row that has none.
			return nil, note(i18n.F("%s is empty.", i18n.V(preview.Humanize(r.Path[len(r.Path)-1])))), nil
		}
	}
	in := c.sc
	in.item = &x
	out, read, err := in.work(context.Background(), e, side.f, c.s)
	if err != nil {
		return nil, msgOf(err), nil
	}
	if slices.ContainsFunc(read, both.hides) {
		if hidden = true; !c.alike {
			return nil, nil, whyNot(apartMsg())
		}
	}
	list, ok := out.([]any)
	if !ok {
		list = []any{out}
	}
	for _, v := range list {
		add(matchKey{foldKey(v), hidden})
	}
	return keys, nil, nil
}

// unseen sets apart the rows matched by a value the AI tool sees only as a placeholder, when they
// have no partner and the other list has rows without one that it can read: they could belong
// together. Whether two of them really do is not looked at, because the answer would tell it.
func (c *comparison) unseen() {
	alone := func(i int, k matchKey) bool {
		_, there := c.sides[1-i].at[k]
		return !there
	}
	var hidden, plain [2]bool
	for i, side := range c.sides {
		for k := range side.at {
			if alone(i, k) {
				hidden[i], plain[i] = hidden[i] || k.hidden, plain[i] || !k.hidden
			}
		}
	}
	for i, side := range c.sides {
		if !hidden[i] || !plain[1-i] {
			continue
		}
		for j, keys := range side.keys {
			if !slices.ContainsFunc(keys, func(k matchKey) bool { return k.hidden && alone(i, k) }) {
				continue
			}
			// A row that is set apart for another reason could be the partner just as well.
			side.unseen++
			if _, set := side.why[j]; !set {
				side.why[j] = apartWhy{apartHidden, apartHidden}
			}
		}
	}
}

// holes notes why something can be missing from each list without anyone knowing what: then it is
// not sure that a row of the other list has no partner.
func (c *comparison) holes() {
	c.s.Holes, c.s.Apart = nil, 0
	for i, side := range c.sides {
		for j, keys := range side.keys {
			if _, set := side.why[j]; set || c.sides[1-i].bad[keys[0]] {
				c.s.Apart++
			}
		}
		var hole *i18n.Msg
		missing, things := side.lost.count()
		switch {
		case side.lack > 0 && side.f != nil:
			hole = note(i18n.F("%s from %s cannot be compared, because nothing is in what the formula reads.", i18n.P(side.lack, "%d row", "%d rows"), side.name))
		case side.lack > 0:
			hole = note(i18n.F("%s from %s cannot be compared, because nothing is in %s.", i18n.P(side.lack, "%d row", "%d rows"), side.name, i18n.V(preview.Humanize(side.by[len(side.by)-1]))))
		case side.unseen > 0:
			hole = note(i18n.F("%s from %s cannot be compared, because the AI tool cannot see what they are matched by.", i18n.P(side.unseen, "%d row", "%d rows"), side.name))
		case missing > 0:
			hole = note(i18n.F("%s are missing from %s, because an earlier step was not sure of them.", i18n.P(missing, "%d row", "%d rows"), side.name))
		case things > 0:
			hole = note(i18n.F("%s is not whole, because %s in it could not be worked out.", side.name, i18n.P(things, "%d thing", "%d things")))
		case side.lost.left != nil:
			hole = note(i18n.F("%s is not whole, because %s was left out: %s", side.name, i18n.M(side.lost.left.title), side.lost.left.why))
		}
		if hole != nil {
			if c.s.Holes == nil {
				c.s.Holes = map[string]i18n.Msg{}
			}
			c.s.Holes[side.word] = *hole
			c.s.warn = append(c.s.warn, *hole)
		}
		if side.lost.cut != nil {
			c.s.warn = append(c.s.warn, *side.lost.cut)
		}
	}
	if c.sides[1].rows.Len() == 0 && c.sides[0].rows.Len() > 0 {
		c.s.warn = append(c.s.warn, i18n.F("%s is empty, so everything in %s seems to be missing from it.", c.sides[1].name, c.sides[0].name))
	}
}

// madeFrom finds what the steps of the run go through and what their lists are made from.
func (sc scope) madeFrom() madeFrom {
	return func(step string) (*contract.OwnEach, *contract.OwnList) {
		switch s := sc.source(step); {
		case s == nil:
		case s.Each != nil:
			return &s.Each.OwnEach, nil
		default:
			return nil, s.List
		}
		return nil, nil
	}
}

// wholeFor is what may be missing from the list, in which a step is going to look for things. A task
// that changes something stops when the list is known to be only a part.
func (sc scope) wholeFor(step, table, path string) (lost, error) {
	gone, err := sc.lostFrom(step, path)
	switch {
	case err != nil || !sc.p.changing:
	case gone.part || sc.partOf(step, path):
		err = whyNot(i18n.F("%s has only a part of its things in this run, so the others would seem to be missing from it.", sc.listName(step, table)))
	case gone.cut != nil:
		err = whyNot(*gone.cut)
	}
	return gone, err
}

// partOf says the list came from a block that went through only a part of its things.
func (sc scope) partOf(step, path string) bool {
	return slices.ContainsFunc(sc.madeFrom().behind(step, path), func(key string) bool {
		s := sc.source(key)
		return s != nil && s.Part
	})
}

// choose keeps only what a person chose, when they chose some by name.
func (c *comparison) choose() error {
	for _, side := range c.sides {
		side.n = side.rows.Len()
	}
	pick := c.sc.p.req.Pick
	if c.s.Picked = false; c.sc.p.in != nil || pick == nil || len(pick.IDs) == 0 || !slices.Contains(c.sc.p.picksIn[pick.Block], c.s.Stage) {
		return nil
	}
	c.s.Picked, c.want = true, map[string]bool{}
	for _, x := range pick.IDs {
		if k := foldKey(x); k != "" {
			c.want[k] = true
		}
	}
	found := false
	for _, side := range c.sides {
		side.n = 0
		for _, keys := range side.keys {
			if c.wanted(keys) {
				side.n++
				found = true
			}
		}
	}
	if !found {
		return whyNot(i18n.F("None of those you chose is in %s or %s.", c.sides[0].name, c.sides[1].name))
	}
	return nil
}

func (c *comparison) wanted(keys []matchKey) bool {
	return c.want == nil || slices.ContainsFunc(keys, func(k matchKey) bool { return c.want[k.text] })
}

// sort puts every row into the list it belongs to.
func (c *comparison) sort() error {
	first, second := c.sides[0], c.sides[1]
	// Some rows at a time, so that each part of the second list is read once for them.
	for from := 0; from < first.rows.Len(); from += lookAtOnce {
		some, whose, places := []rowOf{}, []int{}, []int{}
		partner := map[int]rowOf{}
		for i := from; i < min(from+lookAtOnce, first.rows.Len()); i++ {
			if !c.wanted(first.keys[i]) {
				continue
			}
			x, err := first.rows.At(i)
			if err != nil {
				return err
			}
			if _, set := first.why[i]; !set {
				if at, ok := second.at[first.keys[i][0]]; ok && !second.bad[first.keys[i][0]] {
					places = append(places, at)
					whose = append(whose, len(some))
				}
			}
			x.n = i // where it is, until it is put into a list
			some = append(some, x)
		}
		if err := pickRows(second.rows, places, func(i int, y rowOf) error {
			partner[whose[i]] = y
			return nil
		}); err != nil {
			return err
		}
		for i, x := range some {
			y, paired := partner[i]
			why, set := first.why[x.n]
			switch {
			case set:
				c.setApart(first, x.both, why)
			case paired:
				if err := c.pair(x, y); err != nil {
					return err
				}
			case second.bad[first.keys[x.n][0]]:
				c.setApart(first, x.both, apartWhy{apartOther, apartOther})
			default:
				if err := c.put(contract.ListOnlyFirst, x.both); err != nil {
					return err
				}
			}
		}
	}
	return eachRow(second.rows, func(i int, y rowOf) error {
		keys := second.keys[i]
		if !c.wanted(keys) {
			return nil
		}
		why, set := second.why[i]
		if set {
			c.setApart(second, y.both, why)
			return nil
		}
		if first.bad[keys[0]] {
			c.setApart(second, y.both, apartWhy{apartOther, apartOther})
			return nil
		}
		if _, there := first.at[keys[0]]; there {
			return nil
		}
		return c.put(contract.ListOnlySecond, y.both)
	})
}

// pair compares two rows that belong together. It sets both apart when it is not sure that a field
// is the same or different.
func (c *comparison) pair(x, y rowOf) error {
	real, seen := []any{}, []any{}
	apart := func(why apartWhy) {
		c.setApart(c.sides[0], x.both, why)
		c.setApart(c.sides[1], y.both, why)
	}
	for _, f := range c.s.List.Fields {
		for i, side := range []struct {
			field string
			row   both
		}{{f.First, x.both}, {f.Second, y.both}} {
			fact, ok := c.s.Facts[sideWords[i]+"."+side.field]
			if ok && unknownAt(contract.OwnWhere{Is: contract.WhereIsNot}, side.row.real, splitPath(side.field)) {
				apart(apartWhy{apartFact, i18n.F("%s is not known.", fact.Label)})
				return nil
			}
		}
		a, b := splitPath(f.First), splitPath(f.Second)
		same, sure := sameSeen(bothAt(x.both, a), bothAt(y.both, b))
		if !sure {
			apart(apartWhy{apartHidden, apartHidden})
			return nil
		}
		if same {
			continue
		}
		real = append(real, map[string]any{contract.DiffField: f.First, contract.SideFirst: allAt(x.real, a), contract.SideSecond: allAt(y.real, b)})
		seen = append(seen, map[string]any{contract.DiffField: f.First, contract.SideFirst: allAt(x.seen, a), contract.SideSecond: allAt(y.seen, b)})
	}
	out := both{map[string]any{contract.SideFirst: x.real, contract.SideSecond: y.real}, map[string]any{contract.SideFirst: x.seen, contract.SideSecond: y.seen}}
	if len(real) == 0 {
		return c.put(contract.ListSame, out)
	}
	c.s.differs += len(real)
	return c.put(contract.ListDifferent, both{withField(out.real, contract.DiffFields, real), withField(out.seen, contract.DiffFields, seen)})
}

func (c *comparison) put(list string, x both) error {
	l := c.lists[list]
	l.n++
	if l.w == nil {
		l.first = append(l.first, x)
		return nil
	}
	if len(l.first) < firstShown {
		l.first = append(l.first, x)
	}
	return l.w.put(rowOf{both: x, n: l.n})
}

func (c *comparison) setApart(side *comparedSide, x both, why apartWhy) {
	c.nApart++
	if len(c.apart) < firstShown {
		// The reason can quote the row, so an AI tool gets only which kind of reason it is.
		c.apart = append(c.apart, both{map[string]any{"side": side.word, "why": why.why.English(), contract.BlockItem: x.real}, map[string]any{"side": side.word, "why": why.group.English(), contract.BlockItem: x.seen}})
	}
	g := c.reasons[why.group.Key]
	if g == nil {
		g = &apartGroup{why: why.group}
		c.reasons[why.group.Key] = g
		c.groups = append(c.groups, g)
	}
	g.n++
	if len(g.rows) < firstShown {
		g.rows = append(g.rows, []string{rowName(x.real, side.id), side.name.English()})
	}
}

// keep keeps the tables of a comparison of long lists.
func (c *comparison) keep() error {
	if !c.big {
		return nil
	}
	tables := map[string]*keptTable{}
	for name, l := range c.lists {
		t, err := l.w.done()
		if err != nil {
			return err
		}
		tables[name] = t
	}
	c.s.Tables = map[string]string{}
	for name, t := range tables {
		c.sc.p.open.add(t)
		c.s.Tables[name] = t.id
	}
	return nil
}

func (c *comparison) out() both {
	c.s.Apart = max(c.s.Apart, c.nApart)
	real, seen := map[string]any{}, map[string]any{}
	counts := map[string]any{contract.SideFirst: float64(c.sides[0].n), contract.SideSecond: float64(c.sides[1].n), contract.ListApart: float64(c.nApart)}
	put := func(name string, rows []both) {
		list := listOut(rows)
		real[name], seen[name] = fieldOf(list.real, listItems), fieldOf(list.seen, listItems)
	}
	for name, l := range c.lists {
		put(name, l.first)
		counts[name] = float64(l.n)
	}
	put(contract.ListApart, c.apart)
	real[contract.ListCounts], seen[contract.ListCounts] = counts, counts
	c.s.apartGroups = c.groups
	return both{real, seen}
}

// tableAt is the id of the kept table with the step's list at the path, or "".
func (s *System) tableAt(path string) string {
	if s.Table != "" && path == listItems {
		return s.Table
	}
	return s.Tables[path]
}

// sameValues says two fields hold the same: the same values in any order. Capitals count, and the
// spaces around a text do not. A number is the same as its text.
func sameValues(a, b []any) bool {
	x, y := fieldKeys(a, b)
	return !lacks(x, y) && !lacks(y, x)
}

// sameSeen says two fields hold the same, as sameValues does, without comparing a value the AI tool
// sees only as a placeholder with one it can read. sure is false when each field has a value the
// other lacks, one hidden and one readable: those could be the same, and saying so would tell it.
func sameSeen(a, b []both) (same, sure bool) {
	split := func(list []both) (plain, hidden []any) {
		for _, v := range list {
			if v.hides() {
				hidden = append(hidden, v.real)
			} else {
				plain = append(plain, v.real)
			}
		}
		return plain, hidden
	}
	plainA, hiddenA := split(a)
	plainB, hiddenB := split(b)
	pa, pb := fieldKeys(plainA, plainB)
	ha, hb := fieldKeys(hiddenA, hiddenB)
	if lacks(ha, hb) && lacks(pb, pa) || lacks(hb, ha) && lacks(pa, pb) {
		return false, false
	}
	return !lacks(pa, pb) && !lacks(pb, pa) && !lacks(ha, hb) && !lacks(hb, ha), true
}

// lacks says a has a value that b does not have.
func lacks(a, b map[string]bool) bool {
	for k := range a {
		if !b[k] {
			return true
		}
	}
	return false
}

// fieldKeys are the values of two fields as they are compared with each other.
func fieldKeys(a, b []any) (x, y map[string]bool) {
	numbers, bools := false, false
	for _, v := range slices.Concat(a, b) {
		switch v.(type) {
		case float64, int, int64:
			numbers = true
		case bool:
			bools = true
		}
	}
	keys := func(list []any) map[string]bool {
		out := map[string]bool{}
		for _, v := range list {
			if text, ok := v.(string); ok {
				v = strings.TrimSpace(text)
			}
			if !empty(v) {
				out[sameAs(v, numbers, bools)] = true
			}
		}
		return out
	}
	return keys(a), keys(b)
}

func sameAs(v any, numbers, bools bool) string {
	switch x := v.(type) {
	case bool:
		return strconv.FormatBool(x)
	case string:
		if low := strings.ToLower(x); bools && (low == "true" || low == "false") {
			return low
		}
		if numbers && !strings.ContainsAny(x, "xXpP_") {
			if n, err := strconv.ParseFloat(x, 64); err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) {
				return strconv.FormatFloat(n, 'g', -1, 64)
			}
		}
		return x
	case float64, int, int64:
		return strconv.FormatFloat(asNumber(x), 'g', -1, 64)
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

// shownCompared is what a person sees of the comparison: how many rows are in each list, and then
// the lists.
func (s *System) shownCompared(out any, sc scope) *Shown {
	first := s.List.First
	id := sc.rowID(first.Step, first.Table, first.List)
	counts := fieldOf(out, contract.ListCounts)
	total := func(name string) int { return int(asNumber(fieldOf(counts, name))) }
	sh := &Shown{Label: s.Spec.Title, Columns: []string{i18n.F("Only in the first").Key, i18n.F("Only in the second").Key, i18n.F("Different").Key, i18n.F("The same").Key, i18n.F("Set apart").Key}}
	var row []string
	for _, name := range append(contract.ListsCompared[:len(contract.ListsCompared):len(contract.ListsCompared)], contract.ListApart) {
		row = append(row, strconv.Itoa(total(name)))
	}
	sh.Rows = [][]string{row}
	add := func(t *Shown, of int) {
		if len(t.Rows) > MaxShownRows {
			t.Rows = t.Rows[:MaxShownRows]
		}
		t.More = of
		sh.Parts = append(sh.Parts, t)
	}
	list := func(name string) []any {
		x, _ := fieldOf(out, name).([]any)
		return x
	}
	for i, name := range []string{contract.ListOnlyFirst, contract.ListOnlySecond} {
		if rows := list(name); len(rows) > 0 {
			t := &Shown{Label: sh.Columns[i]}
			showTable(t, rows, "", nil)
			add(t, total(name)-len(t.Rows))
		}
	}
	if rows := list(contract.ListDifferent); len(rows) > 0 {
		t := &Shown{Label: sh.Columns[2], Columns: []string{i18n.F("Name").Key, i18n.F("Field").Key, i18n.F("In the first").Key, i18n.F("In the second").Key}}
		for _, x := range rows {
			name := rowName(fieldOf(x, contract.SideFirst), id)
			fields, _ := fieldOf(x, contract.DiffFields).([]any)
			for _, f := range fields {
				field, _ := fieldOf(f, contract.DiffField).(string)
				t.Rows = append(t.Rows, []string{name, preview.Humanize(lastOf(field)), cell(fieldOf(f, contract.SideFirst)), cell(fieldOf(f, contract.SideSecond))})
			}
		}
		add(t, max(0, s.differs-min(len(t.Rows), MaxShownRows)))
	}
	for _, g := range s.apartGroups {
		add(&Shown{Label: g.why.Key, Columns: []string{i18n.F("Name").Key, i18n.F("List").Key}, Rows: g.rows}, g.n-len(g.rows))
	}
	if rows := list(contract.ListSame); len(rows) > 0 {
		t := &Shown{Label: sh.Columns[3], Columns: []string{i18n.F("Name").Key}}
		for _, x := range rows[:min(len(rows), MaxShownRows)] {
			t.Rows = append(t.Rows, []string{rowName(fieldOf(x, contract.SideFirst), id)})
		}
		add(t, total(contract.ListSame)-len(t.Rows))
	}
	return sh
}

// compareWords say in words what a comparison does.
func compareWords(l contract.OwnList, label func(string) i18n.Msg, from func(string) i18n.Msg) []i18n.Msg {
	lists := l.Lists()
	if len(lists) != 2 {
		return nil
	}
	name := func(x contract.OwnSide) i18n.Msg { return from(cmp.Or(x.Step, x.Table)) }
	by := func(x contract.OwnSide) i18n.Msg {
		field, formula := l.MatchOf(x)
		if formula != "" {
			return i18n.V("“" + cutText(formula, 120) + "”")
		}
		return label(field)
	}
	a, b := by(lists[0]), by(lists[1])
	out := []i18n.Msg{i18n.F("%s with %s", name(lists[0]), name(lists[1]))}
	if l.By != "" {
		out = append(out, i18n.F("Rows belong together when they have the same %s", a))
	} else {
		out = append(out, i18n.F("Rows belong together when %s of the first is the same as %s of the second", a, b))
	}
	for i, f := range l.Fields {
		x := label(f.First)
		if f.First != f.Second {
			x = i18n.F("%s with %s", x, label(f.Second))
		}
		if i == 0 {
			out = append(out, i18n.F("Compares %s", x))
		} else {
			out[len(out)-1] = i18n.F("%s, %s", out[len(out)-1], x)
		}
	}
	return out
}

// compareStage checks the comparison of a step and finds what it gives.
func (b *ownBuild) compareStage(st Stage) (Stage, *i18n.Msg) {
	l := *st.List
	st.facts = st.factsOf(nil)
	var items [2]*Shape
	for i, x := range l.Lists() {
		item := st.ListThing(x.Step, x.Table, x.List)
		if item == nil {
			return st, noListMsg(b, cmp.Or(x.Step, x.Table), x.List)
		}
		by, formula := l.MatchOf(x)
		var fields []string
		if by != "" {
			fields = append(fields, by)
		}
		if formula != "" {
			f, err := values.ParseFormula(formula)
			if err != nil {
				return st, msgOf(err)
			}
			for _, r := range f.Refs {
				switch r.Path[0] {
				case values.NameItem:
					if len(r.Path) > 1 {
						fields = append(fields, strings.Join(r.Path[1:], "."))
					}
				case values.NameAsk:
					if problem := b.askPlain(r.Path[1]); problem != nil {
						return st, problem
					}
				}
			}
		}
		for _, f := range l.Fields {
			name := []string{f.First, f.Second}[i]
			fields = append(fields, name)
			if x := item.at(splitPath(name)); x != nil && x.Fact != nil {
				if st.facts == nil {
					st.facts = map[string]Fact{}
				}
				st.facts[sideWords[i]+"."+name] = *x.Fact
			}
		}
		if problem := hasFields(item, fields); problem != nil {
			return st, problem
		}
		items[i] = item
	}
	st.Gives = compareShape(l, items[0], items[1])
	st.Gives.Label = ListTitle(l.Do)
	return st, nil
}

// compareShape is what a comparison gives, from the shapes of the rows of both lists. The rows set
// apart are not in it, so no step can use them.
func compareShape(l contract.OwnList, first, second *Shape) *Shape {
	number := func(label i18n.Msg) *Shape {
		n := mine(label)
		n.Number = true
		return n
	}
	list := func(label i18n.Msg, item *Shape) *Shape { return &Shape{Items: item, Label: label} }
	pair := func() map[string]*Shape {
		return map[string]*Shape{contract.SideFirst: first, contract.SideSecond: second}
	}
	field := map[string]*Shape{contract.DiffField: mine(i18n.F("Field"))}
	for i, side := range []*Shape{first, second} {
		value := &Shape{Label: i18n.F("Value")}
		for _, f := range l.Fields {
			if x := side.at(splitPath([]string{f.First, f.Second}[i])); x != nil {
				value.OneOf = append(value.OneOf, x)
			}
		}
		if value.OneOf == nil {
			value = mine(value.Label) // nothing is compared, so nothing is ever in it
		}
		field[sideWords[i]] = value
	}
	single := func(row *Shape) *Shape {
		x := *row
		x.singleRow = true
		return &x
	}
	other := make(map[string]string, 2*len(l.Fields))
	var by [2]string
	for i, x := range l.Lists() {
		by[i], _ = l.MatchOf(x)
	}
	for _, f := range l.Fields {
		a, b := contract.SideFirst+"."+f.First, contract.SideSecond+"."+f.Second
		// The field the rows are matched by says which row is meant, so its own side is right.
		if f.First != by[0] {
			other[a] = b
		}
		if f.Second != by[1] {
			other[b] = a
		}
	}
	different := pair()
	different[contract.DiffFields] = list(i18n.F("What is different"), &Shape{Fields: field, Pair: true})
	return &Shape{Fields: map[string]*Shape{
		contract.ListOnlyFirst:  list(i18n.F("Only in the first"), single(first)),
		contract.ListOnlySecond: list(i18n.F("Only in the second"), single(second)),
		contract.ListDifferent:  list(i18n.F("Different"), &Shape{Fields: different, otherField: other, Pair: true}),
		contract.ListSame:       list(i18n.F("The same"), &Shape{Fields: pair(), Pair: true}),
		contract.ListCounts: {Label: i18n.F("How many"), Fields: map[string]*Shape{
			contract.SideFirst: number(i18n.F("In the first")), contract.SideSecond: number(i18n.F("In the second")),
			contract.ListOnlyFirst: number(i18n.F("Only in the first")), contract.ListOnlySecond: number(i18n.F("Only in the second")),
			contract.ListDifferent: number(i18n.F("Different")), contract.ListSame: number(i18n.F("The same")), contract.ListApart: number(i18n.F("Set apart")),
		}},
	}}
}
