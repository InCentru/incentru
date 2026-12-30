// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"
	"github.com/InCentru/incentru/contract"
)

// PickFields are the values of a picked thing an input schema's x-field may name.
var PickFields = []string{"id", "email", "login", contract.FieldTitle, contract.FieldRef}

// readsItem matches an expression that names the variable item.
var readsItem = regexp.MustCompile(`(^|[^.\w'"])item\b`)

// CheckTasks checks the steps of a module's tasks beyond what Parse refuses: every expression
// compiles, every required input of a step's action is mapped, every undo gets the inputs its
// action requires, and what every action's input schema says for the form a person fills in is
// something incentru knows. It warns about the inputs that have no title.
func CheckTasks(m *Module) []Problem {
	c := &checker{}
	for _, t := range m.Tasks {
		if t.SignIn != "" {
			if _, err := program(t.SignIn); err != nil {
				c.errorf("tasks."+t.Key+".sign_in", "%q does not compile: %v", t.SignIn, err)
			}
			for _, g := range connRef.FindAllStringSubmatch(t.SignIn, -1) {
				if _, ok := m.Field(g[1] + g[2]); !ok {
					c.errorf("tasks."+t.Key+".sign_in", "it reads conn.%s, which is not a field of the module's form", g[1]+g[2])
				}
			}
		}
		for _, s := range t.Steps {
			where := fmt.Sprintf("tasks.%s.steps.%s", t.Key, s.Key)
			exprs := s.Exprs()
			for _, at := range slices.Sorted(maps.Keys(exprs)) {
				compile := program
				if strings.HasPrefix(at, "show.columns[") {
					compile = columnProgram
				}
				if _, err := compile(exprs[at]); err != nil {
					c.errorf(where+"."+at, "%q does not compile: %v", exprs[at], err)
				}
			}
			if s.Show != nil && s.Each == "" {
				for i, col := range s.Show.Columns {
					if readsItem.MatchString(col.Value) {
						c.errorf(fmt.Sprintf("%s.show.columns[%d]", where, i), "%q reads item, but a table column reads the row as row; item is only bound in a step with each", col.Value)
					}
				}
			}
			a := m.Actions[s.Action]
			if a == nil {
				continue
			}
			c.stepInput(where, s.Action, a, s.Input)
			if s.Undo != nil {
				u := m.Actions[s.Undo.Action]
				switch {
				case u == nil:
				case len(s.Undo.Input) > 0:
					c.stepInput(where+".undo", s.Undo.Action, u, s.Undo.Input)
				default:
					c.stepUndo(where+".undo", s, u)
				}
			}
		}
	}
	for _, w := range m.Watches {
		exprs := w.Exprs()
		for _, at := range slices.Sorted(maps.Keys(exprs)) {
			if _, err := program(exprs[at]); err != nil {
				c.errorf("watches."+w.Key+"."+at, "%q does not compile: %v", exprs[at], err)
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(m.Actions)) {
		u := m.Actions[key].Undo
		if target := m.Actions[u.Action]; target != nil && len(u.Input) == 0 {
			c.actionUndo("actions."+key+".undo", key, m.Actions[key], u.Action, target)
		}
		if len(u.Input) > 0 {
			where := "actions." + key + ".undo"
			for _, f := range slices.Sorted(maps.Keys(u.Input)) {
				if _, err := program(u.Input[f]); err != nil {
					c.errorf(where+".input."+f, "%q does not compile: %v", u.Input[f], err)
				}
			}
			if target := m.Actions[u.Action]; target != nil {
				c.stepInput(where, u.Action, target, u.Input)
			}
		}
		props, _ := m.Actions[key].InputSchema["properties"].(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(props)) {
			p, ok := props[name].(map[string]any)
			if !ok {
				continue
			}
			where := fmt.Sprintf("actions.%s.input_schema.%s", key, name)
			c.formWords(where, m, p)
			c.within(where, m, m.Actions[key], name, p)
		}
		if about := m.Actions[key].About; about != "" && !contract.IsIndexKind(about) && m.Index.List(about) == nil {
			c.errorf("actions."+key, "about is %q, which is neither a kind from the index nor the label of one of the module's lists", about)
		}
	}
	c.titles(m)
	return c.out
}

// formWords checks what an input's schema says for the form a person fills in.
func (c *checker) formWords(where string, m *Module, p map[string]any) {
	kinds := 0
	kind := func(v any, inList bool) {
		k, _ := v.(string)
		switch {
		case !contract.IsIndexKind(k):
			c.errorf(where, "x-kind %q is not a kind from the index", fmt.Sprint(v))
		case inList && k == "person":
			c.errorf(where, "x-kind is a list of kinds of things, and person stands on its own")
		default:
			kinds++
		}
	}
	switch v := p[contract.WordKind].(type) {
	case nil:
	case []any:
		if len(v) == 0 {
			c.errorf(where, "x-kind is an empty list")
		}
		for _, k := range v {
			kind(k, true)
		}
	default:
		kind(v, false)
	}
	if v, ok := p[contract.WordField]; ok {
		f, _ := v.(string)
		switch {
		case !slices.Contains(PickFields, f):
			c.errorf(where, "x-field is one of id, email, login, title and ref")
		case f != contract.FieldTitle && f != contract.FieldRef:
		case slices.Contains(contract.PropertyKinds(p), "person"):
			c.errorf(where, "x-field %s is for things and groups: a person has id, email and login", f)
		case f == contract.FieldRef && kinds > 0:
			c.refs(where, m, p)
		}
		if kinds == 0 {
			c.warnf(where, "x-field says nothing without x-kind")
		}
	}
	for _, w := range []string{contract.WordTitle, contract.WordHelp, contract.WordList} {
		if v, ok := p[w]; ok {
			if s, _ := v.(string); s == "" {
				c.errorf(where, "%s is a text", w)
			}
		}
	}
	for _, w := range []string{contract.WordMore, contract.WordLong} {
		if v, ok := p[w]; ok {
			if _, isBool := v.(bool); !isBool {
				c.errorf(where, "%s is true or false", w)
			}
		}
	}
	if l, _ := p[contract.WordList].(string); l != "" {
		switch x := m.Index.List(l); {
		case x == nil:
			c.errorf(where, "x-list %q is not the label of one of the module's lists", l)
		case !slices.Contains(contract.PropertyKinds(p), x.Kind):
			c.errorf(where, "x-list %q is a list of the kind %s, and x-kind does not name it", l, x.Kind)
		}
	}
	if v, ok := p[contract.WordOptions]; ok {
		names, isMap := v.(map[string]any)
		if !isMap {
			c.errorf(where, "x-options is an object of value to label")
		}
		enum := contract.PropertyEnum(p)
		for _, value := range slices.Sorted(maps.Keys(names)) {
			if s, _ := names[value].(string); s == "" {
				c.errorf(where, "x-options: the label of %q is a text", value)
			}
			if !slices.ContainsFunc(enum, func(e any) bool { return fmt.Sprint(e) == value }) {
				c.errorf(where, "x-options names %q, which is not in the enum", value)
			}
		}
	}
	for _, in := range contract.InnerProperties(p) {
		if _, ok := in.Schema[contract.WordWithin]; ok {
			c.errorf(where+"."+in.Path, "x-within is for the action's own inputs, not for a value inside one")
		}
		c.formWords(where+"."+in.Path, m, in.Schema)
	}
}

// refs checks that every list an input with x-field ref picks from maps ref.
func (c *checker) refs(where string, m *Module, p map[string]any) {
	lists := listsOf(m, p)
	for _, k := range lists {
		if k.Fields["ref"] == "" {
			c.errorf(where, "x-field is ref, and the list %q does not map ref", k.Label)
		}
	}
	if len(lists) == 0 {
		c.errorf(where, "x-field is ref, and the module has no list to pick from that maps it")
	}
}

// listsOf are the module's lists that a property picks from.
func listsOf(m *Module, p map[string]any) []contract.IndexKind {
	if m.Index == nil {
		return nil
	}
	label, _ := p[contract.WordList].(string)
	kinds := contract.PropertyKinds(p)
	var out []contract.IndexKind
	for _, k := range m.Index.Kinds {
		if slices.Contains(kinds, k.Kind) && (label == "" || k.Label == label) {
			out = append(out, k)
		}
	}
	return out
}

// within checks the x-within of the action's input name, and that an input that sends a ref has
// one when its list says what the things are inside: number 12 there is another thing in another
// place.
func (c *checker) within(where string, m *Module, a *contract.Action, name string, p map[string]any) {
	lists := listsOf(m, p)
	v, ok := p[contract.WordWithin]
	if !ok {
		if p[contract.WordField] == contract.FieldRef {
			for _, k := range lists {
				if k.Fields["within"] != "" {
					c.errorf(where, "x-field is ref, and the list %q says what each thing is within: name the input that holds it in x-within", k.Label)
				}
			}
		}
		return
	}
	key, _ := v.(string)
	in := a.InputProperty(key)
	kinds := contract.PropertyKinds(p)
	switch {
	case in == nil || key == name:
		c.errorf(where, "x-within is %q, which is not the key of another input of the action", fmt.Sprint(v))
		return
	case len(kinds) == 0 || slices.Contains(kinds, "person"):
		c.errorf(where, "x-within is for an input that picks a thing or a group, with x-kind")
		return
	case !single(in):
		c.errorf(where, "x-within names %s, which has to be an input of one text or number", key)
	}
	seen := []string{name}
	for at := key; at != ""; at, _ = a.InputProperty(at)[contract.WordWithin].(string) {
		if slices.Contains(seen, at) {
			c.errorf(where, "x-within goes round in a circle: %s", strings.Join(append(seen, at), ", "))
			break
		}
		seen = append(seen, at)
	}
	for _, k := range lists {
		if k.Fields["within"] == "" {
			c.errorf(where, "it has x-within, and the list %q does not map within", k.Label)
		}
	}
	if len(lists) == 0 {
		c.errorf(where, "it has x-within, and the module has no list to pick from that maps within")
	}
}

// single says the property takes one text or number.
func single(p map[string]any) bool {
	types, _ := p["type"].([]any)
	if t, ok := p["type"].(string); ok {
		types = []any{t}
	}
	return !slices.ContainsFunc(types, func(t any) bool { return t == "array" || t == "object" || t == "boolean" })
}

// The longest an input's title should be.
const (
	maxTitleWords = 4
	maxTitleChars = 40
)

// titles warns once about the inputs without a title, and about each title too long for a label.
func (c *checker) titles(m *Module) {
	var none []string
	for _, key := range m.ActionKeys() {
		if m.OnlyForWatch(key) {
			continue
		}
		a := m.Actions[key]
		for _, in := range a.InputKeys() {
			title, _ := a.InputProperty(in)[contract.WordTitle].(string)
			switch {
			case title == "":
				none = append(none, key+"."+in)
			case len(strings.Fields(title)) > maxTitleWords || utf8.RuneCountInString(title) > maxTitleChars:
				c.warnf(fmt.Sprintf("actions.%s.input_schema.%s", key, in),
					"the title %q is long for a label: use at most %d words and %d characters, and x-help for the rest",
					title, maxTitleWords, maxTitleChars)
			}
		}
	}
	const show = 20
	if n := len(none); n > 0 {
		rest := ""
		if n > show {
			none, rest = none[:show], fmt.Sprintf(" and %d more", n-show)
		}
		c.warnf("actions", "%d inputs have no title, the label a person sees on the form: %s%s", n, strings.Join(none, ", "), rest)
	}
}

// stepInput reports the required inputs of an action that a step leaves unmapped, and warns
// about mapped inputs its schema does not describe.
func (c *checker) stepInput(where, action string, a *contract.Action, input map[string]string) {
	props, described := a.InputSchema["properties"].(map[string]any)
	for _, k := range needs(a) {
		if _, ok := input[k]; !ok {
			c.errorf(where, "the step gives the action %q no %q, which it needs", action, k)
		}
	}
	if !described {
		return
	}
	for _, k := range slices.Sorted(maps.Keys(input)) {
		if _, ok := props[k]; !ok {
			c.warnf(where+".input."+k, "the action %q does not describe an input %q", action, k)
		}
	}
}

// needs are the inputs an action cannot run without: those it requires and has no default for.
func needs(a *contract.Action) []string {
	required := slices.Clone(a.Require)
	if r, ok := a.InputSchema["required"].([]any); ok {
		for _, k := range r {
			if s, ok := k.(string); ok && !slices.Contains(required, s) {
				required = append(required, s)
			}
		}
	}
	return slices.DeleteFunc(required, func(k string) bool {
		_, ok := a.Defaults[k]
		return ok
	})
}

// actionUndo checks an action's undo that has no input of its own, which gets the input the
// action was sent. An input the undo needs and the action does not take is an error. One the
// action can run without is a warning, also when the action has a default for it: a default is
// not part of the input that was sent.
func (c *checker) actionUndo(where, action string, a *contract.Action, undo string, target *contract.Action) {
	props, _ := a.InputSchema["properties"].(map[string]any)
	required, always := needs(target), needs(a)
	var missing, optional []string
	for _, k := range required {
		if slices.Contains(always, k) {
			continue
		}
		if _, ok := props[k]; ok || slices.Contains(a.Require, k) {
			optional = append(optional, k)
		} else {
			missing = append(missing, k)
		}
	}
	write := undoWithInput(undo, required, func(k string) bool { return slices.Contains(always, k) })
	switch {
	case len(missing) > 0:
		c.errorf(where, "it gets the input of %q, which has no %s, and %q needs it: write %s, where out is what %q returns",
			action, quoted(missing), undo, write, action)
	case len(optional) > 0:
		c.warnf(where, "it gets the input of %q, which can run without %s, and %q needs it: write %s, where out is what %q returns",
			action, quoted(optional), undo, write, action)
	default:
		return
	}
	c.out[len(c.out)-1].UndoOnly = true
}

// stepUndo checks a step's undo that has no input of its own, which gets the input the step sends.
func (c *checker) stepUndo(where string, s contract.Step, target *contract.Action) {
	required := needs(target)
	sends := func(k string) bool { _, ok := s.Input[k]; return ok }
	missing := slices.DeleteFunc(slices.Clone(required), sends)
	if len(missing) == 0 {
		return
	}
	c.errorf(where, "it gets the input of the step, which has no %s, and %q needs it: write %s, where out is what %q returns",
		quoted(missing), s.Undo.Action, undoWithInput(s.Undo.Action, required, sends), s.Action)
	c.out[len(c.out)-1].UndoOnly = true
}

// undoWithInput is the undo to write instead of one without input: each required input is read
// from the input that was sent when it is always there, or else from the output.
func undoWithInput(action string, required []string, sent func(string) bool) string {
	fields := make([]string, len(required))
	for i, k := range required {
		from := "out.<field>"
		if sent(k) {
			from = "input." + k
		}
		fields[i] = fmt.Sprintf("%q: %q", k, from)
	}
	return fmt.Sprintf(`{"action": %q, "input": {%s}}`, action, strings.Join(fields, ", "))
}

// quoted lists keys for a message: "a", "b".
func quoted(keys []string) string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = fmt.Sprintf("%q", k)
	}
	return strings.Join(out, ", ")
}

// EvalTask evaluates a task's expression with vars bound (StepScope); names the expression
// does not use may be left out.
func EvalTask(expr string, vars map[string]any) (any, error) {
	return evaluate(expr, vars)
}

// RequiredPicks lists inputs a condition directly requires to be found.
// Follow only AND, since a negation or alternative can allow a missing pick.
func RequiredPicks(when string) []string {
	if when == "" {
		return nil
	}
	e, err := env()
	if err != nil {
		return nil
	}
	a, issues := e.Parse(when)
	if issues.Err() != nil {
		return nil
	}
	var out []string
	var visit func(ast.Expr)
	visit = func(x ast.Expr) {
		if x.Kind() == ast.CallKind && x.AsCall().FunctionName() == operators.LogicalAnd {
			for _, arg := range x.AsCall().Args() {
				visit(arg)
			}
			return
		}
		if x.Kind() != ast.SelectKind || x.AsSelect().IsTestOnly() || x.AsSelect().FieldName() != "found" {
			return
		}
		pick := x.AsSelect().Operand()
		if pick.Kind() != ast.SelectKind {
			return
		}
		root := pick.AsSelect().Operand()
		if root.Kind() != ast.IdentKind || root.AsIdent() != "input" {
			return
		}
		key := pick.AsSelect().FieldName()
		if !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	visit(a.NativeRep().Expr())
	return out
}
