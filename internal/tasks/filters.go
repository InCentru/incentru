// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"maps"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
)

// Filter is an input of a task that is compared with parts of a field the task reads, on one of
// its systems: a word the field contains, or a date it is after.
type Filter struct {
	// Input is the key of the task's input.
	Input string
	Conn  Conn
	// Field is the field's name, or connector.AnyField when the task does not name it.
	Field string
	// Paths are where the field stands in what the part's actions give, or the values under it
	// when it is an object. There are none when no action describes the field.
	Paths []Output
}

// HasPage says the task can be shown as a page with what its steps found: it asks for a period.
func (d Def) HasPage() bool {
	return slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Type == "period" })
}

// Filters are the filters in the steps of the task's parts. page says that what the steps show
// counts as well, which it does when whoever gives the input gets the page. The steps of a task
// that has Stages are written over the inputs of each stage's own task: ask those.
func (d Def) Filters(page bool) ([]Filter, error) {
	if len(d.Inputs) == 0 {
		return nil, nil
	}
	var out []Filter
	for _, p := range d.Parts {
		found, err := connector.TaskFilters(p.Task, page)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			continue
		}
		var outputs []Output
		if m := p.Conn.Module(); m != nil {
			for _, st := range p.Task.Steps {
				outputs = append(outputs, Outputs(m.Actions[st.Action])...)
			}
		}
		for _, key := range slices.Sorted(maps.Keys(found)) {
			for _, input := range d.keysOf(p, key) {
				for _, field := range found[key] {
					f := Filter{Input: input, Conn: p.Conn, Field: field}
					for _, o := range outputs {
						if slices.Contains(strings.Split(o.Path, "."), field) {
							f.Paths = append(f.Paths, o)
						}
					}
					out = append(out, f)
				}
			}
		}
	}
	return out, nil
}

// keysOf are the task's own inputs that fill in the input of the part's task with the key.
func (d Def) keysOf(p Part, key string) []string {
	var out []string
	for _, in := range d.Inputs {
		switch {
		case p.From == nil && (key == connector.AnyInput || key == in.Key):
			out = append(out, in.Key)
		case p.From != nil:
			for from, to := range p.From {
				if to == in.Key && (key == connector.AnyInput || key == from) && !slices.Contains(out, to) {
					out = append(out, to)
				}
			}
		}
	}
	return out
}

// Empty says a value given for an input counts as not filled in.
func Empty(v any) bool { return empty(v) }
