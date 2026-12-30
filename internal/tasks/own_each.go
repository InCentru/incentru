// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/preview"
)

// EachOf is the list a step of an own task goes through.
type EachOf struct {
	contract.OwnEach
	// Read counts the source rows before conditions remove any.
	Read int `json:"read,omitempty"`
	// Title and Conn are the action the list comes from and its system.
	Title string `json:"title"`
	Conn  string `json:"conn"`
	// On are the connections the steps of a block run on.
	On []string `json:"on,omitempty"`
	// People says each thing is a person: a step takes one of its fields where a person goes.
	People bool `json:"people,omitempty"`
}

// takesPeople says a detail of the stage, or of a step of its block, takes a person from the thing.
func (st Stage) takesPeople() bool {
	return slices.ContainsFunc(st.Def.Inputs, func(in contract.TaskInput) bool {
		return in.Type == index.KindPerson && st.Input[in.Key].Item != ""
	}) || slices.ContainsFunc(st.Block, Stage.takesPeople)
}

// Seen gives the copy of what an action of connection conn gave that whoever asked for the plan
// may see. It keeps the shape of out: a value it hides is another value in the same place, or none.
type Seen func(conn string, out any) any

// Carry says whether the value real, which whoever asked for the plan sees as seen, may be sent to
// connection to.
type Carry func(to string, real, seen any) bool

// copyOf is the copy of what the stage src gave that whoever asked for the plan may see: the output
// itself for the person. ok is false when that is no longer known.
func (p *Plan) copyOf(src *System, out any) (seen any, ok bool) {
	switch {
	case !p.BySeen:
		return out, true
	case p.seen == nil:
		return nil, false
	}
	return p.seen(src.Conn, out), true
}

// carried says why the values at the path in x may not be sent to the system s, or nil. Only the
// first one counts when only that one is sent.
func (p *Plan) carried(x both, path, take, from string, s *System) *i18n.Msg {
	if !p.ByCarry {
		return nil
	}
	if p.carry == nil {
		return note(i18n.F("The task changed since it was planned."))
	}
	for _, v := range bothAt(x, strings.Split(path, ".")) {
		if empty(v.real) || !scalar(v.real) {
			continue
		}
		if !p.carry(s.Conn, v.real, v.seen) {
			return note(i18n.F("A value from %s may not be used in %s.", i18n.V(from), i18n.V(s.Conn)))
		}
		if take != contract.TakeAll {
			break
		}
	}
	return nil
}

// eachKey is the bound input of a step that goes through a list: what it sends for each thing.
const eachKey = "each"

// rows are the things the stage runs for. pending says the step that finds them has not run yet.
// When there are none, or they cannot be used, the stage is left out or blocked.
func (s *System) rows(p *Plan, now time.Time, source func(step string) *System) (rows []both, pending bool) {
	src := source(s.Each.Step)
	out, state := src.output()
	switch state {
	case StatePending:
		return nil, true
	case StateFailed:
		s.Blocked = note(i18n.F("%s could not be read in %s, and a later step needs it.", i18n.M(s.Each.Title), i18n.V(s.Each.Conn)))
		return nil, false
	}
	seen, ok := out, true
	if len(s.Each.Where) > 0 || p.ByCarry {
		seen, ok = p.seenOf(src, out)
	}
	if !ok {
		s.Blocked = note(i18n.F("The task changed since it was planned."))
		return nil, false
	}
	all := listAt(out, seen, splitPath(s.Each.List))
	if strings.HasPrefix(p.Task, PrefixGiven) {
		s.Each.Read = len(all)
	}
	k := s.picker(s.Each.Where, now)
	for _, x := range all {
		if k.meets(x) {
			rows = append(rows, x)
		}
	}
	s.NotKnown = k.out
	switch {
	case len(all) == 0:
		s.LeftOut = note(i18n.F("Nothing came from %s.", i18n.M(s.Each.Title)))
	case len(rows) == 0:
		s.LeftOut = note(i18n.F("Nothing from %s meets the conditions.", i18n.M(s.Each.Title)))
	}
	return rows, false
}

func splitPath(path string) []string {
	if path == "" {
		return nil
	}
	return strings.Split(path, ".")
}

// both is a value and the copy of it that may be seen.
type both struct{ real, seen any }

// hidden stands for the copy of a value that has none of the same shape.
type hidden struct{}

// listAt are the things in the list at the path. A list on the way is gone through item by item.
func listAt(real, seen any, path []string) []both {
	switch x := real.(type) {
	case []any:
		var out []both
		for i, y := range x {
			if m, ok := y.(map[string]any); ok && len(path) == 0 {
				out = append(out, both{m, itemOf(seen, i, len(x))})
				continue
			}
			if len(path) > 0 {
				out = append(out, listAt(y, itemOf(seen, i, len(x)), path)...)
			}
		}
		return out
	case map[string]any:
		if len(path) > 0 {
			return listAt(x[path[0]], fieldOf(seen, path[0]), path[1:])
		}
	}
	return nil
}

func itemOf(seen any, i, n int) any {
	if list, ok := seen.([]any); ok && len(list) == n {
		return list[i]
	}
	return hidden{}
}

func fieldOf(seen any, key string) any {
	if m, ok := seen.(map[string]any); ok {
		if v, ok := m[key]; ok {
			return v
		}
	}
	return hidden{}
}

// bothAt are the values at the path, each with its copy. An object at the end of the path is one
// value; a value that is not there gives none.
func bothAt(x both, path []string) []both {
	switch v := x.real.(type) {
	case nil:
		return nil
	case []any:
		var out []both
		for i, y := range v {
			out = append(out, bothAt(both{y, itemOf(x.seen, i, len(v))}, path)...)
		}
		return out
	case map[string]any:
		if len(path) > 0 {
			return bothAt(both{v[path[0]], fieldOf(x.seen, path[0])}, path[1:])
		}
	default:
		if len(path) > 0 {
			return nil
		}
	}
	return []both{x}
}

// Meets says a value meets the condition, whatever field that names. seen is the copy of the value an
// AI tool may read: a value whose copy is not the value itself meets no condition.
func Meets(w contract.OwnWhere, value, seen any, now time.Time) bool {
	w.Field = "value"
	return meets(w, both{map[string]any{"value": value}, map[string]any{"value": seen}}, now)
}

// meets says the thing meets the condition. A value whose copy is not the value itself meets no
// condition, whichever it is, so that nothing can be learned of it by what is picked. The one
// exception is what a value looks like, when its copy says so.
func meets(w contract.OwnWhere, x both, now time.Time) bool {
	values := slices.DeleteFunc(bothAt(x, strings.Split(w.Field, ".")), func(v both) bool {
		return empty(v.real) && reflect.DeepEqual(v.real, v.seen)
	})
	if w.Is == contract.WhereLooks || w.Is == contract.WhereMailDomain {
		return slices.ContainsFunc(values, func(v both) bool {
			return slices.ContainsFunc(lookOf(w.Is, v), func(word string) bool {
				return slices.Contains(w.Values(), any(word))
			})
		})
	}
	if slices.ContainsFunc(values, func(v both) bool { return !reflect.DeepEqual(v.real, v.seen) }) {
		return false
	}
	some := func(is func(real any) bool) bool {
		return slices.ContainsFunc(values, func(v both) bool { return is(v.real) })
	}
	compare := func(is func(text, with string) bool) func(any) bool {
		return func(real any) bool {
			if !scalar(real) {
				return false
			}
			_, yesNo := real.(bool)
			text := strings.ToLower(strings.TrimSpace(plainText(real)))
			return slices.ContainsFunc(w.Values(), func(with any) bool {
				word := strings.ToLower(strings.TrimSpace(plainText(with)))
				if yesNo && word == "yes" {
					word = "true"
				} else if yesNo && word == "no" {
					word = "false"
				}
				return is(text, word)
			})
		}
	}
	same := func(a, b string) bool { return a == b }
	number := func(is func(n, with float64) bool) func(any) bool {
		return func(real any) bool {
			n, ok := numberOf(real)
			with, _ := w.Value.(float64)
			return ok && is(n, with)
		}
	}
	day := func(is func(t, from time.Time) bool) func(any) bool {
		return func(real any) bool {
			t := index.Time(real)
			days, _ := w.Value.(float64)
			return !t.IsZero() && is(t, now.AddDate(0, 0, -int(days)))
		}
	}
	switch w.Is {
	case contract.WhereIs:
		return some(compare(same))
	case contract.WhereIsNot:
		return !some(compare(same))
	case contract.WhereContains:
		return some(compare(strings.Contains))
	case contract.WhereContainsNot:
		return !some(compare(strings.Contains))
	case contract.WhereStartsWith:
		return some(compare(strings.HasPrefix))
	case contract.WhereEndsWith:
		return some(compare(strings.HasSuffix))
	case contract.WhereEmpty:
		return len(values) == 0
	case contract.WhereNotEmpty:
		return len(values) > 0
	case contract.WhereMoreThan:
		return some(number(func(n, with float64) bool { return n > with }))
	case contract.WhereLessThan:
		return some(number(func(n, with float64) bool { return n < with }))
	case contract.WhereNewer:
		return some(day(time.Time.After))
	case contract.WhereOlder:
		return some(day(time.Time.Before))
	}
	return false
}

// lookOf uses only facts in the copy, or the value itself when it is visible.
// Only signs that can be checked on the same single value are conditions.
func lookOf(is string, v both) []string {
	if facts, ok := v.seen.(map[string]any); ok {
		if is == contract.WhereMailDomain {
			domain, _ := facts["domain_type"].(string)
			return []string{domain}
		}
		shape, _ := facts["looks"].(string)
		// The copy can come directly from masking or through JSON.
		signs, _ := facts["signs"].([]string)
		decoded, _ := facts["signs"].([]any)
		if slices.Contains(signs, masking.PromotionalWord) || slices.Contains(decoded, any(masking.PromotionalWord)) {
			return []string{shape, masking.PromotionalWord}
		}
		return []string{shape}
	}
	text, ok := v.real.(string)
	if !ok || !reflect.DeepEqual(v.real, v.seen) {
		return nil
	}
	looks, domain := masking.Looks(text)
	if is == contract.WhereMailDomain {
		return []string{domain}
	}
	return append([]string{looks}, masking.Signs(text)...)
}

func numberOf(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return n, err == nil
	}
	return 0, false
}

// itemForm is the form of the details the stage takes from each thing of its list, or of the
// others. In a block a stage runs for one thing, and that is worked out as any other source is.
func (s *System) itemForm(form []contract.TaskInput, items bool) []contract.TaskInput {
	return slices.DeleteFunc(slices.Clone(form), func(in contract.TaskInput) bool {
		return items != (s.Each != nil && slices.ContainsFunc(s.Given, func(g Given) bool { return g.Key == in.Key && g.Item != "" }))
	})
}

// fillEach binds the stage's details for every thing in rows. shared are the details that are the
// same for all, checked, but for those in left.
func (e *Engine) fillEach(p *Plan, s *System, d Def, part Part, shared map[string]any, left []string, rows []both, searcher *index.Searcher) error {
	s.Spec = part.Task
	if s.LeftOut != nil {
		return nil
	}
	if len(rows) > contract.MaxStepItems {
		s.Blocked = note(i18n.F("%s gives more than %s to go through: add a condition, or ask for fewer.",
			i18n.M(s.Each.Title), i18n.V(strconv.Itoa(contract.MaxStepItems))))
		return nil
	}
	form := s.itemForm(d.Inputs, true)
	var bound []map[string]any
	keys := map[string]bool{}
	for _, row := range rows {
		values := map[string]any{}
		for _, g := range s.Given {
			if g.Item == "" {
				continue
			}
			in := form[slices.IndexFunc(form, func(in contract.TaskInput) bool { return in.Key == g.Key })]
			v, problem := pickFound(row.real, contract.OwnFrom{Value: g.Item, Take: contract.TakeFirst}, in, part, s.Each.Conn != s.Conn)
			if problem == nil {
				problem = p.carried(row, g.Item, contract.TakeFirst, s.Each.Conn, s)
			}
			if problem == nil && empty(v) && in.Required {
				problem = note(i18n.F("Something from %s has nothing for %s: add a condition that leaves it out.", i18n.M(s.Each.Title), i18n.M(in.Label)))
			}
			if problem != nil {
				s.Blocked = problem
				return nil
			}
			values[g.Key] = v
		}
		if s.Blocked = strayed(form, values, func(key string) string {
			i := slices.IndexFunc(s.Given, func(g Given) bool { return g.Key == key })
			if key == "" || i < 0 {
				return ""
			}
			return s.Given[i].Item
		}, row.real, s.Each.Title); s.Blocked != nil {
			return nil
		}
		checked, none, err := check(ownForm(form, s.Given), values, e.cfg.Now())
		if err != nil {
			return err
		}
		maps.Copy(checked, shared)
		none = append(none, left...)
		maps.DeleteFunc(checked, func(k string, v any) bool { return slices.Contains(none, k) || empty(v) })
		sent, msg := bindAction(d.Inputs, checked, part.Conn, actionOf(part), searcher)
		if msg != nil {
			s.LeftOut = msg
			return nil
		}
		for _, in := range d.Inputs {
			if m, ok := sent[in.Key].(map[string]any); ok && contract.IsIndexKind(in.Type) {
				sent[in.Key] = m[sendKey]
			}
		}
		for k := range sent {
			keys[k] = true
		}
		if !slices.ContainsFunc(bound, func(x map[string]any) bool { return reflect.DeepEqual(x, sent) }) {
			bound = append(bound, sent)
		}
	}
	step := part.Task.Steps[0]
	step.Each, step.Input = "input."+eachKey, map[string]string{}
	items := make([]any, len(bound))
	for i, row := range bound {
		for k := range keys {
			step.Input[k] = "item[" + strconv.Quote(k) + "]"
			if _, ok := row[k]; !ok {
				row[k] = nil // it is not sent for this one
			}
		}
		items[i] = row
	}
	s.Spec.Steps, s.Bound = []contract.Step{step}, map[string]any{eachKey: items}
	return nil
}

// fillAll binds the details of the stage, for each thing of its list when it goes through one.
func (e *Engine) fillAll(p *Plan, s *System, d Def, part Part, checked map[string]any, left []string, rows []both, searcher *index.Searcher) error {
	if s.Each != nil {
		return e.fillEach(p, s, d, part, checked, left, rows, searcher)
	}
	if err := checkTeams(d, checked, searcher); err != nil {
		return err
	}
	if s.LeftOut == nil {
		d.Inputs, checked, left, s.LeftOut = d.form(part, checked, left, e.cfg.Now())
	}
	s.fill(d, part, checked, left, searcher)
	return nil
}

// eachDetails checks the list the step goes through, and what it takes from each thing in it.
func (b *ownBuild) eachDetails(s contract.OwnStep, d Def) *i18n.Msg {
	src := b.stages[slices.IndexFunc(b.stages, func(x Stage) bool { return x.Key == s.Each.Step })]
	a := src.Def.ActionOf()
	if a == nil {
		return nil // that step has a problem of its own
	}
	at := func(path string) string {
		if s.Each.List == "" {
			return path
		}
		return s.Each.List + "." + path
	}
	if !givesList(a, s.Each.List) {
		return note(i18n.F("%s gives no list at %s.", i18n.M(src.Def.Title), i18n.V(s.Each.List)))
	}
	paths := []string{}
	for _, w := range s.Each.Where {
		paths = append(paths, at(w.Field))
	}
	for _, k := range sortedOwn(s.Input) {
		if item := s.Input[k].Item; item != "" {
			paths = append(paths, at(item))
		}
	}
	for _, p := range paths {
		if !gives(a, p) {
			return note(i18n.F("%s gives no %s.", i18n.M(src.Def.Title), i18n.V(p)))
		}
	}
	return nil
}

// facts1 notes on a stage of version 1 the facts its conditions read. Using one its step does not
// ask for is a problem.
func (b *ownBuild) facts1(st Stage) (Stage, *i18n.Msg) {
	of := func(step string) *Shape {
		x := b.built(step)
		if x == nil || x.Def.ActionOf() == nil {
			return nil
		}
		return actionShape(x.Def, x.Input)
	}
	for _, k := range sortedOwn(st.Input) {
		if from := st.Input[k].From; from != nil {
			if problem := of(from.Step).At(from.Value).unasked(); problem != nil {
				return st, problem
			}
		}
	}
	if st.Each == nil {
		return st, nil
	}
	item := of(st.Each.Step).At(st.Each.List)
	st.facts = factsIn(item, st.Each.Where)
	paths := []string{}
	for _, w := range st.Each.Where {
		paths = append(paths, w.Field)
	}
	for _, k := range sortedOwn(st.Input) {
		if at := st.Input[k].Item; at != "" {
			paths = append(paths, at)
		}
	}
	for _, path := range paths {
		if problem := item.At(path).unasked(); problem != nil {
			return st, problem
		}
	}
	return st, nil
}

// schemaAt walks the action's output schema to the path, through lists. known is false where the
// schema does not say what is there.
func schemaAt(a *contract.Action, path string) (p map[string]any, there, known bool) {
	p = a.OutputSchema
	if p == nil {
		return nil, true, false
	}
	for _, k := range splitPath(path) {
		p = throughLists(p)
		props, _ := p["properties"].(map[string]any)
		if len(props) == 0 {
			return nil, true, false
		}
		child, ok := props[k].(map[string]any)
		if !ok {
			more, said := p["additionalProperties"]
			return nil, said && more != false, false
		}
		p = child
	}
	return p, true, true
}

func throughLists(p map[string]any) map[string]any {
	for {
		items, ok := p["items"].(map[string]any)
		if !ok {
			return p
		}
		p = items
	}
}

// gives says the action's output has the path, as far as its schema tells.
func gives(a *contract.Action, path string) bool {
	_, there, _ := schemaAt(a, path)
	return there
}

func givesList(a *contract.Action, path string) bool {
	p, there, known := schemaAt(a, path)
	if !known {
		return there
	}
	// A list may also stand further out, on the way to an object in each of its things.
	if hasType(p, "array") || p["items"] != nil {
		return true
	}
	for i := strings.LastIndex(path, "."); i > 0; i = strings.LastIndex(path[:i], ".") {
		if q, _, _ := schemaAt(a, path[:i]); q["items"] != nil {
			return true
		}
	}
	return a.OutputSchema["items"] != nil || p["type"] == nil
}

// daysAgo is the date n days before now as the detail takes it.
func daysAgo(in contract.TaskInput, n int, now time.Time) (any, *i18n.Msg) {
	day := time.Date(now.Year(), now.Month(), now.Day()-n, 0, 0, 0, 0, now.Location())
	switch in.Type {
	case "text", "date":
		return day.Format(time.DateOnly), nil
	case "datetime":
		return day.Format(time.RFC3339), nil
	}
	return nil, note(i18n.F("%s does not take a date.", i18n.M(in.Label)))
}

// EachWords say in words what a step goes through and which things it picks. label names a field
// of them; nil makes a name from the field's key.
func EachWords(each contract.OwnEach, title i18n.Msg, conn string, label func(field string) i18n.Msg) []i18n.Msg {
	out := []i18n.Msg{i18n.F("For each one from %s in %s", title, i18n.V(conn))}
	if conn == "" {
		out[0] = i18n.F("For each one from %s", title)
	}
	for _, w := range each.Where {
		out = append(out, WhereWords(w, label))
	}
	return out
}

// lookWords is a word of WhereLooks or WhereMailDomain in words.
func lookWords(word string) i18n.Msg {
	switch word {
	case masking.ShapeNumber:
		return i18n.F("a number")
	case masking.ShapeRandom:
		return i18n.F("random letters")
	case masking.ShapeWordAndNumber:
		return i18n.F("a word and a number")
	case masking.PromotionalWord:
		return i18n.F("a promotional word")
	case masking.ShapeWord:
		return i18n.F("a word")
	case masking.DomainPublic:
		return i18n.F("a public mail provider")
	case masking.DomainDisposable:
		return i18n.F("a throwaway mail provider")
	case masking.DomainOwn:
		return i18n.F("a domain of its own")
	}
	return i18n.V(word)
}

// WhereWords says the condition in words.
func WhereWords(w contract.OwnWhere, label func(field string) i18n.Msg) i18n.Msg {
	name := i18n.V(preview.Humanize(w.Field))
	if label != nil {
		name = label(w.Field)
	}
	switch w.Is {
	case contract.WhereEmpty:
		return i18n.F("Only when %s is empty", name)
	case contract.WhereNotEmpty:
		return i18n.F("Only when %s is not empty", name)
	case contract.WhereNewer, contract.WhereOlder:
		n, _ := w.Value.(float64)
		if w.Is == contract.WhereNewer {
			return i18n.F("Only when %s is in the last %s", name, i18n.P(int(n), "%d day", "%d days"))
		}
		return i18n.F("Only when %s is more than %s ago", name, i18n.P(int(n), "%d day", "%d days"))
	}
	var values i18n.Msg
	for i, v := range w.Values() {
		word := i18n.V("“" + preview.Words(v) + "”")
		if s, ok := v.(string); ok && (w.Is == contract.WhereLooks || w.Is == contract.WhereMailDomain) {
			word = lookWords(s)
		} else if _, ok := v.(string); !ok {
			word = i18n.V(preview.Words(v))
		}
		if i == 0 {
			values = word
		} else {
			values = i18n.F("%s or %s", values, word)
		}
	}
	switch w.Is {
	case contract.WhereIsNot:
		return i18n.F("Only when %s is not %s", name, values)
	case contract.WhereContains:
		return i18n.F("Only when %s contains %s", name, values)
	case contract.WhereContainsNot:
		return i18n.F("Only when %s does not contain %s", name, values)
	case contract.WhereStartsWith:
		return i18n.F("Only when %s starts with %s", name, values)
	case contract.WhereEndsWith:
		return i18n.F("Only when %s ends with %s", name, values)
	case contract.WhereMoreThan:
		return i18n.F("Only when %s is more than %s", name, values)
	case contract.WhereLessThan:
		return i18n.F("Only when %s is less than %s", name, values)
	case contract.WhereLooks:
		return i18n.F("Only when %s looks like %s", name, values)
	case contract.WhereMailDomain:
		return i18n.F("Only when %s is at %s", name, values)
	}
	return i18n.F("Only when %s is %s", name, values)
}

// FieldLabel names a field of the things in the list at list, by the action's output schema.
func FieldLabel(a *contract.Action, list, field string) i18n.Msg {
	if a != nil {
		path := field
		if list != "" {
			path = list + "." + field
		}
		if p, _, known := schemaAt(a, path); known {
			if s, _ := p[contract.WordTitle].(string); s != "" {
				return i18n.M(s)
			}
		}
	}
	return i18n.V(preview.Humanize(field))
}
