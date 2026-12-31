// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/values"
)

// compared is a list of a comparison that another list came from.
type compared struct {
	// step is the step that compares, and list the name of the list in what it gives.
	step, list string
	// near says no other comparison is in between, and that the step is not inside a block that has
	// ended: such a step compared once for each thing of the block.
	near bool
	// whole says it is about every row of the list, not only about the one in hand.
	whole bool
}

// madeFrom is what a step goes through, or what its list is made from.
type madeFrom func(step string) (each *contract.OwnEach, list *contract.OwnList)

func madeFromStages(all []Stage) madeFrom {
	return func(step string) (*contract.OwnEach, *contract.OwnList) {
		if i := slices.IndexFunc(all, func(st Stage) bool { return st.Key == step }); i >= 0 {
			return all[i].Each, all[i].List
		}
		return nil, nil
	}
}

// comparisons are the lists of comparisons that the list at the path came from, through any other
// steps, also those inside a block. Unlike contract.OwnList.From it also goes through groups, lookups
// and blocks: a change made from any of them can still be wrong because of the comparison.
func (from madeFrom) comparisons(step, path string) []compared {
	return from.comparisonsAt(nil, step, splitPath(path), noneInHand)
}

// comparisonsAt is comparisons for a step inside the blocks around. known is how many fields of the
// path lead to the thing in hand, or noneInHand.
func (from madeFrom) comparisonsAt(around []string, step string, path []string, known int) []compared {
	var out []compared
	been := map[string]bool{}
	var walk func(step string, path []string, known int, near bool)
	walk = func(step string, path []string, known int, near bool) {
		if known == noneInHand && slices.Contains(around, step) {
			known = 0
		}
		at := step + "\n" + strconv.FormatBool(near) + "\n" + pathKey(path, known)
		if step == "" || been[at] {
			return
		}
		been[at] = true
		each, list := from(step)
		switch {
		case each != nil:
			up, next := splitPath(each.List), noneInHand
			if known != noneInHand {
				next = len(up) + max(known-1, 0)
			}
			walk(each.Step, slices.Concat(up, inItem(path)), next, near)
			if key, rest, ok := inStep(path); ok && key != step {
				if known -= 2; known < 0 {
					known = noneInHand
				}
				walk(key, rest, known, false)
			}
		case list == nil || len(path) > 0 && (path[0] == contract.ListCounts || path[0] == "count"):
			// How many there are is not a list.
		default:
			if list.Do == contract.ListCompare {
				if len(path) > 0 {
					out = append(out, compared{step, path[0], near, known < 1})
				}
				near = false
			}
			lists := through(list, path)
			if list.Do == contract.ListLookup && list.In != nil {
				// Whether a row has a match depends on the list the lookup looks in.
				in := list.Lists()[1]
				lists = append(lists, via{in, splitPath(in.List), 1, len(path)})
			}
			for _, v := range lists {
				walk(v.side.Step, v.path, v.inHand(known), near)
			}
		}
	}
	walk(step, path, known, true)
	return out
}

// via is a list that the values at a path in what a list step gives come from.
type via struct {
	side contract.OwnSide
	// path is where the values, or the rows they were made from, are in what the side's step gave.
	path []string
	// row is how many fields of the path before lead to one row of the side, and used how many of
	// them the side's own list stands for.
	row, used int
}

// inHand is how many fields of the via's path lead to the thing in hand, or noneInHand, when known
// is that for the path before.
func (v via) inHand(known int) int {
	if known < v.row {
		return noneInHand
	}
	return len(splitPath(v.side.List)) + max(known-v.used, 0)
}

// through are the lists that the values at the path come from, in what the list step gives. A row
// that is missing from one of them is missing at the path. What a lookup looks in is only among them
// for a path inside what it found, because a lookup keeps every row.
func through(l *contract.OwnList, path []string) []via {
	field := func(i int) string {
		if i < len(path) {
			return path[i]
		}
		return ""
	}
	// inside goes on in the rows of the side with what is left of the path, and rows ends at them.
	inside := func(x contract.OwnSide, row, used int) via {
		return via{x, slices.Concat(splitPath(x.List), path[used:]), row, used}
	}
	rows := func(x contract.OwnSide) via { return via{x, splitPath(x.List), 1, len(path)} }
	lists := l.Lists()
	switch l.Do {
	case contract.ListCompare:
		if len(lists) < 2 {
			return nil
		}
		first, second := lists[0], lists[1]
		pair := field(0) == contract.ListSame || field(0) == contract.ListDifferent
		switch {
		case field(0) == contract.ListOnlyFirst:
			return []via{inside(first, 1, 1)}
		case field(0) == contract.ListOnlySecond:
			return []via{inside(second, 1, 1)}
		case pair && field(1) == contract.SideFirst:
			return []via{inside(first, 1, 2), rows(second)}
		case pair && field(1) == contract.SideSecond:
			return []via{rows(first), inside(second, 1, 2)}
		}
		return []via{rows(first), rows(second)}
	case contract.ListTotal:
	case contract.ListGroup:
		if field(0) == contract.ListItems && field(1) == contract.ListItems {
			return []via{inside(lists[0], 2, 2)}
		}
	case contract.ListLookup:
		if field(0) == contract.ListItems && field(1) == l.Match() && len(lists) > 1 {
			return []via{rows(lists[0]), inside(lists[1], 1, 2)}
		}
		fallthrough
	default:
		if field(0) == contract.ListItems {
			return []via{inside(lists[0], 1, 1)}
		}
	}
	return []via{rows(lists[0])}
}

// behind are the steps the list at the path came from, with the step itself first, and for a path
// into the things of a block the steps inside it.
func (from madeFrom) behind(step, path string) []string {
	var out []string
	been := map[[2]string]bool{}
	var walk func(step string, path []string)
	walk = func(step string, path []string) {
		at := [2]string{step, strings.Join(path, ".")}
		if step == "" || been[at] {
			return
		}
		been[at] = true
		if !slices.Contains(out, step) {
			out = append(out, step)
		}
		each, list := from(step)
		switch {
		case each != nil:
			walk(each.Step, slices.Concat(splitPath(each.List), inItem(path)))
			if key, rest, ok := inStep(path); ok && key != step {
				walk(key, rest)
			}
		case list != nil:
			for _, v := range through(list, path) {
				walk(v.side.Step, v.path)
			}
		}
	}
	walk(step, splitPath(path))
	return out
}

// searched are the lists the step finds things missing from: both of a comparison, and the one a
// lookup looks in.
func searched(l *contract.OwnList) []contract.OwnSide {
	switch {
	case l == nil:
	case l.Do == contract.ListCompare:
		return l.Lists()
	case l.Do == contract.ListLookup && l.In != nil:
		return l.Lists()[1:]
	}
	return nil
}

// gathers are the blocks that change nothing and whose things a comparison works on or a lookup
// looks in. They go through everything, also when a person chose some: with a part the rest would
// seem to be missing.
func (d Def) gathers() map[string]bool {
	all := allStages(d.Stages)
	from, out := madeFromStages(all), map[string]bool{}
	for _, st := range all {
		for _, x := range searched(st.List) {
			for _, key := range from.behind(x.Step, x.List) {
				i := slices.IndexFunc(all, func(b Stage) bool { return b.Key == key })
				if i >= 0 && all[i].Block != nil && len(all[i].changesOf()) == 0 {
					out[key] = true
				}
			}
		}
	}
	return out
}

// change is a kind of change a step makes. sure is false when it can be any.
type change struct {
	kind   string
	sure   bool
	nested bool // in a block inside the block
}

// takes says the change takes something away, or can.
func (c change) takes() bool {
	return !c.sure || c.kind == contract.KindRemoved || c.kind == contract.KindTurnedOff
}

// edits says the change gives something that is there another value, or can.
func (c change) edits() bool { return !c.sure || c.kind == contract.KindChanged }

// changesOf are the changes the stage makes, those of a block by its steps.
func (st Stage) changesOf() []change {
	var out []change
	var walk func(st Stage, nested bool)
	walk = func(st Stage, nested bool) {
		if st.Block != nil {
			for _, x := range st.Block {
				walk(x, nested || x.Block != nil)
			}
			return
		}
		always := map[string]any{}
		for k, v := range st.Input {
			if v.Always != nil {
				always[k] = v.Always
			}
		}
		for _, part := range st.Def.Parts {
			m := part.Conn.Module()
			if m == nil {
				continue
			}
			for _, cs := range part.Task.Steps {
				if a := m.Actions[cs.Action]; a != nil && !a.ReadOnly {
					kind, sure := a.Kind(cs.Action, always)
					if c := (change{kind, sure, nested}); !slices.Contains(out, c) {
						out = append(out, c)
					}
				}
			}
		}
	}
	walk(st, false)
	return out
}

// stops says the rule counts the change.
func stops(r contract.OwnStop, c change) bool {
	switch {
	case c.nested && r.MoreThan == nil:
		return false // a share is counted only for a list at the top of the task
	case r.Of == "":
		return true
	case !c.sure:
		return r.Of != contract.KindMade
	}
	return r.Of == c.kind
}

// unstopped are the rules a task needs and does not have. What a comparison finds is acted on for
// many things at once, and a wrong list on one side makes everything on the other look wrong, so a
// step that takes things away, or changes those only one list has, always needs one.
func (d Def) unstopped(rules []contract.OwnStop) []contract.OwnStop {
	all := allStages(d.Stages)
	var out []contract.OwnStop
	for _, st := range d.Stages {
		for _, r := range unstoppedIn(all, st, rules, false) {
			if !hasStop(out, r) {
				out = append(out, r)
			}
		}
	}
	return out
}

func hasStop(list []contract.OwnStop, r contract.OwnStop) bool {
	return slices.ContainsFunc(list, func(x contract.OwnStop) bool { return x.Of == r.Of })
}

func unstoppedIn(all []Stage, st Stage, rules []contract.OwnStop, nested bool) []contract.OwnStop {
	if st.Block == nil {
		return nil
	}
	var out []contract.OwnStop
	add := func(r contract.OwnStop) {
		if !hasStop(out, r) {
			out = append(out, r)
		}
	}
	if from := madeFromStages(all).comparisons(st.Each.Step, st.Each.List); len(from) > 0 {
		one := slices.ContainsFunc(from, func(c compared) bool {
			return c.list == contract.ListOnlyFirst || c.list == contract.ListOnlySecond
		})
		for _, c := range st.changesOf() {
			c.nested = c.nested || nested
			if !c.takes() && !(one && c.kind == contract.KindChanged) ||
				slices.ContainsFunc(rules, func(r contract.OwnStop) bool { return stops(r, c) }) {
				continue
			}
			most, of := 10, c.kind
			if !c.sure {
				of = ""
			}
			add(contract.OwnStop{MoreThan: &most, Of: of})
		}
	}
	for _, x := range st.Block {
		for _, r := range unstoppedIn(all, x, rules, true) {
			add(r)
		}
	}
	return out
}

// ComparisonWarnings are the details that give a system the value of a compared field it already has,
// where the value in the other list was probably meant. The task can still run: the detail may need
// exactly that value. So nothing is said of a step that only makes something new or takes something
// away, or when a change to the same system uses the other value too, as one that moves somebody from
// one group to another does.
func (d Def) ComparisonWarnings() []DraftProblem {
	all := allStages(d.Stages)
	var out []DraftProblem
	for _, st := range all {
		item := st.sees.item
		if item == nil || len(item.otherField) == 0 || !slices.ContainsFunc(st.changesOf(), change.edits) {
			continue
		}
		for _, key := range sortedOwn(st.Input) {
			for _, path := range copiedPaths(st.Input[key]) {
				if len(path) < 3 || path[0] != values.NameItem {
					continue
				}
				other := item.otherField[strings.Join(path[1:], ".")]
				if other == "" {
					continue
				}
				conn, there := st.Place(path).connName(), item.at(splitPath(other)).connName()
				if conn == "" || conn == there || !st.changesOn(conn) || slices.ContainsFunc(all, func(x Stage) bool {
					return x.sees.item == item && x.changesOn(conn) && x.readsItem(other)
				}) {
					continue
				}
				out = append(out, DraftProblem{Step: st.Key, Part: inputPart(key),
					Msg: i18n.F("%s is what the system already has, so writing it changes nothing. For the value in the other list, use %s.",
						i18n.V(strings.Join(path, ".")), i18n.V(values.NameItem+"."+other))})
			}
		}
	}
	return out
}

// InStep is the problem with the key of its step in front, for where the step is not shown beside it.
func (p DraftProblem) InStep() i18n.Msg {
	if p.Step == "" {
		return p.Msg
	}
	return i18n.F("Step %s: %s", i18n.V(p.Step), p.Msg)
}

// connName is the name of the connection the value comes from, or "".
func (s *Shape) connName() string {
	if s == nil {
		return ""
	}
	return s.Conn.Name
}

// changesOn says the stage changes something on the connection.
func (st Stage) changesOn(conn string) bool {
	return slices.ContainsFunc(st.Def.Parts, func(p Part) bool {
		return p.Conn.Name == conn && p.Conn.Module() != nil && p.Task.Changes(p.Conn.Module())
	})
}

// readsItem says a detail of the stage uses the field of the thing in hand.
func (st Stage) readsItem(field string) bool {
	path := append([]string{values.NameItem}, splitPath(field)...)
	for _, v := range st.Input {
		if slices.ContainsFunc(v.Reads(), func(r values.Named) bool { return slices.Equal(r.Path, path) }) {
			return true
		}
	}
	return false
}

// copiedPaths are the values the detail gives on unchanged.
func copiedPaths(v contract.OwnValue) [][]string {
	if v.Formula != "" {
		if f, err := values.ParseFormula(v.Formula); err == nil {
			return f.Copies
		}
	} else if path := single(v); path != nil {
		return [][]string{path}
	}
	return nil
}

// checkCompared says what is wrong with how the stage uses a comparison, or nil.
func (d Def) checkCompared(st Stage) *i18n.Msg {
	all := allStages(d.Stages)
	if missing := unstoppedIn(all, st, d.Own.StopIf, false); len(missing) > 0 {
		if hasStop(missing, contract.OwnStop{}) {
			missing = slices.DeleteFunc(missing, func(r contract.OwnStop) bool { return r.Of != "" })
		}
		raw, _ := json.Marshal(missing)
		return note(i18n.F("It changes what a comparison found, so the task needs a rule that stops it when that is too much. Add this to the task, with the number you want: %s", i18n.V(`"stop_if": `+string(raw))))
	}
	from := madeFromStages(all)
	for _, x := range allStages([]Stage{st}) {
		if x.Block != nil || !slices.ContainsFunc(x.changesOf(), change.takes) {
			continue
		}
		for _, v := range x.Input {
			for _, r := range v.Reads() {
				if !r.Size && d.readsCompared(from, all, x, r) {
					return note(i18n.F("It takes away everything a comparison found at once, so nothing can count it. Go through the list with each, one at a time."))
				}
			}
		}
	}
	return nil
}

// blocksAround are the keys of the blocks the step is in, with the outermost first.
func blocksAround(all []Stage, step string) []string {
	var out []string
	for _, b := range all {
		if slices.ContainsFunc(allStages(b.Block), func(x Stage) bool { return x.Key == step }) {
			out = append(out, b.Key)
		}
	}
	return out
}

// readsCompared says the value is a whole list that a comparison found: in what a step gave, or in
// the thing in hand.
func (d Def) readsCompared(from madeFrom, all []Stage, st Stage, r values.Named) bool {
	around := blocksAround(all, st.Key)
	var step string
	var path []string
	switch {
	case r.Path[0] == values.NameSteps && len(r.Path) > 2:
		step, path = r.Path[1], r.Path[2:]
	case r.Path[0] == values.NameItem && len(r.Path) > 1 && len(around) > 0:
		step, path = around[len(around)-1], append([]string{contract.BlockItem}, r.Path[1:]...)
	default:
		return false
	}
	if each, _ := from(step); each != nil && path[0] != contract.BlockItem && path[0] != contract.BlockSteps {
		return false // how many things there were, or how they ended
	}
	return slices.ContainsFunc(from.comparisonsAt(around, step, path, noneInHand), func(c compared) bool { return c.whole })
}

// unsure says why the block may not take away what a comparison found only in one list: something
// is missing from the other, and it could be one of these.
func (sc scope) unsure(all []Stage, st Stage) *i18n.Msg {
	if !slices.ContainsFunc(st.changesOf(), change.takes) {
		return nil
	}
	for _, c := range madeFromStages(all).comparisons(st.Each.Step, st.Each.List) {
		other := map[string]string{contract.ListOnlyFirst: contract.SideSecond, contract.ListOnlySecond: contract.SideFirst}[c.list]
		if other == "" {
			continue
		}
		hole, err := sc.holeOf(all, c.step, other)
		switch {
		case err != nil:
			return msgOf(err)
		case hole != nil:
			return note(i18n.F("%s One of them could be what seems to be missing, so nothing is taken away. Fix them, or leave them out with a filter before the comparison.", *hole))
		}
	}
	return nil
}

// holeOf is why something may be missing from the side of the comparison, or nil. A comparison
// inside a block that has ended compared once for each thing, and a hole in any of those counts.
func (sc scope) holeOf(all []Stage, step, side string) (*i18n.Msg, error) {
	if s := sc.source(step); s != nil {
		if hole, ok := s.Holes[side]; ok {
			return &hole, nil
		}
		return nil, nil
	}
	for _, key := range blocksAround(all, step) {
		if s := sc.source(key); s != nil {
			return sc.holeInThings(all, s, step, side)
		}
	}
	return nil, nil
}

// holeInThings is holeOf for a comparison inside the block s.
func (sc scope) holeInThings(all []Stage, s *System, step, side string) (*i18n.Msg, error) {
	s.lost.mu.Lock()
	defer s.lost.mu.Unlock()
	id := step + "\n" + side
	if hole, ok := s.lost.holes[id]; ok {
		return hole, nil
	}
	rows, err := sc.blockRows(s)
	if err != nil {
		return nil, err
	}
	var hole *i18n.Msg
	if ran, some := rows.(ranThings); some {
		for i := 0; i < len(ran.lines) && hole == nil; i++ {
			t, err := ran.load(i)
			if err != nil {
				return nil, err
			}
			if hole, err = t.scope().holeOf(all, step, side); err != nil {
				return nil, err
			}
		}
	}
	if s.lost.holes == nil {
		s.lost.holes = map[string]*i18n.Msg{}
	}
	s.lost.holes[id] = hole
	return hole, nil
}

// picksIn are the comparisons that keep only the things a person chose, by the key of the block the
// choice is for, or "" for a choice that names none. A comparison that another one works on, or that a
// lookup looks in, keeps everything: with a part of a list the rest would seem to be missing.
func (d Def) picksIn() map[string][]string {
	all := allStages(d.Stages)
	from, works := madeFromStages(all), map[string]bool{}
	for _, st := range all {
		for _, x := range searched(st.List) {
			for _, c := range from.comparisons(x.Step, x.List) {
				works[c.step] = true
			}
		}
	}
	out := map[string][]string{}
	for _, st := range d.Stages {
		switch {
		case st.List != nil && st.List.Do == contract.ListCompare && !works[st.Key]:
			out[""] = append(out[""], st.Key)
		case st.Block != nil:
			for _, c := range from.comparisons(st.Each.Step, st.Each.List) {
				if c.near && !works[c.step] {
					out[st.Key] = append(out[st.Key], c.step)
				}
			}
		}
	}
	return out
}

// Picks says the things the task runs for can be chosen by name.
func (d Def) Picks() bool { return d.HasBlock() || len(d.picksIn()[""]) > 0 }

// pickedBefore says a comparison behind the block kept only the things the person chose.
func (p *Plan) pickedBefore(block string) bool {
	return slices.ContainsFunc(p.picksIn[block], func(step string) bool {
		s := p.source(step)
		return s != nil && s.Picked
	})
}
