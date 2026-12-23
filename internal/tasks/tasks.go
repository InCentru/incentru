// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package tasks runs tasks without an AI tool. A task here is something a person wants done in
// their systems, as a few steps: each step is an action of a connection, run on this machine
// through the same path as an AI tool's call, under the owner's locks and with an activity entry.
//
// A task comes from one of three places:
//
//   - a recipe incentru ships (contract.Recipes), whose steps are those of every module task
//     that joins it, on each connection of that module;
//   - a module task with steps, on one connection;
//   - one action of a connection, with a form made from its input schema.
//
// The person fills in the task's inputs and chooses its steps. Plan works out every change and
// shows it before anything changes; Start runs exactly what was shown, step by step, now or at a
// later time; Undo takes back the steps that can be undone. Runs are kept on the machine, sealed
// under the local key, for 30 days.
//
// This is not agentv2.Task, which is one call sent to a node.
package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/preview"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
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

// Config is what an Engine needs.
type Config struct {
	// Conns returns the connections tasks may use: those whose connector the owner's locks
	// leave, without the secret store.
	Conns func() ([]Conn, error)
	Run   RunFunc
	// Activity, when set, is told of every call a task makes.
	Activity func(activity.Entry)
	// Index, when set, returns the index's searcher, which binds people and records.
	Index func() (*index.Searcher, error)
	// Events, when set, returns the changes the index noticed from from on and before to,
	// incentru's own included: a report's People section counts them.
	Events func(from, to time.Time) []index.Event
	// Store keeps runs. Nil keeps them in memory only, and a run cannot be scheduled.
	Store *Store
	// ReadOnly, when set, says whether the owner's read_only lock is on: steps that change
	// something are blocked.
	ReadOnly func() bool
	// Changed, when set, is told the connection a step changed.
	Changed func(conn string)
	// Finished, when set, is told of a scheduled or waiting run that finished, and of a run
	// that failed.
	Finished func(*Run)
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	Log *slog.Logger
}

// Engine plans, runs and undoes tasks.
type Engine struct {
	cfg Config

	mu    sync.Mutex
	plans map[string]*Plan
	// reports are the report pages made of plans, by plan id.
	reports map[string]*Report
	// snaps are runs as last saved: those running in this process, and every run when there is
	// no store. A reader gets a copy, never the run a goroutine is changing.
	snaps  map[string][]byte
	active map[string]bool
	seq    int
}

// New returns an engine.
func New(cfg Config) *Engine {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	return &Engine{cfg: cfg, plans: map[string]*Plan{}, reports: map[string]*Report{}, snaps: map[string][]byte{}, active: map[string]bool{}}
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
	// Recipe is set on a recipe incentru ships; Joins on a module task that joins one.
	Recipe bool
	Joins  string
	Inputs []contract.TaskInput
	Parts  []Part
	// Action is set on a task made from one action.
	Action bool
}

// Part is the steps a task runs on one connection.
type Part struct {
	Conn Conn
	Task contract.Task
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
// recipe (incentru's own texts).
func (d Def) Module() *contract.Module {
	if d.Recipe || len(d.Parts) == 0 {
		return nil
	}
	return d.Parts[0].Conn.Module()
}

func (e *Engine) conns() ([]Conn, error) {
	if e.cfg.Conns == nil {
		return nil, nil
	}
	cs, err := e.cfg.Conns()
	if err != nil {
		return nil, err
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].Name < cs[j].Name })
	return cs, nil
}

// List returns each recipe that at least one connection joins, then each module task with
// steps on each connection.
func (e *Engine) List(ctx context.Context) ([]Def, error) {
	cs, err := e.conns()
	if err != nil {
		return nil, err
	}
	var out []Def
	for _, r := range contract.Recipes() {
		if d := recipeDef(r, cs); len(d.Parts) > 0 || e.peopleReport(r) {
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
	return out, nil
}

// Def returns the task with the id.
func (e *Engine) Def(ctx context.Context, id string) (Def, error) {
	cs, err := e.conns()
	if err != nil {
		return Def{}, err
	}
	switch {
	case strings.HasPrefix(id, PrefixRecipe):
		if r := contract.Recipe(strings.TrimPrefix(id, PrefixRecipe)); r != nil {
			if d := recipeDef(*r, cs); len(d.Parts) > 0 || e.peopleReport(*r) {
				return d, nil
			}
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

func recipeDef(r contract.Task, cs []Conn) Def {
	d := Def{ID: PrefixRecipe + r.Key, Title: r.Title, Description: r.Description, Family: r.Family,
		Recipe: true, Inputs: r.Inputs}
	// A ready-made report gathers the tasks that join the recipe report, of its sections.
	joins := r.Key
	if contract.IsReport(r.Key) {
		joins = contract.RecipeReport
	}
	for _, c := range cs {
		if m := c.Module(); m != nil {
			for _, t := range m.Tasks {
				if t.Recipe != joins || len(t.Steps) == 0 {
					continue
				}
				if len(r.Sections) > 0 && !slices.Contains(r.Sections, contract.SectionFamily(t, m)) {
					continue
				}
				d.Parts = append(d.Parts, Part{Conn: c, Task: t})
			}
		}
	}
	d.Inputs = withActionDefaults(d.Inputs, d.Parts)
	return d
}

func taskDef(c Conn, t contract.Task) Def {
	d := Def{ID: PrefixTask + c.Name + ":" + t.Key, Title: t.Title, Description: t.Description, Family: t.Family,
		Joins: t.Recipe, Inputs: t.Inputs, Parts: []Part{{Conn: c, Task: t}}}
	if r := contract.Recipe(t.Recipe); r != nil {
		d.Inputs = r.Inputs
		if d.Family == "" {
			d.Family = r.Family
		}
	}
	d.Inputs = withActionDefaults(d.Inputs, d.Parts)
	return d
}

// actionDef is a task of one step that runs the action, with inputs made from its schema.
func actionDef(c Conn, key string) (Def, error) {
	var a *contract.Action
	if m := c.Module(); m != nil {
		a = m.Actions[key]
	}
	known := slices.ContainsFunc(c.C.Manifest().Actions, func(x connector.Action) bool { return x.Key == key })
	if !known {
		return Def{}, fmt.Errorf("action %q of %q: %w", key, c.Name, ErrNotFound)
	}
	if a == nil {
		a = &contract.Action{}
	}
	title := a.Title
	if title == "" {
		title = preview.Humanize(key)
	}
	step := contract.Step{Key: "run", Title: title, Action: key}
	t := contract.Task{Key: key, Title: title, Steps: []contract.Step{step}}
	d := Def{ID: PrefixAction + c.Name + ":" + key, Title: title, Description: a.Description, Action: true,
		Inputs: actionInputs(a), Parts: []Part{{Conn: c, Task: t}}}
	return d, nil
}

// actionInputs are the inputs of a form for an action: one per property of its input schema.
// The label is the property's title, else its description, else its key in words. The default
// is the schema's, else the one the action applies when the input is not sent.
func actionInputs(a *contract.Action) []contract.TaskInput {
	schema := a.InputSchema
	props, _ := schema["properties"].(map[string]any)
	var required []string
	if r, ok := schema["required"].([]any); ok {
		for _, k := range r {
			if s, ok := k.(string); ok {
				required = append(required, s)
			}
		}
	}
	var out []contract.TaskInput
	for _, key := range slices.Sorted(maps.Keys(props)) {
		p, _ := props[key].(map[string]any)
		in := contract.TaskInput{Key: key, Required: slices.Contains(required, key)}
		in.Label, _ = p["title"].(string)
		desc, _ := p["description"].(string)
		switch {
		case in.Label == "" && desc != "":
			in.Label = strings.ToUpper(desc[:1]) + desc[1:]
		case in.Label == "":
			in.Label = preview.Humanize(key)
		default:
			in.Help = desc
		}
		in.Type = schemaType(key, p)
		if in.Type == "choice" {
			for _, v := range p["enum"].([]any) {
				s := fmt.Sprint(v)
				in.Options = append(in.Options, contract.Option{Value: s, Label: preview.Humanize(s)})
			}
		}
		if in.Default = p["default"]; in.Default == nil {
			in.Default = formDefault(in, a.Defaults[key])
		}
		out = append(out, in)
	}
	// Required inputs first, each group in key order.
	slices.SortStableFunc(out, func(a, b contract.TaskInput) int {
		switch {
		case a.Required == b.Required:
			return 0
		case a.Required:
			return -1
		}
		return 1
	})
	return out
}

// formDefault is an action's default as a form shows it, or nil when the input's type cannot
// show it.
func formDefault(in contract.TaskInput, d any) any {
	switch x := d.(type) {
	case bool:
		if in.Type == "yes_no" {
			return x
		}
	case float64:
		if in.Type == "number" {
			return x
		}
	case string:
		if x != "" && (in.Type == "text" || in.Type == "choice" &&
			slices.ContainsFunc(in.Options, func(o contract.Option) bool { return o.Value == x })) {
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

func schemaType(key string, p map[string]any) string {
	if k, _ := p["x-kind"].(string); contract.IsIndexKind(k) {
		return k
	}
	if _, ok := p["enum"].([]any); ok {
		return "choice"
	}
	typ, _ := p["type"].(string)
	format, _ := p["format"].(string)
	switch {
	case format == "password" || strings.Contains(strings.ToLower(key), "password"):
		return "password"
	case typ == "integer" || typ == "number":
		return "number"
	case typ == "boolean":
		return "yes_no"
	case typ == "array":
		return "list"
	case typ == "object":
		return "long_text"
	case format == "date":
		return "date"
	case format == "date-time":
		return "datetime"
	}
	return "text"
}

// pickField is the value of a picked thing an action input takes: its schema's x-field, else
// email for a person and id for anything else.
func pickField(schema map[string]any, key string) (kind, field string) {
	props, _ := schema["properties"].(map[string]any)
	p, _ := props[key].(map[string]any)
	kind, _ = p["x-kind"].(string)
	field, _ = p["x-field"].(string)
	if field == "" {
		field = "id"
		if kind == index.KindPerson {
			field = "email"
		}
	}
	return kind, field
}
