// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package tasks runs tasks without an AI tool. A task here is something a person wants done in
// their systems, as a few steps: each step is an action of a connection, run on this machine
// through the same path as an AI tool's call, under the owner's locks and with an activity entry.
//
// A task comes from one of these places:
//
//   - a ready-made task (package ready), whose steps are those of every module task with the
//     same word, on each connection of that module;
//   - a module task with steps, on one connection or on several of the module's;
//   - one action of a connection, with a form made from its input schema.
//
// People can also put these together into a task of their own (contract.OwnTask), which runs them
// one after the other as one plan.
//
// The person fills in the task's inputs and chooses its steps. Plan works out every change and
// shows it before anything changes; Start runs exactly what was shown, step by step, now or at a
// later time; Undo takes back the steps that can be undone. Runs are kept on the machine, sealed
// for 30 days. Supplied files use a separate store for each run.
package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/ready"
	"github.com/InCentru/incentru/internal/rules"
)

// Conn is a connection a task can use, with its connector.
type Conn struct {
	local.Connection
	C connector.Connector
}

// Module is the connection's module, or nil.
func (c Conn) Module() *contract.Module { return connector.ModuleOf(c.C) }

// RunFunc runs one call on this machine: agent.(*Agent).RunLocalDetail. It returns, apart, the
// target's own text about a failure.
type RunFunc func(context.Context, *agentv2.Task) (*agentv2.Result, string)

// PartsFunc is RunFunc for an action that reads a long list: agent.(*Agent).RunLocalParts.
type PartsFunc func(ctx context.Context, t *agentv2.Task, each func(part []byte) error) (r *agentv2.Result, detail string, streamed bool)

// Config is what an Engine needs.
type Config struct {
	Given *GivenFile
	// Conns returns the connections tasks may use: those whose connector the owner's locks
	// leave, without the secret store.
	Conns func() ([]Conn, error)
	Run   RunFunc
	// RunParts, when set, reads the tables of a task from the systems that can give a long list in
	// parts. Others are read page by page with Run.
	RunParts PartsFunc
	// Activity, when set, is told of every call a task makes.
	Activity func(activity.Entry)
	// Index, when set, returns the index's searcher, which binds people and records.
	Index func(context.Context) (*index.Searcher, error)
	// Watches resolves topics on the connections, those the caller may use, to the parts to check
	// against the rules and a read of those watches.
	Watches func(context.Context, *Engine, []Conn, *rules.Source, []string) ([]Part, ReadWatches)
	// ModelView, when set, gives what a model that runs elsewhere may see. Without it a task asks only a
	// model that runs here, as ModelHere says; nil is RunsHere.
	ModelView ModelView
	ModelHere func(Conn) bool
	// Rules, when set, says who may do what: the engine shows and runs only what the rules in force
	// allow to the caller in a context (package rules).
	Rules *rules.Source
	// Scheduled, when set, gives the tasks that run at set times and are on.
	Scheduled func() ([]Scheduled, error)
	// Pairs, when set, gives what people said is the same in two systems.
	Pairs func() (index.Pairs, error)
	// Again, when set, asks the connection with the id conn for a thing of its list as it is now.
	Again func(ctx context.Context, conn string, thing index.Side) (index.Side, error)
	// Events, when set, returns the changes the index noticed from from on and before to,
	// incentru's own included: a report's People section counts them.
	Events func(from, to time.Time) []index.Event
	// Store keeps runs. Nil keeps them in memory only, and a run cannot be scheduled.
	Store *Store
	// Own, when set, keeps the tasks people make themselves.
	Own *OwnStore
	// Ready, when set, gives the ready-made tasks. Nil is the ones incentru ships.
	Ready func() *ready.Set
	// Written, when set, keeps the tasks AI tools write.
	Written *WrittenStore
	// Made, when set, keeps the passwords this engine's runs make, for ShowPasswords. An engine
	// without it leaves the runs that make passwords to one that can show them, for a while
	// (leaveMade).
	Made *MadePasswords
	// ReadOnly, when set, says whether the owner's read_only lock is on: steps that change
	// something are blocked.
	ReadOnly func() bool
	// Changes, when set, gives the changes incentru made since a time, whoever asked for them, and
	// whether it knows of all of them.
	Changes func(since time.Time) (made []activity.Entry, all bool)
	// Changed, when set, is told the connection a step changed.
	Changed func(conn string)
	// Finished, when set, is told of a scheduled or waiting run that finished, and of a run
	// that failed.
	Finished func(*Run)
	// Ended, when set, is told of every run that is over, and again when some of it was taken back,
	// with the name of the paired app that asked for that, if one did.
	Ended func(r *Run, undone bool, app string)
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	Log *slog.Logger
}

// Engine plans, runs and undoes tasks.
type Engine struct {
	cfg Config

	// ended, when set, is told whenever a run is over or paused.
	ended atomic.Pointer[func()]

	// pasts are what the last runs of scheduled tasks wrote.
	pasts pasts

	mu    sync.Mutex
	plans map[string]*Plan
	// reports are the report pages made of plans, by plan id.
	reports map[string]*Report
	// snaps are runs as last saved: those running in this process, and every run when there is
	// no store. A reader gets a copy, never the run a goroutine is changing.
	snaps  map[string][]byte
	active map[string]bool
	lists  lists
	// looks are what the systems answered for examples a moment ago.
	looks recentReads
	// found are the names of the values that steps gave when examples were worked out.
	found foundNames
	// tables are the rows read for a task's tables that no plan was made with yet.
	tables tableDrafts
	// making are the passwords of the runs in hand here, by run and connection, so that every
	// step of a system sends the same one.
	making map[string]string
	// checks are the plans being worked out in the background.
	checks map[string]*planCheck
	// besides are the comparisons with a script being worked out here, by their ids, and besideMu is
	// held while one that is over is changed.
	besides  map[string]*planCheck
	besideMu sync.Mutex
	seq      int
}

// New returns an engine.
func New(cfg Config) *Engine {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	return &Engine{cfg: cfg, plans: map[string]*Plan{}, reports: map[string]*Report{}, snaps: map[string][]byte{}, active: map[string]bool{},
		making: map[string]string{}, checks: map[string]*planCheck{}, besides: map[string]*planCheck{}, lists: lists{drafts: map[string]*ListDraft{}, jobs: map[string]*listJob{}}}
}

// The prefixes of a task's id.
const (
	PrefixRecipe = "recipe:"
	PrefixTask   = "task:"
	PrefixAction = "action:"
)

// ErrNotFound is returned for a task, plan or run that is not there.
var ErrNotFound = errors.New("not found")

// Def is a task that can run: its inputs, and the steps of each system it runs on.
type Def struct {
	ID          string
	Title       string
	Description string
	Family      string
	// Recipe is set on a ready-made task that runs one word on every system with it; Joins on a module
	// task that joins one.
	Recipe bool
	Joins  string
	Inputs []contract.TaskInput
	Parts  []Part
	// Action is set on a task made from one action.
	Action bool
	// Every is set on a task that runs on several connections with the same inputs: a module's
	// task on those of the module, or a job on those of any.
	Every bool
	// Job is set on a word that systems of several kinds have a task for, offered as one task.
	Job *contract.Word
	// Word is set on a step that runs a word incentru knows on every system with it. Texts is the module
	// whose texts the title and inputs are of a word it does not know.
	Word  *contract.Word
	Texts *contract.Module
	// Own is set on a task a person made. Stages are its steps, whose parts are in Parts too,
	// File the file it is written in when it was not made in the app, and Problem why it cannot
	// run here, when it cannot. Problems are those of all its steps, one for each at most.
	Own    *contract.OwnTask
	Stages []Stage
	// Tables are what the task reads before its first step.
	Tables   []TableDef
	File     string
	Problem  *i18n.Msg
	Problems []i18n.Msg
	// Warnings are what is probably not meant in it, though it runs.
	Warnings []DraftProblem
	// Written is set, besides Own, on a task an AI tool wrote and nobody saved.
	Written *Written
}

// Part is the steps a task runs on one connection.
type Part struct {
	Conn Conn
	Task contract.Task
	// Inputs and From are set on a part of a word: the inputs of the module's own task, and by
	// their keys those of the word that fill them in.
	Inputs []contract.TaskInput
	From   map[string]string

	// match is set on a part of UpToDate, once it is worked out for one person or thing.
	match *matching
}

// Changes says the task has a step that changes something.
func (d Def) Changes() bool {
	for _, p := range d.Parts {
		if m := p.Conn.Module(); m != nil && p.Task.Changes(m) {
			return true
		}
	}
	return false
}

// Systems are the names of the connections the task runs on.
func (d Def) Systems() []string {
	var out []string
	for _, p := range d.Parts {
		if !slices.Contains(out, p.Conn.Name) {
			out = append(out, p.Conn.Name)
		}
	}
	return out
}

// Module is the module whose texts the task's title, description and inputs are, or nil for a
// ready-made task or a word incentru knows (its own texts) and a task a person made (theirs).
func (d Def) Module() *contract.Module {
	if d.Texts != nil {
		return d.Texts
	}
	if d.Recipe || d.Job != nil || d.Word != nil || d.Own != nil || len(d.Parts) == 0 {
		return nil
	}
	return d.Parts[0].Conn.Module()
}

func (e *Engine) conns(ctx context.Context) ([]Conn, error) {
	if e.cfg.Conns == nil {
		return nil, nil
	}
	cs, err := e.cfg.Conns()
	if err != nil {
		return nil, err
	}
	if set := e.cfg.Rules.Current(); set != nil {
		who, now := rules.From(ctx), e.cfg.Now()
		cs = slices.DeleteFunc(cs, func(c Conn) bool { return !set.Sees(who, c.ID, now) })
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].Name < cs[j].Name })
	return cs, nil
}

// Kinds says of a connection, by its id, whether the person in ctx may know of it, and which lists of
// its index entries they may see; nil is all.
func (e *Engine) Kinds(ctx context.Context) func(conn string) (index.Kinds, bool) {
	set := e.cfg.Rules.Current()
	if set == nil {
		return func(string) (index.Kinds, bool) { return nil, true }
	}
	who, now := rules.From(ctx), e.cfg.Now()
	cs, _ := e.conns(ctx)
	return func(conn string) (index.Kinds, bool) {
		i := slices.IndexFunc(cs, func(c Conn) bool { return c.ID == conn })
		if i < 0 {
			return nil, who.Machine || who.Itself // kept from a connection that is gone
		}
		return set.Kinds(who, conn, cs[i].Module(), now)
	}
}

// List returns each ready-made task that at least one connection has a part of, then the jobs several
// connections have a task for, then the other module tasks that run on several connections at once, then each
// module task with steps on each connection, then the tasks people made.
func (e *Engine) List(ctx context.Context) ([]Def, error) {
	cs, err := e.conns(ctx)
	if err != nil {
		return nil, err
	}
	var out []Def
	set := e.ready()
	for _, k := range set.Keys() {
		if d, ok := e.readyDef(ctx, k, cs); ok {
			out = append(out, d)
		}
	}
	jobs := jobDefs(set, cs)
	covered := Covered(jobs)
	out = append(out, jobs...)
	for _, d := range everyDefs(cs) {
		if covered[PrefixTask+d.Parts[0].Conn.Name+":"+d.Parts[0].Task.Key] == "" {
			out = append(out, d)
		}
	}
	for _, c := range cs {
		m := c.Module()
		if m == nil {
			continue
		}
		for _, t := range m.Tasks {
			if len(t.Steps) > 0 {
				out = append(out, taskDef(c, t))
			}
		}
	}
	open := out[:0]
	for _, d := range out {
		if e.onlyOpen(ctx, &d) {
			open = append(open, d)
		}
	}
	out = open
	for _, f := range e.cfg.Own.List() {
		d := e.ownFileDef(ctx, f, cs)
		if e.hides(ctx, d, cs) {
			continue
		}
		if us := usesOf(d, Request{}); d.Problem == nil {
			if _, refused, _ := e.allowed(ctx, us); refused != nil {
				d.Problem = &refusal(refused).Msg
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// Def returns the task with the id. A task the rules don't allow is not found, like one that
// doesn't exist.
func (e *Engine) Def(ctx context.Context, id string) (Def, error) {
	d, err := e.def(ctx, id)
	if err != nil {
		return d, err
	}
	// The steps of a ready-made task are worked out on the systems the person sees, so it names no other.
	made := d.Own != nil && !strings.HasPrefix(d.ID, PrefixRecipe)
	if !made && !e.onlyOpen(ctx, &d) || made && e.hides(ctx, d, e.visible(ctx)) {
		return Def{}, fmt.Errorf("task %q: %w", id, ErrNotFound)
	}
	return d, err
}

// OnEnded has f called whenever a run in this process is over or paused.
func (e *Engine) OnEnded(f func()) { e.ended.Store(&f) }

func (e *Engine) visible(ctx context.Context) []Conn {
	cs, _ := e.conns(ctx)
	return cs
}

func (e *Engine) def(ctx context.Context, id string) (Def, error) {
	cs, err := e.conns(ctx)
	if err != nil {
		return Def{}, err
	}
	if g := e.cfg.Given; g != nil && id == PrefixGiven+g.ID {
		d, err := e.OwnDef(ctx, g.File)
		d.ID = id
		return d, err
	}
	if own, ok := strings.CutPrefix(id, PrefixOwn); ok && e.cfg.Own != nil {
		f, err := e.cfg.Own.Get(own)
		if err != nil {
			return Def{}, err
		}
		return e.ownFileDef(ctx, f, cs), nil
	}
	if w, ok := strings.CutPrefix(id, PrefixWritten); ok && e.cfg.Written != nil {
		x, err := e.cfg.Written.Get(w)
		if err != nil {
			return Def{}, err
		}
		d, err := e.OwnDef(ctx, x.Task)
		d.ID, d.Written = id, &x
		return d, err
	}
	return e.find(ctx, id, cs)
}

// find is the recipe, task or action with the id, on the connections cs.
func (e *Engine) find(ctx context.Context, id string, cs []Conn) (Def, error) {
	switch {
	case strings.HasPrefix(id, PrefixRecipe):
		if d, ok := e.readyDef(ctx, strings.TrimPrefix(id, PrefixRecipe), cs); ok {
			return d, nil
		}
	case strings.HasPrefix(id, prefixWord):
		words := strings.Split(strings.TrimPrefix(id, prefixWord), "+")
		if d := wordDef(e.ready().Words, words[0], words[1:], cs); len(d.Parts) > 0 {
			return d, nil
		}
	case strings.HasPrefix(id, PrefixEvery):
		if defs := everyDefs(cs); slices.ContainsFunc(defs, func(d Def) bool { return d.ID == id }) {
			return defs[slices.IndexFunc(defs, func(d Def) bool { return d.ID == id })], nil
		}
	case strings.HasPrefix(id, PrefixJob):
		if defs := jobDefs(e.ready(), cs); slices.ContainsFunc(defs, func(d Def) bool { return d.ID == id }) {
			return defs[slices.IndexFunc(defs, func(d Def) bool { return d.ID == id })], nil
		}
	case strings.HasPrefix(id, PrefixTask):
		conn, key, _ := strings.Cut(strings.TrimPrefix(id, PrefixTask), ":")
		for _, c := range cs {
			if c.Name != conn || c.Module() == nil {
				continue
			}
			for _, t := range c.Module().Tasks {
				if t.Key == key && len(t.Steps) > 0 {
					return taskDef(c, t), nil
				}
			}
		}
	case strings.HasPrefix(id, PrefixAction):
		conn, action, _ := strings.Cut(strings.TrimPrefix(id, PrefixAction), ":")
		for _, c := range cs {
			if c.Name == conn {
				return actionDef(c, action)
			}
		}
	}
	return Def{}, fmt.Errorf("task %q: %w", id, ErrNotFound)
}

// recipe is the ready-made task r that is no file on the connections cs, and whether it is of use here.
func (e *Engine) recipe(ctx context.Context, r contract.Task, cs []Conn) (Def, bool) {
	d := Def{ID: PrefixRecipe + r.Key, Title: r.Title, Description: r.Description, Family: r.Family, Recipe: true}
	for _, c := range cs {
		if m := c.Module(); m != nil {
			for _, t := range m.Tasks {
				if t.Recipe == r.Key && len(t.Steps) > 0 {
					d.Parts = append(d.Parts, Part{Conn: c, Task: t})
				}
			}
		}
	}
	d.Inputs = withActionDefaults(usedInputs(r.Inputs, d.Parts), d.Parts)
	switch {
	case isAdmins(d):
		d.Parts = e.adminParts(ctx, cs)
	case isUpToDate(d):
		d.Inputs = slices.Clone(r.Inputs)
		d = matchParts(d, cs, e.searcher(ctx))
	}
	return d, len(d.Parts) > 0
}

// usedInputs leaves out the optional people and things no step reads, so the form does not ask
// for a laptop when no system hands one out.
func usedInputs(inputs []contract.TaskInput, parts []Part) []contract.TaskInput {
	return slices.DeleteFunc(slices.Clone(inputs), func(in contract.TaskInput) bool {
		if in.Required || in.Apart() || !contract.IsIndexKind(in.Type) || len(parts) == 0 {
			return false
		}
		for _, p := range parts {
			if p.takes(in.Key) {
				return false
			}
			if p.From != nil {
				continue
			}
			for _, st := range p.Task.Steps {
				for _, expr := range st.Exprs() {
					if contract.ReadsInput(expr, in.Key) {
						return false
					}
				}
			}
		}
		return true
	})
}

func taskDef(c Conn, t contract.Task) Def {
	d := Def{ID: PrefixTask + c.Name + ":" + t.Key, Title: t.Title, Description: t.Description, Family: t.Family,
		Joins: t.Recipe, Inputs: t.Inputs, Parts: []Part{{Conn: c, Task: t}}}
	if r := contract.Recipe(t.Recipe); r != nil {
		d.Inputs = r.Inputs
		if d.Family == "" {
			d.Family = r.Family
		}
		d.Inputs = usedInputs(d.Inputs, d.Parts)
	}
	d.Inputs = withActionDefaults(d.Inputs, d.Parts)
	return d
}

// offers says value is one of the input's choices.
func offers(in contract.TaskInput, value string) bool {
	return slices.ContainsFunc(in.Options, func(o contract.Option) bool { return o.Value == value })
}

// formDefault is an action's default as a form shows it, or nil when the input's type cannot
// show it.
func formDefault(in contract.TaskInput, d any) any {
	switch x := d.(type) {
	case []any:
		if in.Type == "list" && len(x) > 0 && !slices.ContainsFunc(x, func(v any) bool { return !offers(in, fmt.Sprint(v)) }) {
			return x
		}
	case bool:
		if in.Type == "yes_no" {
			return x
		}
	case float64:
		if in.Type == "number" {
			return x
		}
	case string:
		if x != "" && (in.Type == "text" || in.Type == "choice" && offers(in, x)) {
			return x
		}
	}
	return nil
}

// withActionDefaults fills in the default of each number and yes or no that states none: the
// one of the action a step passes it on to, when those actions agree. A yes or no no step
// passes on is false when left empty, as the steps' expressions see it.
func withActionDefaults(inputs []contract.TaskInput, parts []Part) []contract.TaskInput {
	out := slices.Clone(inputs)
	for i, in := range out {
		if in.Default != nil || in.Required || in.Type != "number" && in.Type != "yes_no" {
			continue
		}
		var found []any
		for _, p := range parts {
			m := p.Conn.Module()
			for _, st := range p.Task.Steps {
				for k, expr := range st.Input {
					if passedOn(expr) != in.Key {
						continue
					}
					var d any
					if a := m.Actions[st.Action]; a != nil {
						props, _ := a.InputSchema["properties"].(map[string]any)
						s, _ := props[k].(map[string]any)
						if d = formDefault(in, s["default"]); d == nil {
							d = formDefault(in, a.Defaults[k])
						}
					}
					found = append(found, d)
				}
			}
		}
		switch {
		case len(found) == 0 && in.Type == "yes_no":
			out[i].Default = false
		case len(found) > 0 && !slices.ContainsFunc(found, func(d any) bool { return d != found[0] }):
			out[i].Default = found[0]
		}
	}
	return out
}

// WithRules returns an engine like e, with nothing running, that keeps to the rules of in.
func (e *Engine) WithRules(in *rules.Source) *Engine {
	cfg := e.cfg
	cfg.Rules = in
	return New(cfg)
}
