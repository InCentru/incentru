// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"maps"
	"slices"
	"strings"
	"sync"

	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"

	"github.com/InCentru/incentru/contract"
)

// AnyInput and AnyField stand in TaskFilters for every input of the task, and for a field the
// expression does not name, such as a whole answer turned into text.
const (
	AnyInput = "*"
	AnyField = ""
)

// TaskFilters finds the inputs a task's steps compare with parts of what the steps read, each with
// the names of the fields it is compared with. Whoever gives such an input and sees what the task
// picks can work out a field's value piece by piece: "contains", "starts with", "more than".
//
// A comparison of whole values (==, !=, in) is not one of them. It confirms a value somebody knows
// already, and says nothing of a wrong guess but that it is wrong.
//
// It works on the expressions, so that a task needs to declare nothing. A function it does not
// know counts as one that takes a value apart. page says that what the steps show counts too.
func TaskFilters(t contract.Task, page bool) (map[string][]string, error) {
	w := filterWalk{}
	for _, s := range t.Steps {
		vars := map[string]use{"steps": dataOf(AnyField), "out": dataOf(AnyField), "before": dataOf(AnyField)}
		run := func(expr string) (use, error) {
			if expr == "" {
				return use{}, nil
			}
			e, err := parsed(expr)
			if err != nil {
				return use{}, err
			}
			return w.walk(e, vars), nil
		}
		var err error
		if vars["item"], err = run(s.Each); err != nil {
			return nil, err
		}
		if s.Show != nil && page {
			if vars["row"], err = run(s.Show.Rows); err != nil {
				return nil, err
			}
		}
		for where, expr := range s.Exprs() {
			if strings.HasPrefix(where, "show.") && !page {
				continue
			}
			if _, err := run(expr); err != nil {
				return nil, err
			}
		}
	}
	out := map[string][]string{}
	for input, fields := range w {
		out[input] = slices.Sorted(maps.Keys(fields))
	}
	return out, nil
}

var celTrees sync.Map // expression → ast.Expr

func parsed(expr string) (ast.Expr, error) {
	if x, ok := celTrees.Load(expr); ok {
		return x.(ast.Expr), nil
	}
	e, err := env()
	if err != nil {
		return nil, err
	}
	a, iss := e.Compile(expr)
	if iss.Err() != nil {
		return nil, iss.Err()
	}
	x := a.NativeRep().Expr()
	celTrees.Store(expr, x)
	return x, nil
}

var (
	// wholeFuncs keep a value, or each value of a list, whole.
	wholeFuncs = map[string]bool{
		"text": true, "string": true, "int": true, "double": true, "uint": true, "bool": true, "dyn": true, "type": true,
		"trim": true, "lowerAscii": true, "upperAscii": true,
		"asList": true, "objects": true, "obj": true, "walk": true, "first": true, "last": true, "slice": true,
		"flatten": true, "distinct": true, "uniqueBy": true, "reverse": true,
		"merge": true, "compact": true, "joinPresent": true, "join": true,
		operators.Add: true, operators.Index: true, operators.OptIndex: true,
		"optional.of": true, "optional.ofNonZeroValue": true, "optional.none": true, "value": true, "orValue": true, "or": true,
	}
	// orderFuncs keep the values whole too, but the order they give compares them with each other.
	orderFuncs = map[string]bool{"sort": true, "@sortByAssociatedKeys": true}
	// equalFuncs compare whole values.
	equalFuncs = map[string]bool{operators.Equals: true, operators.NotEquals: true, operators.In: true, operators.OldIn: true}
	// logicFuncs give a yes or no that holds nothing of a value but what was compared inside them.
	logicFuncs = map[string]bool{operators.LogicalAnd: true, operators.LogicalOr: true, operators.LogicalNot: true,
		operators.NotStrictlyFalse: true, operators.OldNotStrictlyFalse: true, "present": true, "truthy": true, "hasValue": true}
)

// use is what the value of an expression is made of.
type use struct {
	inputs map[string]bool
	// fields are the names of the fields that what a step read stands in; data says there is any.
	fields map[string]bool
	data   bool
	// cut says the value may be a piece of a field, or worked out from one.
	cut bool
	// of are the entries of an object the expression builds, and raw says some of the value is an
	// object as the step read it, whose entries go by their own names.
	of  map[string]use
	raw bool
	// anyKey says the expression works out the name of an entry, so of may not say what stands under one.
	anyKey bool
}

func (u use) with(o use) use {
	r := use{inputs: map[string]bool{}, fields: map[string]bool{}, of: map[string]use{},
		data: u.data || o.data, cut: u.cut || o.cut, raw: u.raw || o.raw, anyKey: u.anyKey || o.anyKey}
	for _, x := range []use{u, o} {
		maps.Copy(r.inputs, x.inputs)
		maps.Copy(r.fields, x.fields)
		for k, v := range x.of {
			r.of[k] = r.of[k].with(v)
		}
	}
	return r
}

func dataOf(field string) use {
	return use{data: true, raw: true, fields: map[string]bool{field: true}}
}

func inputNamed(key string) use { return use{inputs: map[string]bool{key: true}} }

// entry is the use of the entry of u with the name.
func (u use) entry(name string) use {
	built, ok := u.of[name]
	if !u.raw {
		if ok && !u.anyKey {
			return built
		}
		return u
	}
	if name == "out" {
		name = AnyField // an answer as a whole: steps.find.out
	}
	read := use{data: true, raw: true, cut: u.cut, inputs: u.inputs, fields: map[string]bool{name: true}}
	if u.cut || u.anyKey {
		// What was worked out from a field is still that field's: textPart(u.note, 0, 100).text.
		maps.Copy(read.fields, u.fields)
	}
	return built.with(read)
}

// filterWalk is what a walk found: by input, the fields it is compared with parts of.
type filterWalk map[string]map[string]bool

func (w filterWalk) note(u use) {
	if !u.data {
		return
	}
	for in := range u.inputs {
		if w[in] == nil {
			w[in] = map[string]bool{}
		}
		maps.Copy(w[in], u.fields)
	}
}

func isIdent(e ast.Expr, name string) bool { return e.Kind() == ast.IdentKind && e.AsIdent() == name }

func textLiteral(e ast.Expr) (string, bool) {
	if e.Kind() != ast.LiteralKind {
		return "", false
	}
	s, ok := e.AsLiteral().Value().(string)
	return s, ok
}

// at is the use of what stands at the dotted path in the operand.
func (w filterWalk) at(operand ast.Expr, path string, vars map[string]use) use {
	names := strings.Split(path, ".")
	if isIdent(operand, "input") {
		return inputNamed(names[0])
	}
	u := w.walk(operand, vars)
	if isIdent(operand, "steps") {
		u, names = dataOf(AnyField), names[1:] // a step, by its key
	}
	for _, n := range names {
		u = u.entry(n)
	}
	return u
}

func (w filterWalk) walk(e ast.Expr, vars map[string]use) use {
	var all use
	switch e.Kind() {
	case ast.IdentKind:
		if isIdent(e, "input") {
			return inputNamed(AnyInput)
		}
		return vars[e.AsIdent()]
	case ast.SelectKind:
		return w.at(e.AsSelect().Operand(), e.AsSelect().FieldName(), vars)
	case ast.ListKind:
		for _, x := range e.AsList().Elements() {
			all = all.with(w.walk(x, vars))
		}
	case ast.MapKind:
		for _, x := range e.AsMap().Entries() {
			key, v := x.AsMapEntry().Key(), w.walk(x.AsMapEntry().Value(), vars)
			built := w.walk(key, vars).with(v)
			// The object's own names are the ones it is built with.
			built.raw, built.of, built.anyKey = false, nil, true
			if name, ok := textLiteral(key); ok {
				built.of, built.anyKey = map[string]use{name: v}, false
			}
			all = all.with(built)
		}
	case ast.ComprehensionKind:
		return w.comprehension(e.AsComprehension(), vars)
	case ast.CallKind:
		return w.call(e.AsCall(), vars)
	}
	return all
}

// comprehension covers filter, map, exists, all, sortBy and cel.bind, which are written as one.
func (w filterWalk) comprehension(c ast.ComprehensionExpr, vars map[string]use) use {
	in := maps.Clone(vars)
	things := w.walk(c.IterRange(), vars)
	in[c.IterVar()] = things
	if c.HasIterVar2() {
		in[c.IterVar2()] = things
	}
	in[c.AccuVar()] = w.walk(c.AccuInit(), vars)
	// Twice, so that a step also sees what the step before it gathered.
	for range 2 {
		w.walk(c.LoopCondition(), in)
		in[c.AccuVar()] = in[c.AccuVar()].with(w.walk(c.LoopStep(), in))
	}
	return w.walk(c.Result(), in)
}

func (w filterWalk) call(c ast.CallExpr, vars map[string]use) use {
	args := c.Args()
	if c.IsMemberFunction() {
		args = append([]ast.Expr{c.Target()}, args...)
	}
	name := c.FunctionName()
	switch name {
	case "get", "fact", operators.Index, operators.OptIndex, operators.OptSelect:
		if len(args) < 2 {
			break
		}
		path, ok := textLiteral(args[1])
		if !ok {
			break
		}
		u := w.at(args[0], path, vars)
		for _, x := range args[2:] { // what get gives when there is nothing at the path
			u = u.with(w.walk(x, vars))
		}
		return u
	}
	var all use
	uses := make([]use, len(args))
	for i, x := range args {
		uses[i] = w.walk(x, vars)
		all = all.with(uses[i])
	}
	switch {
	case name == operators.Conditional:
		return uses[1].with(uses[2])
	case logicFuncs[name]:
		return use{}
	case equalFuncs[name]:
		if all.cut {
			w.note(all)
		}
		return use{}
	case name == "lists.range":
		// Equal to one of a range of numbers is less than its end.
		all.cut = true
		return all
	case orderFuncs[name]:
		w.note(all)
		return all
	case wholeFuncs[name]:
		return all
	}
	w.note(all)
	all.cut = all.cut || all.data
	return all
}
