// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// finder looks up the person or the thing that a cell names, among what incentru knows of the
// systems the input picks from. Only an exact name, address, login or number counts, in any case
// and with or without accents: a change must never reach something that is only similar.
type finder struct {
	in    contract.TaskInput
	conns []Conn
	// known are the systems incentru has a list of.
	known []string
	by    map[string][]found
	// number says that a number the list does not have goes on as it is written, for the check to
	// look up: the thing can be newer than the list.
	number bool
	// field is the value of the thing that the action is sent (pickField), "" for a task's input.
	field string
	// mixed says the steps of a task of one's own are sent different values of the thing, so that a
	// number in the file can mean either.
	mixed bool
	// refs says that a thing is also found by the number or tag its system calls it by.
	refs bool
	// holder is the label of the input that holds what the things are inside, "" when there is none.
	// place is what that input is sent in the row being read, "" when it is empty, and placeName
	// what a person calls it.
	holder    string
	place     string
	placeName string
}

// found is one thing a text names.
type found struct {
	key   string // what tells it apart
	text  string // the name, address, login or number it was found by, as the system writes it
	value map[string]any
	// within is what the thing is inside, and byRef says it was found by its number or short name,
	// which another thing can have in another place.
	within string
	byRef  bool
}

// names says how the texts of a column are looked up.
type names int

const (
	byAny   names = iota // by name, number, address or login
	byFact               // by one key fact, such as the SKU
	byTitle              // by name only
)

// codeColumn is a column name that holds a code of the organisation's or the maker's own.
var codeColumn = regexp.MustCompile(`\b(sku|code|cod|codes|ean|gtin|upc|isbn|mpn|barcode|bar code|serial|serie|asset tag|tag|part number|part no|inventory number|numar de inventar|badge|marca)\b`)

func isCode(column string) bool { return codeColumn.MatchString(FoldColumn(column)) }

// systemsFor are the task's connections that input in picks from.
func systemsFor(d Def, in contract.TaskInput) []Conn {
	only := d.PicksFrom(in.Key)
	var out []Conn
	for _, p := range d.Parts {
		if (only == "" || p.Conn.Name == only) && !slices.ContainsFunc(out, func(c Conn) bool { return c.ID == p.Conn.ID }) {
			out = append(out, p.Conn)
		}
	}
	return out
}

func kindsOf(in contract.TaskInput) []string {
	if len(in.Kinds) > 0 {
		return in.Kinds
	}
	return []string{in.Type}
}

// factLabel is the label of the key fact of the input's things that the column is named after, as
// their systems write it, or "".
func factLabel(d Def, in contract.TaskInput, s *index.Searcher, column string) string {
	want := FoldColumn(column)
	label := ""
	look := func(facts []index.Fact) bool {
		for _, f := range facts {
			if FoldColumn(f.Label) == want {
				label = f.Label
			}
		}
		return label != ""
	}
	for _, c := range systemsFor(d, in) {
		snap := snapOf(s, c)
		if snap == nil {
			continue
		}
		switch {
		case in.Type == index.KindPerson:
			for i := range snap.Accounts {
				if look(snap.Accounts[i].Facts) {
					return label
				}
			}
		default:
			kinds := kindsOf(in)
			for i := range snap.Records {
				if slices.Contains(kinds, snap.Records[i].Kind) && look(snap.Records[i].Facts) {
					return label
				}
			}
			if slices.Contains(kinds, index.KindGroup) {
				for i := range snap.Groups {
					if look(snap.Groups[i].Facts) {
						return label
					}
				}
			}
		}
	}
	return ""
}

// newFinder makes the finder of input in for the column. A column that holds a code is looked up
// by that code only, never by number: code 1042 can be the number of another product. The message
// is why nothing in the column can be looked up.
func newFinder(d Def, in contract.TaskInput, s *index.Searcher, column string, cells []listCell) (*finder, *i18n.Msg) {
	f := &finder{in: in, conns: systemsFor(d, in), field: in.Field, mixed: d.Own != nil && in.Field == ""}
	if d.Action {
		p := actionOf(d.Parts[0]).InputProperty(in.Key)
		f.number = hasType(p, "integer") || hasType(p, "number")
	}
	if holder, ok := inputBy(d.Inputs, in.Within); ok {
		f.holder = holder.Label
	}
	how, label := byAny, factLabel(d, in, s, column)
	switch {
	case label != "":
		how = byFact
	case isCode(column):
		how = byTitle
	}
	if how != byAny {
		f.number = false
	}
	f.fill(s, how, label)
	if how == byTitle && !slices.ContainsFunc(cells, func(c listCell) bool { return len(f.by[foldText(c.full())]) > 0 }) {
		m := i18n.F("incentru doesn't know the %s of what is in %s. Use a column with the name or the number instead.",
			i18n.V(column), i18n.V(f.systems()))
		return nil, &m
	}
	if len(f.known) == 0 && !f.number {
		m := i18n.F("incentru has no list of what is in %s yet, so it cannot look up what the column %s says.",
			i18n.V(f.systems()), i18n.V(column))
		return nil, &m
	}
	return f, nil
}

func (f *finder) systems() string {
	var out []string
	for _, c := range f.conns {
		out = append(out, c.Name)
	}
	return strings.Join(out, ", ")
}

func (f *finder) add(text string, x found) {
	k := foldText(text)
	if k == "" || slices.ContainsFunc(f.by[k], func(y found) bool { return y.key == x.key }) {
		return
	}
	x.text = strings.TrimSpace(text)
	f.by[k] = append(f.by[k], x)
}

func (f *finder) fill(s *index.Searcher, how names, label string) {
	f.by = map[string][]found{}
	if s == nil {
		return
	}
	for _, c := range f.conns {
		if snapOf(s, c) != nil {
			f.known = append(f.known, c.Name)
		}
	}
	if f.in.Type == index.KindPerson {
		f.people(s, how, label)
		return
	}
	kinds := kindsOf(f.in)
	for _, c := range f.conns {
		snap := snapOf(s, c)
		if snap == nil {
			continue
		}
		thing := func(kind, entry, id, title, ref, within string, facts []index.Fact, more ...string) {
			if byName(f.field) && f.in.List != "" && snap.EntryLabel(kind, entry) != f.in.List {
				return
			}
			x := found{key: strings.Join([]string{c.ID, kind, entry, id}, "/"), within: within,
				value: map[string]any{"id": id, "system": c.Name, "kind": kind, "title": cmp.Or(title, id)}}
			switch how {
			case byFact:
				f.add(index.FactValue(facts, label), x)
			case byTitle:
				f.add(title, x)
			default:
				switch {
				case f.mixed:
				case byName(f.field):
					y := x
					y.byRef = true
					f.add(ref, y) // 12 in the file is number 12, not the thing whose id is 12
				default:
					f.add(id, x)
					if f.refs {
						f.add(ref, x)
					}
				}
				for _, t := range append([]string{title}, more...) {
					y := x
					y.byRef = f.field == contract.FieldRef && onlyDigits.MatchString(t) // it can be meant as a number
					f.add(t, y)
				}
			}
		}
		for i := range snap.Records {
			if r := &snap.Records[i]; slices.Contains(kinds, r.Kind) {
				thing(r.Kind, r.Entry, r.ID, r.Title, r.Ref, r.Within, r.Facts)
			}
		}
		if slices.Contains(kinds, index.KindGroup) {
			for i := range snap.Groups {
				g := &snap.Groups[i]
				thing(index.KindGroup, "", g.ID, g.Name, g.Ref, g.Within, g.Facts, g.Email)
			}
		}
	}
}

// people fills in the people: by name or address from any system, as a person is the same in all
// of them, and by number, login or key fact only from the systems the input picks from, where
// account 5 can be someone else than in another system.
func (f *finder) people(s *index.Searcher, how names, label string) {
	for _, p := range s.People.List {
		var here []index.Ref
		for _, r := range p.Accounts {
			if slices.ContainsFunc(f.conns, func(c Conn) bool { return r.Snap.Conn == c.ID || r.Snap.ConnName == c.Name }) {
				here = append(here, r)
			}
		}
		if how == byAny {
			for _, r := range p.Accounts {
				for _, email := range r.Account.AllEmails() {
					f.person(email, p, here, func(a *index.Account) bool { return slices.Contains(a.AllEmails(), email) })
				}
			}
			for _, r := range here {
				f.person(r.Account.ID, p, here, func(a *index.Account) bool { return a == r.Account })
				f.person(r.Account.Login, p, here, func(a *index.Account) bool { return strings.EqualFold(a.Login, r.Account.Login) })
			}
		}
		if how == byFact {
			for _, r := range here {
				value := index.FactValue(r.Account.Facts, label)
				f.person(value, p, here, func(a *index.Account) bool { return index.FactValue(a.Facts, label) == value })
			}
			continue
		}
		f.person(p.Name, p, here, nil)
		for _, r := range p.Accounts {
			f.person(r.Account.Name, p, here, nil)
		}
	}
}

// person adds p by text. here are their accounts in the systems the input picks from, and is says
// which of them the text names, or is nil for a name, which says nothing about that. Where p has
// several accounts in one system and the text does not name one, each is added apart, so that the
// text is taken as unclear.
func (f *finder) person(text string, p *index.Person, here []index.Ref, is func(*index.Account) bool) {
	value := func(accounts ...any) map[string]any {
		v := map[string]any{"person": p.ID, "title": cmp.Or(p.Name, p.Email)}
		if len(accounts) > 0 {
			v["accounts"] = accounts
		}
		return v
	}
	key := p.ID
	var meant []any
	for i, r := range here {
		if slices.ContainsFunc(here[:i], func(x index.Ref) bool { return x.Snap == r.Snap }) {
			continue // this system is done
		}
		var all, named []index.Ref
		for _, x := range here {
			if x.Snap == r.Snap {
				all = append(all, x)
				if is != nil && is(x.Account) {
					named = append(named, x)
				}
			}
		}
		if len(all) == 1 {
			continue
		}
		if len(named) == 0 {
			named = all
		}
		if len(named) > 1 {
			for _, x := range named {
				f.add(text, found{key: x.Key(), value: value(x.Key())})
			}
			return
		}
		meant = append(meant, named[0].Key())
		key += "|" + named[0].Key()
	}
	f.add(text, found{key: key, value: value(meant...)})
}

var onlyDigits = regexp.MustCompile(`^\d{1,18}$`)

// written is the one of list that is written exactly as text, accents and capitals included, or
// list when that is not one alone.
func written(list []found, text string) []found {
	if len(list) > 1 {
		exact := slices.DeleteFunc(slices.Clone(list), func(x found) bool { return x.text != strings.TrimSpace(text) })
		if len(exact) == 1 {
			return exact
		}
	}
	return list
}

// one is the picked form of what text names, or why there is none.
func (f *finder) one(text string) (value any, typed string, why *i18n.Msg) {
	list, where := f.by[foldText(text)], f.systems()
	switch {
	case f.place != "":
		where = cmp.Or(f.placeName, f.place)
		list = slices.DeleteFunc(slices.Clone(list), func(x found) bool { return !strings.EqualFold(x.within, f.place) })
	case f.holder != "" && (len(list) > 1 || len(list) == 1 && list[0].byRef || len(list) == 0 && f.number && onlyDigits.MatchString(text)):
		return nil, "", bad("%s can be in more than one place: fill in %s too.", i18n.V(text), i18n.M(f.holder))
	}
	list = written(list, text)
	switch {
	case len(list) == 1:
		return list[0].value, "", nil
	case len(list) > 1 && f.in.Type == index.KindPerson:
		return nil, "", bad("%s fits %s. Write the email address or the login of the one you mean.", i18n.V(text),
			i18n.P(len(list), "%d account", "%d accounts"))
	case len(list) > 1:
		return nil, "", bad("%s fits %s in %s. Write the number of the one you mean.", i18n.V(text),
			i18n.P(len(list), "%d thing", "%d things"), i18n.V(where))
	case f.number && onlyDigits.MatchString(text):
		return text, text, nil
	case f.in.Type == index.KindPerson:
		return nil, "", bad("%s has no account in %s.", i18n.V(text), i18n.V(f.systems()))
	}
	return nil, "", bad("%s is not in %s.", i18n.V(text), i18n.V(where))
}

// titleOf is what a person calls a picked or typed value.
func titleOf(v any) string {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range []string{"title", "id", "person"} {
			if s, _ := x[k].(string); s != "" {
				return s
			}
		}
	case []any:
		var out []string
		for _, y := range x {
			out = append(out, titleOf(y))
		}
		return strings.Join(out, ", ")
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}
