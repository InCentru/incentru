// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"slices"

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
		x, rest, err := sc.root(e, r.Path, s)
		if err != nil {
			continue // it was worked out, so every place can be read
		}
		at := both{allAt(x.real, rest), allAt(x.seen, rest)}
		if r.Size && !scalar(at.real) {
			views[i], _ = sizeAt(x.real, rest)
			continue
		}
		views[i] = at.view()
	}
	h.view = jsonSum(views)
	return h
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

// handed are the details the steps of one thing were given. A block inside it counts as one.
func (p *Plan) handed() []handedValue {
	var out []handedValue
	for _, s := range p.Systems {
		for _, h := range s.handed {
			h.key = s.name() + "\x00" + h.key
			out = append(out, h)
		}
		if b := s.Things; b != nil {
			out = append(out, handedValue{key: s.name(), sum: sha256.Sum256([]byte(b.Digest)), hides: b.hides, view: b.view, rest: b.Of})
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

// look notes what the AI tool sees of the details of all things of the block.
func (b *Things) look(handed [][]handedValue) {
	all := sha256.New()
	for _, list := range handed {
		view := sha256.Sum256([]byte(hiddenView(list)))
		all.Write(view[:])
		for _, h := range list {
			b.hides = b.hides || h.hides
		}
	}
	all.Sum(b.view[:0])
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
