// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// PrefixJob starts the id of a job several systems have a task for, whatever their modules:
// "job:<job>". A person chooses the systems it runs on.
const PrefixJob = "job:"

// jobDefs are the jobs at least two connections have a task for, each as one task on all of
// them, in the order of contract.Jobs.
func jobDefs(cs []Conn) []Def {
	var out []Def
	for _, job := range contract.Jobs() {
		d := Def{ID: PrefixJob + job.Key, Title: job.Title, Description: job.Description, Family: job.Family, Every: true, Job: &job}
		conns := map[string]bool{}
		for _, c := range cs {
			m := c.Module()
			if m == nil {
				continue
			}
			for _, t := range m.Tasks {
				if len(t.Steps) == 0 || contract.JobOf(t) != job.Key || conns[c.Name] {
					continue
				}
				if from, ok := contract.JobInputs(t, job); ok {
					// A second task for the same job in a system stays a task of its own.
					conns[c.Name] = true
					part := Part{Conn: c, Task: t, From: from}
					part.Inputs = withActionDefaults(t.Inputs, []Part{part})
					d.Parts = append(d.Parts, part)
				}
			}
		}
		if len(d.Parts) < 2 {
			continue
		}
		for _, in := range job.Inputs {
			if in.Required || slices.ContainsFunc(d.Parts, func(p Part) bool { return p.takes(in.Key) }) {
				d.Inputs = append(d.Inputs, in)
			}
		}
		out = append(out, d)
	}
	return out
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
					(q.Task.Key == p.Task.Key || job != nil && job.Recipe != "" && r.ID == PrefixRecipe+job.Recipe)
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
