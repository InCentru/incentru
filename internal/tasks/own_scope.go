// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"html"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/values"
)

// Worked is told of a value that a text or a formula made from values hidden from whoever asked for
// the plan: seen are those values as they see them, and field is the detail it is for. From then on
// real is hidden from them too.
type Worked func(seen []any, field string, real any)

// scope is what the steps of an own task of version 2 can work with: the answers, what earlier
// steps gave and, inside a block, the thing in hand. Each value goes with the copy of it that
// whoever asked for the plan may see, so that a value they are not given stays hidden through
// every step.
type scope struct {
	p *Plan
	// step is the system of an earlier step that gives something, or nil.
	step func(key string) *System
	// item is the thing in hand, and hands the things of the blocks around the step, by the key of
	// the block.
	item  *both
	hands map[string]*both
}

// waits says a value comes from a step that has not run yet.
var errWaits = errors.New("the step has not run yet")

// problem is why a value cannot be used, in words for a person.
type problem struct{ msg i18n.Msg }

func (p *problem) Error() string { return p.msg.English() }

func whyNot(m i18n.Msg) error { return &problem{m} }

func msgOf(err error) *i18n.Msg {
	var p *problem
	if errors.As(err, &p) {
		return &p.msg
	}
	return note(i18n.V(err.Error()))
}

// gave is what the step with the key gave. It is errWaits while the step has not run.
func (sc scope) gave(key string) (both, error) {
	if x, ok := sc.hands[key]; ok {
		return both{map[string]any{contract.BlockItem: x.real}, map[string]any{contract.BlockItem: x.seen}}, nil
	}
	src := sc.step(key)
	if src == nil {
		return both{}, whyNot(i18n.F("The task changed since it was planned."))
	}
	return sc.gaveOf(src)
}

// gaveOf is gave for a step's own system. In a block of one action the step has the block's key.
func (sc scope) gaveOf(src *System) (both, error) {
	if src.Each != nil {
		return sc.blockGave(src)
	}
	if src.Table != "" || src.Tables != nil {
		return sc.allOf(src)
	}
	out, state := src.output()
	switch state {
	case StatePending:
		return both{}, errWaits
	case StateFailed:
		return both{}, whyNot(src.unreadMsg())
	}
	seen, ok := sc.p.seenOf(src, out)
	if !ok {
		return both{}, whyNot(i18n.F("The task changed since it was planned."))
	}
	return both{out, seen}, nil
}

// allOf is what a list step gave, with every thing of its kept table.
func (sc scope) allOf(s *System) (both, error) {
	s.copyLock.Lock()
	defer s.copyLock.Unlock()
	if s.gives != nil {
		return *s.gives, nil
	}
	read := func(id string) ([]both, error) {
		t, err := sc.p.open.table(id)
		if err != nil {
			return nil, whyNot(s.unreadMsg())
		}
		return inMemory(t)
	}
	var x both
	if s.Tables == nil {
		all, err := read(s.Table)
		if err != nil {
			return both{}, err
		}
		x = listOut(all)
	} else {
		out, _ := s.output()
		x = both{out, s.listSeen}
		for _, name := range slices.Sorted(maps.Keys(s.Tables)) {
			all, err := read(s.Tables[name])
			if err != nil {
				return both{}, err
			}
			list := listOut(all)
			x = both{withField(x.real, name, fieldOf(list.real, listItems)), withField(x.seen, name, fieldOf(list.seen, listItems))}
		}
	}
	s.gives = &x
	return x, nil
}

// unreadMsg says a later step cannot have what this one gives.
func (s *System) unreadMsg() i18n.Msg {
	if s.Conn == "" {
		return i18n.F("%s could not be done, and a later step needs it.", i18n.M(s.Spec.Title))
	}
	return i18n.F("%s could not be read in %s, and a later step needs it.", i18n.M(s.Spec.Title), i18n.V(s.Conn))
}

// seenOf is copyOf, worked out once for each step: a list can be long, and many things can use it.
func (p *Plan) seenOf(src *System, out any) (any, bool) {
	if !p.BySeen || out == nil {
		return out, true
	}
	if src.List != nil || src.Watch {
		return src.listSeen, src.listSeen != nil
	}
	src.copyLock.Lock()
	defer src.copyLock.Unlock()
	if src.copied == nil || !sameOut(src.copied.real, out) {
		seen, ok := p.copyOf(src, out)
		if !ok {
			return nil, false
		}
		src.copied = &both{out, seen}
	}
	return src.copied.seen, true
}

// sameOut says a and b are the same output, by where it is kept.
func sameOut(a, b any) bool {
	x, y := reflect.ValueOf(a), reflect.ValueOf(b)
	if !x.IsValid() || !y.IsValid() || x.Kind() != y.Kind() {
		return false
	}
	switch x.Kind() {
	case reflect.Map, reflect.Slice:
		return x.Len() == y.Len() && x.UnsafePointer() == y.UnsafePointer()
	}
	return false
}

// answer is what was given for the task's question, for the system s, or nil for no system.
// Placeholders in it are filled in for that system, and seen keeps them.
func (sc scope) answer(e *Engine, key string, s *System) (both, error) {
	if s != nil {
		if a, ok := s.Answers[key]; ok {
			return a.both(), nil
		}
	}
	given := sc.p.req.Inputs
	if given == nil {
		given = sc.p.Inputs // the run started later, from what was kept of it
	}
	v, ok := given[key]
	if !ok || empty(v) {
		v = sc.p.askDefault(key)
	}
	if empty(v) {
		return both{}, nil
	}
	if in, _ := inputBy(sc.p.form, key); in.Type != "" {
		checked, _, err := check(givenOnly([]contract.TaskInput{in}, nil), map[string]any{key: v}, sc.p.Created)
		if err != nil {
			return both{}, whyNot(*problemOf(err))
		}
		v = checked[key]
	}
	if sc.p.prepare == nil || s == nil || s.Conn == "" {
		return both{v, v}, nil
	}
	filled, err := sc.p.prepare(s.Conn, map[string]any{key: v})
	if err != nil {
		return both{}, whyNot(i18n.F("%s", i18n.V(err.Error())))
	}
	return both{filled[key], v}, nil
}

// Answer is an answer as it is sent to one system. Hidden says whoever gave it does not see it as
// it is.
type Answer struct {
	Value  any  `json:"value"`
	Hidden bool `json:"hidden,omitempty"`
}

func (a Answer) both() both {
	if a.Hidden {
		return both{a.Value, hidden{}}
	}
	return both{a.Value, a.Value}
}

// keepAnswers keeps the answers a text or a formula that waits for a step will need: what fills
// them in for the system is gone when the run starts later.
func (s *System) keepAnswers(e *Engine, sc scope) {
	for _, g := range s.Given {
		if g.Text == "" && g.Formula == "" {
			continue
		}
		for _, r := range g.Reads() {
			if r.Path[0] != values.NameAsk {
				continue
			}
			x, err := sc.answer(e, r.Path[1], s)
			if err != nil {
				continue // the detail itself says so when it is worked out
			}
			if s.Answers == nil {
				s.Answers = map[string]Answer{}
			}
			s.Answers[r.Path[1]] = Answer{Value: x.real, Hidden: x.hides()}
		}
	}
}

// TakesFrom says a detail, a condition or the list of the step uses what the step with the key
// gave.
func (s *System) TakesFrom(key string) bool {
	step := contract.OwnStep{If: s.If, List: s.List, Input: map[string]contract.OwnValue{}}
	for _, g := range s.Given {
		step.Input[g.Key] = g.OwnValue
	}
	if s.Each != nil {
		step.Each = &s.Each.OwnEach
	}
	return uses(step, key)
}

// root is the value a path starts from, and what is left of the path.
func (sc scope) root(e *Engine, path []string, s *System) (both, []string, error) {
	switch path[0] {
	case values.NameToday:
		day := sc.p.Created.Format(time.DateOnly)
		return both{day, day}, path[1:], nil
	case values.NameItem:
		if sc.item == nil {
			return both{}, nil, whyNot(i18n.F("The task changed since it was planned."))
		}
		return *sc.item, path[1:], nil
	case values.NameAsk:
		x, err := sc.answer(e, path[1], s)
		return x, path[2:], err
	}
	if len(path) > 2 && path[2] == contract.ListCounts {
		// The numbers are in the plan, however long the lists are.
		if src := sc.source(path[1]); src != nil && src.Tables != nil {
			out, _ := src.output()
			return both{out, src.listSeen}, path[2:], nil
		}
	}
	x, err := sc.gave(path[1])
	return x, path[2:], err
}

// thingAtPath is the value at the path without going through a list: a list there is itself.
func thingAtPath(x both, path []string) both {
	for _, k := range path {
		m, ok := x.real.(map[string]any)
		if !ok {
			return both{}
		}
		if _, there := m[k]; !there {
			return both{}
		}
		x = both{m[k], fieldOf(x.seen, k)}
	}
	return x
}

// severalMsg says a detail takes one value where there are several.
func severalMsg(path []string) i18n.Msg {
	return i18n.F("There are several values of %s, and only one can be used here.", i18n.V(preview.Humanize(path[len(path)-1])))
}

// one is the only value at the path: a second one that is not the same is a problem. One the AI tool
// sees only as a placeholder is never the same as one it can read. It is empty when there is none.
func one(x both, path, name []string) (both, error) {
	var found *both
	for _, v := range bothAt(x, path) {
		if empty(v.real) {
			continue
		}
		if found != nil && !(reflect.DeepEqual(found.real, v.real) && reflect.DeepEqual(found.view(), v.view())) {
			return both{}, whyNot(severalMsg(name))
		}
		if found == nil {
			found = &v
		}
	}
	if found == nil {
		return both{}, nil
	}
	return *found, nil
}

// hides says some value in x is not seen as it is.
func (x both) hides() bool { return !reflect.DeepEqual(x.real, x.seen) }

// may says why a value in x may not be sent to the system s, or nil.
func (p *Plan) may(x both, s *System) error {
	if !p.ByCarry || s.Conn == "" || !x.hides() {
		return nil
	}
	if p.carry == nil {
		return whyNot(i18n.F("The task changed since it was planned."))
	}
	switch v := x.real.(type) {
	case []any:
		for i, y := range v {
			if err := p.may(both{y, itemOf(x.seen, i, len(v))}, s); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		for _, k := range sortedKeys(v) {
			if err := p.may(both{v[k], fieldOf(x.seen, k)}, s); err != nil {
				return err
			}
		}
		return nil
	}
	if !empty(x.real) && !p.carry(s.Conn, x.real, x.seen) {
		return whyNot(i18n.F("A value from an earlier step may not be used in %s.", i18n.V(s.Conn)))
	}
	return nil
}

// result is a value a text or a formula made from the values read. When one of them is hidden, so
// is the result. fixed are the texts of the formula itself, which are not.
func (sc scope) result(real any, field string, read []both, fixed []string) both {
	var seen []any
	for _, x := range read {
		if x.hides() {
			seen = append(seen, x.seen)
		}
	}
	if len(seen) == 0 {
		return both{real, real}
	}
	if sc.p.worked != nil {
		tellWorked(real, func(v any) {
			if text, ok := v.(string); !ok || !slices.Contains(fixed, text) {
				sc.p.worked(seen, field, v)
			}
		})
	}
	return both{real, hidden{}}
}

// tellWorked visits the plain values in v, but for yes and no.
func tellWorked(v any, visit func(any)) {
	switch x := v.(type) {
	case []any:
		for _, y := range x {
			tellWorked(y, visit)
		}
	case map[string]any:
		for _, k := range sortedKeys(x) {
			tellWorked(x[k], visit)
		}
	case string, float64:
		visit(x)
	}
}

// text puts together a text with values in it, for the detail g of the system s.
func (sc scope) text(e *Engine, g Given, s *System) (both, error) {
	if g.Worded != nil {
		return sc.worded(e, g, s)
	}
	parts, err := values.ParseText(g.Text)
	if err != nil {
		return both{}, err
	}
	if len(parts) == 1 && parts[0].Path != nil {
		// A value alone is itself, also a list.
		x, rest, err := sc.root(e, parts[0].Path, s)
		if err != nil {
			return both{}, err
		}
		if v := thingAtPath(x, rest); !scalar(v.real) {
			return v, sc.p.may(v, s)
		}
		v, err := one(x, rest, parts[0].Path)
		if err != nil {
			return both{}, err
		}
		return v, sc.p.may(v, s)
	}
	var read []both
	var missing []string
	words := false
	found := make([]string, len(parts))
	for i, p := range parts {
		if p.Path == nil {
			words = true
			continue
		}
		x, rest, err := sc.root(e, p.Path, s)
		if err != nil {
			return both{}, err
		}
		v, err := one(x, rest, p.Path)
		if err != nil {
			return both{}, err
		}
		if err := sc.p.may(v, s); err != nil {
			return both{}, err
		}
		word, ok := values.PlainWord(v.real)
		if !ok {
			return both{}, whyNot(i18n.F("%s is not one value, and a text takes one.", i18n.V(preview.Humanize(p.Path[len(p.Path)-1]))))
		}
		if word == "" {
			missing = p.Path
			continue
		}
		found[i], read = word, append(read, v)
	}
	if !words && len(read) == 1 {
		return read[0], nil
	}
	if g.Query != "" && g.Query != QueryHTML && missing != nil && (words || len(read) == 0) {
		return both{}, whyNot(i18n.F("%s is empty, and %s needs it.", i18n.V(preview.Humanize(missing[len(missing)-1])), i18n.M(g.Label)))
	}
	var out strings.Builder
	for i, p := range parts {
		if p.Path == nil {
			out.WriteString(p.Words)
			continue
		}
		out.WriteString(Escaped(g.Query, found[i]))
	}
	return sc.result(out.String(), g.Key, read, nil), nil
}

// Escaped is a value as it stands in a text with a grammar of its own.
func Escaped(query, word string) string {
	if query == QueryHTML {
		return html.EscapeString(word)
	}
	names := map[string]string{contract.QueryLDAP: "ldap_escape", contract.QueryDN: "dn_escape"}
	if name := names[query]; name != "" {
		word, _ = values.ApplyTransforms(word, []string{name})
	}
	return word
}

// apartMsg is why a formula is not worked out over a hidden value. It is the same whatever the
// value is.
func apartMsg() i18n.Msg {
	return i18n.F("A formula would show a part of a value that is hidden from the AI tool.")
}

// formula works out a formula, for the detail g of the system s.
func (sc scope) formula(ctx context.Context, e *Engine, g Given, s *System) (both, error) {
	f, err := values.ParseFormula(g.Formula)
	if err != nil {
		return both{}, err
	}
	out, read, err := sc.work(ctx, e, f, s)
	if err != nil {
		return both{}, err
	}
	return sc.result(out, g.Key, read, f.Texts), nil
}

// work is what the formula comes to, for the system s, and the values it read.
func (sc scope) work(ctx context.Context, e *Engine, f *values.Formula, s *System) (out any, read []both, err error) {
	asked, steps := map[string]any{}, map[string]any{}
	names := map[string]any{values.NameAsk: asked, values.NameSteps: steps}
	for _, r := range f.Refs {
		x, rest, err := sc.root(e, r.Path, s)
		if err != nil {
			return nil, nil, err
		}
		switch r.Path[0] {
		case values.NameAsk:
			asked[r.Path[1]] = x.real
		case values.NameSteps:
			steps[r.Path[1]] = x.real
		default:
			names[r.Path[0]] = x.real
		}
		v := both{allAt(x.real, rest), allAt(x.seen, rest)}
		if r.Size && !scalar(v.real) {
			continue // how many there are is no value of theirs
		}
		if v.hides() && !f.Whole {
			return nil, nil, whyNot(apartMsg())
		}
		if err := sc.p.may(v, s); err != nil {
			return nil, nil, err
		}
		read = append(read, v)
	}
	if slices.ContainsFunc(read, both.hides) {
		if slices.ContainsFunc(read, both.tooLong) {
			return nil, nil, whyNot(i18n.F("A value that is hidden from the AI tool is too long for a formula."))
		}
		var blanked map[string]any
		if blanked, err = sc.blanked(e, f, s); err != nil {
			return nil, nil, err
		}
		out, err = f.EvalWhole(ctx, names, blanked)
	} else {
		out, err = f.Eval(ctx, names)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, whyNot(i18n.F("The formula %s cannot be worked out: %s.", i18n.V("“"+cutText(f.Source, 120)+"”"), formulaWhy(err)))
	}
	return out, read, nil
}

// tooLong says a hidden value in x is longer than a formula takes.
func (x both) tooLong() bool {
	switch v := x.real.(type) {
	case []any:
		for i, y := range v {
			if (both{y, itemOf(x.seen, i, len(v))}).tooLong() {
				return true
			}
		}
	case map[string]any:
		for k, y := range v {
			if (both{y, fieldOf(x.seen, k)}).tooLong() {
				return true
			}
		}
	case string:
		return len(v) > values.MaxHiddenValue && x.hides()
	}
	return false
}

// blanked are the names the formula reads, with only the places it names and with the hidden
// values there left empty.
func (sc scope) blanked(e *Engine, f *values.Formula, s *System) (map[string]any, error) {
	type source struct {
		x     both
		paths [][]string
	}
	from := map[string]*source{}
	for _, r := range f.Refs {
		x, rest, err := sc.root(e, r.Path, s)
		if err != nil {
			return nil, err
		}
		key := strings.Join(r.Path[:len(r.Path)-len(rest)], ".")
		if from[key] == nil {
			from[key] = &source{x: x}
		}
		from[key].paths = append(from[key].paths, rest)
	}
	asked, steps := map[string]any{}, map[string]any{}
	names := map[string]any{values.NameAsk: asked, values.NameSteps: steps}
	for key, src := range from {
		v := src.x.blank(src.paths)
		switch name, k, _ := strings.Cut(key, "."); name {
		case values.NameAsk:
			asked[k] = v
		case values.NameSteps:
			steps[k] = v
		default:
			names[name] = v
		}
	}
	return names, nil
}

// blank is what stands at the paths in x, with nothing in place of what is hidden. A list keeps
// its length and a value its kind.
func (x both) blank(paths [][]string) any {
	all := slices.ContainsFunc(paths, func(p []string) bool { return len(p) == 0 })
	switch v := x.real.(type) {
	case []any:
		out := make([]any, len(v))
		for i, y := range v {
			out[i] = both{y, itemOf(x.seen, i, len(v))}.blank(paths)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, y := range v {
			var inner [][]string
			if all {
				inner = [][]string{nil}
			}
			for _, p := range paths {
				if len(p) > 0 && p[0] == k {
					inner = append(inner, p[1:])
				}
			}
			if inner != nil {
				out[k] = both{y, fieldOf(x.seen, k)}.blank(inner)
			}
		}
		return out
	}
	if !x.hides() {
		return x.real
	}
	switch x.real.(type) {
	case string:
		return ""
	case bool:
		return false
	case nil:
		return nil
	}
	return float64(0)
}

// allAt is all that stands at the path, with a list for each list on the way.
func allAt(v any, path []string) any {
	if len(path) == 0 {
		return v
	}
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = allAt(y, path)
		}
		return out
	case map[string]any:
		return allAt(x[path[0]], path[1:])
	case hidden:
		return x
	}
	return nil
}

func formulaWhy(err error) i18n.Msg {
	switch {
	case errors.Is(err, values.ErrFormulaSize):
		return i18n.F("the result is too large")
	case errors.Is(err, values.ErrFormulaCost):
		return i18n.F("it takes too long")
	case errors.Is(err, values.ErrFormulaZero):
		return i18n.F("it divides by zero")
	case errors.Is(err, values.ErrFormulaIndex):
		return i18n.F("a list in it has fewer items")
	}
	return i18n.F("something in it is missing or is not of the kind it needs")
}

// taken is what a detail takes from an earlier step or from the thing in hand. A value the AI tool
// sees only as a placeholder and one it can read count as two, also when they are equal.
func (sc scope) taken(e *Engine, g Given, in contract.TaskInput, part Part, s *System) (both, error) {
	path, take := sourcePath(g.OwnValue), ""
	if g.From != nil {
		take = g.From.Take
	}
	x, rest, err := sc.root(e, path, s)
	if err != nil {
		return both{}, err
	}
	elsewhere := g.Conn != s.Conn
	var all []both
	var hides []bool // of each in all, before it is written the way the detail takes it
	for _, v := range bothAt(x, rest) {
		if empty(v.real) || !scalar(v.real) {
			continue
		}
		if elsewhere && in.Type == index.KindPerson && !strings.Contains(plainText(v.real), "@") {
			return both{}, whyNot(i18n.F("%s is not an email address, and only an address names a person in another system.", i18n.V(plainText(v.real))))
		}
		hid := v.hides()
		if v.real = as(v.real, in, part); v.seen != any(hidden{}) && scalar(v.seen) {
			v.seen = as(v.seen, in, part)
		}
		twice := false
		for i, y := range all {
			twice = twice || hides[i] == hid && reflect.DeepEqual(y.real, v.real)
		}
		if !twice {
			all, hides = append(all, v), append(hides, hid)
		}
	}
	switch {
	case len(all) == 0:
		return both{}, nil
	case take == "" && len(all) > 1:
		return both{}, whyNot(severalMsg(path))
	case take != contract.TakeAll:
		all = all[:1]
	case len(all) > contract.MaxOwnThings:
		return both{}, whyNot(i18n.F("An earlier step found more than %s values for %s.", i18n.V(strconv.Itoa(contract.MaxOwnThings)), i18n.M(in.Label)))
	}
	out := both{make([]any, len(all)), make([]any, len(all))}
	for i, v := range all {
		if err := sc.p.may(v, s); err != nil {
			return both{}, err
		}
		out.real.([]any)[i], out.seen.([]any)[i] = v.real, v.seen
	}
	if !in.Many && in.Type != "list" {
		return all[0], nil
	}
	return out, nil
}

// sourcePath is the place a detail with From or Item takes its value from.
func sourcePath(v contract.OwnValue) []string {
	if r := v.Reads(); len(r) == 1 {
		return r[0].Path
	}
	return []string{values.NameItem}
}

// worksOut adds to known what the details of a step of version 2 come to. It reports whether one of
// them waits for a step that has not run yet. The step is blocked when one cannot be worked out,
// and left out when an earlier step has nothing for a detail it needs.
func (s *System) worksOut(ctx context.Context, e *Engine, sc scope, form []contract.TaskInput, known map[string]any, part Part) (later bool, err error) {
	s.handed = nil
	for _, g := range s.Given {
		in, _ := inputBy(form, g.Key)
		var v both
		var err error
		switch {
		case g.From != nil || g.Item != "":
			v, err = sc.taken(e, g, in, part, s)
		case g.Text != "":
			v, err = sc.text(e, g, s)
		case g.Formula != "":
			v, err = sc.formula(ctx, e, g, s)
		default:
			continue
		}
		switch {
		case errors.Is(err, errWaits):
			later = true
			continue
		case ctx.Err() != nil:
			return false, ctx.Err()
		case err != nil:
			s.Blocked = msgOf(err)
			return false, nil
		}
		handed := sc.handedOf(e, g, v, s) // before v is written the way the detail takes it
		if g.Text != "" || g.Formula != "" {
			v.real = asDetail(v.real, in, part)
		}
		switch {
		case !empty(v.real):
			known[g.Key] = v.real
			s.handed = append(s.handed, handed)
		case !in.Required:
		case g.From != nil:
			s.LeftOut = note(i18n.F("Nothing came from %s.", i18n.M(g.Title)))
			return false, nil
		default:
			s.Blocked = note(i18n.F("There is nothing for %s.", i18n.M(in.Label)))
			return false, nil
		}
	}
	if later {
		s.keepAnswers(e, sc)
	}
	return later, s.apartFromPlace(sc, e, form, known)
}

// apartFromPlace blocks the step when a thing and what it is inside were taken from two different
// things an earlier step found.
func (s *System) apartFromPlace(sc scope, e *Engine, form []contract.TaskInput, known map[string]any) error {
	for _, in := range form {
		a, ok := s.givenOf(in.Key)
		b, okb := s.givenOf(in.Within)
		if !ok || !okb || in.Within == "" || empty(known[in.Key]) || !(a.Item != "" && b.Item != "" || fromOne(a.From, b.From)) {
			continue
		}
		p, q := sourcePath(a.OwnValue), sourcePath(b.OwnValue)
		x, rest, err := sc.root(e, p, s)
		if err != nil {
			continue
		}
		skip := len(p) - len(rest)
		if !sameRow(x.real, strings.Join(rest, "."), strings.Join(q[skip:], ".")) {
			holder, _ := inputBy(form, in.Within)
			s.Blocked = note(i18n.F("The first %s and the first %s that came from %s are not of the same thing.", i18n.M(in.Label), i18n.M(holder.Label), i18n.M(a.Title)))
		}
	}
	return nil
}

func (s *System) givenOf(key string) (Given, bool) {
	i := slices.IndexFunc(s.Given, func(g Given) bool { return g.Key == key })
	if i < 0 {
		return Given{}, false
	}
	return s.Given[i], true
}

// asDetail is what a text or a formula gave, the way the detail takes it.
func asDetail(v any, in contract.TaskInput, part Part) any {
	several := in.Many || in.Type == "list"
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		if !several {
			return x
		}
		out := make([]any, 0, len(x))
		for _, y := range x {
			if scalar(y) {
				y = as(y, in, part)
			}
			if !empty(y) {
				out = append(out, y)
			}
		}
		return out
	case map[string]any:
		return x
	}
	if several {
		if empty(v) {
			return nil
		}
		return []any{as(v, in, part)}
	}
	return as(v, in, part)
}

// sizeAt is how much the list or the object at the path in v holds. ok is false when there is none.
func sizeAt(v any, path []string) (n int, ok bool) {
	for _, k := range path {
		m, isMap := v.(map[string]any)
		if !isMap {
			return 0, false
		}
		v = m[k]
	}
	switch x := v.(type) {
	case []any:
		return len(x), true
	case map[string]any:
		return len(x), true
	}
	return 0, false
}

// judge leaves the step out when one of its conditions does not hold. It reports whether one of
// them waits for a step that has not run yet. A fact that is not known only counts when no other
// condition surely leaves the step out.
func (s *System) judge(e *Engine, sc scope, now time.Time) (later bool) {
	var unknown *i18n.Msg
	for i, c := range s.If {
		x, rest, err := sc.root(e, sourcePath(c.Source()), nil)
		switch {
		case errors.Is(err, errWaits):
			later = true
			continue
		case err != nil && unknown != nil:
			continue
		case err != nil:
			s.Blocked = msgOf(err)
			return false
		}
		if f, ok := s.Facts[conditionKey(i)]; ok && unknownAt(c.Where(), x.real, rest) {
			if unknown == nil {
				unknown = note(i18n.F("%s is not known.", f.Label))
			}
			continue
		}
		list := bothAt(x, rest)
		real, seen := make([]any, len(list)), make([]any, len(list))
		for i, v := range list {
			real[i], seen[i] = v.real, v.seen
		}
		if n, ok := sizeAt(x.real, rest); ok && (c.Is == contract.WhereEmpty || c.Is == contract.WhereNotEmpty) {
			// A list or an object has something in it whatever that is, also when it is hidden.
			real, seen = nil, nil
			if n > 0 {
				real, seen = []any{true}, []any{true}
			}
		}
		field := func(v any) any { return map[string]any{contract.PlainThing: v} }
		if !meets(c.Where(), both{field(real), field(seen)}, now) {
			s.LeftOut, s.unmet = note(sc.p.conditionWords(c)), true
			return false
		}
	}
	if unknown != nil {
		s.LeftOut, s.unmet, s.Unsure = unknown, true, true
		return false
	}
	return later
}
