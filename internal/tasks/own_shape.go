// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
)

// Shape is what is known, before anything is read, of a value one step of an own task gives to
// others: what stands in it, and which action's output each part comes from. A step that works on
// a list keeps where its values come from, so the privacy settings of that place still count.
type Shape struct {
	// Conn is the connection the value comes from, and Path where it stands in what the action
	// gives. Conn is the zero Conn for what incentru says itself, such as a count.
	Conn Conn
	Path string
	// Label names it for people.
	Label i18n.Msg
	// Fields are those of an object, and Items the shape of each thing in a list. Open says there
	// can be more than what is known.
	Fields map[string]*Shape
	Items  *Shape
	Open   bool
	Number bool
	YesNo  bool
	// Fact is set when the value is a fact, which can be not known.
	Fact *Fact
	// Mine says incentru made the value: it says nothing a system holds.
	Mine bool
	// Listed says the value is one of a fixed list the task holds.
	Listed bool
	// SumOf is what a sum adds up: the sum is whoever's those values are.
	SumOf *Shape
	// Looked says it is a whole thing looked up in another list, which may not have had it.
	Looked bool
	// Given is what a column is called of a table whose rows a person gives, by its key and its label:
	// nothing else says what it holds.
	Given string
	// Column is the column of a file the value comes from, when it is hidden from the AI tool. Path is then "".
	Column string
	// Pair says it holds a row of each of two compared lists, in contract.SideFirst and
	// contract.SideSecond.
	Pair bool
	// OneOf are the shapes the value can have, when it is not known which.
	OneOf []*Shape
	// singleRow says it is a row only one list of a comparison has: it has no sides.
	singleRow bool
	// otherField is of a pair of rows that differ: the same field on the other side, for each
	// compared one, such as "second.title" for "first.title".
	otherField map[string]string
}

func mine(label i18n.Msg) *Shape { return &Shape{Mine: true, Label: label} }

// shapeOf is the shape of a part of an action's output with the JSON Schema p.
func shapeOf(c Conn, p map[string]any, path string) *Shape {
	key := path[strings.LastIndex(path, ".")+1:]
	s := &Shape{Conn: c, Path: path, Label: i18n.V(preview.Humanize(key))}
	if label, _ := p[contract.WordTitle].(string); label != "" {
		s.Label = i18n.M(label)
	}
	if input, _ := p[contract.WordFact].(string); input != "" {
		s.Fact = &Fact{Name: key, Label: s.Label, Conn: c.Name, input: input}
	}
	if items, ok := p["items"].(map[string]any); ok {
		s.Items = shapeOf(c, items, path)
		return s
	}
	if hasType(p, "array") {
		s.Items = &Shape{Conn: c, Path: path, Label: s.Label, Open: true}
		return s
	}
	props, _ := p["properties"].(map[string]any)
	more, said := p["additionalProperties"]
	s.Open = len(props) == 0 && (hasType(p, "object") || p["type"] == nil) || said && more != false
	s.Number = hasType(p, "integer") || hasType(p, "number")
	s.YesNo = hasType(p, "boolean")
	for k, v := range props {
		child, _ := v.(map[string]any)
		if s.Fields == nil {
			s.Fields = map[string]*Shape{}
		}
		s.Fields[k] = shapeOf(c, child, strings.TrimPrefix(path+"."+k, "."))
	}
	return s
}

// at is the shape at the path. A list on the way is gone through. It is nil where nothing can be.
func (s *Shape) at(path []string) *Shape {
	for s != nil && len(path) > 0 {
		if s.Items != nil {
			s = s.Items
			continue
		}
		child := s.Fields[path[0]]
		if child == nil {
			if !s.Open {
				return nil
			}
			child = &Shape{Conn: s.Conn, Path: strings.TrimPrefix(s.Path+"."+path[0], "."), Label: i18n.V(preview.Humanize(path[0])), Open: true}
		}
		s, path = child, path[1:]
	}
	return s
}

// At is the shape at the path, written as names with dots between them, or nil.
func (s *Shape) At(path string) *Shape { return s.at(splitPath(path)) }

// Side is which of two compared lists the value at the path comes from, contract.SideFirst or
// contract.SideSecond, or "" when it comes from neither.
func (s *Shape) Side(path string) string {
	for _, k := range splitPath(path) {
		for s != nil && s.Items != nil {
			s = s.Items
		}
		if s == nil {
			return ""
		}
		if s.Pair && (k == contract.SideFirst || k == contract.SideSecond) {
			return k
		}
		s = s.at([]string{k})
	}
	return ""
}

// thing is the shape of each thing in the list at the path, or nil when there is no list. A plain
// value in a list is a thing with one field, contract.PlainThing.
func (s *Shape) thing(path []string) *Shape {
	through := false
	for _, k := range path {
		if s == nil {
			return nil
		}
		for s.Items != nil {
			s, through = s.Items, true
		}
		s = s.at([]string{k})
	}
	if s == nil {
		return nil
	}
	if s.Items == nil && !through && !(s.Open && s.Fields == nil) {
		return nil
	}
	for s.Items != nil {
		s = s.Items
	}
	if s.Fields == nil && !s.Open {
		return &Shape{Conn: s.Conn, Path: s.Path, Label: s.Label, Fields: map[string]*Shape{contract.PlainThing: s}}
	}
	if s.Fields == nil {
		// Nothing says whether these are objects.
		return &Shape{Conn: s.Conn, Path: s.Path, Label: s.Label, Open: true, singleRow: s.singleRow, Fields: map[string]*Shape{contract.PlainThing: s}}
	}
	return s
}

// sideless says what to use in place of the path when it names a side of a row that has none, or nil.
// before is what stands in front of the path where it is written.
func (s *Shape) sideless(path []string, before string) *i18n.Msg {
	if s == nil || !s.singleRow || len(path) < 2 || path[0] != contract.SideFirst && path[0] != contract.SideSecond || s.Fields[path[0]] != nil {
		return nil
	}
	return note(i18n.F("This list holds the row itself. Use %s instead of %s.",
		i18n.V(before+strings.Join(path[1:], ".")), i18n.V(before+strings.Join(path, "."))))
}

// Leaves are the values in it that have no known parts.
func (s *Shape) Leaves() []*Shape {
	if len(s.OneOf) > 0 {
		var out []*Shape
		for _, x := range s.OneOf {
			out = append(out, x.Leaves()...)
		}
		return out
	}
	if s.Items != nil {
		return s.Items.Leaves()
	}
	var out []*Shape
	for _, k := range sortedShape(s.Fields) {
		out = append(out, s.Fields[k].Leaves()...)
	}
	if s.Fields == nil || s.Open {
		out = append(out, s)
	}
	return out
}

// Whole says it is a list or an object, whatever is in it.
func (s *Shape) Whole() bool { return s.Items != nil || s.Fields != nil }

func sortedShape(m map[string]*Shape) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// actionShape is what the one action of a stage with this input gives, or a shape nothing is known
// of.
func actionShape(d Def, input map[string]contract.OwnValue) *Shape {
	a := d.ActionOf()
	if a == nil {
		return &Shape{Open: true}
	}
	c := d.Parts[0].Conn
	if a.OutputSchema == nil {
		return &Shape{Conn: c, Open: true}
	}
	s := shapeOf(c, a.OutputSchema, "")
	s.Label = i18n.M(d.Title)
	s.askFacts(d, input)
	return s
}

// listShape is what a list step gives, from the shape of the things it works on and of those it
// looks in.
func listShape(l contract.OwnList, item, in *Shape) *Shape {
	count := mine(i18n.F("How many"))
	count.Number = true
	field := func(s *Shape, path string) *Shape {
		if x := s.at(splitPath(path)); x != nil {
			return x
		}
		return &Shape{Open: true}
	}
	sums := &Shape{Label: i18n.F("Added up")}
	if len(l.Add) > 0 {
		sums.Fields = map[string]*Shape{}
	}
	for _, f := range l.Add {
		of := field(item, f)
		sum := *of
		sum.SumOf = of
		sum.Number, sum.Items, sum.Fields, sum.Open, sum.Fact = true, nil, nil, false, nil
		sums.Fields[lastOf(f)] = &sum
	}
	group := map[string]*Shape{"count": count}
	if l.By != "" {
		group["key"] = field(item, l.By)
	}
	switch l.Do {
	case contract.ListKeep:
		kept := &Shape{Conn: item.Conn, Path: item.Path, Label: item.Label, Pair: item.Pair}
		for _, f := range l.Names() {
			kept.put(splitPath(f), field(item, f))
		}
		item = kept
	case contract.ListLookup:
		row := *item
		row.Fields = map[string]*Shape{}
		for k, s := range item.Fields {
			row.Fields[k] = s
		}
		if in != nil {
			found := *in
			found.Looked, found.Label = true, i18n.F("What was found")
			if l.As != "" {
				found.Label = i18n.V(preview.Humanize(l.As))
			}
			in = &found
		}
		row.Fields[l.Match()] = in
		item = &row
	case contract.ListGroup:
		group["items"] = &Shape{Items: item, Label: item.Label}
		item = &Shape{Fields: group}
	case contract.ListTotal:
		group["sums"] = sums
		if l.By == "" {
			return &Shape{Fields: group}
		}
		item = &Shape{Fields: group}
	}
	return &Shape{Fields: map[string]*Shape{"items": {Items: item, Label: item.Label}, "count": count}}
}

func lastOf(path string) string { return path[strings.LastIndex(path, ".")+1:] }

// put sets the shape at the path, with the objects on the way.
func (s *Shape) put(path []string, x *Shape) {
	if s.Fields == nil {
		s.Fields = map[string]*Shape{}
	}
	if len(path) == 1 {
		s.Fields[path[0]] = x
		return
	}
	next := s.Fields[path[0]]
	if next == nil || next.Fields == nil {
		next = &Shape{Label: i18n.V(preview.Humanize(path[0]))}
		s.Fields[path[0]] = next
	}
	next.put(path[1:], x)
}

// blockShape is what a block gives: for each thing the thing itself, how it ended, and what each
// of its steps gave.
func blockShape(item *Shape, steps map[string]*Shape) *Shape {
	return &Shape{Items: entryShape(item, steps)}
}

func entryShape(item *Shape, steps map[string]*Shape) *Shape {
	return &Shape{Fields: map[string]*Shape{
		contract.BlockItem:  item,
		contract.BlockEnded: mine(i18n.F("How it ended")),
		contract.BlockSteps: {Fields: steps},
	}}
}

// Thing is the shape of each thing in the list it is, or nil when it is none.
func (s *Shape) Thing() *Shape { return s.thing(nil) }
