// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

const (
	// firstOffers is how many fields of a new system are offered, and firstDays for how long.
	firstOffers = 2
	firstDays   = 7
	// shownValues is how many of a field's values an offer shows.
	shownValues = 4
)

// fieldEvidence is what says which fields of a connection an AI tool needs: how its integration
// uses them, the conditions of the person's own tasks, and the values incentru has read. The keys
// are lower-case field names.
type fieldEvidence struct {
	uses   map[string]connector.FieldUse
	own    map[string]bool
	values map[string]index.FieldValues
}

// weights say how good the evidence for a field is, what counts most first: that the integration
// names its values or searches by it, that a few values repeat, in how many actions the integration
// does so and whether it does both, then that a task uses it in a condition.
func (f fieldEvidence) weights(field string) []int {
	use := f.uses[field]
	yes := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	return []int{yes(use.Named || use.Narrows), yes(f.values[field].Repeats()), use.Actions, yes(use.Named && use.Narrows), yes(use.Task || f.own[field])}
}

// ranked are the fields with evidence, the best first. Between equal ones the name decides.
func (f fieldEvidence) ranked(fields []string) []string {
	weights := map[string][]int{}
	var out []string
	for _, name := range fields {
		w := f.weights(strings.ToLower(name))
		if slices.Max(w) > 0 {
			weights[name] = w
			out = append(out, name)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(slices.Compare(weights[b], weights[a]), cmp.Compare(a, b))
	})
	return out
}

// firstFields are the fields to offer for a system that was just added. What the person already
// chose does not change them, so that declining one does not bring up a different field. named
// says that values are those of people.
func firstFields(c local.Connection, reg *connector.Registry, ms masking.Settings, types map[string]string, f fieldEvidence, named func(index.FieldValues) bool) []string {
	if time.Since(c.Created) > firstDays*24*time.Hour {
		return nil
	}
	classRules, ex, _ := recommendedPrivacy(reg.Module(c.Connector), c.ID)
	rec := localSettings(&local.Masking{Level: masking.Masked, ClassRules: classRules, Exceptions: ex})
	rec.Schemas = ms.Schemas
	ms.Exceptions = nil
	known := maps.Clone(types)
	for name := range f.values {
		if _, ok := known[name]; !ok {
			known[name] = ""
		}
	}
	var out []string
	for _, name := range f.ranked(slices.Collect(maps.Keys(known))) {
		v, read := f.values[name]
		if known[name] == "boolean" || known[name] == "bool" || read && !v.Plain() {
			continue
		}
		classed := ms.Suggestible(name, c.ID) && rec.Rule(name, c.ID) == masking.Real
		judged := len(v.Top) > 0 && v.Repeats() && !v.Who && !v.LooksNamed() && ms.SuggestibleByValues(name, c.ID)
		if !classed && !judged || named(v) {
			continue
		}
		if out = append(out, name); len(out) == firstOffers {
			break
		}
	}
	return out
}

// ownConditions are the fields that the person's own tasks for connection c use in a condition.
func ownConditions(files []tasks.OwnFile, c local.Connection) map[string]bool {
	out := map[string]bool{}
	for _, file := range files {
		if !slices.ContainsFunc(slices.Collect(maps.Values(file.Task.Systems)), func(s contract.OwnSystem) bool {
			switch {
			case s.ID != "":
				return s.ID == c.ID
			case s.Name != "":
				return s.Name == c.Name
			}
			return s.Integration == c.Connector
		}) {
			continue
		}
		columns := map[string]string{} // of the task's tables, to their names in the system
		for _, tb := range file.Task.Tables {
			for _, col := range tb.Columns {
				columns[tb.Key+"."+col.Key] = col.SourceName()
			}
		}
		add := func(table, path string) {
			if name, ok := columns[table+"."+path]; ok {
				path = name
			}
			if name := strings.ToLower(path[strings.LastIndex(path, ".")+1:]); name != "" {
				out[name] = true
			}
		}
		where := func(table string, all []contract.OwnWhere) {
			for _, w := range all {
				add(table, w.Field)
			}
		}
		file.Task.Walk(func(s contract.OwnStep, _ int) {
			for _, cond := range s.If {
				add("", cond.Item)
				if cond.From != nil {
					add("", cond.From.Value)
				}
			}
			if s.List != nil {
				where(s.List.Table, s.List.Where)
			}
			if s.Each != nil {
				where(s.Each.Table, s.Each.Where)
			}
		})
	}
	return out
}

// neededFields says which of the fields an AI tool asked for it needs most. It gives names alone,
// never a value.
func neededFields(directory, locksFile string, reg *connector.Registry) func(local.Connection, []string) []string {
	return func(c local.Connection, fields []string) []string {
		f := fieldEvidence{uses: connector.FieldUses(reg.Module(c.Connector)), own: ownConditions(ownTasks(directory, locksFile).List(), c)}
		if hasLocalKey(directory) {
			if st, err := openIndex(directory); err == nil {
				f.values, _ = st.Values(c.ID) // without the counts the rest still ranks them
			}
		}
		return f.ranked(fields)
	}
}

// readsAll says the person in ctx may see everything incentru read from connection c.
func (o *nodeOps) readsAll(ctx context.Context, c local.Connection, reg *connector.Registry) bool {
	set := o.rulesInForce()
	if set == nil {
		return true
	}
	kinds, ok := set.Kinds(rules.From(ctx), c.ID, reg.Module(c.Connector), time.Now())
	return ok && kinds == nil
}
