// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// MaxEach is the most people one plan is for.
const MaxEach = 100

// previewMost is the longest the previews of a plan for several people may take.
const previewMost = 2 * time.Minute

// Errors of Plan with several people.
var (
	ErrNotMany = errors.New("this task is for one person at a time")
	ErrTooMany = fmt.Errorf("a task is for at most %d people at once", MaxEach)
)

// Each is one of the people a plan for several is for.
type Each struct {
	// Person is the value of the task's person input.
	Person any `json:"person"`
	// Systems are the names of the connections the task runs on for this person; empty for
	// every system they have an account in.
	Systems []string `json:"systems,omitempty"`
}

// For is who a system's steps are for, in a plan for several people.
type For struct {
	// N is their place in the plan, from 1.
	N    int    `json:"n"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

// name is what the ids of the system's steps start with.
func (s *System) name() string {
	switch {
	case s.Stage != "":
		// A stage's key starts with a letter, so it is never taken for a person's number.
		return s.Conn + "@" + s.Stage
	case s.For == nil:
		return s.Conn
	}
	return fmt.Sprintf("%s@%d", s.Conn, s.For.N)
}

// Many is the key of the task's person input when the task can be planned for several people at
// once, or "". It has to change something, and ask for exactly one person who must be given. A
// task that asks for a password, makes accounts, is a single action, or was made by a person is
// for one person.
func (d Def) Many() string {
	if d.Action || d.Own != nil || d.joining() || !d.Changes() {
		return ""
	}
	key := ""
	for _, in := range d.Inputs {
		switch {
		case in.Type == "password" || in.Type == contract.NewPassword:
			return ""
		case in.Type == index.KindPerson && in.Required:
			if key != "" || in.Many {
				return ""
			}
			key = in.Key
		}
	}
	return key
}

// each checks the people of the request and gives the key of the input they fill in.
func (d Def) each(req *Request) (string, error) {
	if len(req.Each) == 0 {
		return "", nil
	}
	key := d.Many()
	if key == "" {
		return "", ErrNotMany
	}
	if len(req.Each) > MaxEach {
		return "", ErrTooMany
	}
	people := []any{}
	for _, x := range req.Each {
		if empty(x.Person) {
			return "", badInput(d.Inputs, key)
		}
		people = append(people, x.Person)
	}
	inputs := map[string]any{}
	for k, v := range req.Inputs {
		inputs[k] = v
	}
	inputs[key] = people
	req.Inputs = inputs
	return key, nil
}

// planTime is how long the previews of a plan for n people may take.
func planTime(n int) time.Duration {
	return min(previewAll+time.Duration(n)*time.Second, previewMost)
}

// planEach works out the task's steps for each person of the plan, a few people at a time. A
// system the person has no account in is left out without a word, unless it was asked for or it
// leaves nothing to do for them.
func (e *Engine) planEach(ctx context.Context, p *Plan, d Def, key string, checked map[string]any, left []string, jobs *previews) {
	ctx, cancel := context.WithTimeout(ctx, planTime(len(p.req.Each)))
	defer cancel()
	searcher := e.searcher()
	systems := make([][]*System, len(p.req.Each))
	own := make([]previews, len(p.req.Each))
	sem := make(chan struct{}, previewParallel)
	var wg sync.WaitGroup
	for i, x := range p.req.Each {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			systems[i] = e.planPerson(ctx, p, d, key, checked, left, x, i+1, searcher, &own[i])
		}()
	}
	wg.Wait()
	for i := range systems {
		p.Systems = append(p.Systems, systems[i]...)
		jobs.jobs = append(jobs.jobs, own[i].jobs...)
	}
}

func (e *Engine) planPerson(ctx context.Context, p *Plan, d Def, key string, checked map[string]any, left []string, x Each, n int, searcher *index.Searcher, jobs *previews) []*System {
	who := &For{N: n}
	who.ID, who.Name = whoIs(x.Person, searcher)
	var out, without []*System
	for _, part := range d.Parts {
		if len(x.Systems) > 0 && !slices.Contains(x.Systems, part.Conn.Name) {
			continue
		}
		in := make(map[string]any, len(checked))
		for k, v := range checked {
			in[k] = v
		}
		in[key] = x.Person
		s := &System{Conn: part.Conn.Name, ConnID: part.Conn.ID, Connector: part.Conn.Connector, For: who, conn: part.Conn}
		if on, ok := p.req.Systems[s.Conn]; ok && !on {
			s.Off = true
		}
		if p.prepare != nil {
			filled, err := p.prepare(s.Conn, in)
			if err != nil {
				m := i18n.F("%s", i18n.V(err.Error()))
				s.LeftOut = &m
			}
			in = filled
		}
		if s.LeftOut == nil {
			s.Bound, s.LeftOut = bind(d.Inputs, in, part.Conn, searcher)
		}
		s.Spec = leaveOut(part.Task, left)
		e.planSystem(ctx, p, s, s.Spec, p.req, jobs)
		if s.LeftOut != nil && len(x.Systems) == 0 {
			without = append(without, s)
			continue
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return without
	}
	return out
}

// whoIs is the id and the name of a person given to a task.
func whoIs(v any, s *index.Searcher) (id, name string) {
	switch x := v.(type) {
	case map[string]any:
		id, _ = x["person"].(string)
		name, _ = x["title"].(string)
	case string:
		name = x
	}
	if p := personOf(v, s); p != nil {
		return p.ID, p.Name
	}
	if name == "" {
		name = id
	}
	return id, name
}

// giveUp cancels what the run still waits to do for a person something failed for.
func (r *Run) giveUp(who *For) {
	r.Lost = true
	for _, s := range r.Plan.Systems {
		if s.For.N != who.N || !slices.ContainsFunc(s.Steps, func(st *Step) bool { return st.State == StateWaiting }) {
			continue
		}
		for _, st := range s.Steps[min(s.Next, len(s.Steps)):] {
			if st.State != "" && st.State != StateWaiting {
				continue
			}
			st.State = StateCancelled
			for _, it := range st.Items {
				it.State = StateCancelled
			}
		}
		s.Next = len(s.Steps)
	}
}

// waits says a step of the run waits for its day.
func (r *Run) waits() bool {
	return slices.ContainsFunc(r.Plan.Systems, func(s *System) bool {
		return slices.ContainsFunc(s.Steps, func(st *Step) bool { return st.State == StateWaiting })
	})
}
