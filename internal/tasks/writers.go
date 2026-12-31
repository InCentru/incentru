// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
)

// Scheduled is a task that runs at set times.
type Scheduled struct {
	// Name is what the person called it, and Task the id of the task it runs.
	Name string
	Task string
	// Next is when it runs next.
	Next time.Time
	// Runs are the runs of the task it started, the last one first. Since says it also ran after the
	// last of them, without a run that was kept.
	Runs  []string
	Since bool
}

// setDetail is one detail of a person or thing in a system, or one group they are in.
type setDetail struct {
	conn, id string
	// detail is what the system calls the detail; group is the id of the group instead.
	detail, group string
}

const (
	// maxWritten is how many things of a run are looked through for who it is about.
	maxWritten = 5000
	// maxPasts is how many runs that was worked out for are kept.
	maxPasts = 16
)

// past is what one run of a task wrote or found already so.
type past struct {
	wrote map[setDetail]bool
	// made are the things it made itself, by their system and id alone: the next run finds them.
	made map[setDetail]bool
	// whole says nothing the run was about is missing from wrote.
	whole bool
}

// pasts are the runs looked through last, since a run that ended stays as it is.
type pasts struct {
	mu   sync.Mutex
	runs map[string]*past
}

// Writers tells which scheduled tasks write a detail of a person or thing too.
type Writers struct {
	e     *Engine
	conns []Conn
	of    []*writer
}

type writer struct {
	Scheduled
	def  Def
	last *past
	read bool
}

// Writers are the scheduled tasks that are on, except those that run the task called except.
func (e *Engine) Writers(ctx context.Context, except string) *Writers {
	w := &Writers{e: e}
	if e.cfg.Scheduled == nil {
		return w
	}
	all, err := e.cfg.Scheduled()
	if err != nil {
		e.cfg.Log.Debug("the scheduled tasks cannot be read", "error", err)
		return w
	}
	for _, s := range all {
		if s.Task == except {
			continue
		}
		d, err := e.Def(ctx, s.Task)
		if err != nil || !d.Changes() {
			continue
		}
		w.of = append(w.of, &writer{Scheduled: s, def: d})
	}
	if len(w.of) > 0 {
		if w.conns, err = e.conns(ctx); err != nil {
			w.of = nil
		}
	}
	return w
}

// Of says which scheduled tasks write what the call changes too, with input as the action's input.
func (w *Writers) Of(conn, action string, input map[string]any) []i18n.Msg {
	c := w.conn(conn)
	if len(w.of) == 0 || c == nil {
		return nil
	}
	var out []i18n.Msg
	for _, x := range writes(*c, action, input) {
		out = append(out, w.say(*c, x)...)
	}
	return out
}

// Detail says which scheduled tasks write the detail, called label by the system, of the person or
// thing with the id in the system conn.
func (w *Writers) Detail(conn, id, label string) []i18n.Msg {
	if c := w.conn(conn); c != nil && len(w.of) > 0 {
		return w.say(*c, setDetail{conn: conn, id: id, detail: label})
	}
	return nil
}

// Group says which scheduled tasks take the person with the id into the group or out of it.
func (w *Writers) Group(conn, id, group string) []i18n.Msg {
	if c := w.conn(conn); c != nil && len(w.of) > 0 {
		return w.say(*c, setDetail{conn: conn, id: id, group: group})
	}
	return nil
}

func (w *Writers) conn(id string) *Conn {
	for i := range w.conns {
		if w.conns[i].ID == id {
			return &w.conns[i]
		}
	}
	return nil
}

func (w *Writers) say(c Conn, x setDetail) []i18n.Msg {
	what := detailWord(x.detail)
	if x.group != "" {
		what = i18n.F("their groups")
	}
	var out []i18n.Msg
	for _, t := range w.of {
		if !t.def.writes(c, x) {
			continue
		}
		if !t.read {
			t.last, t.read = w.e.lastWrote(t.Scheduled, w.conns), true
		}
		name, next := i18n.V(t.Name), i18n.V(t.Next.Format("2006-01-02 15:04"))
		sure := t.last != nil && t.last.wrote[x]
		switch {
		case !sure && t.last != nil && t.last.whole && !t.last.made[setDetail{conn: x.conn, id: x.id}] && !t.Since:
		case !sure:
			out = append(out, i18n.F("The scheduled task “%s” may set this too: %s. If it does, it comes back on %s.", name, what, next))
		case t.def.fromFile():
			out = append(out, i18n.F("The task “%s” sets this from a file: %s. Change it there, or it comes back on %s.", name, what, next))
		case t.def.fromList():
			out = append(out, i18n.F("The task “%s” sets this from a list: %s. Change it there, or it comes back on %s.", name, what, next))
		default:
			out = append(out, i18n.F("The task “%s” sets this: %s. Change it there, or it comes back on %s.", name, what, next))
		}
	}
	return out
}

func (d Def) fromFile() bool {
	return slices.ContainsFunc(d.Tables, func(t TableDef) bool { return t.Source == nil })
}

func (d Def) fromList() bool {
	return len(d.Tables) > 0 || slices.ContainsFunc(d.AllStages(), func(s Stage) bool { return s.Each != nil || s.List != nil })
}

// writes says a step of the task can write the detail: it uses the action that does, on the system,
// and gives the input the detail is in.
func (d Def) writes(c Conn, x setDetail) bool {
	at := map[string][]string{} // the inputs that say what is written, by action
	if x.group != "" {
		for _, g := range groupCalls(c.Module()) {
			at[g.action] = append(at[g.action], g.group)
		}
	} else {
		for _, s := range setsOf(c) {
			if s.label == x.detail {
				for _, p := range s.value {
					at[s.set.Action] = append(at[s.set.Action], p[0])
				}
			}
		}
	}
	has := func(d Def, gives func(p Part, st contract.Step, key string) bool) bool {
		for _, p := range d.Parts {
			for _, st := range p.Task.Steps {
				if p.Conn.ID == c.ID && slices.ContainsFunc(at[st.Action], func(k string) bool { return gives(p, st, k) }) {
					return true
				}
			}
		}
		return false
	}
	stages := d.AllStages()
	if len(stages) == 0 {
		return has(d, func(_ Part, st contract.Step, key string) bool { return len(st.Input) == 0 || st.Input[key] != "" })
	}
	return slices.ContainsFunc(stages, func(s Stage) bool {
		return has(s.Def, func(p Part, st contract.Step, key string) bool {
			if len(st.Input) == 0 { // the step is the action itself
				_, given := s.Input[key]
				return given
			}
			asks, plain := strings.CutPrefix(st.Input[key], "input.")
			if from := p.From[asks]; from != "" {
				asks = from
			}
			_, given := s.Input[asks]
			return st.Input[key] != "" && (given || !plain || strings.Contains(asks, "."))
		})
	})
}

// setting is a detail incentru can change in a system: the paths in the action's input that hold
// the value and the id.
type setting struct {
	label     string
	set       *contract.IndexSet
	value, id [][]string
}

func setsOf(c Conn) []setting {
	spec := indexOf(c)
	if spec == nil {
		return nil
	}
	var out []setting
	add := func(label string, set *contract.IndexSet) {
		s := setting{label: label, set: set}
		at := func(id, value string) map[string]any {
			in, _ := connector.SetInput(set, settings(c), id, value)
			return in
		}
		// What changes with the value is where the value goes, and the same for the id.
		one := at("one", "one")
		s.value, s.id = differ(nil, one, at("one", "two")), differ(nil, one, at("two", "one"))
		if len(s.value) > 0 && len(s.id) > 0 {
			out = append(out, s)
		}
	}
	for i := range spec.Kinds {
		k := &spec.Kinds[i]
		for _, key := range slices.Sorted(maps.Keys(k.Set)) {
			set := k.Set[key]
			add(detailOf(key), &set)
		}
		for _, f := range k.Facts {
			if f.Set != nil {
				add(f.Label, f.Set)
			}
		}
	}
	return out
}

// detailWord is what people call a detail that a system calls label.
func detailWord(label string) i18n.Msg {
	switch label {
	case "Name":
		return i18n.F("Name")
	case "Email":
		return i18n.F("Email")
	case "Login":
		return i18n.F("Login")
	}
	return i18n.M(label)
}

// detailOf is the label of a detail every system has.
func detailOf(field string) string {
	return map[string]string{"title": "Name", "email": "Email", "login": "Login"}[field]
}

// differ are the paths of the values that are not the same in a and b.
func differ(at []string, a, b any) [][]string {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			return [][]string{at}
		}
		var out [][]string
		for _, k := range slices.Sorted(maps.Keys(x)) {
			out = append(out, differ(append(slices.Clone(at), k), x[k], y[k])...)
		}
		return out
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return [][]string{at}
		}
		var out [][]string
		for i := range x {
			out = append(out, differ(append(slices.Clone(at), strconv.Itoa(i)), x[i], y[i])...)
		}
		return out
	}
	if preview.Text(a) != preview.Text(b) {
		return [][]string{at}
	}
	return nil
}

// valueAt is what in holds at the path. Keys are the same in any case, as an LDAP attribute's.
func valueAt(in any, path []string) any {
	for _, k := range path {
		switch x := in.(type) {
		case map[string]any:
			v, ok := x[k]
			for key := range x {
				if !ok && strings.EqualFold(key, k) {
					v, ok = x[key], true
				}
			}
			in = v
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i >= len(x) {
				return nil
			}
			in = x[i]
		default:
			return nil
		}
	}
	return in
}

// groupCall is an action that takes a person into a group or out of it, with the inputs that name
// the two.
type groupCall struct{ action, person, group string }

func groupCalls(m *contract.Module) []groupCall {
	var out []groupCall
	for _, list := range []string{newGroups, oldGroups} {
		steps, _ := groupSteps(m, list)
		for _, st := range steps {
			g := groupCall{action: st.Action}
			for k, x := range st.Input {
				switch {
				case strings.HasPrefix(x, "input.person."):
					g.person = k
				case x == "item" || x == "item.id":
					g.group = k
				}
			}
			if g.person != "" && g.group != "" {
				out = append(out, g)
			}
		}
	}
	return out
}

// writes are the details a call sets, and the groups it takes a person into or out of.
func writes(c Conn, action string, input map[string]any) []setDetail {
	var out []setDetail
	for _, s := range setsOf(c) {
		if s.set.Action != action {
			continue
		}
		id := preview.Text(valueAt(input, s.id[0]))
		if id == "" {
			continue
		}
		filled := slices.ContainsFunc(s.value, func(p []string) bool { return valueAt(input, p) != nil })
		if !filled { // it can empty the detail
			none, err := connector.SetInput(s.set, settings(c), id, "")
			filled = err == nil && preview.Text(none) == preview.Text(input)
		}
		if filled {
			out = append(out, setDetail{conn: c.ID, id: id, detail: s.label})
		}
	}
	for _, g := range groupCalls(c.Module()) {
		x := setDetail{conn: c.ID, id: preview.Text(input[g.person]), group: preview.Text(input[g.group])}
		if g.action == action && x.id != "" && x.group != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// lastWrote is what the last run that ended wrote, or nil when there is none.
func (e *Engine) lastWrote(t Scheduled, conns []Conn) *past {
	if e.cfg.Store == nil {
		return nil
	}
	for _, id := range t.Runs {
		r, err := e.Get(id)
		if err != nil || !r.Over() || r.Plan == nil || r.Plan.Task != t.Task {
			continue
		}
		e.pasts.mu.Lock()
		defer e.pasts.mu.Unlock()
		if p := e.pasts.runs[id]; p != nil {
			return p
		}
		p := &past{wrote: map[setDetail]bool{}, made: map[setDetail]bool{}, whole: true}
		left := maxWritten
		e.addWrites(p, r.Plan, conns, &left)
		if len(e.pasts.runs) >= maxPasts || e.pasts.runs == nil {
			e.pasts.runs = map[string]*past{}
		}
		e.pasts.runs[id] = p
		return p
	}
	return nil
}

func (e *Engine) addWrites(p *past, plan *Plan, conns []Conn, left *int) {
	for _, s := range plan.Systems {
		if b := s.Things; b != nil {
			if b.Same > 0 || b.NotPicked > 0 || b.LeftOut > 0 {
				p.whole = false
			}
			for n := 1; n <= b.Of; n++ {
				if *left--; *left < 0 {
					p.whole = false
					return
				}
				r, err := e.cfg.Store.loadThing(b.ID, n)
				if err != nil || r.Plan == nil {
					p.whole = false
					continue
				}
				e.addWrites(p, r.Plan, conns, left)
			}
			continue
		}
		i := slices.IndexFunc(conns, func(c Conn) bool { return c.ID == cmp.Or(s.ConnID, s.conn.ID) })
		for _, st := range s.Steps {
			if !st.Changes || !st.On || st.Skipped {
				continue
			}
			if (st.Later || st.Blocked != nil) && len(st.Items) == 0 || i < 0 {
				p.whole = false
				continue
			}
			for _, it := range st.Items {
				for _, x := range writes(conns[i], st.Action, it.Input) {
					p.wrote[x] = true
				}
				if out, ok := it.Out.(map[string]any); ok && out["id"] != nil {
					p.made[setDetail{conn: conns[i].ID, id: preview.Text(out["id"])}] = true
				}
			}
		}
	}
}

// warnWritten puts on each change of the plan which scheduled task writes the same.
func (e *Engine) warnWritten(ctx context.Context, p *Plan) {
	var w *Writers
	for _, s := range p.Systems {
		if s.Off || s.LeftOut != nil || s.Things != nil {
			continue
		}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if !st.Changes || it.Idle() {
					continue
				}
				if w == nil {
					w = e.Writers(ctx, p.Task)
				}
				it.Warnings = append(it.Warnings, w.Of(s.conn.ID, st.Action, it.Input)...)
			}
		}
	}
}
