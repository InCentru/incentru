// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// Kinds counts things by the kind of change made to them. A thing counts once for each kind, however
// many steps make a change of that kind, and Any counts it once for all of them.
type Kinds struct {
	Made      int `json:"made,omitempty"`
	Changed   int `json:"changed,omitempty"`
	TurnedOff int `json:"turned_off,omitempty"`
	Removed   int `json:"removed,omitempty"`
	Any       int `json:"any,omitempty"`
	// Unsure are those among Changed whose change can be one of any kind.
	Unsure int `json:"unsure,omitempty"`
	// Open are the kinds of changes nobody can count before the task runs.
	Open []string `json:"open,omitempty"`
}

// of is the count of the kind, or of all of them when it is empty.
func (k Kinds) of(kind string) int {
	switch kind {
	case contract.KindMade:
		return k.Made
	case contract.KindChanged:
		return k.Changed
	case contract.KindTurnedOff:
		return k.TurnedOff
	case contract.KindRemoved:
		return k.Removed
	}
	return k.Any
}

// Of is the count of the kind, or of all things that change when it is empty.
func (k Kinds) Of(kind string) int { return k.of(kind) }

// Total is how many changes there are of every kind together.
func (k Kinds) Total() int { return k.Made + k.Changed + k.TurnedOff + k.Removed }

func (k *Kinds) count(kind string, sure bool, n int) {
	switch kind {
	case contract.KindMade:
		k.Made += n
	case contract.KindTurnedOff:
		k.TurnedOff += n
	case contract.KindRemoved:
		k.Removed += n
	default:
		k.Changed += n
		if !sure {
			k.Unsure += n
		}
	}
	k.Any += n
}

func (k *Kinds) open(kind string) {
	if !slices.Contains(k.Open, kind) {
		k.Open = append(k.Open, kind)
	}
}

func (k *Kinds) add(x Kinds) {
	k.Made, k.Changed, k.TurnedOff, k.Removed = k.Made+x.Made, k.Changed+x.Changed, k.TurnedOff+x.TurnedOff, k.Removed+x.Removed
	k.Any, k.Unsure = k.Any+x.Any, k.Unsure+x.Unsure
	for _, o := range x.Open {
		k.open(o)
	}
}

// once is k with every count at most 1.
func (k Kinds) once() Kinds {
	k.Made, k.Changed, k.TurnedOff, k.Removed = min(1, k.Made), min(1, k.Changed), min(1, k.TurnedOff), min(1, k.Removed)
	k.Any, k.Unsure = min(1, k.Any), min(1, k.Unsure)
	return k
}

// Words say how many things there are of each kind.
func (k Kinds) Words() []i18n.Msg {
	var out []i18n.Msg
	for _, x := range []struct {
		n    int
		word i18n.Msg
	}{{k.Removed, i18n.F("Removed")}, {k.TurnedOff, i18n.F("Turned off")}, {k.Made, i18n.F("Made")}, {k.Changed, i18n.F("Changed")}} {
		if x.n > 0 {
			out = append(out, i18n.F("%s: %s", x.word, i18n.V(plainText(float64(x.n)))))
		}
	}
	return out
}

// kinds counts the changes the plan makes outside of its blocks, each run of a step as one.
func (p *Plan) kinds() Kinds {
	var k Kinds
	for _, s := range p.Systems {
		if s.Off || s.LeftOut != nil || s.isBlock() {
			continue
		}
		for _, st := range s.Steps {
			if !st.Changes || !st.On || st.Skipped {
				continue
			}
			a := s.action(st.Action)
			if a == nil {
				continue
			}
			if !st.Later {
				for _, it := range st.Items {
					if !it.Idle() {
						kind, sure := a.Kind(st.Action, it.Input)
						k.count(kind, sure, 1)
					}
				}
				continue
			}
			kind, sure := a.Kind(st.Action, s.Known)
			k.count(kind, sure, max(1, len(st.Names)))
			cs, _ := specOf(s.Spec.Steps, st.Key)
			if len(st.Names) == 0 && (s.Each != nil || cs.Each != "") {
				k.open(kind)
				if !sure {
					k.open(contract.KindTurnedOff)
					k.open(contract.KindRemoved)
				}
			}
		}
	}
	return k
}

// AllKinds counts all the changes the plan makes, those of its blocks by thing.
func (p *Plan) AllKinds() Kinds {
	k := p.kinds()
	for _, s := range p.Blocks() {
		if !s.Off && s.LeftOut == nil {
			k.add(s.Things.Kinds)
		}
	}
	return k
}

// thingKinds are the kinds of change the plan of one thing makes: its own steps count as one thing,
// and those of a block inside it by the things of that block.
func (p *Plan) thingKinds() Kinds {
	k := p.kinds().once()
	for _, s := range p.Blocks() {
		if !s.Off && s.LeftOut == nil {
			k.add(s.Things.Kinds)
		}
	}
	return k
}

// ranKinds are the kinds of change the run of one thing made.
func (r *Run) ranKinds() Kinds {
	var k Kinds
	for _, s := range r.Plan.Systems {
		if s.isBlock() {
			continue
		}
		for _, st := range s.Steps {
			a := s.action(st.Action)
			if !st.Changes || a == nil {
				continue
			}
			for _, it := range st.Items {
				if it.State == StateDone && !it.Unchanged {
					kind, sure := a.Kind(st.Action, it.Input)
					k.count(kind, sure, 1)
				}
			}
		}
	}
	k = k.once()
	for _, s := range r.Plan.Blocks() {
		k.add(s.Things.Kinds)
	}
	return k
}

// listOf is where the list of the block was read: how many things it had before a step chose some of
// them, and what a person calls it.
func (p *Plan) listOf(sc scope, st Stage) (n int, title i18n.Msg, source string, err error) {
	table, step, path := st.Each.Table, st.Each.Step, st.Each.List
	for table == "" {
		s := sc.source(step)
		if s == nil {
			break
		}
		title = i18n.M(s.StageTitle)
		if s.List == nil {
			break
		}
		from, ok := s.List.From(path)
		if !ok {
			break
		}
		table, step, path = from.Table, from.Step, from.List
	}
	if table != "" {
		_, t, err := p.tableOf(table)
		if err != nil {
			return 0, title, "", err
		}
		return t.Count, i18n.V(t.Label), table, nil
	}
	rows, err := sc.things(step, "", path)
	if err != nil {
		return 0, title, "", err
	}
	return rows.Len(), title, step, nil
}

// TakesAway are the kinds of change of the task that take something away (contract.KindTurnedOff and
// contract.KindRemoved), as far as a step that makes them runs more than once.
func (d Def) TakesAway() []string {
	var out []string
	add := func(kind string, sure bool) {
		for _, k := range []string{contract.KindTurnedOff, contract.KindRemoved} {
			if (k == kind || !sure) && !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	steps := func(d Def, input map[string]any, all bool) {
		for _, part := range d.Parts {
			m := part.Conn.Module()
			if m == nil {
				continue
			}
			for _, cs := range part.Task.Steps {
				if a := m.Actions[cs.Action]; a != nil && !a.ReadOnly && (all || cs.Each != "") {
					add(a.Kind(cs.Action, input))
				}
			}
		}
	}
	if d.Own == nil {
		steps(d, nil, false)
	}
	var walk func(stages []Stage, inside bool)
	walk = func(stages []Stage, inside bool) {
		for _, st := range stages {
			if st.Block != nil {
				walk(st.Block, true)
				continue
			}
			always := map[string]any{}
			for k, v := range st.Input {
				if v.Always != nil {
					always[k] = v.Always
				}
			}
			steps(st.Def, always, inside || st.Each != nil)
		}
	}
	walk(d.Stages, false)
	slices.Sort(out)
	return out
}
