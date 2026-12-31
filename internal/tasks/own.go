// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/preview"
)

// PrefixOwn starts the id of a task a person made themselves.
const PrefixOwn = "own:"

// Stage is one step of an own task: an existing task or action, and where each of its details
// comes from. A stage's steps finish before the next stage's start.
type Stage struct {
	Key string
	// Def is the task or action, on the systems the stage runs on.
	Def Def
	// Optional says the person may leave the stage out; Off that it is out unless turned on.
	Optional bool
	Off      bool
	Each     *contract.OwnEach
	Input    map[string]contract.OwnValue

	// The rest is set only in a task of version 2: If and List are the step's, Gives is what it
	// gives to later steps, and sees what it can use of earlier ones.
	If    []contract.OwnCondition
	List  *contract.OwnList
	Watch []string // the topics it checks
	watch ReadWatches
	// Model is what the step asks a model. Input are then the values the model looks at.
	Model *contract.OwnModelAsk
	// Block are the steps that run for each thing in the list of Each.
	Block []Stage
	// Whole is the list of the output that has to be read to its end: see System.Whole.
	Whole string
	Gives *Shape
	sees  sees
	// Holds is the name of the message the step sends, when each one waits for a person's OK.
	Holds string
	// facts are the facts its conditions read: see System.Facts.
	facts map[string]Fact
}

// Given is where a detail of an own task's step comes from.
type Given struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	contract.OwnValue
	// Title and Conn are the action the value comes from and its system, for a value from an
	// earlier step.
	Title string `json:"title,omitempty"`
	Conn  string `json:"conn,omitempty"`
	// Query is the grammar of the detail (contract.WordQuery), when it has one of its own.
	Query string `json:"query,omitempty"`
	// Person says the detail takes a person.
	Person bool `json:"person,omitempty"`
}

// Details says, for a stage that is worked out when it runs, where each of its details comes
// from: the value, when it is known already, or the step that finds it. They stand in for the
// preview such a stage cannot have.
func (p *Plan) Details(s *System) []i18n.Msg {
	if !s.Later {
		return nil
	}
	secret := p.passwordValues()
	var out []i18n.Msg
	for _, c := range s.If {
		out = append(out, i18n.F("Condition: %s", p.conditionWords(c)))
	}
	if s.List != nil {
		out = append(out, ListWords(*s.List, func(f string) i18n.Msg { return i18n.V(preview.Humanize(f)) }, func(step string) i18n.Msg {
			if src := p.source(step); src != nil {
				return i18n.M(src.StageTitle)
			}
			if i := slices.IndexFunc(p.Tables, func(t *PlanTable) bool { return t.Key == step }); i >= 0 {
				return i18n.V(p.Tables[i].Label)
			}
			return i18n.V(step)
		})...)
	}
	if s.Each != nil {
		a := p.source(s.Each.Step).action0()
		out = EachWords(s.Each.OwnEach, i18n.M(s.Each.Title), s.Each.Conn, func(f string) i18n.Msg { return FieldLabel(a, s.Each.List, f) })
	}
	for _, g := range s.Given {
		if g.Item != "" {
			out = append(out, i18n.F("%s: %s of each one", i18n.M(g.Label), i18n.V(preview.Humanize(g.Item))))
		} else if g.Worded != nil && s.Known[g.Key] == nil {
			out = append(out, i18n.F("%s: from the message %s", i18n.M(g.Label), i18n.V("“"+g.Worded.Name+"”")))
		} else if (g.Text != "" || g.Formula != "") && s.Known[g.Key] == nil {
			out = append(out, i18n.F("%s: worked out as %s", i18n.M(g.Label), i18n.V(g.Text+g.Formula)))
		} else if g.From != nil && s.Known[g.Key] == nil {
			out = append(out, i18n.F("%s: from %s in %s", i18n.M(g.Label), i18n.M(g.Title), i18n.V(g.Conn)))
		} else if v := s.Known[g.Key]; !empty(v) {
			out = append(out, i18n.F("%s: %s", i18n.M(g.Label), i18n.V(redactString(inWords(v), secret))))
		}
	}
	return out
}

// inWords is a detail's value as a person reads it: something picked by its title.
func inWords(v any) string {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range []string{"title", "person", "id"} {
			if s, _ := x[k].(string); s != "" {
				return s
			}
		}
	case []any:
		words := make([]string, len(x))
		for i, y := range x {
			words[i] = inWords(y)
		}
		return strings.Join(words, ", ")
	}
	return preview.Words(v)
}

// ProblemError is the error of an own task that cannot run on this machine.
type ProblemError struct{ Msg i18n.Msg }

func (e *ProblemError) Error() string { return e.Msg.English() }

// SaysValue says a reason a plan is blocked holds a value a system gave. Any other holds only
// names of systems, actions and details. Why a row cannot be read quotes its cell, unless the cell is
// empty or the row is there twice.
func SaysValue(m i18n.Msg) bool {
	if m.Key == "Row %s: %s" && len(m.Args) == 2 {
		return m.Args[1].Key != "There is nothing for %s." && m.Args[1].Key != "Several rows have the same %s, so it is not clear which one counts."
	}
	return m.Key == "%s is not an email address, and only an address names a person in another system."
}

// Own is where the own tasks are kept, or nil.
func (e *Engine) Own() *OwnStore { return e.cfg.Own }

// OwnDef is the own task on this machine's systems, whether it is kept or not. Its Problem says
// why it cannot run, when it cannot.
func (e *Engine) OwnDef(ctx context.Context, t contract.OwnTask) (Def, error) {
	cs, err := e.conns(ctx)
	if err != nil {
		return Def{}, err
	}
	d := Def{}
	if err := contract.CheckOwnTask(t); err != nil {
		d.Problem = note(i18n.V(err.Error()))
	}
	return e.ownDef(ctx, d, t, cs), nil
}

func (e *Engine) ownFileDef(ctx context.Context, f OwnFile, cs []Conn) Def {
	d := Def{File: f.Path}
	if f.Problem != "" {
		d.Problem = note(i18n.V(f.Problem))
	}
	return e.ownDef(ctx, d, f.Task, cs)
}

// ownDef fills in d with the own task's stages, and with the first problem it finds. A stage
// whose task or action is not here has a Def without parts.
func (e *Engine) ownDef(ctx context.Context, d Def, t contract.OwnTask, cs []Conn) Def {
	d.ID, d.Title, d.Description, d.Own = PrefixOwn+t.ID, t.Name, t.Description, &t
	if d.Problem != nil {
		return d
	}
	return e.buildOwn(ctx, d, t, cs, nil)
}

// buildOwn is ownDef for a task whose file is right. With draft, it goes on after a problem.
func (e *Engine) buildOwn(ctx context.Context, d Def, t contract.OwnTask, cs []Conn, draft *draftBuild) Def {
	written := t // d.Own stays as it was written
	d.ID, d.Title, d.Description, d.Own = PrefixOwn+t.ID, t.Name, t.Description, &written
	t = t.WithMessages()
	b := ownBuild{e: e, t: t, cs: cs, draft: draft, asks: map[string]contract.TaskInput{}, askConns: map[string][]string{}, known: map[string]known{}}
	b.t.Inputs = slices.Clone(t.Inputs) // ask gives a text the type of its detail, and the task stays as it was written
	t.Walk(func(s contract.OwnStep, _ int) {
		for _, v := range s.Input {
			b.uses = append(b.uses, v.Ask)
		}
	})
	all, top := sees{steps: map[string]*Shape{}}, &builder{changed: map[string]bool{}}
	for _, tb := range t.Tables {
		x, problem := b.table(ctx, tb)
		if problem = b.trouble(tb.Key, "", problem); problem != nil {
			problem = note(i18n.F("%s: %s", i18n.V(tb.Label), *problem))
			d.Problems = append(d.Problems, *problem)
			if d.Problem == nil {
				d.Problem = problem
			}
		}
		if x.Source != nil {
			d.Parts = append(d.Parts, x.Source.Def.Parts...)
		}
		d.Tables = append(d.Tables, x)
		all.steps[tb.Key] = &Shape{Items: x.Row, Label: i18n.V(tb.Label)}
	}
	for i, s := range t.Steps {
		var st Stage
		var problem *i18n.Msg
		if d.Version2() {
			if st, problem = b.stage2(ctx, s, all); problem == nil {
				problem = b.trouble(s.Key, "", b.when(top, &st))
			}
			all.steps[s.Key] = st.Gives
		} else {
			st, problem = b.stage(ctx, s)
		}
		if problem != nil && d.Problem == nil {
			d.Problem = note(i18n.F("Step %s: %s", i18n.V(strconv.Itoa(i+1)), *problem))
		}
		if problem != nil {
			d.Problems = append(d.Problems, i18n.F("Step %s: %s", i18n.V(strconv.Itoa(i+1)), *problem))
		}
		b.stages = append(b.stages, st)
		for _, x := range allStages([]Stage{st}) {
			d.Parts = append(d.Parts, x.Def.Parts...)
		}
	}
	d.Stages, d.Warnings = b.stages, b.warnings
	for _, k := range t.UnusedMessages() {
		d.Warnings = append(d.Warnings, DraftProblem{Part: "message." + k, Msg: i18n.F("No step sends the message %s.", i18n.V("“"+t.Messages[k].Name+"”"))})
	}
	b.wholeLists()
	for i, st := range d.Stages {
		if !d.Version2() {
			break
		}
		if draft != nil {
			draft.compared(d, st)
			continue
		}
		if problem := d.checkCompared(st); problem != nil {
			problem = note(i18n.F("Step %s: %s", i18n.V(strconv.Itoa(i+1)), *problem))
			d.Problems = append(d.Problems, *problem)
			if d.Problem == nil {
				d.Problem = problem
			}
		}
	}
	for _, in := range t.Inputs {
		if x, ok := b.asks[in.Key]; ok {
			d.Inputs = append(d.Inputs, x)
		} else if x, ok := b.plain[in.Key]; ok {
			d.Inputs = append(d.Inputs, x)
		}
	}
	if d.Problem == nil {
		if _, _, err := check(givenOnly(d.Inputs, nil), nil, e.cfg.Now()); err != nil {
			part := ""
			if x, ok := err.(*InputError); ok && x.Input != "" {
				part = "ask." + x.Input
			}
			d.Problem = b.trouble("", part, problemOf(err))
		}
	}
	return d
}

func problemOf(err error) *i18n.Msg {
	if x, ok := err.(*InputError); ok {
		return &x.Msg
	}
	return note(i18n.V(err.Error()))
}

// ownBuild works out an own task's stages one after the other.
type ownBuild struct {
	e      *Engine
	t      contract.OwnTask
	cs     []Conn
	stages []Stage
	// asks are the task's inputs, with the form of the first detail each fills in, and askConns
	// the systems that detail is on.
	asks     map[string]contract.TaskInput
	askConns map[string][]string
	// plain are the inputs a text, a formula or a condition works with, and uses the keys of those
	// a detail takes as they are.
	plain map[string]contract.TaskInput
	uses  []string
	// inner are the steps of blocks, and known says when what a step gives is known.
	inner []Stage
	known map[string]known
	// draft is set for a task somebody is still writing.
	draft *draftBuild
	// warnings are what is probably not meant, though the task runs with it.
	warnings []DraftProblem
}

func (b *ownBuild) stage(ctx context.Context, s contract.OwnStep) (Stage, *i18n.Msg) {
	st, problem := b.target(ctx, Stage{Key: s.Key, Optional: s.Optional || s.Off, Off: s.Off, Each: s.Each, Input: s.Input}, s)
	if problem != nil {
		return st, problem
	}
	if problem := b.details(s, st.Def); problem != nil {
		return st, problem
	}
	return b.facts1(st)
}

// target finds what the step runs, and where.
func (b *ownBuild) target(ctx context.Context, st Stage, s contract.OwnStep) (Stage, *i18n.Msg) {
	slots := s.Systems
	if s.Recipe == "" && s.Every == "" {
		slots = []string{s.System}
	}
	conns, bySlot := []Conn{}, map[string]string{}
	for _, slot := range slots {
		c, problem := ownConn(b.t.Systems[slot], b.cs)
		if problem != nil {
			return st, problem
		}
		conns, bySlot[slot] = append(conns, c), c.Name
	}
	if (s.Recipe != "" || s.Every != "") && len(slots) == 0 {
		conns = b.cs
	}
	id := ""
	switch {
	case s.Recipe != "":
		id = PrefixRecipe + s.Recipe
	case s.Every != "":
		id = WordID(s.Every, s.Work)
	case s.Task != "":
		id = PrefixTask + conns[0].Name + ":" + s.Task
	default:
		id = PrefixAction + conns[0].Name + ":" + s.Action
		if m := conns[0].Module(); m != nil && m.OnlyForWatch(s.Action) {
			id = ""
		}
	}
	d, err := b.e.find(ctx, id, conns)
	switch {
	case err != nil || len(d.Parts) == 0:
		what := s.Action + s.Task + s.Recipe + s.Every
		if s.Every != "" && len(slots) == 0 {
			title := i18n.V(what)
			if w := b.e.ready().Words.Task(s.Every); w != nil {
				title = i18n.F(w.Title)
			}
			return st, note(i18n.F("No system here has a task for %s.", title))
		}
		if len(conns) == 1 {
			return st, note(i18n.F("%s has no %s.", i18n.V(conns[0].Name), i18n.V(what)))
		}
		return st, note(i18n.F("No system here has %s.", i18n.V(what)))
	case d.Alone():
		return st, note(i18n.F("%s cannot be a step: run it on its own.", i18n.M(d.Title)))
	case s.Every != "" && len(slots) == 0 && d.takesPassword():
		return st, note(i18n.F("%s takes a password: name the systems it runs on.", i18n.M(d.Title)))
	}
	for _, slot := range slots {
		if !slices.ContainsFunc(d.Parts, func(p Part) bool { return p.Conn.Name == bySlot[slot] }) {
			return st, note(i18n.F("%s has no %s.", i18n.V(bySlot[slot]), i18n.V(s.Recipe+s.Every)))
		}
	}
	for k, on := range s.Choices {
		slot, key, _ := strings.Cut(k, "/")
		if !choose(d.Parts, bySlot[slot], key, on) {
			return st, note(i18n.F("%s has no step %s to choose.", i18n.V(bySlot[slot]), i18n.V(key)))
		}
	}
	st.Def = d
	return st, nil
}

func (d Def) takesPassword() bool {
	return slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Type == "password" })
}

// Alone says the task cannot be a step of an own task: it is one itself, it makes passwords, or
// it starts on a day of its own.
func (d Def) Alone() bool {
	return d.Own != nil || d.Every || isAdmins(d) || d.joining() || d.Starts() != "" ||
		slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Type == contract.NewPassword })
}

// PersonPicksFrom is the one system whose people the input key takes, or "" when it takes people of
// any: several systems use the answer, no step takes it as a person of its system, or the system's
// list of people is not known.
func (d Def) PersonPicksFrom(key string, s *index.Searcher) string {
	parts, account := d.Parts, true
	if d.Own != nil {
		parts, account = nil, false
		for _, st := range d.AllStages() {
			if !slices.Contains((contract.OwnStep{Input: st.Input, If: st.If, List: st.List}).Asks(), key) {
				continue
			}
			if len(st.Def.Parts) == 0 {
				return ""
			}
			parts = append(parts, st.Def.Parts...)
			// A step that takes the answer as text, such as one that makes an account, takes anyone.
			account = account || slices.ContainsFunc(st.Def.Inputs, func(in contract.TaskInput) bool {
				return in.Type == index.KindPerson && st.Input[in.Key].Ask == key
			})
		}
	}
	if !account || len(parts) == 0 {
		return ""
	}
	conn := parts[0].Conn
	if slices.ContainsFunc(parts, func(p Part) bool { return p.Conn.Name != conn.Name }) {
		return ""
	}
	if read, refused := snapOf(s, conn).PeopleRead(); !read || refused {
		return ""
	}
	return conn.Name
}

// PicksFrom is the one connection the own task's input picks a thing from, or "" when it can
// be from any: a person is the same in all of them.
func (d Def) PicksFrom(key string) string {
	for _, st := range d.AllStages() {
		for _, in := range st.Def.Inputs {
			if st.Input[in.Key].Ask != key || in.Type == index.KindPerson || !contract.IsIndexKind(in.Type) {
				continue
			}
			if conns := st.Def.Systems(); len(conns) == 1 {
				return conns[0]
			}
		}
	}
	return ""
}

// choose turns an optional step of the task on or off before anyone is asked. A step that gives
// administrator rights is only ever turned on by the person who runs the task.
func choose(parts []Part, conn, key string, on bool) bool {
	for i, p := range parts {
		if p.Conn.Name != conn {
			continue
		}
		for j, cs := range p.Task.Steps {
			if cs.Key != key || !cs.Optional && !cs.Off || cs.Admin && on {
				continue
			}
			parts[i].Task.Steps = slices.Clone(p.Task.Steps)
			parts[i].Task.Steps[j].Optional, parts[i].Task.Steps[j].Off = true, !on
			return true
		}
	}
	return false
}

// details checks where the step's details come from, against the form of what it runs.
func (b *ownBuild) details(s contract.OwnStep, d Def) *i18n.Msg {
	form := map[string]contract.TaskInput{}
	for _, in := range d.Inputs {
		form[in.Key] = in
		if v, ok := s.Input[in.Key]; !ok || v.Always != nil && empty(v.Always) {
			if in.Required && empty(in.Default) {
				return note(i18n.F("Fill in %s.", i18n.M(in.Label)))
			}
		}
	}
	always := map[string]any{}
	for _, k := range sortedOwn(s.Input) {
		in, ok := form[k]
		if !ok {
			return note(i18n.F("%s does not take %s.", i18n.M(d.Title), i18n.V(k)))
		}
		v := s.Input[k]
		if in.Type == "password" && v.Ask == "" {
			return note(i18n.F("%s is a password: the task has to ask for it.", i18n.M(in.Label)))
		}
		var problem *i18n.Msg
		switch {
		case v.Ask != "":
			// The question about what it is inside, when the task asks that too.
			in.Within = s.Input[in.Within].Ask
			problem = b.ask(v.Ask, in, d.Systems())
		case v.From != nil:
			problem = b.from(*v.From, in, d.Systems())
		case v.Item != "":
			problem = b.from(contract.OwnFrom{Step: s.Each.Step, Value: v.Item}, in, d.Systems())
		case v.DaysAgo != nil:
			_, problem = daysAgo(in, *v.DaysAgo, b.e.cfg.Now())
		default:
			always[k] = v.Always
		}
		if problem != nil {
			return problem
		}
	}
	if _, _, err := check(givenOnly(d.Inputs, always), always, b.e.cfg.Now()); err != nil {
		return problemOf(err)
	}
	for _, in := range d.Inputs {
		step := foundIn(s.Input[in.Key], s.Each)
		if step == "" || in.Within == "" {
			continue
		}
		i := slices.IndexFunc(b.stages, func(x Stage) bool { return x.Key == step })
		if holder, _ := inputBy(d.Inputs, in.Within); !samePlace(s, in, b.stages[i].Input) {
			return note(i18n.F("%s and %s have to come from the same thing in %s: take both from there.",
				i18n.M(in.Label), i18n.M(holder.Label), i18n.M(b.stages[i].Def.Title)))
		}
	}
	if s.Each != nil {
		return b.eachDetails(s, d)
	}
	return nil
}

// givenOnly is the form with nothing required but what is in given.
func givenOnly(inputs []contract.TaskInput, given map[string]any) []contract.TaskInput {
	out := slices.Clone(inputs)
	for i, in := range out {
		if _, ok := given[in.Key]; !ok {
			out[i].Required = false
		}
	}
	return out
}

// ask makes the task's input key have the form of the detail it fills in. An input that fills
// in several has to suit them all.
func (b *ownBuild) ask(key string, in contract.TaskInput, conns []string) *i18n.Msg {
	i := slices.IndexFunc(b.t.Inputs, func(x contract.OwnInput) bool { return x.Key == key })
	own := b.t.Inputs[i]
	if own.Type != in.Type && own.Type == "text" && contract.IsIndexKind(in.Type) && (b.asks[key].Key == "" || b.asks[key].Type == in.Type) {
		b.t.Inputs[i].Type = in.Type
		own = b.t.Inputs[i]
	}
	if own.Type != in.Type {
		if b.asks[key].Key != "" {
			return note(i18n.F("%s already fills in something of another kind: ask for %s with an input of its own.", i18n.V(own.Label), i18n.M(in.Label)))
		}
		if contract.IsIndexKind(in.Type) {
			return note(i18n.F("%s does not ask for what %s takes: give it the type text.", i18n.V(own.Label), i18n.M(in.Label)))
		}
		return note(i18n.F("%s does not ask for what %s takes: give it the type %s.", i18n.V(own.Label), i18n.M(in.Label), i18n.V(in.Type)))
	}
	if in.Field == "" && in.Type != index.KindPerson && contract.IsIndexKind(in.Type) {
		in.Field = "id" // what a task of a system takes of a thing
	}
	first, again := b.asks[key]
	if !again {
		first = in
		first.Key, first.Label, first.Required, first.More, first.AdminApart, first.Like = key, own.Label, own.Required, false, false, ""
		if own.Default != nil || own.Required {
			first.Default = own.Default // a required answer is never the action's default: it could mean everything
		}
		b.askConns[key] = conns
	} else if first.Many != in.Many || !slices.Equal(first.Kinds, in.Kinds) || !slices.Equal(optionValues(first.Options), optionValues(in.Options)) ||
		in.Type != index.KindPerson && contract.IsIndexKind(in.Type) && !slices.Equal(b.askConns[key], conns) {
		return note(i18n.F("%s does not ask for what %s takes.", i18n.V(own.Label), i18n.M(in.Label)))
	}
	if first.Field != in.Field {
		first.Field = "" // each step sends its own
	}
	if first.Within != in.Within {
		first.Within = "" // each step checks its own
	}
	first.Required = first.Required || in.Required
	b.asks[key] = first
	return nil
}

func optionValues(opts []contract.Option) []string {
	var out []string
	for _, o := range opts {
		out = append(out, o.Value)
	}
	return out
}

// from checks that what an earlier step finds suits the detail. An id means something only in
// its own system: account 5 there is someone else here. So only a person goes from one system
// to another, and only by email address.
func (b *ownBuild) from(f contract.OwnFrom, in contract.TaskInput, conns []string) *i18n.Msg {
	src := b.stages[slices.IndexFunc(b.stages, func(s Stage) bool { return s.Key == f.Step })]
	switch {
	case in.Type == "period":
		return note(i18n.F("%s cannot come from an earlier step.", i18n.M(in.Label)))
	case f.Take == contract.TakeAll && !in.Many && in.Type != "list":
		return note(i18n.F("%s takes one value, not all of them.", i18n.M(in.Label)))
	}
	here := src.Def.Systems()
	if len(here) == 0 {
		return nil // that step has a problem of its own
	}
	if !contract.IsIndexKind(in.Type) || slices.Equal(here, conns) {
		return nil
	}
	last := f.Value[strings.LastIndex(f.Value, ".")+1:]
	if in.Type != index.KindPerson || !strings.Contains(strings.ToLower(last), "mail") {
		return note(i18n.F("%s cannot come from %s: only a person's email address means the same in another system.",
			i18n.M(in.Label), i18n.V(here[0])))
	}
	return nil
}

// ownConn is the connection a system of an own task means.
func ownConn(s contract.OwnSystem, cs []Conn) (Conn, *i18n.Msg) {
	var here []Conn
	for _, c := range cs {
		if c.Connector == s.Integration {
			here = append(here, c)
		}
	}
	for _, c := range here {
		if s.ID != "" && c.ID == s.ID {
			return c, nil
		}
	}
	for _, c := range here {
		if s.Name != "" && c.Name == s.Name {
			return c, nil
		}
	}
	switch {
	case s.Name != "":
		return Conn{}, note(i18n.F("%s is not set up on this computer.", i18n.V(s.Name)))
	case len(here) == 0:
		return Conn{}, note(i18n.F("No %s system is set up on this computer.", i18n.V(s.Integration)))
	case s.ID != "":
		return Conn{}, note(i18n.F("The %s system it was made for is no longer on this computer.", i18n.V(s.Integration)))
	case len(here) > 1:
		return Conn{}, note(i18n.F("There are several %s systems on this computer: choose one.", i18n.V(s.Integration)))
	}
	return here[0], nil
}

// OwnConn is the connection a system of an own task means, when it is here.
func OwnConn(s contract.OwnSystem, cs []Conn) (Conn, bool) {
	c, problem := ownConn(s, cs)
	return c, problem == nil
}

func sortedOwn(m map[string]contract.OwnValue) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// leftOut says the stage is not run, with the person's choices of steps.
func (st Stage) leftOut(steps map[string]bool) bool {
	if on, ok := steps["@"+st.Key]; ok && st.Optional {
		return !on
	}
	return st.Off
}

// AskedBy are the keys of the stages the own task's input fills in a detail of.
func (d Def) AskedBy(key string) []string {
	var out []string
	for _, st := range d.Stages {
		if slices.ContainsFunc(allStages([]Stage{st}), func(x Stage) bool {
			return slices.Contains(contract.OwnStep{Input: x.Input, If: x.If, List: x.List}.Asks(), key)
		}) {
			out = append(out, st.Key)
		}
	}
	return out
}

// Needed is the task's form with the choices of steps: what only a step left out asks for is
// not required.
func (d Def) Needed(steps map[string]bool) []contract.TaskInput {
	if d.Own == nil {
		return d.Inputs
	}
	off := map[string]bool{}
	for _, st := range d.Stages {
		off[st.Key] = st.leftOut(steps)
	}
	out := slices.Clone(d.Inputs)
	for i, in := range out {
		if !slices.ContainsFunc(d.AskedBy(in.Key), func(k string) bool { return !off[k] }) {
			out[i].Required = false
		}
	}
	return out
}

// planOwn works out the stages of an own task, one after the other.
func (e *Engine) planOwn(ctx context.Context, p *Plan, d Def, searcher *index.Searcher, jobs *previews) error {
	if err := e.readTables(ctx, p, d, searcher); err != nil {
		return err
	}
	return e.planStages(ctx, p, d, d.Stages, searcher, jobs)
}

// planStages works out the stages, which are those of the task d or of a block in it.
func (e *Engine) planStages(ctx context.Context, p *Plan, d Def, stages []Stage, searcher *index.Searcher, jobs *previews) error {
	done := map[string]*System{}
	changed := map[string]bool{}
	look := p.req.look
	for _, st := range stages {
		off := st.leftOut(p.req.Steps)
		if look != nil {
			if st.Key == look.Step && look.words != nil {
				return look.message(ctx, e, p, d, st, p.scopeOf(done), done)
			}
			if st.Key == look.Step && look.answers == nil {
				return look.work(ctx, e, p.scopeOf(done))
			}
			if look.broken[st.Key] && !look.around[st.Key] {
				look.went(note(i18n.F("Finish the steps before this one to see what it comes to.")))
				continue
			}
		}
		if st.watch != nil || st.List != nil {
			s := e.planList(ctx, p, st, off, p.scopeOf(done))
			p.Systems, done[st.Key] = append(p.Systems, s), s
			if look != nil {
				look.saw(s)
			}
			continue
		}
		if st.Model != nil {
			if look != nil && look.answers != nil && st.Key == look.Step {
				return look.answer(ctx, e, p, d, st, off, p.scopeOf(done), done)
			}
			s := e.planModel(ctx, p, d, st, off, p.scopeOf(done), done)
			p.Systems, done[st.Key] = append(p.Systems, s), s
			if look != nil {
				look.saw(s)
			}
			if s.NotSure != nil && p.in != nil {
				return nil // the whole thing is left alone
			}
			continue
		}
		if st.Block != nil {
			s := blockSystem(p, st, off, done)
			p.Systems, done[st.Key] = append(p.Systems, s), s
			if !off {
				if err := e.planBlock(ctx, p, d, st, s, p.scopeOf(done), searcher, p.Created); err != nil {
					return err
				}
			}
			if look != nil {
				look.saw(s)
				if look.around[st.Key] {
					return nil // the step is in it
				}
			}
			if s.Things != nil {
				for _, c := range s.Things.Conns {
					if i := slices.IndexFunc(d.Parts, func(x Part) bool { return x.Conn.Name == c }); i >= 0 {
						changed[d.Parts[i].Conn.ID] = true
					}
				}
			}
			continue
		}
		var here []*System
		for _, part := range st.Def.Parts {
			s := p.stageSystem(d, st, part, done, changed, off)
			p.Systems = append(p.Systems, s)
			if err := e.planStage(ctx, p, s, st.Def, part, done, searcher, jobs); err != nil {
				if look == nil || ctx.Err() != nil {
					return err
				}
				s.Blocked = why(err)
			}
			if look != nil {
				look.saw(s)
				if out, state := s.output(); state == StateDone {
					e.found.learn(st.Def, st.Input, out)
				}
			}
			if p.req.beside.asides() && s.LeftOut != nil && s.unmet && st.Def.Changes() {
				aside := p.stageSystem(d, st, part, done, changed, off)
				aside.If = nil
				if err := e.planStage(ctx, p, aside, st.Def, part, done, searcher, jobs); err == nil {
					s.Aside = aside
				}
			}
			here = append(here, s)
		}
		for _, s := range here {
			if s.Off || s.LeftOut != nil {
				continue
			}
			if slices.ContainsFunc(s.Steps, func(st *Step) bool { return st.Changes && st.On && !st.Skipped }) {
				changed[s.ConnID] = true
			}
		}
		if st.Def.Action {
			done[st.Key] = here[0]
		}
	}
	return nil
}

// stageSystem is the stage on one of its connections, before anything of it is worked out. changed are
// the connections a stage before it changes something on, and off says the person turned it off.
func (p *Plan) stageSystem(d Def, st Stage, part Part, done map[string]*System, changed map[string]bool, off bool) *System {
	s := &System{Conn: part.Conn.Name, ConnID: part.Conn.ID, Connector: part.Conn.Connector, Action: st.Def.Action, conn: part.Conn,
		Stage: st.Key, StageOf: st.Def.ID, StageTitle: st.Def.Title, StageOptional: st.Optional, Off: off, after: changed[part.Conn.ID], Whole: st.Whole, Holds: st.Holds}
	for _, k := range []string{s.Conn, s.name()} {
		if on, ok := p.req.Systems[k]; ok && !on {
			s.Off = true
		}
	}
	s.Given, s.If, s.Facts = given(st, d, p.scopeOf(done).step), st.If, st.facts
	if st.Each != nil {
		src := done[st.Each.Step]
		s.Each = &EachOf{OwnEach: *st.Each, Title: src.Spec.Title, Conn: src.Conn, People: st.takesPeople()}
	}
	return s
}

// given says where each detail of the stage comes from, in the order of its form.
func given(st Stage, d Def, step func(key string) *System) []Given {
	var out []Given
	for _, in := range st.Def.Inputs {
		v, ok := st.Input[in.Key]
		if !ok {
			continue
		}
		g := Given{Key: in.Key, Label: in.Label, OwnValue: v, Person: in.Type == index.KindPerson}
		if d.Version2() {
			g.Query = queryOf(st.Def, in.Key)
			if path := single(v); path != nil {
				if sh := st.Place(path); sh != nil {
					g.Conn = sh.Conn.Name
				}
				if v.From != nil {
					if src := step(v.From.Step); src != nil {
						g.Title = src.Spec.Title
					}
				}
			}
		} else if v.From != nil {
			src := step(v.From.Step)
			g.Title, g.Conn = src.Spec.Title, src.Conn
		}
		out = append(out, g)
	}
	return out
}

// planStage works out a stage's steps on one connection. When a detail comes from a step that
// has not run yet, the steps are only listed: they are worked out when they run.
func (e *Engine) planStage(ctx context.Context, p *Plan, s *System, d Def, part Part, done map[string]*System, searcher *index.Searcher, jobs *previews) error {
	if s.Off {
		s.Spec = part.Task
		e.planSystem(ctx, p, s, part.Task, p.req, jobs)
		return nil
	}
	known := map[string]any{}
	asked := map[string]bool{}
	for _, g := range s.Given {
		switch {
		case g.Always != nil:
			known[g.Key] = g.Always
		case g.DaysAgo != nil:
			in := d.Inputs[slices.IndexFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Key == g.Key })]
			known[g.Key], _ = daysAgo(in, *g.DaysAgo, p.Created)
		case g.Ask != "":
			asked[g.Key] = true
			if v, ok := p.req.Inputs[g.Ask]; ok && !empty(v) {
				known[g.Key] = v
			} else if v := p.askDefault(g.Ask); !empty(v) {
				known[g.Key] = v
			}
		}
	}
	namePicks(d.Inputs, known, []Part{part}, []Conn{part.Conn}, searcher)
	source := func(step string) *System { return done[step] }
	later, err := e.findDetails(ctx, p, s, p.scopeOf(done), d.Inputs, known, part, source, p.Created)
	if err != nil {
		return err
	}
	if p.req.sample {
		s.sampled = known
		if part.Task.Changes(part.Conn.Module()) {
			s.Later, s.Spec = later, part.Task
			e.listSteps(s, p.req, later)
			return nil
		}
	}
	var rows []both
	if s.Each != nil && s.LeftOut == nil && s.Blocked == nil {
		var pending bool
		rows, pending = s.rows(p, p.Created, source)
		later = later || pending
	}
	if later && s.LeftOut == nil && s.Blocked == nil {
		// What is known already is checked now, so that a wrong answer is told of before the run.
		checked, left, err := check(givenOnly(ownForm(d.Inputs, s.Given), known), known, e.cfg.Now())
		if err != nil {
			return err
		}
		for _, k := range left {
			delete(checked, k)
		}
		s.Known = map[string]any{}
		for k := range known {
			if v, ok := checked[k]; ok {
				s.Known[k] = v
			}
		}
		if s.Known = e.prepared(p, s, s.Known, asked); s.LeftOut == nil {
			s.Later, s.Spec = true, part.Task
			e.listSteps(s, p.req, true)
			return nil
		}
	}
	if s.LeftOut != nil || s.Blocked != nil {
		s.Spec = part.Task
		e.listSteps(s, p.req, false)
		return nil
	}
	checked, left, err := check(ownForm(s.itemForm(d.Inputs, false), s.Given), known, e.cfg.Now())
	if err != nil {
		return err
	}
	if err := e.fillAll(p, s, d, part, e.prepared(p, s, checked, asked), left, rows, searcher); err != nil {
		return err
	}
	if s.Blocked != nil {
		e.listSteps(s, p.req, false)
		return nil
	}
	e.planSystem(ctx, p, s, s.Spec, p.req, jobs)
	s.teamSteps(d, snapOf(searcher, part.Conn))
	return nil
}

func (p *Plan) askDefault(key string) any {
	for _, in := range p.form {
		if in.Key == key {
			return in.Default
		}
	}
	return nil
}

// ownForm is the form with the texts an earlier step found taken as they are, even when they
// read as JSON.
func ownForm(inputs []contract.TaskInput, given []Given) []contract.TaskInput {
	out := slices.Clone(inputs)
	for i, in := range out {
		if slices.ContainsFunc(given, func(g Given) bool {
			return g.Key == in.Key && (g.From != nil || g.Text != "" || g.Formula != "" || g.Item != "" && !in.Plain)
		}) {
			out[i].Plain = true
		}
	}
	return out
}

// prepared fills in what the answers hold that only the system may see. What comes from an
// earlier step or is always the same is data, and is left as it is.
func (e *Engine) prepared(p *Plan, s *System, in map[string]any, asked map[string]bool) map[string]any {
	if p.prepare == nil {
		return in
	}
	answers := map[string]any{}
	for k, v := range in {
		if asked[k] {
			answers[k] = v
		}
	}
	filled, err := p.prepare(s.Conn, answers)
	if err != nil {
		s.LeftOut, s.Unsure = note(i18n.F("%s", i18n.V(err.Error()))), true
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
		if asked[k] {
			out[k] = filled[k]
		}
	}
	return out
}

// scopeOf is what a step can work with after the steps in done.
func (p *Plan) scopeOf(done map[string]*System) scope {
	return p.scopeWith(func(key string) *System { return done[key] })
}

// findDetails adds to known what the stage's details take from earlier steps, and judges its
// conditions. It reports whether something waits for a step that has not run yet.
func (e *Engine) findDetails(ctx context.Context, p *Plan, s *System, sc scope, form []contract.TaskInput, known map[string]any, part Part, source func(step string) *System, now time.Time) (later bool, err error) {
	if !p.Version2 {
		return s.found(p, form, known, part, source), nil
	}
	waits := s.judge(e, sc, now)
	if s.LeftOut != nil || s.Blocked != nil {
		return false, nil
	}
	later, err = s.worksOut(ctx, e, sc, form, known, part)
	return later || waits, err
}

// found adds to known what earlier steps found for the stage's details. It reports whether one
// of them has not run yet, and leaves the stage out when nothing was found for a detail it
// needs.
func (s *System) found(p *Plan, form []contract.TaskInput, known map[string]any, part Part, source func(step string) *System) (later bool) {
	for _, g := range s.Given {
		if g.From == nil {
			continue
		}
		in := form[slices.IndexFunc(form, func(in contract.TaskInput) bool { return in.Key == g.Key })]
		src := source(g.From.Step)
		out, state := src.output()
		switch state {
		case StatePending:
			later = true
			continue
		case StateFailed:
			s.Blocked = note(i18n.F("%s could not be read in %s, and a later step needs it.", i18n.M(g.Title), i18n.V(g.Conn)))
			return false
		}
		v, problem := pickFound(out, *g.From, in, part, src.Conn != s.Conn)
		if problem == nil && p.ByCarry {
			if seen, ok := p.copyOf(src, out); !ok {
				problem = note(i18n.F("The task changed since it was planned."))
			} else {
				problem = p.carried(both{out, seen}, g.From.Value, g.From.Take, src.Conn, s)
			}
		}
		if problem != nil {
			s.Blocked = problem
			return false
		}
		if !empty(v) {
			known[g.Key] = v
		} else if in.Required {
			s.LeftOut = note(i18n.F("Nothing came from %s.", i18n.M(g.Title)))
			return false
		}
	}
	for _, g := range s.Given {
		if g.From == nil || empty(known[g.Key]) {
			continue
		}
		out, _ := source(g.From.Step).output()
		if s.Blocked = strayed(form, known, func(key string) string {
			i := slices.IndexFunc(s.Given, func(x Given) bool { return x.Key == key })
			if key == "" || i < 0 || !fromOne(g.From, s.Given[i].From) {
				return ""
			}
			return s.Given[i].From.Value
		}, out, g.Title); s.Blocked != nil {
			return false
		}
	}
	return later
}

// output is what a stage of one action gave, and whether it is there: StateDone, with nothing
// when the stage was left out, StatePending or StateFailed.
func (s *System) output() (any, string) {
	if s.Off || s.LeftOut != nil {
		return nil, StateDone
	}
	if len(s.Steps) == 0 {
		return nil, StateFailed // a value it was given is wrong, so nothing was worked out
	}
	st := s.Steps[0]
	if s.Each != nil && (st.State == StateRead || st.State == StateDone) {
		outs := []any{}
		for _, it := range st.Items {
			outs = append(outs, it.Out)
		}
		return outs, StateDone
	}
	switch st.State {
	case StateRead, StateDone:
		if len(st.Items) > 0 {
			return st.Items[0].Out, StateDone
		}
		return nil, StateDone
	case StateFailed:
		return nil, StateFailed
	case StateSkipped, StateCancelled, StateStopped, StateUndone:
		return nil, StateDone
	}
	return nil, StatePending
}

// pickFound is the value at the place f names in what a step gave, as the detail in takes it.
func pickFound(out any, f contract.OwnFrom, in contract.TaskInput, part Part, elsewhere bool) (any, *i18n.Msg) {
	var all []any
	for _, v := range valuesAt(out, strings.Split(f.Value, ".")) {
		if empty(v) {
			continue
		}
		if elsewhere && in.Type == index.KindPerson && !strings.Contains(plainText(v), "@") {
			return nil, note(i18n.F("%s is not an email address, and only an address names a person in another system.", i18n.V(plainText(v))))
		}
		if v = as(v, in, part); !slices.Contains(all, v) {
			all = append(all, v)
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	if f.Take != contract.TakeAll {
		if in.Many || in.Type == "list" {
			return all[:1], nil
		}
		return all[0], nil
	}
	if len(all) > contract.MaxStepItems {
		return nil, note(i18n.F("An earlier step found more than %s values for %s.", i18n.V(strconv.Itoa(contract.MaxStepItems)), i18n.M(in.Label)))
	}
	return all, nil
}

// valuesAt are the plain values at the path in v. Lists are gone through item by item.
func valuesAt(v any, path []string) []any {
	switch x := v.(type) {
	case []any:
		var out []any
		for _, y := range x {
			out = append(out, valuesAt(y, path)...)
		}
		return out
	case map[string]any:
		if len(path) == 0 {
			return nil
		}
		return valuesAt(x[path[0]], path[1:])
	}
	if len(path) > 0 || v == nil {
		return nil
	}
	return []any{v}
}

// as is a plain value the way the form of the detail gives it: text, unless the detail takes
// numbers or yes and no.
func as(v any, in contract.TaskInput, part Part) any {
	switch {
	case in.Type == "number" || in.Type == "yes_no":
		return v
	case in.Type == "list":
		if len(part.Task.Steps) > 0 {
			if of, _ := actionOf(part).InputProperty(in.Key)["items"].(map[string]any); hasType(of, "integer") || hasType(of, "number") {
				return v
			}
		}
	}
	return plainText(v)
}

func plainText(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// fillLater binds a stage whose details come from steps that have run by now. When it cannot,
// the stage is left out, or fails.
func (e *Engine) fillLater(ctx context.Context, r *Run, s *System) *i18n.Msg {
	d, part, ok := e.stageAgain(ctx, r, s)
	if !ok {
		return note(i18n.F("The task changed since it was planned."))
	}
	known := make(map[string]any, len(s.Known))
	for k, v := range s.Known {
		known[k] = v
	}
	if _, err := e.findDetails(ctx, r.Plan, s, r.scope(), d.Inputs, known, part, r.Plan.source, e.cfg.Now()); err != nil {
		return note(i18n.V(err.Error()))
	}
	var rows []both
	if s.Each != nil && s.LeftOut == nil && s.Blocked == nil {
		rows, _ = s.rows(r.Plan, e.cfg.Now(), r.Plan.source)
	}
	switch {
	case s.Blocked != nil:
		why := s.Blocked
		s.Blocked = nil
		return why
	case s.LeftOut != nil:
		return nil
	}
	checked, left, err := check(ownForm(s.itemForm(d.Inputs, false), s.Given), known, e.cfg.Now())
	if err != nil {
		return problemOf(err)
	}
	// The person's choices are in the planned steps, not in the task as it is now.
	part.Task = s.Spec
	if err := e.fillAll(r.Plan, s, d, part, checked, left, rows, e.searcher(ctx)); err != nil {
		return problemOf(err)
	}
	if why := s.Blocked; why != nil {
		s.Blocked = nil
		return why
	}
	s.Later, s.Known = false, nil
	return nil
}

// source is the stage with the key: the one system of a step that runs a single action.
func (p *Plan) source(step string) *System {
	if i := slices.IndexFunc(p.Systems, func(x *System) bool { return x.Stage == step }); i >= 0 {
		return p.Systems[i]
	}
	if p.in != nil {
		if s := p.in.outer.step(step); s != nil {
			return s
		}
	}
	return &System{}
}

// scope is what a step of the run can work with.
func (r *Run) scope() scope { return r.Plan.scope() }

// scope is what a step after all those of the plan can work with.
func (p *Plan) scope() scope {
	return p.scopeWith(func(key string) *System {
		if i := slices.IndexFunc(p.Systems, func(x *System) bool { return x.Stage == key }); i >= 0 {
			return p.Systems[i]
		}
		return nil
	})
}

// action0 is what the module says about the one action the stage runs, or nil.
func (s *System) action0() *contract.Action {
	if len(s.Spec.Steps) == 0 || s.conn.C == nil {
		return nil
	}
	return s.action(s.Spec.Steps[0].Action)
}

// stageAgain finds the task or action of a planned stage, and reports whether its steps are
// still those that were planned.
func (e *Engine) stageAgain(ctx context.Context, r *Run, s *System) (Def, Part, bool) {
	all, err := e.conns(ctx)
	if err != nil {
		return Def{}, Part{}, false
	}
	var conns []Conn
	for _, c := range all {
		if slices.ContainsFunc(r.Plan.Systems, func(x *System) bool { return x.Stage == s.Stage && x.Conn == c.Name }) {
			conns = append(conns, c)
		}
	}
	d, err := e.find(ctx, s.StageOf, conns)
	if err != nil {
		return d, Part{}, false
	}
	for _, p := range d.Parts {
		if p.Conn.Name == s.Conn {
			gone := slices.ContainsFunc(s.Given, func(g Given) bool {
				return !slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Key == g.Key })
			})
			return d, p, !gone && sameSteps(p.Task.Steps, s.Spec.Steps)
		}
	}
	return d, Part{}, false
}

// sameSteps says two lists of steps are the same but for which are on.
func sameSteps(a, b []contract.Step) bool {
	plain := func(steps []contract.Step) string {
		steps = slices.Clone(steps)
		for i := range steps {
			steps[i].Optional, steps[i].Off = false, false
		}
		raw, _ := json.Marshal(steps)
		return string(raw)
	}
	return plain(a) == plain(b)
}

// runLater gets a stage ready to run, and reports whether it can: when it cannot, its steps are
// over, and failed says so.
func (e *Engine) runLater(ctx context.Context, r *Run, s *System) (ready, failed bool) {
	why := e.fillLater(ctx, r, s)
	if why == nil && s.LeftOut == nil {
		return true, false
	}
	for _, st := range s.Steps {
		e.skip(st)
	}
	if why != nil {
		if i := slices.IndexFunc(s.Steps, func(st *Step) bool { return st.On }); i >= 0 {
			st, now := s.Steps[i], e.cfg.Now()
			st.State = StateFailed
			st.Items = []*Item{{ID: st.ID, State: StateFailed, Note: why, Started: now, Ended: now}}
		}
	}
	s.Next, s.Later, s.Known = len(s.Steps), false, nil
	return false, why != nil
}
