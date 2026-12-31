// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/ready"
)

// PrefixJob starts the id of a job several systems have a task for, whatever their modules:
// "job:<job>". A person chooses the systems it runs on.
const PrefixJob = "job:"

func taskWords(set *ready.Set, cs []Conn) []string {
	var words, others []string
	for _, w := range set.Words.Tasks {
		words = append(words, w.Key)
	}
	for _, c := range cs {
		if m := c.Module(); m != nil {
			for _, t := range m.Tasks {
				for _, w := range contract.WordsOf(t) {
					if !slices.Contains(words, w) && !slices.Contains(others, w) && !contract.BuiltIn(w) {
						others = append(others, w)
					}
				}
			}
		}
	}
	slices.Sort(others)
	return append(words, others...)
}

// jobDefs are the words at least two connections have a task for, each as one task on all of them:
// those incentru describes in their order, then the others. A word a ready-made task runs is not
// there again.
func jobDefs(set *ready.Set, cs []Conn) []Def {
	var out []Def
	for _, w := range taskWords(set, cs) {
		d := wordDef(set.Words, w, nil, cs)
		kinds := make([]string, len(d.Parts))
		for i, p := range d.Parts {
			kinds[i] = contract.SectionFamily(p.Task, p.Conn.Module())
		}
		if len(d.Parts) < 2 || set.Covers(w, kinds) {
			continue
		}
		d.ID, d.Every, d.Job, d.Word = PrefixJob+w, true, d.Word, nil
		if d.Job == nil {
			d.Job = &contract.Word{Key: w, Title: d.Title, Description: d.Description, Family: d.Family, Inputs: d.Inputs}
		}
		d.Inputs = slices.DeleteFunc(d.Inputs, func(in contract.TaskInput) bool {
			return !in.Required && !slices.ContainsFunc(d.Parts, func(p Part) bool { return p.From == nil || p.takes(in.Key) })
		})
		out = append(out, d)
	}
	return out
}

// WordSteps are the words a step can run on every system, even if only one has a task for it.
func (e *Engine) WordSteps(ctx context.Context) ([]Def, error) {
	cs, err := e.conns(ctx)
	if err != nil {
		return nil, err
	}
	set := e.ready()
	var out []Def
	for _, w := range taskWords(set, cs) {
		d := wordDef(set.Words, w, nil, cs)
		if len(d.Parts) == 0 || d.Alone() || d.takesPassword() || !e.onlyOpen(ctx, &d) {
			continue
		}
		out = append(out, d)
	}
	return out, nil
}

// takes says the part's task has an input the job's input with the key fills in.
func (p Part) takes(key string) bool {
	for _, k := range p.From {
		if k == key {
			return true
		}
	}
	return false
}

// chosen says why the task cannot run on the systems of the request, when nobody chose them:
// the same new password never goes to every system because nobody said which.
func (d Def) chosen(only []string) error {
	if d.Job == nil || only != nil || len(d.Parts) < 2 {
		return nil
	}
	return &InputError{Msg: i18n.F("Choose the systems: %s.", i18n.V(strings.Join(d.Systems(), ", ")))}
}

// form are the inputs of the task on the part, with what the person gave for them and those
// left empty that are not sent. Without a job these are the task's own.
func (d Def) form(part Part, given map[string]any, left []string, now time.Time) ([]contract.TaskInput, map[string]any, []string, *i18n.Msg) {
	if part.From == nil || given == nil {
		return d.Inputs, given, left, nil
	}
	for _, in := range d.Inputs {
		if !part.takes(in.Key) && !empty(given[in.Key]) {
			m := i18n.F("It cannot do this part here: %s.", i18n.M(in.Label))
			return nil, nil, nil, &m
		}
	}
	var rest []contract.TaskInput
	for _, in := range part.Inputs {
		if part.From[in.Key] == "" {
			rest = append(rest, in)
		}
	}
	in, gone, err := check(rest, nil, now)
	if err != nil {
		m := i18n.F("%s", i18n.V(err.Error()))
		return nil, nil, nil, &m
	}
	for key, from := range part.From {
		if v, ok := given[from]; ok {
			in[key] = v
		}
		if slices.Contains(left, from) {
			gone = append(gone, key)
		}
	}
	return part.Inputs, in, gone, nil
}

// Lists are the ids of the tasks of the job's systems that can run for a list, with the name of
// the system of each.
func (d Def) Lists() [][2]string {
	var out [][2]string
	if d.Job == nil {
		return nil
	}
	for _, p := range d.Parts {
		if t := taskDef(p.Conn, p.Task); t.ListOffered() {
			out = append(out, [2]string{t.ID, p.Conn.Name})
		}
	}
	return out
}

// PartOf is the id of the ready-made task in defs that does all d does, and more, or "".
func PartOf(d Def, defs []Def) string {
	if d.Recipe || d.Own != nil || d.Action || len(d.Parts) == 0 {
		return ""
	}
	found := ""
	for _, r := range defs {
		if !r.Recipe {
			continue
		}
		all := !slices.ContainsFunc(d.Parts, func(p Part) bool {
			job := contract.JobByKey(contract.JobOf(p.Task))
			return !slices.ContainsFunc(r.Parts, func(q Part) bool {
				return q.Conn.Name == p.Conn.Name &&
					(q.Task.Key == p.Task.Key || job != nil && job.PartOf != "" && r.ID == PrefixRecipe+job.PartOf)
			})
		})
		// The report on everything stands before those on one kind of system.
		if all && (found == "" || r.ID == PrefixRecipe+contract.RecipeReport) {
			found = r.ID
		}
	}
	return found
}

// Once is defs with each job there once: without the tasks of one system that another task in
// defs does on several, and without the parts of a ready-made task.
func Once(defs []Def) []Def {
	covered := Covered(defs)
	return slices.DeleteFunc(slices.Clone(defs), func(d Def) bool { return covered[d.ID] != "" || PartOf(d, defs) != "" })
}
