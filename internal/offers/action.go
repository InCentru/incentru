// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package offers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
)

// Added is an action somebody added, as it is kept on their computer.
type Added struct {
	Raw    []byte
	Action *contract.Action
	// Run is what a run of it was made of, or nil when it has not run as it is now.
	Run *connector.RunForm
}

// ActionPath is where the action key of an integration goes in the repository.
func ActionPath(integration, key string) string {
	return "integrations/" + integration + "/offers/" + key + ".json"
}

// Action offers the action key of module m. added are the actions the person added beside m, by
// key without contract.OwnPrefix, and said their wording of the texts, by Text.Path.
func Action(f *Finder, m *contract.Module, key string, added map[string]Added, said map[string]string, modules Modules) (*Offer, error) {
	m = m.Official()
	main, ok := added[key]
	if !ok {
		return nil, fmt.Errorf("no action %s was added", key)
	}
	o := &Offer{Path: ActionPath(m.Key, key)}
	keys, err := together(key, added)
	if err != nil {
		return nil, err
	}
	if same := connector.Same(m, key, main.Action); same != "" {
		title := same
		if a := m.Actions[same]; a.Title != "" {
			title = a.Title
		}
		o.problem(i18n.F("%s can do this itself now: “%s”.", i18n.V(m.Name), i18n.V(title)))
	}
	if main.Run == nil {
		o.problem(i18n.F("Run it once, then offer it: its test is made from what a run looked like, without the values."))
	}
	actions, tests := object(), object()
	for _, k := range keys {
		tree, err := parseTree(added[k].Raw)
		if err != nil {
			return nil, err
		}
		plainKeys(tree)
		at, of := []string{"actions", k}, ""
		if k != key {
			of = added[k].Action.Title
		}
		o.dropSamples(f, tree, at)
		withTitles(tree)
		o.texts(f, tree, at, of, actionPlace, said)
		if t := tree.get("title"); k == key && t != nil {
			o.Title = t.text
		}
		actions.set(k, tree)
		sketch := sketchOf(f, m, added[k])
		if sketch == nil {
			o.Untested = append(o.Untested, k)
			continue
		}
		o.Tests = append(o.Tests, k)
		tests.set(k, sketch)
	}
	file := object("offer", &node{kind: '0', text: fmt.Sprint(Format)}, "integration", textNode(m.Key),
		"made_with", textNode(m.Version), "actions", actions, "tests", tests)
	o.finish(f, file, filePlace, func(raw []byte) []Problem { return Check(o.Path, raw, modules) })
	return o, nil
}

// together is key and the added actions it needs: those that take it back or show its change.
func together(key string, added map[string]Added) ([]string, error) {
	keys := []string{key}
	for i := 0; i < len(keys); i++ {
		a := added[keys[i]].Action
		names := []string{a.Undo.Action}
		if a.Preview != nil {
			names = append(names, a.Preview.Read)
		}
		for _, n := range names {
			k, own := strings.CutPrefix(n, contract.OwnPrefix)
			if !own || slices.Contains(keys, k) {
				continue
			}
			if _, ok := added[k]; !ok {
				return nil, fmt.Errorf("the action %s names %s, which is not here", keys[i], n)
			}
			keys = append(keys, k)
		}
	}
	return keys, nil
}

// plainKeys takes contract.OwnPrefix off the actions the action names.
func plainKeys(action *node) {
	for _, at := range [][]string{{"undo", "action"}, {"preview", "read"}} {
		if n := action.get(at...); n != nil && n.kind == '"' {
			n.text = strings.TrimPrefix(n.text, contract.OwnPrefix)
		}
	}
}

// dropSamples leaves out the suggested values of the inputs that hold a detail: a form works
// without them.
func (o *Offer) dropSamples(f *Finder, action *node, at []string) {
	action.walk(nil, func(path []string, n *node) {
		if n.kind != '{' {
			return
		}
		for _, k := range []string{"default", "examples"} {
			in := append(slices.Clone(path), k)
			v := n.get(k)
			if v == nil || actionPlace(in) != placeSample {
				continue
			}
			details, _ := f.scan(v, func([]string) place { return placeSample })
			if len(details) > 0 {
				o.LeftOut = append(o.LeftOut, strings.Join(append(slices.Clone(at), in...), "."))
				n.drop(k)
			}
		}
	})
}

// withTitles gives each input without a title one made from its name, which the person is shown.
func withTitles(action *node) {
	props := action.get("input_schema", "properties")
	if props == nil {
		return
	}
	for i, p := range props.kids {
		if t := p.get(contract.WordTitle); p.kind != '{' || t != nil && t.kind == '"' && t.text != "" {
			continue
		}
		words := strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(props.keys[i]))
		if len(words) > maxInputWords {
			words = words[:maxInputWords]
		}
		title := strings.Join(words, " ")
		if title != "" {
			title = strings.ToUpper(title[:1]) + title[1:]
		}
		p.setFirst(contract.WordTitle, textNode(title))
	}
}

// sketchOf is a test of the action, or nil when none can be made.
func sketchOf(f *Finder, m *contract.Module, a Added) *node {
	if a.Run == nil {
		return nil
	}
	known := func(s string) bool {
		return slices.ContainsFunc(f.find(s, asValue), func(d Detail) bool { return d.Kind == KindPerson })
	}
	s, err := connector.NewSketch(m, a.Action, *a.Run, known)
	if err != nil {
		return nil
	}
	tree, err := treeOf(s)
	if err != nil {
		return nil
	}
	return tree
}

// Read reads the file of an action.
func Read(raw []byte) (*File, error) {
	var file File
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, err
	}
	if file.Offer != Format {
		return nil, fmt.Errorf("offer is %d: this incentru reads %d", file.Offer, Format)
	}
	return &file, nil
}

// Added are the file's actions as they stand beside their integration on a computer: with
// contract.OwnPrefix in front of the ones that name each other.
func (file *File) Added() (map[string]*contract.Action, error) {
	out := map[string]*contract.Action{}
	for _, k := range slices.Sorted(maps.Keys(file.Actions)) {
		a, err := contract.ParseAction(file.Actions[k])
		if err != nil {
			return nil, fmt.Errorf("actions.%s: %w", k, err)
		}
		if _, ours := file.Actions[a.Undo.Action]; ours {
			a.Undo.Action = contract.OwnPrefix + a.Undo.Action
		}
		if a.Preview != nil {
			if _, ours := file.Actions[a.Preview.Read]; ours {
				p := *a.Preview
				p.Read = contract.OwnPrefix + p.Read
				a.Preview = &p
			}
		}
		out[contract.OwnPrefix+k] = a
	}
	return out, nil
}

// checkAction is Check for an action's file.
func checkAction(path string, tree *node, raw []byte, modules Modules) []Problem {
	one := func(err error) []Problem { return []Problem{{Text: err.Error()}} }
	file, err := Read(raw)
	if err != nil {
		return one(err)
	}
	m := modules(file.Integration)
	switch {
	case m == nil:
		return one(fmt.Errorf("there is no integration %q", file.Integration))
	case file.MadeWith == "":
		return one(errors.New("made_with is empty: it is the version of the integration the action was made beside"))
	case len(file.Actions) == 0 || len(file.Actions) > maxActions:
		return one(fmt.Errorf("the file has %d actions: one, and up to %d it needs", len(file.Actions), maxActions-1))
	}
	m = m.Official()
	added, err := file.Added()
	if err != nil {
		return one(err)
	}
	var out []Problem
	fault := func(where, format string, args ...any) {
		out = append(out, Problem{where, fmt.Sprintf(format, args...)})
	}

	if path != "" {
		key := strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".json")
		if path != ActionPath(file.Integration, key) {
			fault("", "the file belongs at %s", ActionPath(file.Integration, key))
		}
		if _, ok := file.Actions[key]; !ok {
			fault("actions", "the file is named %s and has no such action", key)
		} else {
			kept := map[string]Added{}
			for k, a := range added {
				kept[strings.TrimPrefix(k, contract.OwnPrefix)] = Added{Action: a}
			}
			if keys, err := together(key, kept); err != nil {
				fault("actions", "%v", err)
			} else if len(keys) != len(kept) {
				fault("actions", "the file has an action that %s does not need", key)
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(file.Actions)) {
		at, a := "actions."+k, added[contract.OwnPrefix+k]
		if same := connector.Same(m, k, a); same != "" {
			fault(at, "%s has it already: %s", m.Name, same)
		}
		for _, p := range connector.CheckAction(m, k, a, added) {
			if p.Severity == "error" {
				fault(at, "%s", p)
			}
		}
		for _, in := range a.InputKeys() {
			title, _ := a.InputProperty(in)[contract.WordTitle].(string)
			if n := len(strings.Fields(title)); n == 0 || n > maxInputWords || len([]rune(title)) > maxInputTitle {
				fault(at+".input_schema.properties."+in, "give it a title of 1 to %d words and at most %d characters", maxInputWords, maxInputTitle)
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(file.Tests)) {
		a, ok := added[contract.OwnPrefix+k]
		if !ok {
			fault("tests."+k, "there is no such action in the file")
			continue
		}
		s := file.Tests[k]
		if err := s.Holds(m, a); err != nil {
			fault("tests."+k, "the test does not hold: %v", err)
		}
	}
	return append(out, checkDetails(tree, filePlace, m)...)
}
