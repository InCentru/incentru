// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// An input can name another one that holds what its thing is inside, such as the repository of an
// issue (x-within). Number 12 is another issue in another repository, so a picked issue brings its
// repository along, and never goes with a different one.

// inputBy is the input of the form with the key, and whether there is one.
func inputBy(inputs []contract.TaskInput, key string) (contract.TaskInput, bool) {
	i := slices.IndexFunc(inputs, func(in contract.TaskInput) bool { return in.Key == key })
	if key == "" || i < 0 {
		return contract.TaskInput{}, false
	}
	return inputs[i], true
}

// picks are the things in v that were picked rather than typed.
func picks(v any) []map[string]any {
	var out []map[string]any
	for _, x := range items(v) {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// placeOf is what the things picked in v, for input in, are inside: the value sent for the input
// that in names. It is "" when nothing was picked. The message is why it cannot be told.
func placeOf(in contract.TaskInput, v any, c Conn, snap *index.Snapshot) (string, *i18n.Msg) {
	place := ""
	for _, picked := range picks(v) {
		name := i18n.V(pickedTitle(picked))
		if elsewhere(picked, c) {
			return "", note(i18n.F("%s is in another system.", name))
		}
		things := thingsOf(in, picked, snap)
		if len(things) == 0 {
			return "", note(i18n.F("%s is not in %s.", name, i18n.V(c.Name)))
		}
		at := things[0].within
		if slices.ContainsFunc(things, func(t thing) bool { return t.within != at }) {
			return "", note(i18n.F("%s fits more than one thing in %s, so incentru cannot tell which one you mean.", name, i18n.V(c.Name)))
		}
		if at == "" {
			return "", note(i18n.F("%s does not say where it is in what incentru found in %s. Refresh the system, then pick it again.", name, i18n.V(c.Name)))
		}
		if place != "" && place != at {
			return "", note(i18n.F("What you picked for %s is not all in the same place.", i18n.M(in.Label)))
		}
		place = at
	}
	return place, nil
}

// thingAt is the picked form of the one thing that input in sends as value, or nil when the index
// has none or several.
func thingAt(in contract.TaskInput, value string, c Conn, snap *index.Snapshot) map[string]any {
	record := findPlace(in, value, false, snap)
	if record.ID == "" {
		return nil
	}
	title := record.Title
	if title == "" {
		title = record.ID
	}
	return map[string]any{"id": record.ID, "system": c.Name, "kind": record.Kind, "title": title}
}

// placeValue is what input in sends for r.
func placeValue(in contract.TaskInput, r index.Record) string {
	switch in.Field {
	case "id":
		return r.ID
	case contract.FieldTitle:
		return r.Title
	case contract.FieldRef:
		return r.Ref
	}
	return ""
}

// findPlace is the one thing that input in sends as value, or an empty record when the index has
// none or several. With matchTitle the thing can also have value as its title. A title that is what
// is sent for another thing fits both, so it names neither.
func findPlace(in contract.TaskInput, value string, matchTitle bool, snap *index.Snapshot) index.Record {
	if snap == nil || value == "" || in.Type == index.KindPerson || !contract.IsIndexKind(in.Type) {
		return index.Record{}
	}
	var match index.Record
	count := 0
	look := func(r index.Record) {
		sent := placeValue(in, r)
		if sent == value || matchTitle && r.Title == value {
			match = r
			count++
		}
	}
	kinds := kindsOf(in)
	if slices.Contains(kinds, index.KindGroup) {
		for _, g := range snap.Groups {
			look(index.Record{Kind: index.KindGroup, ID: g.ID, Title: g.Name, Ref: g.Ref})
		}
	}
	for _, r := range snap.Records {
		if slices.Contains(kinds, r.Kind) && (in.List == "" || snap.EntryLabel(r.Kind, r.Entry) == in.List) {
			look(r)
		}
	}
	if count != 1 {
		return index.Record{}
	}
	return match
}

// containerOf is the value for the input that in names, for what was picked in v: the thing it is
// inside, picked, or the text that is sent for it when the index does not have that thing. It is
// nil when nothing was picked or its place is not known.
func containerOf(d Def, in contract.TaskInput, v any, s *index.Searcher) any {
	holder, ok := inputBy(d.Inputs, in.Within)
	conns := systemsFor(d, in)
	if !ok || len(conns) != 1 {
		return nil
	}
	snap := snapOf(s, conns[0])
	place, why := placeOf(in, v, conns[0], snap)
	if why != nil || place == "" {
		return nil
	}
	if picked := thingAt(holder, place, conns[0], snap); picked != nil {
		return picked
	}
	if contract.IsIndexKind(holder.Type) && holder.Field == "" {
		return nil // steps send different values of it, and a text is only one of them
	}
	return place
}

// Within is what the thing picked in v, for the input of the task, is inside: the value for the
// input that holds it, or nil when that is not known.
func (e *Engine) Within(ctx context.Context, id, input string, v any) (any, error) {
	d, err := e.Def(ctx, id)
	if err != nil {
		return nil, err
	}
	in, ok := inputBy(d.Inputs, input)
	if !ok {
		return nil, nil
	}
	return containerOf(d, in, v, e.searcher(ctx)), nil
}

// Inside says which things can be picked for the input of the task, with what is filled in for the
// input that holds what they are inside. It is nil when any can.
func (e *Engine) Inside(ctx context.Context, id, input string, place any) (func(*index.Snapshot, *index.Group, *index.Record) bool, error) {
	d, err := e.Def(ctx, id)
	if err != nil {
		return nil, err
	}
	in, ok := inputBy(d.Inputs, input)
	if !ok {
		return nil, nil
	}
	at, why := sentPlace(d, in, map[string]any{in.Within: place}, e.searcher(ctx))
	if why != nil || at == "" {
		return nil, nil
	}
	return func(_ *index.Snapshot, g *index.Group, r *index.Record) bool {
		if g != nil {
			return strings.EqualFold(g.Within, at)
		}
		return r != nil && strings.EqualFold(r.Within, at)
	}, nil
}

// sentPlace is what the value of the input that in names is sent as, or "" when it is empty or
// cannot be told before the task runs.
func sentPlace(d Def, in contract.TaskInput, values map[string]any, s *index.Searcher) (string, *i18n.Msg) {
	if holder, ok := inputBy(d.Inputs, in.Within); ok {
		return sentAs(d, holder, values[in.Within], s)
	}
	// A task of one's own can have the place filled in for good.
	place := ""
	for _, st := range d.AllStages() {
		for _, x := range st.Def.Inputs {
			holder, ok := inputBy(st.Def.Inputs, x.Within)
			if !ok || st.Input[x.Key].Ask != in.Key {
				continue
			}
			at, why := sentAs(st.Def, holder, st.Input[holder.Key].Always, s)
			if why != nil || at == "" || place != "" && place != at {
				return "", why
			}
			place = at
		}
	}
	return place, nil
}

// sentAs is what value v of input in is sent as to the one system the input picks from.
func sentAs(d Def, in contract.TaskInput, v any, s *index.Searcher) (string, *i18n.Msg) {
	conns := systemsFor(d, in)
	switch {
	case empty(v) || len(conns) != 1:
		return "", nil
	case !contract.IsIndexKind(in.Type):
		return idText(v), nil
	case in.Field == "" || in.Many:
		return "", nil
	}
	snap := snapOf(s, conns[0])
	text, why := pickedValue(in, v, in.Field, conns[0], s, snap)
	if why == nil && len(picks(v)) == 0 {
		if value := placeValue(in, findPlace(in, text, true, snap)); value != "" {
			return value, nil
		}
	}
	return text, why
}

// placesFirst are the inputs with each one after the input that holds what it is inside.
func placesFirst(inputs []contract.TaskInput) []contract.TaskInput {
	var out []contract.TaskInput
	var add func(in contract.TaskInput, deep int)
	add = func(in contract.TaskInput, deep int) {
		if _, done := inputBy(out, in.Key); done {
			return
		}
		if holder, ok := inputBy(inputs, in.Within); ok && deep < len(inputs) {
			add(holder, deep+1)
		}
		if _, done := inputBy(out, in.Key); !done {
			out = append(out, in)
		}
	}
	for _, in := range inputs {
		add(in, 0)
	}
	return out
}

// foundIn is the key of the earlier step a detail comes from, or "". each is the list its own step
// goes through.
func foundIn(v contract.OwnValue, each *contract.OwnEach) string {
	switch {
	case v.From != nil:
		return v.From.Step
	case v.Item != "" && each != nil:
		return each.Step
	}
	return ""
}

// samePlace says that the detail in of step s, which comes from an earlier step, comes together
// with what it is inside. What a step found is plain data, which says nothing about its place, so
// the two have to stand side by side there, or the earlier step, whose details are source, was
// itself given that place.
func samePlace(s contract.OwnStep, in contract.TaskInput, source map[string]contract.OwnValue) bool {
	v, holder := s.Input[in.Key], s.Input[in.Within]
	if v.Item != "" && holder.Item != "" {
		return sideBySide(v.Item, holder.Item)
	}
	if fromOne(v.From, holder.From) && sideBySide(v.From.Value, holder.From.Value) {
		return true
	}
	if holder.Item != "" || reflect.DeepEqual(holder, contract.OwnValue{}) {
		return false // the thing of another list, or nothing at all
	}
	for _, x := range source {
		if reflect.DeepEqual(x, holder) {
			return true
		}
	}
	return false
}

// fromOne says that a and b each take one value of the same earlier step.
func fromOne(a, b *contract.OwnFrom) bool {
	return a != nil && b != nil && a.Step == b.Step && a.Take != contract.TakeAll && b.Take != contract.TakeAll
}

// sideBySide says that the paths a and b name two values of the same object.
func sideBySide(a, b string) bool {
	return a[:strings.LastIndex(a, ".")+1] == b[:strings.LastIndex(b, ".")+1]
}

// sameRow says that the first value at the path a in what a step gave, and the first one at the
// path b beside it, are of the same thing. Things without a value are passed over, so that the two
// can be of different ones.
func sameRow(out any, a, b string) bool {
	at := strings.LastIndex(a, ".")
	rows := bothAt(both{real: out}, splitPath(a[:max(at, 0)]))
	first := func(path string) int {
		return slices.IndexFunc(rows, func(r both) bool {
			return slices.ContainsFunc(valuesAt(r.real, []string{path[at+1:]}), func(v any) bool { return !empty(v) })
		})
	}
	return first(a) == first(b)
}

// strayed is why the values taken for the details from what an earlier step gave may not be sent: one
// of them and what it is inside are of different things there. given is the path of a detail in what
// the step gave, or "" for one that does not come from there. out is what it gave, and title the
// step's.
func strayed(form []contract.TaskInput, values map[string]any, given func(key string) string, out any, title string) *i18n.Msg {
	for _, in := range form {
		a, b := given(in.Key), given(in.Within)
		if a == "" || b == "" || empty(values[in.Key]) || sameRow(out, a, b) {
			continue
		}
		holder, _ := inputBy(form, in.Within)
		return note(i18n.F("The first %s and the first %s that came from %s are not of the same thing.", i18n.M(in.Label), i18n.M(holder.Label), i18n.M(title)))
	}
	return nil
}

// fillPlaces fills in what the picked things are inside, for the inputs left empty. A place that is
// itself inside something brings that along too. It leaves values as it is.
func fillPlaces(d Def, values map[string]any, s *index.Searcher) map[string]any {
	out := values
	for range d.Inputs {
		filled := false
		for _, in := range d.Inputs {
			if in.Within == "" || empty(out[in.Key]) || !empty(out[in.Within]) {
				continue
			}
			v := containerOf(d, in, out[in.Key], s)
			if v == nil {
				continue
			}
			if !filled {
				out = maps.Clone(out)
			}
			out[in.Within], filled = v, true
		}
		if !filled {
			break
		}
	}
	return out
}

// checkPlaces checks that every picked thing is inside what is sent for the input that holds its
// place. given are the checked inputs and bound what bindAction made of them. A place that someone
// typed with other capitals, or by a title that only one thing has, is sent as the system writes it.
func checkPlaces(inputs []contract.TaskInput, given, bound map[string]any, c Conn, snap *index.Snapshot) *i18n.Msg {
	for _, in := range inputs {
		if in.Within == "" || len(picks(given[in.Key])) == 0 {
			continue
		}
		place, why := placeOf(in, given[in.Key], c, snap)
		if why != nil {
			return why
		}
		holder, ok := inputBy(inputs, in.Within)
		if !ok {
			holder.Label = in.Within
		}
		if empty(given[in.Within]) {
			return note(i18n.F("Fill in %s.", i18n.M(holder.Label)))
		}
		sent := bound[in.Within]
		b, isBound := sent.(map[string]any)
		if isBound {
			sent = b[sendKey]
		}
		text := idText(sent)
		if text == place {
			continue
		}
		typed := len(picks(given[in.Within])) == 0
		_, sentText := sent.(string)
		canPick := contract.IsIndexKind(holder.Type) && holder.Type != index.KindPerson && !holder.Many
		matchesTitle := typed && canPick && sentText &&
			placeValue(holder, findPlace(holder, text, true, snap)) == place
		if typed && (strings.EqualFold(text, place) || matchesTitle) {
			if isBound {
				bound[in.Within] = map[string]any{sendKey: place}
			} else {
				bound[in.Within] = place
			}
			continue
		}
		called := func(value string) string {
			if t := thingAt(holder, value, c, snap); t != nil {
				return pickedTitle(t)
			}
			return value
		}
		want, got := called(place), called(text)
		if want == got { // two things with one title
			want, got = place, text
		}
		name := i18n.V(titleOf(given[in.Key]))
		if typed && canPick {
			return note(i18n.F("%s is in %s, not in %s. Leave %s empty or pick the right one.", name, i18n.V(want), i18n.V(got), i18n.M(holder.Label)))
		}
		return note(i18n.F("%s is in %s, not in %s.", name, i18n.V(want), i18n.V(got)))
	}
	return nil
}
