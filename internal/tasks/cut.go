// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/InCentru/incentru/contract"
)

var (
	// limitInputs are the inputs by which an action is told how many to list at most.
	limitInputs = []string{"max", "limit", "max_results", "per_page", "page_size", "top", "first"}
	// pageInputs are the inputs that ask for a later part of a list.
	pageInputs = []string{"page", "offset", "after", "cursor"}
)

// totalInputs are the inputs that say how much of a list is wanted at most, and not only how much of
// it is given at a time.
var totalInputs = []string{"max", "limit", "max_results", "top", "first", "size_limit", "max_rows"}

// wantsPart says the step asks for only a part of the action's list.
func (st Stage) wantsPart() bool {
	return slices.ContainsFunc(append(totalInputs[:len(totalInputs):len(totalInputs)], pageInputs...), func(k string) bool {
		v, ok := st.Input[k]
		return ok && !(v.Always != nil && empty(v.Always))
	})
}

// wholeLists finds the lists that have to be read to their end: those a block goes through or a list
// step works on, unless the step that reads them asks for a part. A list something is looked up in
// or that is compared is always one, since what is not in a part of it can still be there.
func (b *ownBuild) wholeLists() {
	if b.t.Version != contract.OwnTaskVersion {
		return
	}
	var find func(stages []Stage, key string) *Stage
	find = func(stages []Stage, key string) *Stage {
		for i := range stages {
			if stages[i].Key == key {
				return &stages[i]
			}
			if x := find(stages[i].Block, key); x != nil {
				return x
			}
		}
		return nil
	}
	var need func(st *Stage, path []string, all bool)
	need = func(st *Stage, path []string, all bool) {
		switch {
		case st == nil:
		case st.Block != nil:
			if key, rest, ok := inStep(path); ok {
				need(find(st.Block, key), rest, all)
			}
			if in := inItem(path); all || len(in) > 0 {
				need(find(b.stages, st.Each.Step), slices.Concat(splitPath(st.Each.List), in), all)
			}
		case st.List != nil:
			for _, v := range through(st.List, path) {
				need(find(b.stages, v.side.Step), v.path, all)
			}
		case len(path) > 0 && (all || !st.wantsPart()):
			if a := st.Def.ActionOf(); a != nil && a.ReadOnly {
				st.Whole = cmp.Or(st.Whole, path[0])
			}
		}
	}
	for _, st := range allStages(b.stages) {
		if st.Each != nil {
			need(find(b.stages, st.Each.Step), splitPath(st.Each.List), false)
		}
		if st.List != nil {
			for i, x := range st.List.Lists() {
				need(find(b.stages, x.Step), splitPath(x.List), i > 0 || st.List.Do == contract.ListCompare)
			}
		}
	}
}

// cutList says a read action's list of n items is only the first part of what the system has:
// the action's output says there is more, or the list is as long as its limit. A list read from
// a later page is never said to be cut, since its items are not the first.
func cutList(a *contract.Action, in map[string]any, out any, n int) bool {
	m, ok := out.(map[string]any)
	if !ok {
		return false
	}
	value := func(k string) any {
		if v := in[k]; v != nil || a == nil {
			return v
		}
		if d := a.Defaults[k]; d != nil {
			return d
		}
		props, _ := a.InputSchema["properties"].(map[string]any)
		p, _ := props[k].(map[string]any)
		return p["default"]
	}
	for _, k := range pageInputs {
		switch v := value(k); {
		case empty(v):
		case k == "page" && asNumber(v) <= 1, k == "offset" && asNumber(v) == 0:
		default:
			return false
		}
	}
	lists := 0
	matches := false
	for _, v := range m {
		if l, ok := v.([]any); ok {
			lists++
			matches = matches || len(l) == n
		}
	}
	// Rows a step picked out of the list say nothing about the list itself.
	if !matches {
		return false
	}
	for _, k := range []string{"more", "truncated"} {
		if m[k] == true {
			return true
		}
	}
	for _, k := range []string{"next_page", "next"} {
		if v := m[k]; !empty(v) && v != false {
			return true
		}
	}
	if total, ok := m["total"].(float64); ok && lists == 1 {
		return total > float64(n)
	}
	if m["more"] == false || m["truncated"] == false {
		return false
	}
	for _, k := range limitInputs {
		if asNumber(value(k)) == float64(n) {
			return true
		}
	}
	return false
}

// asNumber is a number given as one or as text, and 0 for anything else.
func asNumber(v any) float64 {
	f, _ := strconv.ParseFloat(fmt.Sprint(v), 64)
	return f
}
