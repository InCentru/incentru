// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/values"
)

// lost is what may be missing from a list because of the steps it came from. Who looks for a thing
// in the list and does not find it can't tell whether the thing is really not there.
type lost struct {
	// rows are how many rows a step left out because it was not sure of them, and things the things
	// of a block for which the step that gives the list did not work or did not run. Both go by
	// where that was, so that a step many things use counts once.
	rows   map[string]int
	things map[string]bool
	// left says which step was left out without knowing that it should be, and why.
	left *leftUnsure
	// part says a block went through only a part of its things, and cut is set when only the first
	// part of a longer list was read.
	part bool
	cut  *i18n.Msg
}

type leftUnsure struct {
	title string
	why   i18n.Msg
}

func (l lost) nothing() bool {
	return len(l.rows) == 0 && len(l.things) == 0 && l.left == nil && !l.part && l.cut == nil
}

func (l lost) count() (rows, things int) {
	for _, n := range l.rows {
		rows += n
	}
	return rows, len(l.things)
}

// lostCache keeps what is lost in the things of a block, by the path that was looked at: a step of
// another block can ask for each of its own things. holes are those of the comparisons inside the
// block, by the step and the side, with nil for none.
type lostCache struct {
	mu    sync.Mutex
	at    map[string]lost
	holes map[string]*i18n.Msg
}

// lostFrom is what may be missing from the list at the path in what the step gave, once that is
// there. A row that a condition surely leaves out is not lost.
func (sc scope) lostFrom(step, path string) (lost, error) {
	w := newLostWalk()
	err := w.walk(sc, step, splitPath(path), noneInHand)
	return w.lost, err
}

// noneInHand says a path does not go through the thing in hand.
const noneInHand = -1

// lostWalk goes back through the steps a list came from.
type lostWalk struct {
	lost
	been map[string]bool
}

func newLostWalk() *lostWalk {
	return &lostWalk{lost: lost{rows: map[string]int{}, things: map[string]bool{}}, been: map[string]bool{}}
}

// walk adds what is lost on the way to the values at the path in what the step gave. known is how
// many fields of the path lead to the thing in hand, or noneInHand. That thing is there, so what was
// lost beside it does not count, only what was lost inside it.
func (w *lostWalk) walk(sc scope, step string, path []string, known int) error {
	if step == "" || known >= len(path) {
		return nil
	}
	if _, in := sc.hands[step]; in {
		p := sc.p
		for p.in != nil && p.in.key != step {
			p = p.in.outer.p
		}
		if p.in == nil {
			return nil
		}
		return w.source(p.in.outer, p.in.each, path, max(known, 0))
	}
	if src := sc.source(step); src != nil {
		return w.system(sc, src, path, known)
	}
	return nil
}

// source goes on in the list that a block goes through, for a path in a thing of the block.
func (w *lostWalk) source(sc scope, each *contract.OwnEach, path []string, known int) error {
	up := splitPath(each.List)
	if known != noneInHand {
		known = len(up) + max(known-1, 0)
	}
	return w.walk(sc, each.Step, slices.Concat(up, inItem(path)), known)
}

// inItem is what is left of a path in a thing of a block inside the thing the block took. It is
// empty for a path to anything else, such as how the thing ended.
func inItem(path []string) []string {
	if len(path) > 0 && path[0] == contract.BlockItem {
		return path[1:]
	}
	return nil
}

// inStep is the step of a block that a path in a thing of the block goes to, and what is left of the
// path in what that step gave.
func inStep(path []string) (key string, rest []string, ok bool) {
	if len(path) < 2 || path[0] != contract.BlockSteps {
		return "", nil, false
	}
	return path[1], path[2:], true
}

func (w *lostWalk) system(sc scope, s *System, path []string, known int) error {
	at := sc.where(s)
	id := at + "\n" + pathKey(path, known)
	if w.been[id] {
		return nil
	}
	w.been[id] = true
	if known == noneInHand {
		n := s.Apart
		for _, k := range s.NotKnown {
			n += k.Count
		}
		if n > 0 {
			w.rows[at] = n
		}
		w.part = w.part || s.Part
		if s.CutAt > 0 && w.cut == nil {
			w.cut = note(cutMsg(s.Spec.Title, s.CutAt))
		}
		if s.LeftOut != nil && w.left == nil {
			unsure, err := s.leftUnsurely(sc)
			if err != nil {
				return err
			}
			if unsure {
				w.left = &leftUnsure{s.StageTitle, *s.LeftOut}
			}
		}
	}
	switch {
	case s.Each != nil:
		key, rest, ok := inStep(path)
		if !ok {
			return w.source(sc, &s.Each.OwnEach, path, known)
		}
		if known == noneInHand {
			if err := w.source(sc, &s.Each.OwnEach, nil, noneInHand); err != nil {
				return err
			}
		}
		if known -= 2; known < 0 {
			known = noneInHand
		}
		return w.inThings(sc, s, key, rest, known)
	case s.List != nil:
		for _, v := range through(s.List, path) {
			if err := w.walk(sc, v.side.Step, v.path, v.inHand(known)); err != nil {
				return err
			}
		}
	}
	return nil
}

func pathKey(path []string, known int) string {
	return strings.Join(path, ".") + "\n" + strconv.Itoa(known)
}

// where names the step the system is of: one step has one name, however it was reached, and in each
// thing of a block it has another.
func (sc scope) where(s *System) string {
	p := sc.p
	for p.in != nil && p.in.outer.step(s.Stage) == s {
		p = p.in.outer.p
	}
	if p.in == nil {
		return s.Stage
	}
	return thingID(p.in.folder, p.in.n) + "/" + s.Stage
}

func thingID(folder string, n int) string { return folder + "/" + strconv.Itoa(n) }

// inThings adds what is lost in the things of the block s, on the way to the path in what their step
// with the key gave.
func (w *lostWalk) inThings(sc scope, s *System, key string, path []string, known int) error {
	s.lost.mu.Lock()
	defer s.lost.mu.Unlock()
	id := key + "\n" + pathKey(path, known)
	found, ok := s.lost.at[id]
	if !ok {
		rows, err := sc.blockRows(s)
		if err != nil {
			return err
		}
		all := newLostWalk()
		if ran, some := rows.(ranThings); some {
			for i := range ran.lines {
				if err := all.inThing(ran, i, key, path, known); err != nil {
					return err
				}
			}
		}
		if found = all.lost; s.lost.at == nil {
			s.lost.at = map[string]lost{}
		}
		s.lost.at[id] = found
	}
	for k, n := range found.rows {
		w.rows[k] = n
	}
	for k := range found.things {
		w.things[k] = true
	}
	w.part = w.part || found.part
	if w.left == nil {
		w.left = found.left
	}
	if w.cut == nil {
		w.cut = found.cut
	}
	return nil
}

// inThing is inThings for thing i.
func (w *lostWalk) inThing(ran ranThings, i int, key string, path []string, known int) error {
	t, err := ran.load(i)
	if err != nil {
		return err
	}
	line, sc := ran.lines[i], t.scope()
	gone := func() { w.things[thingID(ran.s.Things.ID, line.N)] = true }
	at := slices.IndexFunc(t.Plan.Systems, func(s *System) bool { return s.Stage == key })
	if at < 0 {
		if line.State != ThingLeftOut {
			gone()
		}
		return nil
	}
	s := t.Plan.Systems[at]
	switch {
	case s.Off:
		return nil
	case s.LeftOut != nil:
		unsure, err := s.leftUnsurely(sc)
		if err != nil {
			return err
		}
		if unsure {
			gone()
			return nil
		}
	default:
		if there, waits := s.gaveAll(sc); !there {
			// A thing that is the same as another one is done with that one.
			if !waits || line.Same == 0 {
				gone()
			}
			return nil
		}
	}
	return w.system(sc, s, path, known)
}

// gaveAll says the step ran and what it gave is there, or that it still waits.
func (s *System) gaveAll(sc scope) (there, waits bool) {
	if s.isBlock() {
		_, err := sc.blockRows(s)
		return err == nil, errors.Is(err, errWaits)
	}
	if s.Blocked != nil || len(s.Steps) == 0 {
		return false, false
	}
	_, state := s.output()
	return s.Steps[0].State == StateRead || s.Steps[0].State == StateDone, state == StatePending
}

// leftUnsurely says the step was left out without knowing that it should be: a fact its conditions
// read is not known, or something may be missing from what its conditions and details read.
func (s *System) leftUnsurely(sc scope) (bool, error) {
	if s.Unsure {
		return true, nil
	}
	var reads []values.Named
	for _, c := range s.If {
		reads = append(reads, c.Source().Reads()...)
	}
	for _, g := range s.Given {
		reads = append(reads, g.Reads()...)
	}
	for _, r := range reads {
		var step string
		var path []string
		switch {
		case r.Path[0] == values.NameSteps:
			step, path = r.Path[1], r.Path[2:]
		case r.Path[0] == values.NameItem && sc.p.in != nil:
			step, path = sc.p.in.key, append([]string{contract.BlockItem}, r.Path[1:]...)
		default:
			continue
		}
		w := newLostWalk()
		if err := w.walk(sc, step, path, noneInHand); err != nil || !w.nothing() {
			return err == nil, err
		}
	}
	return false, nil
}
