// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/InCentru/incentru/contract"
)

// PickFields are the values of a picked thing an input schema's x-field may name.
var PickFields = []string{"id", "email", "login"}

// readsItem matches an expression that names the variable item.
var readsItem = regexp.MustCompile(`(^|[^.\w'"])item\b`)

// CheckTasks checks the steps of a module's tasks beyond what Parse refuses: every expression
// compiles, every required input of a step's action (and of an action's undo that builds its
// input) is mapped, and the x-kind and x-field of every action's input schema name a kind and a
// value incentru knows.
func CheckTasks(m *Module) []Problem {
	c := &checker{}
	for _, t := range m.Tasks {
		for _, s := range t.Steps {
			where := fmt.Sprintf("tasks.%s.steps.%s", t.Key, s.Key)
			exprs := s.Exprs()
			for _, at := range slices.Sorted(maps.Keys(exprs)) {
				if _, err := program(exprs[at]); err != nil {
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
			if s.Undo != nil && s.Undo.Input != nil {
				if u := m.Actions[s.Undo.Action]; u != nil {
					c.stepInput(where+".undo", s.Undo.Action, u, s.Undo.Input)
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
		if u := m.Actions[key].Undo; len(u.Input) > 0 {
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
			p, _ := props[name].(map[string]any)
			where := fmt.Sprintf("actions.%s.input_schema.%s", key, name)
			kind, _ := p["x-kind"].(string)
			field, _ := p["x-field"].(string)
			if kind != "" && !contract.IsIndexKind(kind) {
				c.errorf(where, "x-kind %q is not a kind from the index", kind)
			}
			if field != "" && !slices.Contains(PickFields, field) {
				c.errorf(where, "x-field is one of id, email and login")
			}
			if field != "" && kind == "" {
				c.warnf(where, "x-field says nothing without x-kind")
			}
		}
	}
	return c.out
}

// stepInput reports the required inputs of an action that a step leaves unmapped, and warns
// about mapped inputs its schema does not describe.
func (c *checker) stepInput(where, action string, a *contract.Action, input map[string]string) {
	props, described := a.InputSchema["properties"].(map[string]any)
	required := slices.Clone(a.Require)
	if r, ok := a.InputSchema["required"].([]any); ok {
		for _, k := range r {
			if s, ok := k.(string); ok && !slices.Contains(required, s) {
				required = append(required, s)
			}
		}
	}
	for _, k := range required {
		if _, ok := input[k]; ok {
			continue
		}
		if _, ok := a.Defaults[k]; ok {
			continue
		}
		c.errorf(where, "the step gives the action %q no %q, which it needs", action, k)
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

// EvalTask evaluates a task's expression with vars bound (StepScope); names the expression
// does not use may be left out.
func EvalTask(expr string, vars map[string]any) (any, error) {
	return evaluate(expr, vars)
}
