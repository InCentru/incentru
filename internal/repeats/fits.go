// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package repeats

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/tasks"
)

// filledIn ends a fit whose task needs something filled in to do what the call did, so running
// the task with nothing filled in would be another job.
const filledIn = "+"

const watchPrefix = "watch:"

var (
	quoted = regexp.MustCompile(`'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"`)
	// asksTask matches an expression that names what a person fills in, an earlier step or an
	// item, once its string literals are gone.
	asksTask = regexp.MustCompile(`(^|[^.\w])(input|steps|item|out|before)\b`)
	// oneInput matches an expression that is just one of the task's inputs, or a part of one.
	oneInput = regexp.MustCompile(`^(?:(?:int|string|text|double)\()?input\.(\w+)(\.\w+)?\)?$`)
	// inputName finds the inputs an expression names.
	inputName = regexp.MustCompile(`(?:^|[^.\w])input\.(\w+)`)
	// stepName finds the earlier steps an expression names.
	stepName = regexp.MustCompile(`(?:^|[^.\w])steps\.(\w+)`)
	// sizeKeys say how much of a list to read, not which list.
	sizeKeys = []string{"max", "limit", "page", "per_page"}
)

// Fits returns the steps of c's tasks ("task:<connection>:<key>/<step>") and the watches
// ("watch:<connection>:<key>") that do what a call of action with input does. input is what the
// AI tool sent, so a hidden value is still its placeholder. lookup is Call.Lookup.
//
// A step fits when each value it sends is the one the call sent, or one the person fills in. What
// a read asks for says which job it is, so a read whose query the step works out by itself does
// not fit; a change that acts on what an earlier step found does.
func Fits(c tasks.Conn, action string, input map[string]any, now time.Time) (fits []string, lookup bool) {
	m := c.Module()
	if m == nil {
		return nil, false
	}
	a := m.Actions[action]
	if a == nil {
		return nil, false
	}
	settings := tasks.Settings(c)
	for _, t := range m.Tasks {
		inputs := t.Inputs
		if r := contract.Recipe(t.Recipe); r != nil {
			inputs = r.Inputs
		}
		for _, st := range t.Steps {
			if st.Action != action {
				continue
			}
			f := fit{a: a, inputs: inputs, change: !a.ReadOnly, vars: map[string]any{"conn": settings, "now": now.Format(time.RFC3339)}}
			if f.all(st.Input, input) {
				name := tasks.PrefixTask + c.Name + ":" + t.Key + "/" + st.Key
				if f.filled {
					name += filledIn
				}
				fits = append(fits, name)
			}
		}
	}
	for _, w := range m.Watches {
		if w.Read == nil || w.Read.Action != action {
			continue
		}
		f := fit{a: a, vars: map[string]any{"conn": settings, "now": now.Format(time.RFC3339)}}
		if f.all(w.Read.Input, input) {
			fits = append(fits, watchPrefix+c.Name+":"+w.Key)
		}
	}
	lookup = len(fits) == 0 && a.ReadOnly && m.Index != nil &&
		slices.ContainsFunc(m.Index.Kinds, func(k contract.IndexKind) bool { return k.Action == action })
	return fits, lookup
}

// fit compares one call with one step.
type fit struct {
	a      *contract.Action
	inputs []contract.TaskInput
	change bool
	vars   map[string]any
	// filled is set when the call gave a value the person would fill in.
	filled bool
}

func (f *fit) all(exprs map[string]string, input map[string]any) bool {
	for k, v := range input {
		if _, ok := exprs[k]; !ok && v != nil && !slices.Contains(sizeKeys, k) && !f.isDefault(k, v) {
			return false
		}
	}
	for k, expr := range exprs {
		if !slices.Contains(sizeKeys, k) && !f.one(k, strings.TrimSpace(expr), input[k]) {
			return false
		}
	}
	return true
}

// one says whether expr, the step's value for the key k, gives v, the call's, nil when it has none.
func (f *fit) one(k, expr string, v any) bool {
	bare := quoted.ReplaceAllString(expr, "''")
	if !asksTask.MatchString(bare) {
		x, err := connector.EvalTask(expr, f.vars)
		if err != nil {
			return false
		}
		if v == nil {
			return x == nil || f.isDefault(k, x)
		}
		return same(x, v)
	}
	m := oneInput.FindStringSubmatch(bare)
	if m == nil {
		return f.change
	}
	i := slices.IndexFunc(f.inputs, func(in contract.TaskInput) bool { return in.Key == m[1] })
	if i < 0 {
		return false
	}
	in := f.inputs[i]
	switch {
	case v == nil:
		// The person may leave the input empty, and then the step sends what the call did.
		return !in.Required && in.Default == nil
	case in.Type == "choice" && m[2] == "":
		if !slices.ContainsFunc(in.Options, func(o contract.Option) bool { return o.Value == fmt.Sprint(v) }) {
			return false
		}
	}
	if in.Type != "period" && !same(in.Default, v) && !blank(v) {
		f.filled = true
	}
	return true
}

// isDefault says whether v is what the action takes for k when a call leaves it out.
func (f *fit) isDefault(k string, v any) bool {
	if d, ok := f.a.Defaults[k]; ok {
		return same(d, v)
	}
	props, _ := f.a.InputSchema["properties"].(map[string]any)
	p, _ := props[k].(map[string]any)
	d, ok := p["default"]
	return ok && same(d, v)
}

func blank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	}
	return false
}

// same compares two values as JSON does, numbers as numbers.
func same(a, b any) bool {
	x, okA := plain(a)
	y, okB := plain(b)
	return okA && okB && reflect.DeepEqual(x, y)
}

func plain(v any) (any, bool) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	var out any
	err = json.Unmarshal(raw, &out)
	return out, err == nil
}

// TaskFit is the fit of a run_task call with the inputs the AI tool gave.
func TaskFit(d tasks.Def, inputs map[string]any) string {
	for _, in := range d.Inputs {
		if v := inputs[in.Key]; in.Type != "period" && !blank(v) && !same(in.Default, v) {
			return d.ID + filledIn
		}
	}
	return d.ID
}
