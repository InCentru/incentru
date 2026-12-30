// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"slices"
	"strings"

	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"

	"github.com/InCentru/incentru/contract"
)

// AI tools read a field that identifies nobody, such as status, as it is, and every other one
// hidden. The name decides, so an added action could show a person's name by calling it status.
// ownShown refuses that: such a field takes its value from a field of the system that is shown as
// well, and the names of the fields are fixed text.
func (c *checker) ownShown(m *Module, a *contract.Action) {
	s := shownFields{m.FieldClasses()}
	for f, class := range a.Classes {
		if f = strings.ToLower(f); class != contract.ClassOrganisational {
			s.classes[f] = contract.Stricter(s.classes[f], class)
		}
	}
	entry := func(where, name string, x ast.Expr) {
		if s.shown(name) && !s.from(name, x, nil) {
			c.errorf(where, "AI tools read the field %q as it is, so take it from the system's field of that name, as in \"{'%s': r.<name>.body.%s}\", or give it another name", name, name, name)
		}
	}
	visit := func(where, expr string) {
		x, err := parsed(expr)
		if expr == "" || err != nil {
			return // reported with the action's other expressions
		}
		ast.PreOrderVisit(x, ast.NewExprVisitor(func(x ast.Expr) {
			if x.Kind() != ast.MapKind {
				return
			}
			for _, e := range x.AsMap().Entries() {
				name, ok := fixedText(e.AsMapEntry().Key())
				if !ok {
					c.errorf(where, "write the name of each field as fixed text: AI tools read the names of the fields")
					continue
				}
				entry(where, name, e.AsMapEntry().Value())
			}
		}))
	}
	for i, v := range a.Vars {
		where := fmt.Sprintf("vars.%d", i)
		visit(where, v.Expr)
		// A var is read by its name, like a field.
		if x, err := parsed(v.Expr); err == nil {
			entry(where, v.Name, x)
		}
	}
	for i, r := range a.Requests {
		visit(fmt.Sprintf("requests.%d.for_each", i), r.ForEach)
		if r.Paginate != nil {
			visit(fmt.Sprintf("requests.%d.paginate.items", i), r.Paginate.Items)
		}
	}
	visit("output", a.Output)
}

// shownFields are the fields AI tools read as they are, by the classes of the integration and of
// the action.
type shownFields struct{ classes map[string]string }

func (s shownFields) shown(name string) bool {
	name = strings.ToLower(name)
	return contract.Stricter(s.classes[name], defaultClass(name)) == contract.ClassOrganisational
}

// nameParts are the fields of an object that say what the object is called.
var nameParts = []string{"name", "value", "label", "title", "id", "key"}

// yields are the operators and functions whose result is a number or a yes or no.
var yields = []string{operators.Equals, operators.NotEquals, operators.Less, operators.LessEquals, operators.Greater,
	operators.GreaterEquals, operators.LogicalAnd, operators.LogicalOr, operators.LogicalNot, operators.In,
	"size", "present", "truthy", "startsWith", "endsWith", "contains", "matches"}

// passes are the functions whose result holds nothing but their first argument.
var passes = []string{"text", "string", "int", "double", "bool", "day", "first", "asList", "obj", "objects", "compact",
	"lowerAscii", "upperAscii", "trim"}

// from says the value x of the field name comes only from shown fields of the system, from what
// the caller sent, and from fixed text. held are the variables known to hold such a value.
func (s shownFields) from(name string, x ast.Expr, held []string) bool {
	all := func(xs ...ast.Expr) bool {
		return !slices.ContainsFunc(xs, func(x ast.Expr) bool { return !s.from(name, x, held) })
	}
	switch x.Kind() {
	case ast.LiteralKind, ast.MapKind: // the entries of a map are checked one by one
		return true
	case ast.ListKind:
		return all(x.AsList().Elements()...)
	case ast.IdentKind:
		return slices.Contains(held, x.AsIdent())
	case ast.SelectKind:
		sel := x.AsSelect()
		return sel.IsTestOnly() || s.field(name, sel.Operand(), sel.FieldName())
	case ast.ComprehensionKind:
		comp := x.AsComprehension()
		if !all(comp.AccuInit()) {
			return false
		}
		within := slices.DeleteFunc(slices.Clone(held), func(v string) bool {
			return v == comp.IterVar() || v == comp.IterVar2() || v == comp.AccuVar()
		})
		within = append(within, comp.AccuVar())
		if s.from(name, comp.IterRange(), held) && !comp.HasIterVar2() {
			within = append(within, comp.IterVar())
		}
		return s.from(name, comp.LoopStep(), within) && s.from(name, comp.Result(), within)
	case ast.CallKind:
		call := x.AsCall()
		fn, args := call.FunctionName(), call.Args()
		if call.IsMemberFunction() {
			args = append([]ast.Expr{call.Target()}, args...)
		}
		switch {
		case slices.Contains(yields, fn):
			return true
		case slices.Contains(passes, fn):
			return all(args[0])
		case fn == operators.Conditional:
			return all(args[1], args[2])
		case fn == operators.Add, fn == "merge":
			return all(args...)
		case fn == operators.Index, fn == "get":
			path, ok := fixedText(args[1])
			if !ok {
				return all(args[0])
			}
			return s.field(name, args[0], path) && all(args[2:]...)
		}
	}
	return false
}

// field says the field path of on may be shown as name.
func (s shownFields) field(name string, on ast.Expr, path string) bool {
	if on.Kind() == ast.IdentKind && on.AsIdent() == "input" {
		return true
	}
	steps := strings.Split(path, ".")
	like := func(step string) bool { return plainName(step) == plainName(name) || s.shown(step) }
	last := steps[len(steps)-1]
	if like(last) {
		return true
	}
	if !slices.Contains(nameParts, strings.ToLower(last)) {
		return false
	}
	if len(steps) > 1 {
		return like(steps[len(steps)-2])
	}
	return on.Kind() == ast.SelectKind && like(on.AsSelect().FieldName())
}

// plainName is a field's name without what differs between ways of writing it: createdAt and
// created_at are alike.
func plainName(s string) string {
	return strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(s))
}
