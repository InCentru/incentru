// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/values"
)

// listAction is the action of the one step a list step has. It names nothing a system does.
const listAction = "list"

// ListTitle says what a list step does.
func ListTitle(do string) i18n.Msg {
	switch do {
	case contract.ListFilter:
		return i18n.F("Choose from a list")
	case contract.ListSort:
		return i18n.F("Sort a list")
	case contract.ListKeep:
		return i18n.F("Keep some fields of a list")
	case contract.ListUnique:
		return i18n.F("Remove duplicates from a list")
	case contract.ListGroup:
		return i18n.F("Group a list")
	case contract.ListTotal:
		return i18n.F("Count and add up a list")
	case contract.ListLookup:
		return i18n.F("Look up in another list")
	}
	return i18n.V(do)
}

// ListWords say in words what a list step does. label names a field of the things in it, and from
// the step a list comes from.
func ListWords(l contract.OwnList, label func(field string) i18n.Msg, from func(step string) i18n.Msg) []i18n.Msg {
	names := func(fields []string) i18n.Msg {
		var out i18n.Msg
		for i, f := range fields {
			if i == 0 {
				out = label(f)
			} else {
				out = i18n.F("%s, %s", out, label(f))
			}
		}
		return out
	}
	out := []i18n.Msg{i18n.F("From %s", from(l.Step))}
	switch l.Do {
	case contract.ListFilter:
		for _, w := range l.Where {
			out = append(out, WhereWords(w, label))
		}
	case contract.ListSort:
		if l.Down {
			out = append(out, i18n.F("By %s, from the last to the first", label(l.By)))
		} else {
			out = append(out, i18n.F("By %s", label(l.By)))
		}
	case contract.ListKeep:
		out = append(out, i18n.F("Keeps %s", names(l.Fields)))
	case contract.ListUnique:
		if l.By == "" {
			out = append(out, i18n.F("Keeps the first of those that are the same"))
		} else {
			out = append(out, i18n.F("Keeps the first of those with the same %s", label(l.By)))
		}
	case contract.ListGroup:
		out = append(out, i18n.F("One group for each %s", label(l.By)))
	case contract.ListTotal:
		if l.By != "" {
			out = append(out, i18n.F("One line for each %s", label(l.By)))
		}
		if len(l.Add) > 0 {
			out = append(out, i18n.F("Adds up %s", names(l.Add)))
		}
	case contract.ListLookup:
		out = append(out, i18n.F("Finds the first one from %s whose %s is the same as %s", from(l.In.Step), i18n.V(preview.Humanize(l.In.By)), label(l.By)))
	}
	return out
}

// planList works out a list step. It reads no system, so it is done as soon as its list is there.
func (e *Engine) planList(p *Plan, st Stage, off bool, sc scope) *System {
	title := ListTitle(st.List.Do).English()
	s := &System{Stage: st.Key, StageTitle: title, StageOptional: st.Optional, Off: off, Action: true, List: st.List, If: st.If, now: p.Created,
		Spec: contract.Task{Title: title, Steps: []contract.Step{{Key: "run", Title: title, Action: listAction}}}}
	s.Steps = []*Step{{ID: s.name() + "/run", Key: "run", Title: title, Action: listAction, On: true}}
	if off {
		return s
	}
	s.Later = s.runList(e, sc, p.Created)
	s.Steps[0].Later = s.Later
	return s
}

// runList does what the list step says, once its list is there. It reports whether that waits for
// a step that has not run yet.
func (s *System) runList(e *Engine, sc scope, now time.Time) (later bool) {
	st := s.Steps[0]
	if later = s.judge(e, sc, now); s.LeftOut != nil {
		return false
	}
	var out both
	if s.Blocked == nil && !later {
		var err error
		out, err = s.workList(sc, now)
		if errors.Is(err, errWaits) {
			later = true
		} else if err != nil {
			s.Blocked = msgOf(err)
		}
	}
	if later {
		return true
	}
	it := &Item{ID: st.ID, State: StateRead, Started: now, Ended: now}
	if s.Blocked != nil {
		it.State, it.Note = StateFailed, s.Blocked
	} else {
		it.Out, s.listSeen = out.real, out.seen
		it.Shown = autoShow(s.Spec.Title, out.real, nil)
	}
	st.State, st.Items, st.Later = it.State, []*Item{it}, false
	return false
}

// runListStep does a list step that waited for a step before it, and reports whether it failed.
func (e *Engine) runListStep(r *Run, s *System) (failed bool) {
	if s.Later {
		if s.Later = s.runList(e, r.scope(), e.cfg.Now()); s.Later {
			s.Later, s.Blocked = false, note(i18n.F("The task changed since it was planned."))
			it := &Item{ID: s.Steps[0].ID, State: StateFailed, Note: s.Blocked}
			s.Steps[0].State, s.Steps[0].Items = StateFailed, []*Item{it}
		}
		if failed = s.Blocked != nil; failed {
			s.Blocked = nil // it is on the step
		}
		if s.LeftOut != nil {
			e.skip(s.Steps[0])
		}
	}
	s.Next = 1
	_ = e.save(r)
	return failed
}

// things are those of the list at the path in what a step gave. A plain value in the list is a
// thing with the field contract.PlainThing.
func (sc scope) things(step, path string) ([]both, error) {
	x, err := sc.gave(step)
	if err != nil {
		return nil, err
	}
	all := thingsAt(x.real, x.seen, splitPath(path))
	if len(all) > contract.MaxOwnThings {
		return nil, whyNot(tooManyMsg(len(all)))
	}
	return all, nil
}

func tooManyMsg(n int) i18n.Msg {
	return i18n.F("The list has %s things, and a task goes through at most %s: ask for fewer.", i18n.V(strconv.Itoa(n)), i18n.V(strconv.Itoa(contract.MaxOwnThings)))
}

// thingsAt is listAt, with the plain values of a list as things too.
func thingsAt(real, seen any, path []string) []both {
	switch x := real.(type) {
	case []any:
		var out []both
		for i, y := range x {
			copied := itemOf(seen, i, len(x))
			switch {
			case len(path) > 0:
				out = append(out, thingsAt(y, copied, path)...)
			case y == nil:
			case scalar(y):
				out = append(out, both{map[string]any{contract.PlainThing: y}, map[string]any{contract.PlainThing: copied}})
			default:
				if _, ok := y.(map[string]any); ok {
					out = append(out, both{y, copied})
				}
			}
		}
		return out
	case map[string]any:
		if len(path) > 0 {
			return thingsAt(x[path[0]], fieldOf(seen, path[0]), path[1:])
		}
	}
	return nil
}

// workList is what the list step gives: {"items", "count"}, or a total without a list.
func (s *System) workList(sc scope, now time.Time) (both, error) {
	l := *s.List
	items, err := sc.things(l.Step, l.List)
	if err != nil {
		return both{}, err
	}
	switch l.Do {
	case contract.ListFilter:
		items = slices.DeleteFunc(items, func(x both) bool {
			return slices.ContainsFunc(l.Where, func(w contract.OwnWhere) bool { return !meets(w, x, now) })
		})
	case contract.ListSort:
		order, err := orderBy(items, l.By, l.Down)
		if err != nil {
			return both{}, err
		}
		sorted := make([]both, len(items))
		for i, j := range order {
			sorted[i] = items[j]
		}
		items = sorted
	case contract.ListKeep:
		for i, x := range items {
			kept := both{map[string]any{}, map[string]any{}}
			for _, f := range l.Fields {
				path := splitPath(f)
				keepAt(kept.real.(map[string]any), x.real, path)
				keepAt(kept.seen.(map[string]any), x.seen, path)
			}
			items[i] = kept
		}
	case contract.ListUnique:
		seen := map[string]bool{}
		items = slices.DeleteFunc(items, func(x both) bool {
			k := sameKey(x.real, l.By)
			if k == "" {
				return false // one without a value is the same as no other
			}
			was := seen[k]
			seen[k] = true
			return was
		})
	case contract.ListGroup, contract.ListTotal:
		if l.Do == contract.ListTotal && l.By == "" {
			real, seen, err := totals(items, l.Add)
			return both{real, seen}, err
		}
		if items, err = grouped(items, l); err != nil {
			return both{}, err
		}
	case contract.ListLookup:
		in, err := sc.things(l.In.Step, l.In.List)
		if err != nil {
			return both{}, err
		}
		found := map[string]both{}
		for _, y := range in {
			for _, v := range bothAt(y, splitPath(l.In.By)) {
				if k := foldKey(v.real); k != "" {
					if _, ok := found[k]; !ok {
						found[k] = y
					}
				}
			}
		}
		for i, x := range items {
			match := both{}
			for _, v := range bothAt(x, splitPath(l.By)) {
				if y, ok := found[foldKey(v.real)]; ok && match.real == nil {
					match = y
				}
			}
			items[i] = both{withField(x.real, l.Match(), match.real), withField(x.seen, l.Match(), match.seen)}
		}
	}
	return listOut(items), nil
}

func listOut(items []both) both {
	real, seen := make([]any, len(items)), make([]any, len(items))
	for i, x := range items {
		real[i], seen[i] = x.real, x.seen
	}
	n := float64(len(items))
	return both{map[string]any{"items": real, "count": n}, map[string]any{"items": seen, "count": n}}
}

// orderBy is the order of the things sorted by the field: numbers by their value, then texts
// without regard to capitals, then those without one.
func orderBy(items []both, by string, down bool) ([]int, error) {
	keys := make([]any, len(items))
	for i, x := range items {
		k := map[string]any{"n": int64(i)}
		if v := firstAt(x.real, by); v != nil {
			k["k"] = v
		}
		keys[i] = k
	}
	out, err := values.ApplyDataOp("sort", map[string]any{"items": keys, "by": "k", "descending": down})
	if err != nil {
		return nil, err
	}
	order := make([]int, 0, len(items))
	for _, x := range out["items"].([]any) {
		order = append(order, int(x.(map[string]any)["n"].(int64)))
	}
	return order, nil
}

func firstAt(v any, path string) any {
	for _, x := range valuesAt(v, splitPath(path)) {
		if !empty(x) {
			return x
		}
	}
	return nil
}

// keepAt copies what stands at the path in from to the same place in to.
func keepAt(to map[string]any, from any, path []string) {
	m, ok := from.(map[string]any)
	if !ok {
		return
	}
	v, ok := m[path[0]]
	switch {
	case !ok:
	case len(path) == 1:
		to[path[0]] = v
	default:
		switch inner := v.(type) {
		case map[string]any:
			next, ok := to[path[0]].(map[string]any)
			if !ok {
				next = map[string]any{}
				to[path[0]] = next
			}
			keepAt(next, inner, path[1:])
		case []any:
			next, ok := to[path[0]].([]any)
			if !ok || len(next) != len(inner) {
				next = make([]any, len(inner))
				for i := range next {
					next[i] = map[string]any{}
				}
				to[path[0]] = next
			}
			for i, y := range inner {
				keepAt(next[i].(map[string]any), y, path[1:])
			}
		}
	}
}

// sameKey is the same for two things with the same value of the field, or for two that are the
// same when there is no field.
func sameKey(v any, by string) string {
	if by != "" {
		return foldKey(firstAt(v, by))
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

// foldKey is a plain value as it is compared: without regard to capitals or the spaces around it.
func foldKey(v any) string {
	if empty(v) || !scalar(v) {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(plainText(v)))
}

// grouped makes a thing of each group of things with the same value of the field, in the order the
// first of each comes.
func grouped(items []both, l contract.OwnList) ([]both, error) {
	at, members := map[string]int{}, [][]both{}
	for _, x := range items {
		k := foldKey(firstAt(x.real, l.By))
		i, ok := at[k]
		if !ok {
			i = len(members)
			at[k] = i
			members = append(members, nil)
		}
		members[i] = append(members[i], x)
	}
	out := make([]both, len(members))
	for i, list := range members {
		var key both
		for _, v := range bothAt(list[0], splitPath(l.By)) {
			if !empty(v.real) {
				key = v
				break
			}
		}
		real, seen := map[string]any{}, map[string]any{}
		if l.Do == contract.ListTotal {
			var err error
			if real, seen, err = totals(list, l.Add); err != nil {
				return nil, err
			}
		} else {
			all := listOut(list)
			real, seen = all.real.(map[string]any), all.seen.(map[string]any)
		}
		real["key"], seen["key"] = key.real, key.seen
		out[i] = both{real, seen}
	}
	return out, nil
}

// totals count the things and add up the fields. A value that is no number stops it, as the total
// would be wrong without anyone seeing it.
func totals(items []both, add []string) (real, seen map[string]any, err error) {
	sums, seenSums := map[string]any{}, map[string]any{}
	for _, f := range add {
		sum, hides := 0.0, false
		for _, x := range items {
			for _, v := range bothAt(x, splitPath(f)) {
				if empty(v.real) && !isNumberZero(v.real) {
					continue
				}
				n, ok := numberOf(v.real)
				if !ok {
					return nil, nil, whyNot(i18n.F("%s is not a number everywhere, so it cannot be added up.", i18n.V(preview.Humanize(f))))
				}
				sum, hides = sum+n, hides || v.hides()
			}
		}
		sums[lastOf(f)], seenSums[lastOf(f)] = sum, any(sum)
		if hides {
			seenSums[lastOf(f)] = hidden{}
		}
	}
	n := float64(len(items))
	return map[string]any{"count": n, "sums": sums}, map[string]any{"count": n, "sums": seenSums}, nil
}

func isNumberZero(v any) bool { n, ok := v.(float64); return ok && n == 0 }

func withField(v any, key string, x any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := make(map[string]any, len(m)+1)
	for k, y := range m {
		out[k] = y
	}
	out[key] = x
	return out
}
