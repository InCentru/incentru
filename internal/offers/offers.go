// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package offers makes the file somebody gives to everybody from an action they added or a task of
// their own, and checks such a file. An offer is one file for the public repository of the
// integrations. Nothing here sends it: the person does, in their browser.
//
// Two things keep a person's own details out of an offer. Clean texts: every text is shown to the
// person with the details found in it already taken out. And the last look: the finished file is
// read again as a whole, and one with a detail left in it is not given out.
package offers

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
)

const (
	// Format is the version of an action's file.
	Format = 1
	// MaxFile is the most bytes of an offer.
	MaxFile = 64 << 10
	// maxActions is the most actions of one file: the one offered and those it names.
	maxActions = 5
)

// File is the file an action is offered in: integrations/<integration>/offers/<key>.json in the
// repository. The keys of the actions are without contract.OwnPrefix.
type File struct {
	Offer       int    `json:"offer"`
	Integration string `json:"integration"`
	// MadeWith is the version of the integration the action was made beside.
	MadeWith string `json:"made_with"`
	// Actions are the one offered, and those of the person's own that take it back or show its
	// change before it runs.
	Actions map[string]json.RawMessage `json:"actions"`
	// Tests are by the key of the action. An action without one needs a test written by hand.
	Tests map[string]connector.Sketch `json:"tests"`
}

// Text is a text of the offer the person can word otherwise.
type Text struct {
	// Path says which text it is, for the person's own wording of it.
	Path  string
	Label i18n.Msg
	// Of is the title of the action the text is of, when the offer has several.
	Of string
	// Value is the text as it goes into the file, with a mark in the place of each detail.
	Value string
	// Most is the most characters.
	Most int
	// Problems say what has to change before the offer can leave, and Look what to look at.
	Problems []i18n.Msg
	Look     []string
}

// Value is a fixed value in the offer that only the person can tell about.
type Value struct {
	Path, Value string
	// Look says it is also the name of somebody or something here.
	Look bool
}

// Offer is what would leave the computer.
type Offer struct {
	// Path is where the file goes in the repository, and Title what is offered.
	Path, Title string
	Texts       []Text
	Values      []Value
	// LeftOut are the places of suggested values that held a detail and are not in the file.
	LeftOut []string
	// Tests are the keys of the actions with a test in the file, and Untested of those without.
	Tests, Untested []string
	// Problems are what keeps the offer from leaving that no other wording of a text helps.
	Problems []i18n.Msg
	// File is the finished file, or nil while anything keeps it from leaving.
	File []byte
}

// Ready says the offer can leave.
func (o *Offer) Ready() bool { return o.File != nil }

func (o *Offer) problem(m i18n.Msg) {
	same := func(x i18n.Msg) bool { return x.English() == m.English() }
	if !slices.ContainsFunc(o.Problems, same) {
		o.Problems = append(o.Problems, m)
	}
}

// texts puts the person's wording said, by path, in the texts of tree, the part of the file under
// at, and lists them. of is Text.Of.
func (o *Offer) texts(f *Finder, tree *node, at []string, of string, placeOf func([]string) place, said map[string]string) {
	tree.walk(nil, func(path []string, n *node) {
		if n.kind != '"' || placeOf(path) != placeText {
			return
		}
		t := Text{Path: strings.Join(append(slices.Clone(at), path...), "."), Label: label(path), Of: of}
		if own, ok := said[t.Path]; ok {
			n.text = strings.Join(strings.Fields(own), " ")
		} else {
			n.text = f.Clean(n.text)
		}
		var words int
		t.Value = n.text
		t.Most, words = longest(path)
		for _, d := range f.find(n.text, asWords) {
			switch {
			case d.Look:
				t.Look = append(t.Look, d.Text)
			case d.Kind == KindStandIn:
				t.Problems = append(t.Problems, i18n.F("Write it without %s.", i18n.V(d.Text)))
			default:
				t.Problems = append(t.Problems, i18n.F("Take out “%s”: it is %s.", i18n.V(d.Text), d.Kind.words()))
			}
		}
		switch {
		case strings.TrimSpace(n.text) == "" && needed(path):
			t.Problems = append(t.Problems, i18n.F("Write something here."))
		case utf8.RuneCountInString(n.text) > t.Most:
			t.Problems = append(t.Problems, i18n.P(t.Most, "At most %d character.", "At most %d characters."))
		case words > 0 && len(strings.Fields(n.text)) > words:
			t.Problems = append(t.Problems, i18n.P(words, "At most %d word.", "At most %d words."))
		case strings.ContainsFunc(n.text, unicode.IsControl):
			t.Problems = append(t.Problems, i18n.F("Write it on one line."))
		}
		o.Texts = append(o.Texts, t)
	})
}

// needed says the text at path cannot be empty.
func needed(path []string) bool {
	return path[0] != "undo_note" && path[0] != "output_schema" && !(path[0] == "description" && len(path) > 1)
}

// finish looks at the finished file as a whole and keeps it when nothing is left to change.
func (o *Offer) finish(f *Finder, tree *node, placeOf func([]string) place, check func(raw []byte) []Problem) {
	details, fixed := f.scan(tree, placeOf)
	for _, d := range details {
		if d.Look || d.place == placeText && !d.field {
			continue // shown with the text
		}
		o.problem(i18n.F("%s holds “%s”: it is %s. Change that first.", i18n.V(strings.Join(d.path, ".")), i18n.V(d.Text), d.Kind.words()))
	}
	for _, v := range fixed {
		if len(v.path) > 0 && v.path[0] == "tests" { // invented, or a value of the action
			continue
		}
		x := Value{Path: strings.Join(v.path, "."), Value: v.text}
		x.Look = slices.ContainsFunc(f.find(v.text, asValue), func(d Detail) bool { return d.Look && d.Kind == KindPerson })
		if !slices.Contains(o.Values, x) {
			o.Values = append(o.Values, x)
		}
	}
	for _, d := range details {
		// A name that stands where no value is listed, such as in a field's name.
		if !d.Look || d.Kind != KindPerson || d.place == placeText && !d.field || d.path[0] == "tests" {
			continue
		}
		at := strings.Join(d.path, ".")
		if !slices.ContainsFunc(o.Values, func(v Value) bool { return v.Path == at && strings.Contains(v.Value, d.Text) }) {
			o.Values = append(o.Values, Value{Path: at, Value: d.Text, Look: true})
		}
	}
	if len(o.Problems) > 0 || slices.ContainsFunc(o.Texts, func(t Text) bool { return len(t.Problems) > 0 }) {
		return
	}
	raw := append(tree.raw(), '\n')
	for _, p := range check(raw) {
		o.problem(i18n.V(p.String()))
	}
	if len(o.Problems) == 0 {
		o.File = raw
	}
}

// Problem is what is wrong with an offer's file.
type Problem struct {
	Path string
	Text string
}

func (p Problem) String() string {
	if p.Path == "" {
		return p.Text
	}
	return p.Path + ": " + p.Text
}

// Modules gives the module of an integration, or nil when it is not one everybody has.
type Modules func(key string) *contract.Module

// Check says what is wrong with the file raw offered at path in the repository, from the file and
// the integrations alone: nothing of a person's computer is known. An empty path leaves out what
// the path says.
func Check(path string, raw []byte, modules Modules) []Problem {
	if len(raw) > MaxFile {
		return []Problem{{Text: fmt.Sprintf("the file has more than %d KiB", MaxFile>>10)}}
	}
	tree, err := parseTree(raw)
	if err != nil {
		return []Problem{{Text: "the file does not read as JSON: " + err.Error()}}
	}
	if tree.get("offer") != nil {
		return checkAction(path, tree, raw, modules)
	}
	return checkTask(path, tree, raw, modules)
}

// checkDetails is what is left in the tree that must not be there.
func checkDetails(tree *node, placeOf func([]string) place, modules ...*contract.Module) []Problem {
	var files [][]byte
	for _, m := range modules {
		files = append(files, m.Official().Raw())
	}
	details, _ := NewFinder(nil, nil, files...).scan(tree, placeOf)
	var out []Problem
	for _, d := range details {
		if d.Look {
			continue
		}
		p := Problem{Path: strings.Join(d.path, "."), Text: fmt.Sprintf("holds %q, which is %s", d.Text, d.Kind.words().English())}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b Problem) int { return cmp.Compare(a.Path, b.Path) })
	return out
}
