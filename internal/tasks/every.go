// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// PrefixEvery starts the id of a module task run on several connections of its module at once:
// "every:<connector>:<task>".
const PrefixEvery = "every:"

// MaxSystems is the most systems a task runs on at once.
const MaxSystems = 200

// everyParallel is how many systems a task on several reads at a time: each is another server.
const everyParallel = 8

// everyDefs are the module tasks at least two connections of a module have, each as one task on
// all of them, by the connector and in the module's order.
func everyDefs(cs []Conn) []Def {
	by := map[string][]Conn{}
	for _, c := range cs {
		if c.Module() != nil {
			by[c.Connector] = append(by[c.Connector], c)
		}
	}
	var out []Def
	for _, key := range slices.Sorted(maps.Keys(by)) {
		list := by[key]
		if len(list) < 2 {
			continue
		}
		for _, t := range list[0].Module().Tasks {
			if !onEvery(t) {
				continue
			}
			d := taskDef(list[0], t)
			d.ID, d.Every = PrefixEvery+key+":"+t.Key, true
			for _, c := range list[1:] {
				d.Parts = append(d.Parts, Part{Conn: c, Task: t})
			}
			out = append(out, d)
		}
	}
	return out
}

// onEvery says whether a module's task can run on several of its connections with the same
// inputs. One that joins a recipe runs on them all through the recipe; a password is for one
// account; and a thing, such as an order, is in one system only.
func onEvery(t contract.Task) bool {
	return len(t.Steps) > 0 && t.Recipe == "" && !slices.ContainsFunc(t.Inputs, func(in contract.TaskInput) bool {
		return in.Type == "password" || in.Type == contract.NewPassword ||
			contract.IsIndexKind(in.Type) && in.Type != index.KindPerson && in.Type != index.KindGroup
	})
}

// Covered gives, by the id of a task on one system, the id of the task in defs that does the
// same on several.
func Covered(defs []Def) map[string]string {
	out := map[string]string{}
	for _, d := range defs {
		if !d.Every {
			continue
		}
		for _, p := range d.Parts {
			out[PrefixTask+p.Conn.Name+":"+p.Task.Key] = d.ID
		}
	}
	return out
}

// byName gives a group picked in one system by its name, which the others may have a group of
// as well.
func (d Def) byName(inputs map[string]any) {
	for _, in := range d.Inputs {
		if m, ok := inputs[in.Key].(map[string]any); ok && in.Type == index.KindGroup {
			if title, _ := m["title"].(string); title != "" {
				inputs[in.Key] = title
			}
		}
	}
}

// only leaves the task the connections with the ids in only. It never adds one, and a connection
// the ids do not name is out, whenever it was added.
func (d Def) only(only []string) (Def, error) {
	if d.Own != nil {
		return d, &InputError{Msg: i18n.F("This task runs on the systems it was made with.")}
	}
	d.Parts = slices.DeleteFunc(slices.Clone(d.Parts), func(p Part) bool { return !slices.Contains(only, p.Conn.ID) })
	return d, nil
}

// planParts works out the task on each of its connections, a few at a time, and adds the systems
// to the plan in the order of the parts.
func (e *Engine) planParts(ctx context.Context, p *Plan, d Def, checked map[string]any, left []string, from planFrom, jobs *previews) error {
	if d.joining() || len(d.Parts) < 2 {
		// The first system works out who a new person is for the others.
		for _, part := range d.Parts {
			s, err := e.planPart(ctx, p, d, part, checked, left, from, jobs)
			p.Systems = append(p.Systems, s)
			if err != nil {
				return err
			}
		}
		return nil
	}
	if prepare := p.prepare; prepare != nil {
		// Whoever asked for the plan fills in one system at a time.
		var mu sync.Mutex
		p.prepare = func(conn string, inputs map[string]any) (map[string]any, error) {
			mu.Lock()
			defer mu.Unlock()
			return prepare(conn, inputs)
		}
	}
	parallel := previewParallel
	if d.Every {
		parallel = everyParallel
	}
	systems, own, errs := make([]*System, len(d.Parts)), make([]previews, len(d.Parts)), make([]error, len(d.Parts))
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, part := range d.Parts {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			systems[i], errs[i] = e.planPart(ctx, p, d, part, checked, left, from, &own[i])
		}()
	}
	wg.Wait()
	for i, s := range systems {
		if errs[i] != nil {
			return errs[i]
		}
		p.Systems = append(p.Systems, s)
		jobs.jobs = append(jobs.jobs, own[i].jobs...)
	}
	return nil
}

// OnEach says the plan is one question or one job for several systems of a kind, whose answers
// read best as one table.
func (p *Plan) OnEach() bool {
	return len(p.Systems) > 1 && (strings.HasPrefix(p.Task, PrefixEvery) || p.Task == PrefixRecipe+contract.RecipeAdmins)
}

// SystemColumn is the title of the column Together adds.
var SystemColumn = i18n.F("System").Key

// saidBy are sentences that stand among those of other systems: one that doesn't name its system
// starts with the name.
func saidBy(name string, says []string) []string {
	out := make([]string, len(says))
	for i, line := range says {
		if out[i] = line; !strings.Contains(strings.ToLower(line), strings.ToLower(name)) {
			out[i] = name + ": " + line
		}
	}
	return out
}

// Together are the plan's results with those of the same shape as one table, whose first column
// names the system each row is from.
func (p *Plan) Together() []*Shown {
	var out []*Shown
	at := map[string]*Shown{}
	for _, s := range p.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				sh := it.Shown
				if sh == nil {
					continue
				}
				columns, rows, links := sh.Columns, sh.Rows, sh.Links
				if columns == nil && sh.Value == "" && len(sh.Says) > 0 {
					columns, rows = []string{}, nil // it has nothing but sentences
				} else if columns == nil {
					columns, rows = []string{sh.Label}, [][]string{{sh.Value}}
				}
				key := strings.Join(append([]string{st.Key, sh.Label}, columns...), "\x00")
				t := at[key]
				if t == nil {
					t = &Shown{Label: sh.Label}
					if len(columns) > 0 {
						t.Columns = append([]string{SystemColumn}, columns...)
					}
					at[key] = t
					out = append(out, t)
				}
				t.Says = append(t.Says, saidBy(s.Conn, sh.Says)...)
				for i, row := range rows {
					t.Rows = append(t.Rows, append([]string{s.Conn}, row...))
					link := ""
					if i < len(links) {
						link = links[i]
					}
					t.Links = append(t.Links, link)
				}
				t.More += sh.More
				t.Cut = t.Cut || sh.Cut
			}
		}
	}
	for _, t := range out {
		if !slices.ContainsFunc(t.Links, func(l string) bool { return l != "" }) {
			t.Links = nil
		}
	}
	return out
}
