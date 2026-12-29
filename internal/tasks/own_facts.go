// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/values"
)

// A fact (contract.WordFact) can be not known. That is neither yes nor no nor an old date, so no
// condition on it holds, not even "is not": a task that turns off the accounts nobody uses must not
// pick the ones it knows nothing about. The task then says how many it left out for that.

// Fact is a fact a value is.
type Fact struct {
	// Name is its name in the action's output, and Label the one for people.
	Name  string   `json:"name"`
	Label i18n.Msg `json:"label"`
	// Conn is the connection it comes from.
	Conn string `json:"conn,omitempty"`

	// input is the key of the action's input that asks for it, and notAsked what is wrong when the
	// step does not ask.
	input    string
	notAsked *i18n.Msg
}

// NotKnown is how many things a step left out only because a fact about them is not known.
type NotKnown struct {
	Fact
	Count int `json:"count"`
}

// askFacts notes on the facts in s that the step's input does not ask for.
func (s *Shape) askFacts(d Def, input map[string]contract.OwnValue) {
	if s == nil {
		return
	}
	if f := s.Fact; f != nil {
		v, given := input[f.input]
		names, _ := v.Always.([]any)
		if one, ok := v.Always.(string); ok {
			names = []any{one}
		}
		// Which facts an answer or an earlier step asks for is known only when the task runs.
		if (!given || v.Always != nil) && !slices.Contains(names, any(f.Name)) {
			label := i18n.V(f.input)
			if in, ok := inputBy(d.Inputs, f.input); ok {
				label = i18n.M(in.Label)
			}
			f.notAsked = note(i18n.F("%s gives %s only when %s asks for it.", i18n.M(d.Title), f.Label, label))
		}
	}
	s.Items.askFacts(d, input)
	for _, k := range sortedShape(s.Fields) {
		s.Fields[k].askFacts(d, input)
	}
}

// unasked is what is wrong with using the value: it is a fact its step does not ask for.
func (s *Shape) unasked() *i18n.Msg {
	if s == nil || s.Fact == nil {
		return nil
	}
	return s.Fact.notAsked
}

// factsIn are the facts the conditions on a thing read, by their field.
func factsIn(item *Shape, where []contract.OwnWhere) map[string]Fact {
	var out map[string]Fact
	for _, w := range where {
		if x := item.at(splitPath(w.Field)); x != nil && x.Fact != nil {
			if out == nil {
				out = map[string]Fact{}
			}
			out[w.Field] = *x.Fact
		}
	}
	return out
}

// conditionKey names the i-th condition of a step in System.Facts.
func conditionKey(i int) string { return "if " + strconv.Itoa(i) }

// factsOf are the facts the stage's conditions read: those on the things of its list by their
// field, and its own by conditionKey.
func (st Stage) factsOf(item *Shape) map[string]Fact {
	var where []contract.OwnWhere
	if st.Each != nil {
		where = st.Each.Where
	}
	if st.List != nil {
		where = st.List.Where
	}
	out := factsIn(item, where)
	for i, c := range st.If {
		if x := st.Place(sourcePath(c.Source())); x != nil && x.Fact != nil {
			if out == nil {
				out = map[string]Fact{}
			}
			out[conditionKey(i)] = *x.Fact
		}
	}
	return out
}

// unknownAt says a condition on the fact at the path cannot be decided for x.
func unknownAt(w contract.OwnWhere, x any, path []string) bool {
	if w.Is == contract.WhereEmpty {
		return false
	}
	there, missing := 0, 0
	var walk func(v any, path []string)
	walk = func(v any, path []string) {
		if list, ok := v.([]any); ok {
			for _, y := range list {
				walk(y, path)
			}
			return
		}
		if m, ok := v.(map[string]any); ok && len(path) > 0 {
			walk(m[path[0]], path[1:])
			return
		}
		if len(path) > 0 || empty(v) {
			missing++
		} else {
			there++
		}
	}
	walk(x, path)
	if w.Is == contract.WhereIsNot || w.Is == contract.WhereContainsNot {
		return missing > 0 || there == 0
	}
	return there == 0
}

// picker decides which things meet all conditions, and counts those left out only because a fact is
// not known.
type picker struct {
	where []contract.OwnWhere
	facts map[string]Fact
	now   time.Time
	out   []NotKnown
}

func (s *System) picker(where []contract.OwnWhere, now time.Time) *picker {
	return &picker{where: where, facts: s.Facts, now: now}
}

func (k *picker) meets(x both) bool {
	var unknown *Fact
	for _, w := range k.where {
		if f, ok := k.facts[w.Field]; ok && unknownAt(w, x.real, strings.Split(w.Field, ".")) {
			if unknown == nil {
				unknown = &f
			}
			continue
		}
		if !meets(w, x, k.now) {
			return false
		}
	}
	if unknown == nil {
		return true
	}
	i := slices.IndexFunc(k.out, func(n NotKnown) bool { return n.Name == unknown.Name && n.Conn == unknown.Conn })
	if i < 0 {
		k.out, i = append(k.out, NotKnown{Fact: *unknown}), len(k.out)
	}
	k.out[i].Count++
	return false
}

// NotKnown says how many things steps left out only because a fact about them is not known, once
// per message. A step that nothing was left for says so too: then it matters most.
func (p *Plan) NotKnown() []i18n.Msg {
	var out []i18n.Msg
	for _, s := range p.Systems {
		if s.Off {
			continue
		}
		for _, n := range s.NotKnown {
			m := i18n.F("%s left out: %s is not known.", i18n.V(strconv.Itoa(n.Count)), n.Label)
			if p.keepsNot(n.Fact) {
				m = i18n.F("%s does not keep %s, so nothing is picked by it: %s left out.", i18n.V(n.Conn), n.Label, i18n.V(strconv.Itoa(n.Count)))
			}
			if !slices.ContainsFunc(out, func(o i18n.Msg) bool { return o.English() == m.English() }) {
				out = append(out, m)
			}
		}
	}
	return out
}

// keepsNot says a step of the plan found out that its system keeps the fact for nobody.
func (p *Plan) keepsNot(f Fact) bool {
	return slices.ContainsFunc(p.Systems, func(s *System) bool {
		if s.Conn != f.Conn || !s.Action || s.List != nil || s.Things != nil {
			return false
		}
		out, state := s.output()
		m, _ := out.(map[string]any)
		names, _ := m[contract.FactsNotKept].([]any)
		return state == StateDone && slices.Contains(names, any(f.Name))
	})
}

// useFact checks the facts among the values a detail or a condition reads.
func (st Stage) useFact(v contract.OwnValue) *i18n.Msg {
	for _, r := range v.Reads() {
		if r.Path[0] != values.NameItem && r.Path[0] != values.NameSteps {
			continue
		}
		if problem := st.Place(r.Path).unasked(); problem != nil {
			return problem
		}
	}
	return nil
}
