// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/preview"
)

// An input's expression that is one value, on its own or inside a conversion, tells what the
// value is of.
var (
	converted = regexp.MustCompile(`^(?:int|text|string|double)\((.+)\)$`)
	fromInput = regexp.MustCompile(`^input\.([A-Za-z0-9_]+)\.([A-Za-z0-9_]+)$`)
	fromItem  = regexp.MustCompile(`^item(?:\.([A-Za-z0-9_]+))?$`)
	fromStep  = regexp.MustCompile(`^steps\.([A-Za-z0-9_]+)\.out\.([A-Za-z0-9_.]+)$`)
	// itself matches the fields of a picked person or thing that tell which one it is.
	itself = regexp.MustCompile(`^(id|login|email|send)$`)
	// tellsApart matches the fields that tell which one something is.
	tellsApart = regexp.MustCompile(`(?i)(^|_|\.)(id|dn|key|tag|ref|number|login|email|username|slug|sys_id|primaryEmail)$`)
)

// source is expr without the conversion around it.
func source(expr string) string {
	expr = strings.TrimSpace(expr)
	if m := converted.FindStringSubmatch(expr); m != nil {
		return strings.TrimSpace(m[1])
	}
	return expr
}

// namesFor are what a person calls the things the inputs of a step's item hold by an id, by
// input. An input whose thing is not known for certain is left out. in is the item's input;
// an input that is only known when the step runs may be missing from it.
func (e *Engine) namesFor(ctx context.Context, p *Plan, s *System, cs contract.Step, item any, in map[string]any) map[string]string {
	searcher := e.searcher(ctx)
	snap := snapOf(searcher, s.conn)
	action := s.action(cs.Action)
	if action == nil {
		action = &contract.Action{}
	}
	out := map[string]string{}
	for k, expr := range cs.Input {
		id := preview.Text(in[k])
		name := ""
		expr = source(expr)
		if m := fromInput.FindStringSubmatch(expr); m != nil && itself.MatchString(m[2]) {
			name = s.boundName(m[1])
		} else if m := fromItem.FindStringSubmatch(expr); m != nil && (m[1] == "" || tellsApart.MatchString(m[1])) {
			name = nameOfItem(item, snap)
		} else if m := fromStep.FindStringSubmatch(expr); m != nil && tellsApart.MatchString(m[2]) && p.Person != nil && s.findsNew(m[1]) {
			name = p.Person.name()
		}
		if name == "" || name == id {
			name = nameIn(snap, s.conn.Module(), k, action.InputProperty(k), in[k])
		}
		if name != "" {
			out[k] = name
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// boundName is the name of the person or thing the system's input k is, or "".
func (s *System) boundName(k string) string {
	b, _ := s.Bound[k].(map[string]any)
	for _, f := range []string{"name", "title"} {
		if n, _ := b[f].(string); n != "" {
			return n
		}
	}
	return ""
}

// findsNew says step key gives the new person: it makes something, or looks for their login or
// address.
func (s *System) findsNew(key string) bool {
	cs, ok := specOf(s.Spec.Steps, key)
	if !ok {
		return false
	}
	if !s.readOnly(cs.Action) {
		return true
	}
	for _, expr := range cs.Input {
		if x := source(expr); x == "input.email" || x == "input.login" {
			return true
		}
	}
	return false
}

func (n *NewPerson) name() string {
	return strings.TrimSpace(n.FirstName + " " + n.LastName)
}

// madeWho is the new person's name when the step makes their account, or "".
func (p *Plan) madeWho(cs contract.Step) string {
	if p.Person == nil {
		return ""
	}
	for _, expr := range cs.Input {
		if x := source(expr); x == "input.first_name" || x == "input.last_name" || strings.Contains(x, "input.first_name") {
			return p.Person.name()
		}
	}
	return ""
}

// nameOfItem is what a person calls an item of a step's each, or "" when only its id is known.
func nameOfItem(x any, snap *index.Snapshot) string {
	if m, ok := x.(map[string]any); ok {
		for _, k := range []string{"name", "title", "label", "display_name", "subject"} {
			if s, _ := m[k].(string); s != "" {
				return s
			}
		}
		x = m["id"]
	}
	id := preview.Text(x)
	if snap == nil || id == "" {
		return ""
	}
	for _, g := range snap.Groups {
		if g.ID == id && g.Name != "" {
			return g.Name
		}
	}
	return ""
}

// minLoneID is how long an id must be to be looked up without knowing what kind of thing it is.
const minLoneID = 12

// nameIn is the name in snap of what value v of m's input key, with property p, holds, or "". An
// input that does not say what kind of thing it takes is looked up by what the module's index
// reads as a thing's Ref when both have the same name, such as a device's asset_tag. Otherwise it
// is only looked up by an id too long and mixed to be anything else: order 5 is not a quantity
// of 5.
func nameIn(snap *index.Snapshot, m *contract.Module, key string, p map[string]any, v any) string {
	if snap == nil {
		return ""
	}
	if len(contract.PropertyKinds(p)) > 0 {
		return namesIn(snap)(p, v)
	}
	id, _ := v.(string)
	if id == "" {
		return ""
	}
	if name := nameByRef(snap, m, key, id); name != "" {
		return name
	}
	if len(id) < minLoneID || !strings.ContainsFunc(id, unicode.IsLetter) {
		return ""
	}
	var names []string
	for _, a := range snap.Accounts {
		if a.ID == id {
			names = append(names, cmp.Or(a.Name, a.Email, a.Login))
		}
	}
	for _, g := range snap.Groups {
		if g.ID == id {
			names = append(names, g.Name)
		}
	}
	for _, r := range snap.Records {
		if r.ID == id {
			names = append(names, r.Title)
		}
	}
	if name := onlyOne(names); name != id {
		return name
	}
	return ""
}

// nameByRef is the name of the one thing in snap whose Ref is ref, among the kinds whose Ref m's
// index reads from the field called key, or "". It is ref itself for a thing without a name of
// its own. A Ref that is only unique within something else, such as an issue's number in its
// repository, does not tell which thing it is.
func nameByRef(snap *index.Snapshot, m *contract.Module, key, ref string) string {
	if m == nil || m.Index == nil {
		return ""
	}
	var names []string
	for _, k := range m.Index.Kinds {
		if source(k.Fields["ref"]) != "row."+key || k.Fields["within"] != "" {
			continue
		}
		if k.Kind == index.KindGroup {
			for _, g := range snap.Groups {
				if g.Ref == ref {
					names = append(names, g.Name)
				}
			}
			continue
		}
		for _, r := range snap.Records {
			if r.Ref == ref && r.Kind == k.Kind && snap.EntryLabel(r.Kind, r.Entry) == k.Label {
				names = append(names, r.Title)
			}
		}
	}
	return onlyOne(names)
}

// onlyOne is the name all of names are, or "" when they differ or there are none.
func onlyOne(names []string) string {
	if names = slices.Compact(names); len(names) == 1 {
		return names[0]
	}
	return ""
}

// NamesOf are the names in the index of what the inputs of an action hold by an id, by input.
func NamesOf(s *index.Searcher, c Conn, action string, in map[string]any) map[string]string {
	snap := snapOf(s, c)
	a := &contract.Action{}
	if m := c.Module(); m != nil && m.Actions[action] != nil {
		a = m.Actions[action]
	}
	out := map[string]string{}
	for k, v := range in {
		if n := nameIn(snap, c.Module(), k, a.InputProperty(k), v); n != "" {
			out[k] = n
		}
	}
	return out
}

// undoNames are the names of what the undo of item it sends: those its own inputs had, and of
// what it made.
func (e *Engine) undoNames(ctx context.Context, p *Plan, s *System, cs contract.Step, it *Item, in map[string]any) map[string]string {
	a := s.action(it.UndoAction)
	if a == nil {
		a = &contract.Action{}
	}
	made := cmp.Or(p.madeWho(cs), madeName(it))
	out := NamesOf(e.searcher(ctx), s.conn, it.UndoAction, in)
	for k, v := range in {
		id := preview.Text(v)
		if id == "" {
			continue
		}
		// Prefer the current name on this system over one saved with the run.
		if out[k] != "" {
			continue
		}
		if n := it.Names[k]; n != "" && preview.Text(it.Input[k]) == id {
			out[k] = n
			continue
		}
		if !preview.HoldsID(k, a.InputProperty(k)) && !tellsApart.MatchString(k) {
			continue
		}
		for _, k2 := range sortedKeys(it.Input) {
			if n := it.Names[k2]; n != "" && preview.Text(it.Input[k2]) == id {
				out[k] = n
				break
			}
		}
		if out[k] == "" && made != "" && made != id && gave(it.Out, id) {
			out[k] = made
		}
	}
	return out
}

// madeName is the name of what the item made.
func madeName(it *Item) string {
	if it.Preview != nil && it.Preview.Target != "" {
		return it.Preview.Target
	}
	for _, k := range []string{"name", "display_name", "title", "subject"} {
		if s, _ := it.Input[k].(string); s != "" {
			return s
		}
	}
	return ""
}

// gave says a step's output holds the id.
func gave(out any, id string) bool {
	switch x := out.(type) {
	case map[string]any:
		for _, v := range x {
			if gave(v, id) {
				return true
			}
		}
		return false
	case []any:
		return slices.ContainsFunc(x, func(v any) bool { return gave(v, id) })
	}
	return preview.Text(out) == id
}

// change is what a preview describes for a call of the step.
func (e *Engine) change(ctx context.Context, p *Plan, s *System, cs contract.Step, title string, in map[string]any, names map[string]string) preview.Change {
	return preview.Change{Connector: s.conn.C, Connection: s.Conn, Action: cs.Action, Title: title, Input: in,
		Names: names, Who: p.madeWho(cs), Name: namesIn(snapOf(e.searcher(ctx), s.conn))}
}

// laterDoes says what a step that is worked out when it runs will do, one sentence for each item
// it is known to go through, or one without them. names are those items' names.
func (e *Engine) laterDoes(ctx context.Context, p *Plan, s *System, st *Step, cs contract.Step, results map[string]any) []i18n.Msg {
	values := p.passwordValues()
	for i, name := range st.Names {
		st.Names[i] = redactString(name, values)
	}
	each, names := st.each, st.Names
	if len(names) == 0 {
		each, names = []any{nil}, []string{""}
	}
	var out []i18n.Msg
	for i, name := range names {
		var item any
		if i < len(each) {
			item = each[i]
		}
		vars := s.vars(results, map[string]any{"item": item})
		in := map[string]any{}
		var missing []string
		for k, expr := range cs.Input {
			v, err := evalOne(expr, vars)
			if err != nil {
				missing = append(missing, k)
			} else if v != nil {
				in[k] = v
			}
		}
		known := e.namesFor(ctx, p, s, cs, item, in)
		// Remove secrets before the preview shortens long values.
		if len(values) > 0 {
			in = redact(in, values).(map[string]any)
			for k, n := range known {
				known[k] = redactString(n, values)
			}
		}
		enough := true
		a := s.action(cs.Action)
		for _, k := range missing {
			switch {
			case known[k] != "":
				in[k] = known[k]
			case a != nil && preview.HoldsID(k, a.InputProperty(k)):
				enough = false
			}
		}
		switch {
		case enough:
			out = append(out, preview.For(e.change(ctx, p, s, cs, st.Title, in, known)).Does())
		case name != "":
			out = append(out, i18n.F("%s: %s", i18n.M(st.Title), i18n.V(name)))
		default:
			return nil
		}
	}
	if len(values) > 0 {
		for i, m := range out {
			out[i] = m.Map(func(v string) string { return redactString(v, values) })
		}
	}
	return out
}

// LaterMsgs are what an approval says about a step that is worked out when it runs, with the
// system: a sentence for each change it is known to make, or that it is not known yet.
func LaterMsgs(s *System, st *Step) []i18n.Msg {
	if len(st.Does) == 0 {
		if len(st.Names) > 0 {
			return []i18n.Msg{i18n.F("%s: %s", i18n.M(st.Title), i18n.V(strings.Join(st.Names, ", ")))}
		}
		return []i18n.Msg{i18n.F("%s: worked out when it runs", i18n.M(st.Title))}
	}
	var out []i18n.Msg
	for _, m := range st.Does {
		out = append(out, i18n.F("%s (%s)", m, i18n.V(s.Conn)))
	}
	return out
}

func evalOne(expr string, vars map[string]any) (any, error) {
	in, err := evalInput(map[string]string{"v": expr}, vars)
	if err != nil {
		return nil, fmt.Errorf("not known yet: %w", err)
	}
	return in["v"], nil
}

// namePicks replaces display text on picked inputs with names from the index.
// A title can distinguish records with the same id in different lists, but
// only a matching record can supply the name shown to the person. A pick that says its system is
// looked up there, among conns, also when the task doesn't run on it. Any other pick is looked up
// on the system of the task's only part.
func namePicks(inputs []contract.TaskInput, values map[string]any, parts []Part, conns []Conn, searcher *index.Searcher) {
	for _, in := range inputs {
		if !contract.IsIndexKind(in.Type) {
			continue
		}
		name := func(v any) any {
			picked, ok := v.(map[string]any)
			if !ok {
				return v
			}
			clean := maps.Clone(picked)
			delete(clean, "name")
			delete(clean, "title")
			if in.Type == index.KindPerson {
				if person := personOf(picked, searcher); person != nil {
					clean["title"] = person.Name
				}
				return clean
			}
			system, _ := picked["system"].(string)
			look := conns
			if system == "" {
				if len(parts) != 1 {
					return clean
				}
				look = []Conn{parts[0].Conn}
			}
			for _, c := range look {
				if elsewhere(picked, c) {
					continue
				}
				things := thingsOf(in, picked, snapOf(searcher, c))
				if len(things) == 1 && things[0].title != "" {
					clean["title"] = things[0].title
				}
				break
			}
			return clean
		}
		if v, ok := values[in.Key]; ok {
			if list, ok := v.([]any); ok {
				named := slices.Clone(list)
				for i, item := range list {
					named[i] = name(item)
				}
				values[in.Key] = named
			} else {
				values[in.Key] = name(v)
			}
		}
	}
}
