// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/values"
)

// Version2 says the task is written in version 2 of the file.
func (d Def) Version2() bool { return d.Own != nil && d.Own.Version == contract.OwnTaskVersion }

// sees are the shapes of what a step of a task of version 2 can use.
type sees struct {
	steps map[string]*Shape
	item  *Shape
}

// Place is the shape of a value a detail or a condition of the stage names (contract.OwnValue's
// Reads), or nil for an answer, the day, and what is not there.
func (st Stage) Place(path []string) *Shape {
	switch {
	case path[0] == values.NameItem && st.sees.item != nil:
		return st.sees.item.at(path[1:])
	case path[0] == values.NameSteps && len(path) > 1:
		return st.sees.steps[path[1]].at(path[2:])
	}
	return nil
}

// QueryOf is the grammar of the stage's detail with the key (contract.WordQuery), or "".
func (st Stage) QueryOf(key string) string { return queryOf(st.Def, key) }

// SeenList is what a list or watch step gave as whoever asked for the plan may see it. ok is false when
// that is no longer known.
func (p *Plan) SeenList(s *System) (seen any, ok bool) {
	out, state := s.output()
	if s.List == nil && !s.Watch || state != StateDone {
		return nil, false
	}
	if seen, ok = p.seenOf(s, out); !ok {
		return nil, false
	}
	return withoutHidden(seen), true
}

// KeepSeen takes over what the list and watch steps of from gave as whoever asked for it may see it. from is
// the plan a finished run was started from: a run's own copy does not hold that.
func (p *Plan) KeepSeen(from *Plan) {
	if len(p.Systems) != len(from.Systems) {
		return
	}
	for i, s := range from.Systems {
		p.Systems[i].listSeen = s.listSeen
	}
}

// HiddenWord stands for a value that is hidden and has no placeholder.
const HiddenWord = "[hidden]"

func withoutHidden(v any) any {
	switch x := v.(type) {
	case hidden:
		return HiddenWord
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = withoutHidden(y)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, y := range x {
			out[k] = withoutHidden(y)
		}
		return out
	}
	return v
}

// ListThing is the shape of a thing in a list an earlier step gave, or in a table, or nil.
func (st Stage) ListThing(step, table, list string) *Shape {
	return st.sees.steps[cmp.Or(step, table)].thing(splitPath(list))
}

// stage2 is stage for a step of version 2.
func (b *ownBuild) stage2(ctx context.Context, s contract.OwnStep, in sees) (Stage, *i18n.Msg) {
	st := Stage{Key: s.Key, Optional: s.Optional || s.Off, Off: s.Off, Each: s.Each, Input: s.Input, If: s.If, List: s.List,
		sees: sees{steps: maps.Clone(in.steps), item: in.item}, Gives: &Shape{Open: true}}
	if b.broken(s.Key) && s.Each == nil {
		return st, nil
	}
	if problem := b.conditions2(st); problem != nil {
		return st, problem
	}
	switch {
	case s.Watch != nil:
		st.Def.Title, st.Watch = WatchTitle().English(), s.Watch
		st.Gives = watchShape()
		st.facts = st.factsOf(nil)
		if b.e.cfg.Watches != nil {
			st.Def.Parts, st.watch = b.e.cfg.Watches(ctx, b.e, b.cs, b.e.cfg.Rules, s.Watch)
		}
		if st.watch == nil {
			return st, b.trouble(s.Key, "watch", note(i18n.F("None of your systems offers this check.")))
		}
		return st, nil
	case s.AskModel != nil:
		return b.modelStage(ctx, st, s)
	case s.List != nil:
		st, problem := b.listStage(st)
		return st, b.trouble(s.Key, "list", problem)
	case s.Each != nil:
		return b.blockStage(ctx, st, s)
	}
	st, problem := b.target(ctx, st, s)
	if problem != nil {
		return st, b.trouble(s.Key, "run", problem)
	}
	if problem := b.trouble(s.Key, "message", b.message(&st, s)); problem != nil {
		return st, problem
	}
	st.facts = st.factsOf(nil)
	if st.Def.Action {
		st.Gives = actionShape(st.Def, st.Input)
		if b.draft != nil {
			b.e.found.tell(st.Def, st.Input, st.Gives)
		}
	}
	return st, b.details2(st)
}

func (b *ownBuild) listStage(st Stage) (Stage, *i18n.Msg) {
	l := *st.List
	st.Def = Def{Title: ListTitle(l.Do).English()}
	if l.Do == contract.ListCompare {
		return b.compareStage(st)
	}
	item := st.ListThing(l.Step, l.Table, l.List)
	if item == nil {
		return st, noListMsg(b, cmp.Or(l.Step, l.Table), l.List)
	}
	fields := append(l.Names(), l.Add...)
	if l.By != "" {
		fields = append(fields, l.By)
	}
	for _, w := range l.Where {
		fields = append(fields, w.Field)
	}
	if problem := hasFields(item, fields); problem != nil {
		return st, problem
	}
	var in *Shape
	if l.In != nil {
		if in = st.ListThing(l.In.Step, l.In.Table, l.In.List); in == nil {
			return st, noListMsg(b, cmp.Or(l.In.Step, l.In.Table), l.In.List)
		}
		if problem := hasFields(in, []string{l.In.By}); problem != nil {
			return st, problem
		}
	}
	st.facts = st.factsOf(item)
	st.Gives = listShape(l, item, in)
	st.Gives.Label = ListTitle(l.Do)
	return st, nil
}

func noListMsg(b *ownBuild, step, list string) *i18n.Msg {
	return note(i18n.F("%s gives no list at %s.", b.nameOf(step), i18n.V(list)))
}

func hasFields(item *Shape, fields []string) *i18n.Msg {
	for _, f := range fields {
		if problem := item.sideless(splitPath(f), ""); problem != nil {
			return problem
		}
		if item.at(splitPath(f)) == nil {
			return note(i18n.F("The things in the list have no %s.", i18n.V(f)))
		}
		if problem := item.at(splitPath(f)).unasked(); problem != nil {
			return problem
		}
	}
	return nil
}

// built is the step with the key, at the top or in a block, or nil.
func (b *ownBuild) built(step string) *Stage {
	for _, list := range [][]Stage{b.stages, b.inner} {
		if i := slices.IndexFunc(list, func(s Stage) bool { return s.Key == step }); i >= 0 {
			return &list[i]
		}
	}
	return nil
}

// nameOf is the title of the step with the key.
func (b *ownBuild) nameOf(step string) i18n.Msg {
	if x := b.built(step); x != nil && x.Def.Title != "" {
		return i18n.M(x.Def.Title)
	}
	if t, ok := b.t.Table(step); ok {
		return i18n.V(t.Label)
	}
	return i18n.V(step)
}

// names checks that the values a detail or a condition names can be there.
func (b *ownBuild) names(st Stage, v contract.OwnValue) *i18n.Msg {
	for _, r := range v.Reads() {
		if r.Path[0] == values.NameItem {
			if problem := st.sees.item.sideless(r.Path[1:], values.NameItem+"."); problem != nil {
				return problem
			}
		}
		if r.Path[0] != values.NameItem && r.Path[0] != values.NameSteps || st.Place(r.Path) != nil {
			continue
		}
		if r.Path[0] == values.NameItem {
			return note(i18n.F("The things in the list have no %s.", i18n.V(strings.Join(r.Path[1:], "."))))
		}
		return note(i18n.F("%s gives no %s.", b.nameOf(r.Path[1]), i18n.V(strings.Join(r.Path[2:], "."))))
	}
	return st.useFact(v)
}

func (b *ownBuild) conditions2(st Stage) *i18n.Msg {
	for i, c := range st.If {
		problem := b.names(st, c.Source())
		if problem == nil && c.Ask != "" {
			problem = b.askPlain(c.Ask)
		}
		if problem = b.trouble(st.Key, ifPart(i), problem); problem != nil {
			return problem
		}
	}
	return nil
}

// details2 is details for a step of version 2.
func (b *ownBuild) details2(st Stage) *i18n.Msg {
	d := st.Def
	always := map[string]any{}
	for _, in := range d.Inputs {
		if v, ok := st.Input[in.Key]; (!ok || v.Always != nil && empty(v.Always)) && in.Required && empty(in.Default) {
			if problem := b.troubleOf(st.Key, inputPart(in.Key), MissingValue, note(i18n.F("Fill in %s.", i18n.M(in.Label)))); problem != nil {
				return problem
			}
		}
	}
	for _, k := range sortedOwn(st.Input) {
		if problem := b.trouble(st.Key, inputPart(k), b.detail2(st, k, always)); problem != nil {
			return problem
		}
	}
	form := d.Inputs
	if b.draft != nil {
		// What is missing was said already.
		form = slices.Clone(form)
		form = slices.DeleteFunc(form, func(in contract.TaskInput) bool { return always[in.Key] == nil })
	}
	if _, _, err := check(givenOnly(form, always), always, b.e.cfg.Now()); err != nil {
		part := ""
		if x, ok := err.(*InputError); ok && x.Input != "" {
			part = inputPart(x.Input)
		}
		return b.trouble(st.Key, part, problemOf(err))
	}
	return nil
}

// detail2 checks the detail with the key k of a step of version 2, and adds a fixed one to always.
func (b *ownBuild) detail2(st Stage, k string, always map[string]any) *i18n.Msg {
	d := st.Def
	in, ok := inputBy(d.Inputs, k)
	if !ok {
		return note(i18n.F("%s does not take %s.", i18n.M(d.Title), i18n.V(k)))
	}
	v := st.Input[k]
	if in.Type == "password" && v.Ask == "" {
		return note(i18n.F("%s is a password: the task has to ask for it.", i18n.M(in.Label)))
	}
	if problem := b.names(st, v); problem != nil {
		return problem
	}
	if problem := queryFits(in, v, queryOf(d, k)); problem != nil {
		return problem
	}
	var problem *i18n.Msg
	switch {
	case v.Ask != "":
		in.Within = st.Input[in.Within].Ask
		problem = b.ask(v.Ask, in, d.Systems())
	case v.From != nil && v.From.Take == contract.TakeAll && !in.Many && in.Type != "list":
		problem = note(i18n.F("%s takes one value, not all of them.", i18n.M(in.Label)))
	case v.DaysAgo != nil:
		_, problem = daysAgo(in, *v.DaysAgo, b.e.cfg.Now())
	case v.Always != nil:
		always[k] = v.Always
	default:
		problem = b.worked(st, in, v)
	}
	if problem != nil {
		return problem
	}
	return b.placed(st, in)
}

// queryOf is the grammar of the action's input with the key (contract.WordQuery), or "".
func queryOf(d Def, key string) string {
	a := d.ActionOf()
	if a == nil {
		return ""
	}
	q, _ := a.InputProperty(key)[contract.WordQuery].(string)
	if q == "" && key == "body_html" {
		return QueryHTML
	}
	return q
}

// queryFits checks a detail with a grammar of its own: a value that is not escaped could change
// what the action does, such as a * that finds everybody.
func queryFits(in contract.TaskInput, v contract.OwnValue, query string) *i18n.Msg {
	switch {
	case query == "" || query == QueryHTML || v.Always != nil || v.Ask != "":
	case query == contract.QuerySQL:
		return note(i18n.F("%s can only be a fixed text or an answer: a value put into it could change what it does. Give the values apart.", i18n.M(in.Label)))
	case v.Formula != "":
		return note(i18n.F("%s takes a text, not a formula: a text escapes the values put into it.", i18n.M(in.Label)))
	}
	return nil
}

// single is the value alone that the detail takes, also when it is written as a text, or nil.
func single(v contract.OwnValue) []string {
	if v.Worded != nil {
		return nil // a message is always a text
	}
	if v.Text != "" {
		if parts, err := values.ParseText(v.Text); err != nil || len(parts) != 1 || parts[0].Path == nil {
			return nil
		}
	} else if v.From == nil && v.Item == "" {
		return nil
	}
	return sourcePath(v)
}

// worked checks a detail that takes a value of an earlier step or of the thing in hand, alone or
// in a text or a formula. An id means something only in its own system: only a person goes from
// one system to another, and only by email address.
func (b *ownBuild) worked(st Stage, in contract.TaskInput, v contract.OwnValue) *i18n.Msg {
	if in.Type == "period" {
		return note(i18n.F("%s cannot come from an earlier step.", i18n.M(in.Label)))
	}
	for _, r := range v.Reads() {
		if r.Path[0] == values.NameAsk {
			if problem := b.askPlain(r.Path[1]); problem != nil {
				return problem
			}
		}
	}
	path := single(v)
	if path == nil || !contract.IsIndexKind(in.Type) {
		return nil
	}
	from := st.Place(path)
	if from == nil || from.Mine || slices.Equal(st.Def.Systems(), []string{from.Conn.Name}) {
		return nil
	}
	if in.Type != index.KindPerson || !strings.Contains(strings.ToLower(cmp.Or(from.Given, lastOf(from.Path))), "mail") {
		if from.Conn.Name == "" {
			return note(i18n.F("%s cannot come from there: only a person's email address means the same in another system.", i18n.M(in.Label)))
		}
		return note(i18n.F("%s cannot come from %s: only a person's email address means the same in another system.",
			i18n.M(in.Label), i18n.V(from.Conn.Name)))
	}
	return nil
}

// placed checks that a thing an earlier step found comes with what it is inside.
func (b *ownBuild) placed(st Stage, in contract.TaskInput) *i18n.Msg {
	path := single(st.Input[in.Key])
	if in.Within == "" || path == nil {
		return nil
	}
	holder := single(st.Input[in.Within])
	if holder != nil && slices.Equal(path[:len(path)-1], holder[:len(holder)-1]) {
		return nil
	}
	if path[0] == values.NameSteps {
		if x := b.built(path[1]); x != nil && samePlace(contract.OwnStep{Input: st.Input}, in, x.Input) {
			return nil
		}
	}
	h, _ := inputBy(st.Def.Inputs, in.Within)
	return note(i18n.F("%s and %s have to come from the same thing: take both from there.", i18n.M(in.Label), i18n.M(h.Label)))
}

// askPlain makes a question of the task's input for an answer a text, a formula or a condition
// works with. When a detail takes the same answer, the question has that detail's form.
func (b *ownBuild) askPlain(key string) *i18n.Msg {
	if _, ok := b.asks[key]; ok {
		return nil
	}
	i := slices.IndexFunc(b.t.Inputs, func(x contract.OwnInput) bool { return x.Key == key })
	in := b.t.Inputs[i]
	if in.Type == "choice" {
		// Its options are those of a detail that takes the same answer, which can come later.
		if !slices.ContainsFunc(b.uses, func(k string) bool { return k == key }) {
			return note(i18n.F("%s is a choice, and no detail says what there is to choose from: ask for a text.", i18n.V(in.Label)))
		}
		return nil
	}
	if b.plain == nil {
		b.plain = map[string]contract.TaskInput{}
	}
	b.plain[key] = contract.TaskInput{Key: key, Label: in.Label, Type: in.Type, Required: in.Required, Default: in.Default}
	return nil
}

// ConditionWords say a condition on a step in words. label names the value it is on.
func ConditionWords(c contract.OwnCondition, label i18n.Msg) i18n.Msg {
	return WhereWords(c.Where(), func(string) i18n.Msg { return label })
}

// ConditionLabel names the value a condition is on. ask gives the label of a question.
func ConditionLabel(c contract.OwnCondition, ask func(key string) string) i18n.Msg {
	switch {
	case c.Ask != "":
		return i18n.V(ask(c.Ask))
	case c.Item != "":
		return i18n.V(preview.Humanize(lastOf(c.Item)))
	}
	return i18n.V(preview.Humanize(lastOf(c.From.Value)))
}

func (p *Plan) conditionWords(c contract.OwnCondition) i18n.Msg {
	return ConditionWords(c, ConditionLabel(c, func(key string) string {
		in, _ := inputBy(p.form, key)
		return in.Label
	}))
}
