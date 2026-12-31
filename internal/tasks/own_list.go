// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"context"
	"crypto/sha256"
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
	case contract.ListCompare:
		return i18n.F("Compare two lists")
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
	if l.Do == contract.ListCompare {
		return compareWords(l, label, from)
	}
	out := []i18n.Msg{i18n.F("From %s", from(cmp.Or(l.Step, l.Table)))}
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
		out = append(out, i18n.F("Keeps %s", names(l.Names())))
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
		out = append(out, i18n.F("Finds the first one from %s whose %s is the same as %s", from(cmp.Or(l.In.Step, l.In.Table)), i18n.V(preview.Humanize(l.In.By)), label(l.By)))
	}
	return out
}

// planList works out a list or watch step, which gives one list across systems.
func (e *Engine) planList(ctx context.Context, p *Plan, st Stage, off bool, sc scope) *System {
	title := st.Def.Title
	s := &System{Stage: st.Key, StageTitle: title, StageOptional: st.Optional, Off: off, Action: true, Watch: st.watch != nil, List: st.List, If: st.If, Facts: st.facts, now: p.Created,
		Spec: contract.Task{Title: title, Steps: []contract.Step{{Key: "run", Title: title, Action: listAction}}}}
	s.Steps = []*Step{{ID: s.name() + "/run", Key: "run", Title: title, Action: listAction, On: true}}
	if off {
		return s
	}
	if s.Watch {
		s.checkWatches(ctx, e, sc, st.watch)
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
		out, err = s.workList(e, sc, now)
		if errors.Is(err, errWaits) {
			later = true
		} else if err != nil {
			s.Blocked = msgOf(err)
		}
	}
	if later {
		return true
	}
	s.listResult(st, out, sc, now)
	return false
}

func (s *System) listResult(st *Step, out both, sc scope, now time.Time) {
	it := &Item{ID: st.ID, State: StateRead, Started: now, Ended: now}
	if s.Blocked != nil {
		it.State, it.Note = StateFailed, s.Blocked
	} else {
		it.Out, s.listSeen = out.real, out.seen
		if it.Shown, it.Warnings = autoShow(s.Spec.Title, out.real, nil), s.warn; s.List != nil && s.List.Do == contract.ListCompare {
			it.Shown = s.shownCompared(out.real, sc)
		}
		if m, _ := out.real.(map[string]any); s.Table != "" {
			first := lengthOf(m, listItems)
			for _, t := range append([]*Shown{it.Shown}, it.Shown.Parts...) {
				if len(t.Rows) > 0 && len(t.Rows)+t.More == first {
					t.More += int(asNumber(m["count"])) - first
				}
			}
		}
	}
	st.State, st.Items, st.Later = it.State, []*Item{it}, false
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

// things are those of a table, or of the list at the path in what a step gave. A plain value in a
// list is a thing with the field contract.PlainThing.
func (sc scope) things(step, table, path string) (rowSet, error) {
	if table != "" {
		t, _, err := sc.p.tableOf(table)
		if err != nil {
			return nil, err
		}
		return t, nil
	}
	if src := sc.source(step); src != nil {
		if src.CutAt > 0 && sc.p.changing {
			return nil, whyNot(cutMsg(src.Spec.Title, src.CutAt))
		}
		if src.Each != nil && path == "" {
			if rows, err := sc.blockRows(src); err != nil || rows.Len() > contract.MaxOwnThings {
				return rows, err
			}
		}
		if id := src.tableAt(path); id != "" {
			t, err := sc.p.open.table(id)
			if err != nil {
				return nil, whyNot(src.unreadMsg())
			}
			return t, nil
		}
	}
	x, err := sc.gave(step)
	if err != nil {
		return nil, err
	}
	all := thingsAt(x.real, x.seen, splitPath(path))
	if len(all) > contract.MaxOwnThings {
		return nil, whyNot(tooManyMsg(len(all)))
	}
	return memRows(all), nil
}

// rowID resolves the list in this scope and looks for its table in the enclosing task.
func (sc scope) rowID(step, table, path string) string {
	p := sc.p
	for p.in != nil {
		p = p.in.outer.p
	}
	return p.rowID(step, table, path, sc.source)
}

// source is the system of an earlier step, or nil for a block the step is in.
func (sc scope) source(step string) *System {
	if _, in := sc.hands[step]; in {
		return nil
	}
	return sc.step(step)
}

// listItems is where a list step gives its list.
const listItems = contract.ListItems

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

// workList is what the list step gives: {"items", "count"}, or a total without a list. A list made
// from a table goes into a table of its own, and the output has its count and its first rows.
func (s *System) workList(e *Engine, sc scope, now time.Time) (both, error) {
	l := *s.List
	if l.Do == contract.ListCompare {
		return s.compare(e, sc)
	}
	items, err := sc.things(l.Step, l.Table, l.List)
	if err != nil {
		return both{}, err
	}
	if l.Do == contract.ListGroup || l.Do == contract.ListTotal {
		return s.workGroups(items)
	}
	if sc.p.in != nil {
		// Each thing of a block works the list out again, so no table is kept for it.
		all, err := inMemory(items)
		if err != nil {
			return both{}, err
		}
		items = memRows(all)
	}
	var out memRows
	put := func(x rowOf) error { out = append(out, x.both); return nil }
	var w *tableWriter
	if _, small := items.(memRows); !small {
		w = newTable(sc.p.open.files, tableHead{})
		put = func(x rowOf) error {
			if len(out) < firstShown {
				out = append(out, x.both)
			}
			return w.put(x)
		}
	}
	if err := s.workRows(sc, items, now, put); err != nil {
		if w != nil {
			w.drop()
		}
		return both{}, err
	}
	if w == nil {
		return listOut(out), nil
	}
	t, err := w.done()
	if err != nil {
		w.drop()
		return both{}, err
	}
	sc.p.open.add(t)
	s.Table = t.id
	first, n := listOut(out), float64(t.Len())
	return both{withField(first.real, "count", n), withField(first.seen, "count", n)}, nil
}

// firstShown is how many rows of a kept table a plan has.
const firstShown = 100

// workRows does what the list step says with each thing, and gives put those of its list.
func (s *System) workRows(sc scope, items rowSet, now time.Time, put func(rowOf) error) error {
	l := *s.List
	switch l.Do {
	case contract.ListFilter:
		k := s.picker(l.Where, now)
		err := eachRow(items, func(_ int, x rowOf) error {
			if !x.meetsAll(k) {
				return nil
			}
			return put(x)
		})
		s.NotKnown = k.out
		return err
	case contract.ListSort:
		// Where a hidden value falls would tell the AI tool what it is, so it counts as none.
		s.warn = nil
		keys, hides := make([]any, 0, items.Len()), false
		if err := eachRow(items, func(_ int, x rowOf) error {
			v := firstBoth(x.both, l.By)
			if v.hides() {
				v.real, hides = nil, true
			}
			keys = append(keys, v.real)
			return nil
		}); err != nil {
			return err
		}
		if hides {
			s.warn = append(s.warn, i18n.F("Some values of %s are hidden from the AI tool, so those things come last, in the order they came. Run the task yourself to sort all of them.", i18n.V(preview.Humanize(l.By))))
		}
		order, err := orderBy(keys, l.Down)
		if err != nil {
			return err
		}
		return pickRows(items, order, func(_ int, x rowOf) error { return put(x) })
	case contract.ListKeep:
		return eachRow(items, func(_ int, x rowOf) error {
			x.both = kept(x.both, l.Names())
			return put(x)
		})
	case contract.ListUnique:
		seen := map[[sha256.Size]byte]bool{}
		return eachRow(items, func(_ int, x rowOf) error {
			if k := sameKey(x.both, l.By); k != "" { // one without a value is the same as no other
				sum := sha256.Sum256([]byte(k))
				if seen[sum] {
					return nil
				}
				seen[sum] = true
			}
			return put(x)
		})
	}
	return s.lookUp(sc, items, put)
}

// lookUp puts, into each thing, the first thing of the other list with the same value. A value the AI
// tool sees only as a placeholder is never the same as one it can read. When that could be why a thing
// was not found, a task that changes something stops, and one that only reads says so.
func (s *System) lookUp(sc scope, items rowSet, put func(rowOf) error) error {
	l := *s.List
	s.warn = nil
	if sc.p.changing && sc.partOf(l.In.Step, l.In.List) {
		return whyNot(i18n.F("%s has only a part of its things in this run, so the others would seem to be missing from it.", sc.listName(l.In.Step, l.In.Table)))
	}
	in, err := sc.things(l.In.Step, l.In.Table, l.In.List)
	if err != nil {
		return err
	}
	if sc.p.changing {
		gone, err := sc.wholeFor(l.In.Step, l.In.Table, l.In.List)
		if err != nil {
			return err
		}
		if why := gone.lookMsg(sc.listName(l.In.Step, l.In.Table)); why != nil {
			return whyNot(*why)
		}
	}
	if in.Len() == 0 && items.Len() > 0 && sc.p.changing && sc.p.in == nil {
		// An empty answer is more often a broken one, and here it would make everything look gone.
		title := i18n.M("")
		if src := sc.source(l.In.Step); src != nil {
			title = i18n.M(src.StageTitle)
		}
		return whyNot(i18n.F("%s gave nothing to look in, so everything would seem to be missing.", title))
	}
	found := map[matchKey]int{}
	if err := eachRow(in, func(i int, y rowOf) error {
		named := false
		for _, v := range bothAt(y.both, splitPath(l.In.By)) {
			if k := keyOf(v); k.text != "" {
				named = true
				if _, ok := found[k]; !ok {
					found[k] = i
				}
			}
		}
		if !named && y.why != nil {
			// What the row stands for would look as if it were not there.
			return whyNot(rowMsg(y.n, *y.why))
		}
		return nil
	}); err != nil {
		return err
	}
	// used are the values of the other list that some thing has. missedHidden and missedPlain say a
	// thing has such a value and the other list does not.
	used, missedHidden, missedPlain := map[matchKey]bool{}, false, false
	// Some things at a time, so that each part of the other list is read once for them.
	for from := 0; from < items.Len(); from += lookAtOnce {
		some := make([]rowOf, 0, lookAtOnce)
		places, who := []int{}, []int{}
		for i := from; i < min(from+lookAtOnce, items.Len()); i++ {
			x, err := items.At(i)
			if err != nil {
				return err
			}
			matched := false
			for _, v := range bothAt(x.both, splitPath(l.By)) {
				k := keyOf(v)
				at, ok := found[k]
				switch {
				case ok && !matched:
					matched = true
					places, who = append(places, at), append(who, len(some))
				case !ok && !matched && k.text != "":
					missedHidden, missedPlain = missedHidden || k.hidden, missedPlain || !k.hidden
				}
				if ok {
					used[k] = true
				}
			}
			some = append(some, x)
		}
		match := make([]both, len(some))
		if err := pickRows(in, places, func(i int, y rowOf) error {
			match[who[i]] = y.both
			return nil
		}); err != nil {
			return err
		}
		for i, x := range some {
			x.both = both{withField(x.real, l.Match(), match[i].real), withField(x.seen, l.Match(), match[i].seen)}
			if err := put(x); err != nil {
				return err
			}
		}
	}
	for k := range found {
		if !used[k] && (k.hidden && missedPlain || !k.hidden && missedHidden) {
			if sc.p.changing {
				return whyNot(lookupHidden)
			}
			s.warn = append(s.warn, lookupHidden)
			break
		}
	}
	return nil
}

// lookMsg says why nothing can be looked up in the list with the name, or nil.
func (l lost) lookMsg(name i18n.Msg) *i18n.Msg {
	switch rows, things := l.count(); {
	case rows > 0:
		return note(i18n.F("%s did not give everything: a step was not sure of %s. What it left out would seem to be missing here. Fix it, or leave it out with a filter before that step.", name, i18n.P(rows, "%d row", "%d rows")))
	case things > 0:
		return note(i18n.F("%s did not give everything: %s in it could not be worked out. What is in them would seem to be missing here.", name, i18n.P(things, "%d thing", "%d things")))
	case l.left != nil:
		return note(i18n.F("%s did not give everything, because %s was left out: %s What it gives would seem to be missing here.", name, i18n.M(l.left.title), l.left.why))
	}
	return nil
}

// lookupHidden is why a lookup is not sure that a thing is missing. It is the same whatever the
// hidden value is.
var lookupHidden = i18n.F("Something to look up by is hidden from the AI tool in only one of the two lists, so a thing could seem to be missing. Run the task yourself, or leave such things out with a filter before this step.")

// lookAtOnce is how many things are in memory while something is looked up for them, or while they
// are sorted.
const lookAtOnce = 5000

// pickRows visits the things of the list at the places, in the order of places. A kept table is read
// in its own order, some things at a time.
func pickRows(rs rowSet, places []int, visit func(i int, x rowOf) error) error {
	if _, small := rs.(memRows); small {
		return eachRow(someRows{rs, places}, visit)
	}
	for from := 0; from < len(places); from += lookAtOnce {
		some := places[from:min(from+lookAtOnce, len(places))]
		order := make([]int, len(some))
		for i := range order {
			order[i] = i
		}
		slices.SortFunc(order, func(a, b int) int { return some[a] - some[b] })
		rows := make([]rowOf, len(some))
		for _, i := range order {
			var err error
			if rows[i], err = rs.At(some[i]); err != nil {
				return err
			}
		}
		for i, x := range rows {
			if err := visit(from+i, x); err != nil {
				return err
			}
		}
	}
	return nil
}

// meetsAll says the thing meets every condition. One that cannot be read meets them all, so that it
// is shown with what is wrong with it and not left out unseen.
func (x rowOf) meetsAll(k *picker) bool { return x.why != nil || k.meets(x.both) }

// workGroups is what a group or a total step gives. It is worked out in memory.
func (s *System) workGroups(items rowSet) (both, error) {
	l := *s.List
	all, small := items.(memRows)
	if !small {
		if l.Do == contract.ListGroup && items.Len() > contract.MaxOwnThings {
			return both{}, whyNot(tooManyMsg(items.Len()))
		}
		fields := append([]string{}, l.Add...)
		if l.By != "" {
			fields = append(fields, l.By)
		}
		if err := eachRow(items, func(_ int, x rowOf) error {
			if x.why != nil {
				return whyNot(rowMsg(x.n, *x.why))
			}
			if l.Do == contract.ListTotal {
				x.both = kept(x.both, fields)
			}
			all = append(all, x.both)
			return nil
		}); err != nil {
			return both{}, err
		}
	}
	if l.Do == contract.ListTotal && l.By == "" {
		real, seen, err := totals(all, l.Add)
		return both{real, seen}, err
	}
	out, err := grouped(all, l)
	if err != nil {
		return both{}, err
	}
	if len(out) > contract.MaxOwnThings {
		return both{}, whyNot(tooManyMsg(len(out)))
	}
	return listOut(out), nil
}

// kept is the thing with only the fields.
func kept(x both, fields []string) both {
	out := both{map[string]any{}, map[string]any{}}
	for _, f := range fields {
		path := splitPath(f)
		keepAt(out.real.(map[string]any), x.real, path)
		keepAt(out.seen.(map[string]any), x.seen, path)
	}
	return out
}

func listOut(items []both) both {
	real, seen := make([]any, len(items)), make([]any, len(items))
	for i, x := range items {
		real[i], seen[i] = x.real, x.seen
	}
	n := float64(len(items))
	return both{map[string]any{"items": real, "count": n}, map[string]any{"items": seen, "count": n}}
}

// orderBy is the order of the things sorted by their values of a field: numbers by their value, then texts
// without regard to capitals, then those without one.
func orderBy(by []any, down bool) ([]int, error) {
	keys := make([]any, len(by))
	for i, v := range by {
		k := map[string]any{"n": int64(i)}
		if v != nil {
			k["k"] = v
		}
		keys[i] = k
	}
	out, err := values.ApplyDataOp("sort", map[string]any{"items": keys, "by": "k", "descending": down})
	if err != nil {
		return nil, err
	}
	order := make([]int, 0, len(by))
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

// firstBoth is firstAt with the copy of the value that may be seen.
func firstBoth(x both, path string) both {
	for _, v := range bothAt(x, splitPath(path)) {
		if !empty(v.real) {
			return v
		}
	}
	return both{}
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
// same when there is no field. A value the AI tool sees only as a placeholder is never the same as
// one it can read. It is empty for a thing without a value.
func sameKey(x both, by string) string {
	if by != "" {
		k := keyOf(firstBoth(x, by))
		if k.text != "" && k.hidden {
			return "hidden\x00" + k.text
		}
		return k.text
	}
	raw, _ := json.Marshal(x.real)
	if x.hides() {
		seen, _ := json.Marshal(x.seen)
		return string(raw) + "\x00" + string(seen)
	}
	return string(raw)
}

// foldKey is a plain value as it is compared: without regard to capitals or the spaces around it.
func foldKey(v any) string {
	if empty(v) || !scalar(v) {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(plainText(v)))
}

// matchKey is a value as it is compared with others. A value the AI tool sees only as
// a placeholder is never the same as one it can read: a match would tell it that a guess is right.
type matchKey struct {
	text   string // "" for no value
	hidden bool
}

func keyOf(v both) matchKey {
	k := matchKey{foldKey(v.real), v.hides()}
	if k.hidden && !scalar(v.real) {
		// Two objects are the same only when they hide the same places.
		view, _ := json.Marshal(v.view())
		k.text += "\x00" + string(view)
	}
	return k
}

// grouped makes a thing of each group of things with the same value of the field, in the order the
// first of each comes.
func grouped(items []both, l contract.OwnList) ([]both, error) {
	at, members := map[matchKey]int{}, [][]both{}
	for _, x := range items {
		k := keyOf(firstBoth(x, l.By))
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
		key := firstBoth(list[0], l.By)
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
