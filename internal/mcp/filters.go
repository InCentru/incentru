// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
)

// A task can have a filter of its own: an input its steps look for in what they read. Over a field
// that is hidden from the AI tool, what the task picks would tell the AI tool whether a guess was
// right, one letter at a time. So only the user gives such an input. See docs/security-model.md.

// heldFilter is a task input that filters by a field hidden from the AI tool.
type heldFilter struct {
	// systems are where it does, and fields the names of the hidden fields.
	systems, fields []string
	// everywhere says it does on every system the task runs on.
	everywhere bool
}

// filterHidden says the filter goes over a field the AI tool does not get as it is.
func (s *server) filterHidden(f tasks.Filter) bool {
	if f.Field == connector.AnyField {
		return !s.cfg.Masking.Clear()
	}
	if len(f.Paths) == 0 {
		return !s.visible(f.Conn.ID, f.Field, false)
	}
	return slices.ContainsFunc(f.Paths, func(o tasks.Output) bool {
		if lastKey(o.Path) != f.Field && !s.cfg.Masking.Clear() {
			return true // an object as a whole, which can hold more than the action describes
		}
		return !s.visible(f.Conn.ID, o.Path, o.Number)
	})
}

// hiddenFilters are the task's inputs that filter by a hidden field, by key. only, when it is not
// nil, are the ids of the connections that count. For a task made of stages, an input counts when a
// stage asks for it to fill in such a filter. page says the AI tool gets what the steps show, as a
// page does.
func (s *server) hiddenFilters(d tasks.Def, only []string, page bool) map[string]*heldFilter {
	out := map[string]*heldFilter{}
	add := func(input, system, field string) {
		h := out[input]
		if h == nil {
			h = &heldFilter{}
			out[input] = h
		}
		if !slices.Contains(h.systems, system) {
			h.systems = append(h.systems, system)
		}
		if field != connector.AnyField && !slices.Contains(h.fields, field) {
			h.fields = append(h.fields, field)
		}
	}
	if d.Own != nil {
		for _, st := range d.AllStages() {
			for input, h := range s.hiddenFilters(st.Def, nil, page) {
				ask := st.Input[input].Ask
				if ask == "" {
					continue
				}
				for _, system := range h.systems {
					add(ask, system, connector.AnyField)
				}
				for _, field := range h.fields {
					add(ask, h.systems[0], field)
				}
				out[ask].everywhere = true // a stage's systems are not the AI tool's to choose
			}
		}
		return out
	}
	d.Parts = slices.DeleteFunc(slices.Clone(d.Parts), func(p tasks.Part) bool {
		return only != nil && !slices.Contains(only, p.Conn.ID)
	})
	filters, err := d.Filters(page)
	if err != nil {
		// Steps that cannot be read could compare anything.
		for _, in := range d.Inputs {
			for _, system := range d.Systems() {
				add(in.Key, system, connector.AnyField)
			}
		}
	}
	for _, f := range filters {
		if s.filterHidden(f) {
			add(f.Input, f.Conn.Name, f.Field)
		}
	}
	for _, h := range out {
		h.everywhere = len(h.systems) == len(d.Systems())
	}
	return out
}

// fillsHidden says a stage of the task fills in a hidden filter with something other than what the
// AI tool is asked for: a fixed value, one from an earlier step, or a default.
func (s *server) fillsHidden(d tasks.Def) bool {
	page := d.HasPage()
	for _, st := range d.AllStages() {
		for input := range s.hiddenFilters(st.Def, nil, page) {
			v, ok := st.Input[input]
			switch {
			case !ok:
			case v.Ask != "":
				if slices.ContainsFunc(d.Own.Inputs, func(in contract.OwnInput) bool {
					return in.Key == v.Ask && !tasks.Empty(in.Default)
				}) {
					return true
				}
			case v.From != nil, v.Item != "", v.DaysAgo != nil, v.Text != "", v.Formula != "", !tasks.Empty(v.Always):
				return true
			}
		}
	}
	return false
}

// filterRefused is the answer when the AI tool gives an input that filters by a hidden field, or
// nil. It depends on the task and on the privacy settings, never on the value or on what the
// systems hold, and it comes before anything is read.
func (s *server) filterRefused(d tasks.Def, only []string, given map[string]any) map[string]any {
	held := s.hiddenFilters(d, only, d.HasPage())
	for _, in := range d.Inputs {
		h := held[in.Key]
		if h == nil || tasks.Empty(given[in.Key]) {
			continue
		}
		what := "values"
		if len(h.fields) > 0 {
			slices.Sort(h.fields)
			what = strings.Join(h.fields, ", ")
		}
		return refuse(sessions.WhyInput, "Not run: `"+in.Key+"` picks by "+what+" on "+strings.Join(h.systems, ", ")+
			", hidden from you there, so only the user can give it. Run the task without it, or ask the user to run it "+
			"in the incentru app. Nothing was read or changed.")
	}
	return nil
}
