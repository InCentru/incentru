// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"slices"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"
)

// A task keeps to the rules about who may do what (package rules) as a whole: every action it could
// run is asked about before it reads anything, and again before it starts. One that isn't allowed
// stops the task before it changed anything.

// Use is one action a task may run on one connection.
type Use struct {
	// Conn is the connection's id.
	Conn   string `json:"conn"`
	Action string `json:"action"`
	Reads  bool   `json:"reads,omitempty"`
	// name and title are the connection's name and the action's title, for a message.
	name, title string
	// optional says the person may switch the step off.
	optional bool
}

// RulesError says that the rules don't allow a task to the person who asks for it.
type RulesError struct{ Msg i18n.Msg }

func (e *RulesError) Error() string { return e.Msg.English() }

// NeedsOKError says that a task's changes wait for an OK nobody who may give it has given.
type NeedsOKError struct{ Needs []rules.Need }

func (e *NeedsOKError) Error() string { return "the task needs an OK first" }

// usesOf are the actions d may run as req asks for it: those of the steps the person did not switch
// off, wherever they are, with the conditions of a step taken as met.
func usesOf(d Def, req Request) []Use {
	out := []Use{}
	add := func(d Def, stage string, watch bool) {
		for _, p := range d.Parts {
			if on, ok := req.Systems[p.Conn.Name]; !watch && ok && !on || req.Only != nil && !slices.Contains(req.Only, p.Conn.ID) {
				continue
			}
			m := p.Conn.Module()
			for _, st := range p.Task.Steps {
				optional, id := st.Optional || st.Off, p.Conn.Name+"/"+st.Key
				if stage != "" {
					id = p.Conn.Name + "@" + stage + "/" + st.Key
				}
				if on, ok := req.Steps[id]; optional && (ok && !on || !ok && st.Off) {
					continue
				}
				u := Use{Conn: p.Conn.ID, Action: st.Action, name: p.Conn.Name, title: st.Action, optional: optional}
				if m != nil && m.Actions[st.Action] != nil {
					u.Reads, u.title = m.Actions[st.Action].ReadOnly, m.Actions[st.Action].Title
				}
				if i := slices.IndexFunc(out, func(x Use) bool { return x.Conn == u.Conn && x.Action == u.Action }); i >= 0 {
					out[i].optional = out[i].optional && u.optional
					continue
				}
				out = append(out, u)
			}
		}
	}
	if d.Own == nil {
		add(d, "", false)
		return out
	}
	for _, t := range d.Tables {
		if t.Source != nil {
			add(t.Source.Def, t.Key, false)
		}
	}
	var walk func(stages []Stage)
	walk = func(stages []Stage) {
		for _, st := range stages {
			if st.leftOut(req.Steps) {
				continue
			}
			add(st.Def, st.Key, st.watch != nil)
			walk(st.Block)
		}
	}
	walk(d.Stages)
	return out
}

// allowed asks the rules in force about every use, for the caller in ctx. It returns whose OK the
// changes need, each once, or the first use that is not allowed.
func (e *Engine) allowed(ctx context.Context, us []Use) (needs []rules.Need, refused *Use, why string) {
	set := e.cfg.Rules.Current()
	if set == nil {
		return nil, nil, ""
	}
	who, now := rules.From(ctx), e.cfg.Now()
	for _, u := range us {
		a := set.May(who, u.Conn, u.Action, u.Reads, now)
		if !a.Allowed() {
			return nil, &u, a.Why
		}
		if a.Asks() && !slices.ContainsFunc(needs, a.Need.Equal) {
			needs = append(needs, a.Need)
		}
	}
	return needs, nil, ""
}

// refusal is what somebody reads whose task has a step the rules don't allow. The task runs only on
// systems this person may know of, so it can name the step.
func refusal(u *Use) *RulesError {
	if u.name == "" {
		return &RulesError{i18n.F("You may no longer use everything this task needs, so it does not run.")}
	}
	return &RulesError{i18n.F("You may not use \"%s\" on %s, so this task does not run. Nothing was changed.", i18n.M(u.title), i18n.V(u.name))}
}

// mayPlan asks the rules about the task before anything is read for it.
func (e *Engine) mayPlan(ctx context.Context, d Def, req Request) ([]Use, []rules.Need, error) {
	us := usesOf(d, req)
	if req.sample {
		us = slices.DeleteFunc(us, func(u Use) bool { return !u.Reads })
	}
	needs, refused, why := e.allowed(ctx, us)
	if refused == nil {
		return us, needs, nil
	}
	e.recordRefusal(ctx, req.By, d.ID, refused, why)
	return nil, nil, refusal(refused)
}

// mayStart asks the rules again about a plan that is about to run, whose changes the people in ok
// gave their OK for.
func (e *Engine) mayStart(ctx context.Context, p *Plan, ok []string, by By) error {
	set := e.cfg.Rules.Current()
	if set == nil {
		return nil
	}
	if p.Uses == nil {
		return &RulesError{i18n.F("This task was prepared before there were rules about who may do what. Start it again.")}
	}
	needs, refused, why := e.allowed(ctx, p.Uses)
	if refused != nil {
		e.recordRefusal(ctx, by, p.Task, refused, why)
		return refusal(refused)
	}
	given := rules.WithOK(ctx, ok...)
	needs = slices.DeleteFunc(needs, func(n rules.Need) bool { return set.HasOK(given, n) })
	if len(needs) > 0 {
		return &NeedsOKError{Needs: needs}
	}
	return nil
}

// ruledOut says why the plan may not go on, when the rules changed or ended while it ran.
func (e *Engine) ruledOut(ctx context.Context, p *Plan) *i18n.Msg {
	if _, refused, _ := e.allowed(ctx, p.Uses); refused != nil {
		return note(i18n.F("You may no longer use everything this task needs, so incentru did not go on."))
	}
	return nil
}

// recordRefusal writes a use the rules refused to the activity log, by its real names.
func (e *Engine) recordRefusal(ctx context.Context, by By, task string, u *Use, why string) {
	e.cfg.Log.Warn("the rules don't allow a task", "task", task, "action", u.Action, "why", why)
	if e.cfg.Activity == nil {
		return
	}
	conn := u.name
	if conn == "" {
		conn = u.Conn
	}
	entry := activityEntry(e.cfg.Now(), by.tool(), conn, u.Action, !u.Reads, false, callInfo{task: task, by: by})
	entry.Refused, entry.RefusedBy, entry.Person = true, activity.RefusedByRules, rules.From(ctx).Person
	e.cfg.Activity(entry)
}

// open reports whether the person may run d with the steps they may switch off left out. The list of
// tasks holds no other.
func (e *Engine) open(ctx context.Context, d Def) bool {
	us := slices.DeleteFunc(usesOf(d, Request{}), func(u Use) bool { return u.optional })
	_, refused, _ := e.allowed(ctx, us)
	return refused == nil
}

// onlyOpen leaves the systems out of a task for several systems on which the person may not run it. It
// reports whether the task is still one for this person.
func (e *Engine) onlyOpen(ctx context.Context, d *Def) bool {
	if e.cfg.Rules.Current() == nil {
		return true
	}
	if !d.Every {
		return e.open(ctx, *d)
	}
	var parts []Part
	for _, p := range d.Parts {
		one := *d
		one.Parts = []Part{p}
		if e.open(ctx, one) {
			parts = append(parts, p)
		}
	}
	d.Parts = parts
	return len(parts) > 0
}

// hides reports whether the own task d names a connection this person may not know of. The task is then not
// theirs to see: its problem would name the system.
func (e *Engine) hides(ctx context.Context, d Def, visible []Conn) bool {
	if d.Own == nil || e.cfg.Rules.Current() == nil || e.cfg.Conns == nil {
		return false
	}
	all, err := e.cfg.Conns()
	if err != nil {
		return true
	}
	for _, s := range d.Own.Systems {
		on, problem := ownConn(s, all)
		if problem == nil && !slices.ContainsFunc(visible, func(v Conn) bool { return v.ID == on.ID }) {
			return true
		}
	}
	return false
}

// as returns ctx for the work of the run: that of the person who started it, with the OKs it was
// given. It is never that of whoever happens to look at the run.
func (e *Engine) as(ctx context.Context, r *Run) context.Context {
	return rules.WithOK(rules.For(ctx, e.cfg.Rules.Current().Asker(r.By.Who)), r.By.OK...)
}

// hiddenError is ErrNotFound for a task that exists and that the rules keep from the person.
type hiddenError struct{}

func (hiddenError) Error() string        { return ErrNotFound.Error() }
func (hiddenError) Is(target error) bool { return target == ErrNotFound }

// Recorded reports whether err is a refusal by the rules that the activity log has already.
func Recorded(err error) bool {
	var no *RulesError
	return errors.As(err, &no) || errors.As(err, &hiddenError{})
}

// Hidden returns the error for task id, which the person in ctx was told doesn't exist. When it is the
// rules that keep it from them, it writes the request to the activity log. Either way the error is
// ErrNotFound and reads the same.
func (e *Engine) Hidden(ctx context.Context, id string, by By) error {
	if e.cfg.Rules.Current() == nil {
		return ErrNotFound
	}
	d, err := e.def(rules.Itself(ctx), id)
	if err != nil {
		return ErrNotFound
	}
	if _, refused, why := e.allowed(ctx, usesOf(d, Request{})); refused != nil {
		e.recordRefusal(ctx, by, id, refused, why)
		return hiddenError{}
	}
	return ErrNotFound
}

// whyNotStarted is what a run says that was to start by itself and may not.
func whyNotStarted(err error) *i18n.Msg {
	var no *RulesError
	if errors.As(err, &no) {
		return &no.Msg
	}
	return note(i18n.F("This task needs an OK it was not given, so it did not start."))
}
