// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"

	"github.com/InCentru/incentru/contract"
)

// FieldUse says how an integration uses a field of its system.
type FieldUse struct {
	// Named says the integration lists the field's possible values. Narrows says one of its
	// actions that read takes the field to give fewer of the records that have it. Task says one of
	// its tasks compares the field with something.
	Named, Narrows, Task bool
	// Actions is how many actions name the values or narrow by the field.
	Actions int
	// Label is what the integration calls the field, in English, or "".
	Label string
}

// FieldUses says how module m uses its system's fields, by lower-case name. It returns nil for a
// nil module. The caller may not change the map.
func FieldUses(m *Module) map[string]FieldUse {
	if m == nil {
		return nil
	}
	if out, ok := fieldUses.Load(m); ok {
		return out.(map[string]FieldUse)
	}
	out := fieldUsesOf(m)
	fieldUses.Store(m, out)
	return out
}

// fieldUses holds FieldUses' answer per module: a loaded module does not change.
var fieldUses sync.Map

// The places a label can come from, the best first.
const (
	labelOutput = iota
	labelFact
	labelNarrows
	labelInput
)

type fieldLabel struct {
	from int
	text string
}

func fieldUsesOf(m *Module) map[string]FieldUse {
	out := map[string]FieldUse{}
	labels := map[string][]fieldLabel{}
	note := func(name string, change func(*FieldUse)) {
		u := out[strings.ToLower(name)]
		change(&u)
		out[strings.ToLower(name)] = u
	}
	label := func(name string, from int, text any) {
		if s, _ := text.(string); strings.TrimSpace(s) != "" {
			labels[strings.ToLower(name)] = append(labels[strings.ToLower(name)], fieldLabel{from, strings.TrimSpace(s)})
		}
	}
	listed := map[string]bool{} // the fields of records in lists
	for _, a := range m.Actions {
		if a != nil {
			eachProperty(a.OutputSchema, false, 0, func(name string, _ map[string]any, inList bool) {
				if inList {
					listed[strings.ToLower(name)] = true
				}
			})
		}
	}
	for _, a := range m.Actions {
		if a == nil {
			continue
		}
		used := map[string]bool{}
		inputs, _ := a.InputSchema["properties"].(map[string]any)
		for name, p := range inputs {
			s, _ := p.(map[string]any)
			named := namesValues(s)
			// A date, an address or one thing of the system picks records, but is no kind of record.
			picks := s["format"] != nil || s[contract.WordKind] != nil
			narrows := a.ReadOnly && listed[strings.ToLower(name)] && !container(s) && s["type"] != "boolean" && !picks
			if named || narrows {
				used[strings.ToLower(name)] = true
			}
			if named {
				note(name, func(u *FieldUse) { u.Named = true })
				label(name, labelInput, s["title"])
			}
			if narrows {
				note(name, func(u *FieldUse) { u.Narrows = true })
				label(name, labelNarrows, s["title"])
			}
		}
		eachProperty(a.OutputSchema, false, 0, func(name string, s map[string]any, _ bool) {
			if container(s) {
				return
			}
			label(name, labelOutput, s["title"])
			if namesValues(s) {
				note(name, func(u *FieldUse) { u.Named = true })
				used[strings.ToLower(name)] = true
			}
		})
		for name := range used {
			note(name, func(u *FieldUse) { u.Actions++ })
		}
	}
	if m.Index != nil {
		for i := range m.Index.Kinds {
			for _, f := range m.Index.Kinds[i].Facts {
				if name, ok := strings.CutPrefix(f.Value, "row."); ok && !strings.ContainsAny(name, ".([? ") {
					label(name, labelFact, f.Label)
				}
			}
		}
	}
	for i := range m.Tasks {
		for _, st := range m.Tasks[i].Steps {
			for _, expr := range stepConditions(st) {
				for _, name := range comparedFields(expr) {
					note(name, func(u *FieldUse) { u.Task = true })
				}
			}
		}
	}
	for name, all := range labels {
		best := slices.MinFunc(all, func(a, b fieldLabel) int {
			return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(len(a.text), len(b.text)), cmp.Compare(a.text, b.text))
		})
		note(name, func(u *FieldUse) { u.Label = best.text })
	}
	return out
}

// namesValues says the schema lists at least two texts the value can be.
func namesValues(s map[string]any) bool {
	if items, ok := s["items"].(map[string]any); ok {
		s = items
	}
	list, _ := s["enum"].([]any)
	n := 0
	for _, x := range list {
		if v, ok := x.(string); ok && v != "" {
			n++
		}
	}
	return n > 1
}

// eachProperty calls do for every property in the schema, also those of the objects and lists in
// it. inList says the property is one of the things in a list.
func eachProperty(s map[string]any, inList bool, depth int, do func(name string, s map[string]any, inList bool)) {
	if s == nil || depth > 32 {
		return
	}
	props, _ := s["properties"].(map[string]any)
	for name, p := range props {
		sub, _ := p.(map[string]any)
		do(name, sub, inList)
		eachProperty(sub, inList, depth+1, do)
	}
	for _, key := range []string{"items", "additionalProperties"} {
		sub, _ := s[key].(map[string]any)
		eachProperty(sub, inList || key == "items", depth+1, do)
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		list, _ := s[key].([]any)
		for _, x := range list {
			sub, _ := x.(map[string]any)
			eachProperty(sub, inList, depth+1, do)
		}
	}
}

// stepConditions are the step's expressions that choose what it does and shows.
func stepConditions(st contract.Step) []string {
	out := []string{st.When, st.Each, st.Expect}
	if st.Show != nil {
		out = append(out, st.Show.Rows)
	}
	return slices.DeleteFunc(out, func(expr string) bool {
		return !strings.Contains(expr, "==") && !strings.Contains(expr, "!=") && !strings.Contains(expr, " in ")
	})
}

// comparedFields are the names of the fields the expression compares with something.
func comparedFields(expr string) []string {
	e, err := parsed(expr)
	if err != nil {
		return nil
	}
	var out []string
	ast.PreOrderVisit(e, ast.NewExprVisitor(func(e ast.Expr) {
		if e.Kind() == ast.CallKind && equalFuncs[e.AsCall().FunctionName()] {
			for _, x := range e.AsCall().Args() {
				if name := fieldRead(x); name != "" {
					out = append(out, name)
				}
			}
		}
	}))
	return out
}

// fieldRead is the name of the field whose whole value the expression is, or "". What the person
// gave and the connection's settings are no fields.
func fieldRead(e ast.Expr) string {
	switch e.Kind() {
	case ast.SelectKind:
		if of := e.AsSelect().Operand(); isIdent(of, "input") || isIdent(of, "conn") || isIdent(of, "steps") {
			return ""
		}
		return e.AsSelect().FieldName()
	case ast.CallKind:
		c := e.AsCall()
		args := c.Args()
		if c.IsMemberFunction() {
			args = append([]ast.Expr{c.Target()}, args...)
		}
		switch name := c.FunctionName(); {
		case len(args) == 0:
		case name == "get" || name == operators.Index || name == operators.OptIndex || name == operators.OptSelect:
			if len(args) > 1 && !isIdent(args[0], "input") && !isIdent(args[0], "conn") {
				path, _ := textLiteral(args[1])
				return path[strings.LastIndex(path, ".")+1:]
			}
		case wholeFuncs[name]:
			return fieldRead(args[0])
		}
	}
	return ""
}
