// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/ready"
)

// prefixWord starts the id of a step that runs a word on every system that has a task for it:
// "word:<word>", and "word:<word>+<kind of work>" for each kind of work it is limited to.
const prefixWord = "word:"

// WordID is the id of what a step with the word and the kinds of work runs. It names the step's form: a
// word is no task that runs by itself.
func WordID(word string, work []string) string {
	return prefixWord + strings.Join(append([]string{word}, work...), "+")
}

// ready is the set of ready-made tasks.
func (e *Engine) ready() *ready.Set {
	if e.cfg.Ready != nil {
		return e.cfg.Ready()
	}
	return ready.Bundled()
}

// Ready is the set of ready-made tasks the engine runs.
func (e *Engine) Ready() *ready.Set { return e.ready() }

// partsOf are the parts of the word that c has: each task that joins the recipe with that key, or else
// the first task for the word. A second task that does the same job in a system stays a task of its own.
func partsOf(c Conn, word string, w *contract.Word) []Part {
	m := c.Module()
	if m == nil {
		return nil
	}
	var out []Part
	for _, t := range m.Tasks {
		if len(t.Steps) == 0 || !slices.Contains(contract.WordsOf(t), word) || len(out) > 0 && t.Recipe != word {
			continue
		}
		part := Part{Conn: c, Task: t}
		if w != nil {
			from, ok := w.From(t)
			if !ok {
				continue
			}
			part.From = from
		}
		if t.Recipe != word {
			part.Inputs = withActionDefaults(t.Inputs, []Part{part})
		}
		out = append(out, part)
	}
	return out
}

// wordDef is the word on the connections cs, as one task: a part for each that has a task for it. work,
// when it is not empty, leaves only the tasks of those kinds of work. A word nobody described has
// the title of the first of its tasks, and asks for what they all take.
func wordDef(words contract.Words, word string, work []string, cs []Conn) Def {
	w := words.Task(word)
	d := Def{ID: WordID(word, work), Title: word}
	for _, c := range cs {
		for _, p := range partsOf(c, word, w) {
			if len(work) == 0 || slices.Contains(work, contract.SectionFamily(p.Task, c.Module())) {
				d.Parts = append(d.Parts, p)
			}
		}
	}
	if w == nil {
		return d.undescribed()
	}
	d.Title, d.Description, d.Family, d.Word = w.Title, w.Description, w.Family, w
	d.Inputs = withActionDefaults(usedInputs(w.Inputs, d.Parts), d.Parts)
	return d
}

// undescribed gives a word without a description the texts of its first task and the inputs all its
// tasks share, and leaves out the tasks that need more than those.
func (d Def) undescribed() Def {
	if len(d.Parts) == 0 {
		return d
	}
	var shared []contract.TaskInput
	for _, in := range d.Parts[0].Inputs {
		all := true
		for _, p := range d.Parts[1:] {
			i := slices.IndexFunc(p.Inputs, func(x contract.TaskInput) bool { return x.Key == in.Key && sameAsk(x, in) })
			if i < 0 {
				all = false
				break
			}
			in.Required = in.Required || p.Inputs[i].Required
		}
		if all {
			shared = append(shared, in)
		}
	}
	has := func(key string) bool {
		return slices.ContainsFunc(shared, func(x contract.TaskInput) bool { return x.Key == key })
	}
	// An input that needs another one is only of use with it.
	for n := -1; n != len(shared); {
		n = len(shared)
		shared = slices.DeleteFunc(shared, func(in contract.TaskInput) bool {
			return in.Within != "" && !has(in.Within) || in.Like != "" && !has(in.Like)
		})
	}
	d.Parts = slices.DeleteFunc(d.Parts, func(p Part) bool {
		return slices.ContainsFunc(p.Inputs, func(in contract.TaskInput) bool { return in.Required && empty(in.Default) && !has(in.Key) })
	})
	if len(d.Parts) == 0 {
		return d
	}
	for i, p := range d.Parts {
		d.Parts[i].From = map[string]string{}
		for _, in := range p.Inputs {
			if has(in.Key) {
				d.Parts[i].From[in.Key] = in.Key
			}
		}
	}
	first := d.Parts[0]
	d.Title, d.Description, d.Family, d.Inputs, d.Texts = first.Task.Title, first.Task.Description, first.Task.Family, shared, first.Conn.Module()
	return d
}

// sameAsk says two inputs ask for the same thing.
func sameAsk(a, b contract.TaskInput) bool {
	return a.Type == b.Type && a.Many == b.Many && a.Like == b.Like && a.Within == b.Within && a.Field == b.Field &&
		slices.Equal(a.Kinds, b.Kinds) && reflect.DeepEqual(optionValues(a.Options), optionValues(b.Options))
}

// readyDef is the ready-made task with the key on the connections cs, and whether it is of use here.
func (e *Engine) readyDef(ctx context.Context, key string, cs []Conn) (Def, bool) {
	set := e.ready()
	t := set.Task(key)
	if t == nil {
		if r := contract.Recipe(key); r != nil && contract.BuiltIn(key) {
			return e.recipe(ctx, *r, cs)
		}
		return Def{}, false
	}
	word, work, plain := t.Word()
	if !plain {
		d := e.buildOwn(ctx, Def{Family: t.Family}, t.File, cs, nil)
		d.ID = PrefixRecipe + key
		return d, d.Problem == nil
	}
	d := wordDef(set.Words, word, work, cs)
	d.ID, d.Title, d.Description, d.Family = PrefixRecipe+key, t.File.Name, t.File.Description, t.Family
	d.Recipe, d.Word, d.Texts = true, nil, nil
	d.Inputs = slices.Clone(d.Inputs)
	for i, in := range d.Inputs {
		j := slices.IndexFunc(t.File.Inputs, func(x contract.OwnInput) bool { return x.Key == in.Key })
		if j < 0 {
			if in.Required && empty(in.Default) {
				return d, false // the file does not ask for all the word needs
			}
			continue
		}
		x := t.File.Inputs[j]
		in.Label, in.Help, in.Required = x.Label, x.Help, in.Required || x.Required
		if x.Default != nil || x.Required {
			in.Default = x.Default
		}
		d.Inputs[i] = in
	}
	return d, len(d.Parts) > 0 || e.peopleReport(ctx, key, nil)
}

// reportWork are the kinds of work the ready-made report with the key covers, or none for all of them.
// ok is false when it is no report.
func (e *Engine) reportWork(key string) (work []string, ok bool) {
	set := e.ready()
	if !set.IsReport(key) {
		return nil, false
	}
	_, work, _ = set.Task(key).Word()
	return work, true
}
