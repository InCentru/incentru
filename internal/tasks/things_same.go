// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/values"
)

// handedValue is a detail one thing of a block was given, to tell whether two things are the same
// without telling the AI tool what a hidden value is.
type handedValue struct {
	key string // the step and the detail
	sum [sha256.Size]byte
	// hides says the AI tool does not see the value as it is, and view stands for what it does see of
	// what the value was made from: where something is hidden, and what stands beside that.
	hides bool
	view  [sha256.Size]byte
	// plain says only one value in it can be another one for another thing, and rest is what is left of a block inside
	// this one when its details do not count.
	plain bool
	rest  int
	// waits says it is read by something that waits for a step that has not run yet, so the binding of the thing does
	// not have it.
	waits bool
}

// handedOf is the detail g of the system s, which came to v.
func (sc scope) handedOf(e *Engine, g Given, v both, s *System) handedValue {
	reads := g.Reads()
	vary := 0 // the answers and the day are the same for every thing
	for _, r := range reads {
		if r.Path[0] != values.NameAsk && r.Path[0] != values.NameToday {
			vary++
		}
	}
	h := handedValue{key: g.Key, sum: jsonSum(v.real), hides: v.hides(), plain: vary == 1}
	if !h.hides {
		return h
	}
	if g.Text == "" && g.Formula == "" {
		h.view = jsonSum(v.view())
		return h
	}
	views := make([]any, len(reads))
	for i, r := range reads {
		if at, err := sc.readAt(e, r, s); err == nil { // it was worked out, so every place can be read
			views[i] = at.view()
		}
	}
	h.view = jsonSum(views)
	return h
}

// readAt is all that stands at the place r reads, or how many things do when that is all it reads.
func (sc scope) readAt(e *Engine, r values.Named, s *System) (both, error) {
	x, rest, err := sc.root(e, r.Path, s)
	if err != nil {
		return both{}, err
	}
	at := both{allAt(x.real, rest), allAt(x.seen, rest)}
	if r.Size && !scalar(at.real) {
		n, _ := sizeAt(x.real, rest)
		return both{n, n}, nil
	}
	return at, nil
}

// waitingReads are the places read by what the step still has to work out: its texts and formulas
// that wait for a step, the lists of a list step, and all that the steps of a block take from
// outside it.
func (s *System) waitingReads(e *Engine, sc scope) []values.Named {
	var out []values.Named
	list := func(step, path string) {
		if step != "" {
			out = append(out, values.Named{Path: append([]string{values.NameSteps, step}, splitPath(path)...)})
		}
	}
	lists := func(l *contract.OwnList) {
		if l != nil {
			for _, x := range l.Lists() {
				list(x.Step, x.List)
			}
		}
	}
	for _, g := range s.Given {
		if g.Text == "" && g.Formula == "" {
			continue // one place alone is known, or is all that waits
		}
		reads := g.Reads()
		if slices.ContainsFunc(reads, func(r values.Named) bool {
			_, _, err := sc.root(e, r.Path, s)
			return errors.Is(err, errWaits)
		}) {
			out = append(out, reads...)
		}
	}
	lists(s.List)
	var inside func(each *contract.OwnEach)
	inside = func(each *contract.OwnEach) {
		list(each.Step, each.List)
		take := func(v contract.OwnValue) {
			for _, r := range v.Reads() {
				if r.Path[0] == values.NameSteps { // an item is a thing of the block itself
					out = append(out, r)
				}
			}
		}
		for _, x := range each.Steps {
			for _, k := range slices.Sorted(maps.Keys(x.Input)) {
				take(x.Input[k])
			}
			for _, c := range x.If {
				take(c.Source())
			}
			lists(x.List)
			if x.Each != nil {
				inside(x.Each)
			}
		}
	}
	if s.Each != nil {
		inside(&s.Each.OwnEach)
	}
	return out
}

// varies says what the step or the block with the key gives can be something else for another thing.
func (sc scope) varies(key string) bool {
	if _, in := sc.hands[key]; in {
		return true
	}
	for sc.p.in != nil {
		sc = sc.p.in.outer
	}
	return sc.step(key) == nil
}

// waitingFor are the values that are there already for what the step still has to work out, as far
// as they can be other ones for another thing.
func (s *System) waitingFor(e *Engine, sc scope) []handedValue {
	var out []handedValue
	had := map[string]bool{}
	for _, r := range s.waitingReads(e, sc) {
		if r.Path[0] != values.NameItem && (r.Path[0] != values.NameSteps || !sc.varies(r.Path[1])) {
			continue
		}
		key := "\x00" + strings.Join(r.Path, ".")
		if r.Size {
			key += "\x00size"
		}
		if had[key] {
			continue
		}
		had[key] = true
		at, err := sc.readAt(e, r, s)
		if err != nil {
			continue // it waits too, or cannot be read
		}
		if empty(at.real) {
			key += "\x00empty" // everybody sees that, so it is never one that could be the same as a hidden value
		}
		out = append(out, handedValue{key: key, sum: jsonSum(at.real), hides: at.hides(), view: jsonSum(at.view()), plain: r.Path[0] == values.NameItem, waits: true})
	}
	return out
}

// view is x with a mark in place of what is hidden.
func (x both) view() any {
	switch v := x.real.(type) {
	case []any:
		out := make([]any, len(v))
		for i, y := range v {
			out[i] = both{y, itemOf(x.seen, i, len(v))}.view()
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, y := range v {
			out[k] = both{y, fieldOf(x.seen, k)}.view()
		}
		return out
	}
	if x.hides() {
		return hidden{}
	}
	return x.real
}

func jsonSum(v any) [sha256.Size]byte {
	raw, _ := json.Marshal(v)
	return sha256.Sum256(raw)
}

// handed are the details the steps of one thing were given, and what those that wait will use. A
// block inside it counts as one.
func (p *Plan) handed(e *Engine) []handedValue {
	var out []handedValue
	sc := p.scope()
	for _, s := range p.Systems {
		list := s.handed
		if s.waiting() {
			list = append(slices.Clone(list), s.waitingFor(e, sc)...)
		}
		for _, h := range list {
			h.key = s.name() + "\x00" + h.key
			out = append(out, h)
		}
		if b := s.Things; b != nil {
			out = append(out, handedValue{key: s.name(), sum: sha256.Sum256(append([]byte(b.Digest), b.waits[:]...)), hides: b.hides, view: b.view, rest: b.Of, waits: true})
		}
	}
	return out
}

// hiddenView stands for what the AI tool sees of the hidden details in list. It is empty when none
// of them is hidden.
func hiddenView(list []handedValue) string {
	var out []byte
	for _, h := range list {
		if h.hides {
			out = append(append(append(out, h.key...), 0), h.view[:]...)
		}
	}
	return string(out)
}

// waitingValues stands for the values in list that the binding of the thing does not have.
func waitingValues(list []handedValue) string {
	var out []byte
	for _, h := range list {
		if h.waits {
			out = append(append(append(out, h.key...), 0), h.sum[:]...)
		}
	}
	return string(out)
}

// look notes what the AI tool sees of the details of all things of the block, and what their
// binding does not have.
func (b *Things) look(handed [][]handedValue) {
	all, waits := sha256.New(), sha256.New()
	for _, list := range handed {
		view := sha256.Sum256([]byte(hiddenView(list)))
		all.Write(view[:])
		later := sha256.Sum256([]byte(waitingValues(list)))
		waits.Write(later[:])
		for _, h := range list {
			b.hides = b.hides || h.hides
		}
	}
	all.Sum(b.view[:0])
	waits.Sum(b.waits[:0])
}

// setAside leaves out the things that could be the same as another one without anyone being told so:
// a detail is hidden from the AI tool in one of them only, and all other details are the same. It
// goes by what the AI tool sees already and never by whether the two are equal, because the answer
// would confirm a guess at the hidden value.
func (s *System) setAside(sc scope, st Stage, all []Thing, handed [][]handedValue) {
	const isHidden, isReadable = 1, 2
	todo := func(i int) bool { return all[i].State == ThingWillMake || all[i].State == ThingWillChange }
	how, plain := map[string]int{}, map[string]bool{}
	for i, list := range handed {
		if !todo(i) {
			continue
		}
		for _, h := range list {
			if h.hides {
				how[h.key] |= isHidden
			} else {
				how[h.key] |= isReadable
			}
			plain[h.key] = h.plain
		}
	}
	mixed := func(h handedValue) bool { return how[h.key] == isHidden|isReadable }
	some, simple := false, true
	for key, x := range how {
		if x == isHidden|isReadable {
			some, simple = true, simple && plain[key]
		}
	}
	if !some || simple && sc.oneOrigin(st.Each.Step, st.Each.Table) {
		return // a system's own list hides the same value everywhere in a field
	}
	rest := func(list []handedValue) [sha256.Size]byte {
		sum := sha256.New()
		for _, h := range list {
			sum.Write(append([]byte(h.key), 0))
			if mixed(h) {
				_ = binary.Write(sum, binary.BigEndian, int64(h.rest))
				continue
			}
			sum.Write(h.sum[:])
			sum.Write(h.view[:])
		}
		return [sha256.Size]byte(sum.Sum(nil))
	}
	type place struct {
		rest [sha256.Size]byte
		key  string
	}
	readable := map[place]bool{}
	for i, list := range handed {
		if !todo(i) {
			continue
		}
		like := rest(list)
		for _, h := range list {
			if mixed(h) && !h.hides {
				readable[place{like, h.key}] = true
			}
		}
	}
	for i, list := range handed {
		if !todo(i) {
			continue
		}
		like := rest(list)
		for _, h := range list {
			if h.hides && readable[place{like, h.key}] {
				line := &all[i]
				line.State, line.Changes, line.Kinds = ThingWrong, 0, Kinds{}
				line.Why = note(i18n.F("It could be the same as another one in the list, but a value is hidden from the AI tool in only one of them. Run the task yourself to do them all."))
				break
			}
		}
	}
}

// oneOrigin says the things of the step's list all come from one list of one system, so that a field
// of theirs shows the same value in the same way everywhere.
func (sc scope) oneOrigin(step, table string) bool {
	if table != "" {
		return slices.ContainsFunc(sc.p.Tables, func(t *PlanTable) bool { return t.Key == table && t.Conn != "" })
	}
	src := sc.source(step)
	switch {
	case src == nil || src.Each != nil:
		return false
	case src.List == nil:
		return src.Conn != ""
	case src.List.Do == contract.ListCompare:
		return false
	}
	for _, x := range src.List.Lists() {
		if !sc.oneOrigin(x.Step, x.Table) {
			return false
		}
	}
	return true
}
