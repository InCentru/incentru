// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/values"
)

// Output is a value a later step of an own task can take from what an action gives.
type Output struct {
	// Path is where it stands, for contract.OwnFrom.
	Path string
	// Labels name it, from the outside in: "Orders", "Number".
	Labels []string
	// Many says it stands in a list, so there can be several, and List where the outermost list
	// it stands in does.
	Many bool
	List string
	// Number says it is a number, and YesNo that it is yes or no.
	Number, YesNo bool
	// Fact is the key of the action's input that asks for it, when it is a fact.
	Fact string
}

// maxOutputs is the most outputs listed for an action.
const maxOutputs = 100

// Outputs are the plain values the action's output schema names. Without a schema nothing says
// what an action gives, and there are none.
func Outputs(a *contract.Action) []Output {
	if a == nil {
		return nil
	}
	var out []Output
	var walk func(p map[string]any, path, labels []string, list string, many bool)
	walk = func(p map[string]any, path, labels []string, list string, many bool) {
		if items, ok := p["items"].(map[string]any); ok {
			if !many {
				list = strings.Join(path, ".")
			}
			walk(items, path, labels, list, true)
			return
		}
		props, _ := p["properties"].(map[string]any)
		if len(props) == 0 {
			if len(path) > 0 && !hasType(p, "object") && !hasType(p, "array") {
				fact, _ := p[contract.WordFact].(string)
				out = append(out, Output{Path: strings.Join(path, "."), Labels: labels, Many: many, List: list,
					Number: hasType(p, "integer") || hasType(p, "number"), YesNo: hasType(p, "boolean"), Fact: fact})
			}
			return
		}
		if len(path) == 8 {
			return
		}
		for k, v := range props {
			child, _ := v.(map[string]any)
			label, _ := child[contract.WordTitle].(string)
			if label == "" {
				label = preview.Humanize(k)
			}
			walk(child, append(slices.Clone(path), k), append(slices.Clone(labels), label), list, many)
		}
	}
	walk(a.OutputSchema, nil, nil, "", false)
	out = slices.DeleteFunc(out, func(o Output) bool {
		return contract.CheckOwnPath(o.Path) != nil
	})
	place := func(o Output) int {
		if i := slices.Index(a.OutputOrder, o.Path); i >= 0 {
			return i
		}
		return len(a.OutputOrder)
	}
	slices.SortFunc(out, func(a, b Output) int {
		if pa, pb := place(a), place(b); pa != pb {
			return pa - pb
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out[:min(len(out), maxOutputs)]
}

// ActionOf is the action a form of a single action runs, or nil.
func (d Def) ActionOf() *contract.Action {
	if !d.Action || len(d.Parts) == 0 {
		return nil
	}
	return actionOf(d.Parts[0])
}

// asker collects the questions of a task being made. Details that were given the same thing
// share one question.
type asker struct {
	inputs []contract.OwnInput
	given  []string
}

func (a *asker) ask(in contract.TaskInput, value, preset any, conns []string, step string) string {
	if in.Type == index.KindPerson {
		conns = nil // a person is the same in every system
	}
	raw, _ := json.Marshal([]any{in.Type, in.Many, in.Kinds, in.List, optionValues(in.Options), value, conns})
	if i := slices.Index(a.given, string(raw)); i >= 0 && in.Type != "password" {
		a.inputs[i].Required = a.inputs[i].Required || in.Required
		return a.inputs[i].Key
	}
	key := freeKey(in.Key, "q", func(k string) bool {
		return slices.ContainsFunc(a.inputs, func(x contract.OwnInput) bool { return x.Key == k })
	})
	label := in.Label
	if slices.ContainsFunc(a.inputs, func(x contract.OwnInput) bool { return x.Label == label }) {
		label = fmt.Sprintf("%s (%s)", label, step)
	}
	a.inputs = append(a.inputs, contract.OwnInput{Key: key, Label: cutText(label, contract.MaxOwnLabel), Type: in.Type, Required: in.Required, Default: preset})
	a.given = append(a.given, string(raw))
	return key
}

func cutText(s string, most int) string {
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	return string([]rune(s)[:most-1]) + "…"
}

// freeKey makes a key of an own task from name, one taken does not have yet.
func freeKey(name, start string, taken func(string) bool) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	key := strings.Trim(b.String(), "_")
	if key == "" || key[0] < 'a' {
		key = strings.Trim(start+"_"+key, "_")
	}
	key = strings.TrimRight(key[:min(len(key), 28)], "_")
	for n := 1; ; n++ {
		k := key
		if n > 1 {
			k += strconv.Itoa(n)
		}
		if !taken(k) {
			return k
		}
	}
}

// OwnFromRuns makes a task of the runs with the ids, the oldest first: one step for each, which
// runs what the run did. It guesses where each detail comes from: an earlier run's result, a
// question for what is likely to differ next time, or else what it was. The task has the run's
// name when there is one, and is not kept yet.
func (e *Engine) OwnFromRuns(ctx context.Context, ids []string) (contract.OwnTask, error) {
	t := contract.OwnTask{Systems: map[string]contract.OwnSystem{}}
	var runs []*Run
	for _, id := range ids {
		if slices.ContainsFunc(runs, func(r *Run) bool { return r.ID == id }) {
			continue
		}
		r, err := e.Get(id)
		if err != nil {
			return t, err
		}
		runs = append(runs, r)
	}
	if len(runs) == 0 || len(runs) > contract.MaxOwnSteps {
		return t, &ProblemError{i18n.F("Choose between one and %s runs.", i18n.V(strconv.Itoa(contract.MaxOwnSteps)))}
	}
	slices.SortStableFunc(runs, func(a, b *Run) int { return a.Plan.Created.Compare(b.Plan.Created) })
	cs, err := e.conns(ctx)
	if err != nil {
		return t, err
	}
	var asks asker
	var before []madeStep
	for _, r := range runs {
		s, err := e.stepFromRun(ctx, &t, r, cs, &asks, before)
		if err != nil {
			return t, err
		}
		before = append(before, madeStep{s, r})
		t.Steps = append(t.Steps, s)
	}
	t.Inputs = asks.inputs
	if len(runs) == 1 {
		t.Name = cutText(runs[0].Plan.Title, contract.MaxOwnName)
	}
	return t, nil
}

// madeStep is a step made from a run.
type madeStep struct {
	step contract.OwnStep
	run  *Run
}

func (e *Engine) stepFromRun(ctx context.Context, t *contract.OwnTask, r *Run, cs []Conn, asks *asker, before []madeStep) (contract.OwnStep, error) {
	p := r.Plan
	title := i18n.V(p.Title)
	if strings.HasPrefix(p.Task, PrefixOwn) {
		return contract.OwnStep{}, &ProblemError{i18n.F("%s is a task you made: open it to change it.", title)}
	}
	d, err := e.find(ctx, p.Task, cs)
	if err != nil {
		return contract.OwnStep{}, &ProblemError{i18n.F("%s can no longer run here.", title)}
	}
	switch {
	case d.joining():
		return contract.OwnStep{}, &ProblemError{i18n.F("%s cannot be a step: run it on its own.", title)}
	case slices.ContainsFunc(p.Systems, func(s *System) bool { return s.For != nil }):
		return contract.OwnStep{}, &ProblemError{i18n.F("%s ran for several people: run it for one person and save that.", title)}
	}
	_, target, _ := strings.Cut(p.Task, ":")
	s := contract.OwnStep{Input: map[string]contract.OwnValue{}}
	if d.Recipe {
		s.Recipe = target
	} else {
		_, target, _ = strings.Cut(target, ":")
		if d.Action {
			s.Action = target
		} else {
			s.Task = target
		}
	}
	s.Key = freeKey(target, "s", func(k string) bool {
		return slices.ContainsFunc(t.Steps, func(x contract.OwnStep) bool { return x.Key == k })
	})
	s.Choices = choicesOf(p, d)
	some := len(s.Choices) > 0 || slices.ContainsFunc(p.Systems, func(x *System) bool { return x.Off })
	slots := map[string]string{}
	for _, part := range d.Parts {
		on := slices.ContainsFunc(p.Systems, func(x *System) bool { return x.Conn == part.Conn.Name && !x.Off })
		if d.Recipe && (!some || !on) {
			continue
		}
		slot := slotOf(t, part.Conn)
		slots[part.Conn.Name] = slot
		if d.Recipe {
			s.Systems = append(s.Systems, slot)
		} else {
			s.System = slot
		}
	}
	choices := s.Choices
	s.Choices = nil
	for k, on := range choices {
		i := strings.LastIndex(k, "/")
		if s.Choices == nil {
			s.Choices = map[string]bool{}
		}
		s.Choices[slots[k[:i]]+k[i:]] = on
	}
	for _, in := range d.Inputs {
		v := p.Inputs[in.Key]
		if in.Type == "password" {
			if !empty(v) || in.Required {
				s.Input[in.Key] = contract.OwnValue{Ask: asks.ask(in, nil, nil, d.Systems(), d.Title)}
			}
			continue
		}
		if empty(v) || reflect.DeepEqual(v, in.Default) || in.Default == nil && (v == 0.0 || v == false) {
			continue
		}
		if from := foundBefore(sentFor(p, in, v), in, d, cs, before); from != nil {
			s.Input[in.Key] = contract.OwnValue{From: from}
			continue
		}
		switch {
		case in.Type == "period":
			var preset any
			if m, _ := v.(map[string]any); m["key"] != nil {
				preset = m["key"]
			}
			s.Input[in.Key] = contract.OwnValue{Ask: asks.ask(in, v, preset, d.Systems(), d.Title)}
		case contract.IsIndexKind(in.Type), in.Type == "date", in.Type == "datetime":
			s.Input[in.Key] = contract.OwnValue{Ask: asks.ask(in, v, nil, d.Systems(), d.Title)}
		default:
			s.Input[in.Key] = contract.OwnValue{Always: v}
		}
	}
	for _, in := range d.Inputs {
		from := s.Input[in.Key].From
		if from == nil || in.Within == "" {
			continue
		}
		i := slices.IndexFunc(t.Steps, func(x contract.OwnStep) bool { return x.Key == from.Step })
		if !samePlace(s, in, t.Steps[i].Input) {
			s.Input[in.Key] = contract.OwnValue{Ask: asks.ask(in, p.Inputs[in.Key], nil, d.Systems(), d.Title)}
		}
	}
	return s, nil
}

// choicesOf are the optional steps of the task the person turned on or off in the run, by
// "<connection>/<step>". Rights of an administrator are chosen each time.
func choicesOf(p *Plan, d Def) map[string]bool {
	if d.Action {
		return nil
	}
	out := map[string]bool{}
	for _, part := range d.Parts {
		for _, s := range p.Systems {
			if s.Conn != part.Conn.Name || s.Off {
				continue
			}
			for _, st := range s.Steps {
				cs, ok := specOf(part.Task.Steps, st.Key)
				if ok && !cs.Admin && (cs.Optional || cs.Off) && st.On == cs.Off {
					out[part.Conn.Name+"/"+st.Key] = st.On
				}
			}
		}
	}
	return out
}

// Complete fills in what a task written by hand leaves out: a step may name its systems by the
// names of connections, one without a key gets the name of what it runs, and something the task
// asks for is a text, with its key as the label, when the file does not say.
func Complete(t *contract.OwnTask, conns []Conn) {
	systems := map[string]contract.OwnSystem{}
	for k, s := range t.Systems {
		systems[k] = s
	}
	t.Systems = systems
	t.Inputs = slices.Clone(t.Inputs)
	for i, in := range t.Inputs {
		if words := strings.TrimSpace(strings.ReplaceAll(in.Key, "_", " ")); in.Label == "" && words != "" {
			t.Inputs[i].Label = strings.ToUpper(words[:1]) + words[1:]
		}
		if in.Type == "" {
			t.Inputs[i].Type = "text"
		}
	}
	slot := func(name string) string {
		if _, ok := t.Systems[name]; ok {
			return name
		}
		for _, c := range conns {
			if c.Name == name {
				return slotOf(t, c)
			}
		}
		return name
	}
	taken := map[string]bool{}
	t.Walk(func(s contract.OwnStep, _ int) { taken[s.Key] = true })
	t.Tables = slices.Clone(t.Tables)
	for i, tb := range t.Tables {
		taken[tb.Key] = true
		if tb.From != nil && tb.From.System != "" {
			from := *tb.From
			from.System = slot(from.System)
			t.Tables[i].From = &from
		}
	}
	*t, _ = t.EditSteps(func(s *contract.OwnStep) error {
		choices := map[string]bool{}
		for k, on := range s.Choices {
			if j := strings.LastIndex(k, "/"); j > 0 {
				k = slot(k[:j]) + k[j:]
			}
			choices[k] = on
		}
		if len(choices) > 0 {
			s.Choices = choices
		}
		if s.System != "" {
			s.System = slot(s.System)
		}
		s.Systems = slices.Clone(s.Systems)
		for j, name := range s.Systems {
			s.Systems[j] = slot(name)
		}
		if s.Key == "" {
			name := s.Action + s.Task + s.Recipe + s.Every
			switch {
			case s.Watch != nil:
				name = "check"
			case s.AskModel != nil:
				name = "ask"
			case s.List != nil:
				name = s.List.Do
			case s.Each != nil && len(s.Each.Steps) > 0:
				name = "each"
			}
			s.Key = freeKey(name, "s", func(k string) bool { return taken[k] })
			taken[s.Key] = true
		}
		return nil
	})
}

// slotOf is the task's name for the connection, added when it has none.
func slotOf(t *contract.OwnTask, c Conn) string {
	for k, s := range t.Systems {
		if s.ID == c.ID {
			return k
		}
	}
	k := freeKey(c.Name, "s", func(k string) bool { _, ok := t.Systems[k]; return ok })
	t.Systems[k] = contract.OwnSystem{Integration: c.Connector, ID: c.ID, Name: c.Name}
	return k
}

// sentFor is what the run sent for the input: for something picked, the value found for it.
func sentFor(p *Plan, in contract.TaskInput, v any) any {
	if contract.IsIndexKind(in.Type) && len(p.Systems) == 1 {
		if b, ok := p.Systems[0].Bound[in.Key].(map[string]any); ok && b[sendKey] != nil {
			return b[sendKey]
		}
	}
	return v
}

// foundBefore is the place in what an earlier run gave where the value v stands, when it names
// somebody or something there: an id or a login of the same system, or an email address. Anything
// else is the same by chance as often as not.
func foundBefore(v any, in contract.TaskInput, d Def, cs []Conn, before []madeStep) *contract.OwnFrom {
	if !scalar(v) {
		return nil
	}
	want := plainText(v)
	for _, b := range slices.Backward(before) {
		if b.step.Action == "" || len(b.run.Plan.Systems) != 1 {
			continue
		}
		s := b.run.Plan.Systems[0]
		same := slices.Equal(d.Systems(), []string{s.Conn})
		if !same && (!strings.Contains(want, "@") || contract.IsIndexKind(in.Type) && in.Type != index.KindPerson) {
			continue
		}
		i := slices.IndexFunc(cs, func(c Conn) bool { return c.Name == s.Conn && c.Module() != nil })
		if i < 0 || len(s.Steps) == 0 || len(s.Steps[0].Items) == 0 {
			continue
		}
		for _, o := range Outputs(cs[i].Module().Actions[b.step.Action]) {
			last := strings.ToLower(o.Path[strings.LastIndex(o.Path, ".")+1:])
			mail := strings.Contains(last, "mail")
			if !mail && (!same || !strings.HasSuffix(last, "id") && !strings.Contains(last, "login")) {
				continue
			}
			// Only the first one found is what the step takes next time.
			for _, x := range valuesAt(s.Steps[0].Items[0].Out, strings.Split(o.Path, ".")) {
				if empty(x) {
					continue
				}
				if plainText(x) == want {
					return &contract.OwnFrom{Step: b.step.Key, Value: o.Path, Take: contract.TakeFirst}
				}
				break
			}
		}
	}
	return nil
}

// Shared is an own task made ready to give to somebody else.
type Shared struct {
	Task contract.OwnTask
	// Asked are the labels of the details that held something of the person's own and are asked
	// for instead. Reworded says the name, the description or a question named somebody.
	Asked    []string
	Reworded bool
	// Passwords are the names of the messages that may no longer hold a password: whoever gets the file
	// chooses that anew.
	Passwords []string
}

// Share is the own task d without anything about this computer or the people it is about: its
// systems keep only their integration, and what was picked, or holds a detail scan finds, is
// asked for instead. scan returns a text with people's details replaced. The keys are made anew,
// because they may come from names too.
func (d Def) Share(scan func(string) string) (Shared, error) {
	var out Shared
	if d.Own == nil || d.Problem != nil {
		return out, &ProblemError{i18n.F("This task cannot run here, so it cannot be saved to a file: change it first.")}
	}
	own := func(v any) bool { return holdsOwn(v, scan) }
	text := func(s string, most int) string {
		clean := scan(s)
		if clean != s {
			out.Reworded = true
		}
		return cutText(clean, most)
	}
	t := *d.Own
	t.Script, t.LeftOut = nil, nil
	t.ID, t.Name, t.Description = "", text(t.Name, contract.MaxOwnName), text(t.Description, contract.MaxOwnDescription)
	slots, systems := map[string]string{}, map[string]contract.OwnSystem{}
	use := func(keys ...string) {
		for _, k := range keys {
			if k == "" || slots[k] != "" {
				continue
			}
			slot := freeKey(t.Systems[k].Integration, "s", func(k string) bool { _, ok := systems[k]; return ok })
			slots[k], systems[slot] = slot, contract.OwnSystem{Integration: t.Systems[k].Integration}
		}
	}
	for _, tb := range t.Tables {
		if tb.From != nil {
			use(tb.From.System)
		}
	}
	t.Walk(func(st contract.OwnStep, _ int) { use(append([]string{st.System}, st.Systems...)...) })
	t.Systems = systems

	inputs := map[string]string{}
	var asks asker
	for i, in := range t.Inputs {
		in.Lines = ""
		inputs[in.Key] = "q" + strconv.Itoa(i+1)
		if in.Default != nil && (contract.IsIndexKind(in.Type) || own(in.Default)) {
			in.Default = nil
			out.Asked = append(out.Asked, in.Label)
		}
		in.Key, in.Label, in.Help = inputs[in.Key], text(in.Label, contract.MaxOwnLabel), text(in.Help, contract.MaxOwnHelp)
		asks.inputs, asks.given = append(asks.inputs, in), append(asks.given, "")
	}
	steps := map[string]string{}
	t.Walk(func(st contract.OwnStep, _ int) { steps[st.Key] = "s" + strconv.Itoa(len(steps)+1) })
	renamed := func(name, key string) string {
		names := inputs
		if name == values.NameSteps {
			names = steps
		}
		if to := names[key]; to != "" {
			return to
		}
		return key
	}
	messages := map[string]string{}
	for i, k := range slices.Sorted(maps.Keys(t.Messages)) {
		messages[k] = "m" + strconv.Itoa(i+1)
	}
	if t.Messages = nil; len(messages) > 0 {
		t.Messages = map[string]contract.OwnMessage{}
	}
	details := func(def Def, from map[string]contract.OwnValue) (to map[string]contract.OwnValue) {
		for _, in := range def.Inputs {
			v, ok := from[in.Key]
			if !ok {
				continue
			}
			switch {
			case v.Ask != "":
				v = contract.OwnValue{Ask: inputs[v.Ask]}
			case v.From != nil:
				x := *v.From
				x.Step = steps[x.Step]
				v = contract.OwnValue{From: &x}
			case v.Text != "":
				v = contract.OwnValue{Text: values.RenameText(v.Text, renamed)}
			case v.Formula != "":
				v = contract.OwnValue{Formula: values.RenameFormula(v.Formula, renamed)}
			case v.Item != "", v.DaysAgo != nil:
			case contract.IsIndexKind(in.Type) || own(v.Always):
				v = contract.OwnValue{Ask: asks.ask(in, v.Always, nil, def.Systems(), def.Title)}
				out.Asked = append(out.Asked, in.Label)
			}
			if to == nil {
				to = map[string]contract.OwnValue{}
			}
			to[in.Key] = v
		}
		return to
	}
	t.Tables = slices.Clone(t.Tables)
	for i, tb := range t.Tables {
		steps[tb.Key] = "t" + strconv.Itoa(i+1)
		tb.Key, tb.Label, tb.Columns = steps[tb.Key], text(tb.Label, contract.MaxOwnLabel), slices.Clone(tb.Columns)
		for j, c := range tb.Columns {
			if own(c.Name) {
				return out, &ProblemError{i18n.F("A column of %s names somebody, so the task cannot be saved to a file: change it first.", i18n.V(tb.Label))}
			}
			tb.Columns[j].Label = text(c.Label, contract.MaxOwnLabel)
		}
		switch {
		case tb.From == nil:
		case tb.From.Result != nil:
			// The other task is not where this one goes.
			tb.From = nil
			out.Asked = append(out.Asked, tb.Label)
		default:
			from := *tb.From
			if namesSomebody(contract.OwnStep{Input: from.Input}, own) {
				return out, &ProblemError{i18n.F("A text or a formula of %s names somebody, so the task cannot be saved to a file: change it first.", i18n.V(tb.Label))}
			}
			from.System, from.Input = slots[from.System], details(d.Tables[i].Source.Def, from.Input)
			tb.From = &from
		}
		t.Tables[i] = tb
	}
	// share is a step without what is somebody's own. n is its number, or that of the block it is in.
	var share func(st contract.OwnStep, stage Stage, n string) (contract.OwnStep, error)
	share = func(st contract.OwnStep, stage Stage, n string) (contract.OwnStep, error) {
		def, s := stage.Def, st
		s.Lines = ""
		if stage.Block != nil && len(st.Each.Steps) == 0 {
			def = stage.Block[0].Def
		}
		s.Key, s.System, s.Systems = steps[st.Key], slots[st.System], nil
		for _, k := range st.Systems {
			s.Systems = append(s.Systems, slots[k])
		}
		if st.Each != nil {
			// A condition is never left out: the task would change more than its owner chose.
			for _, w := range st.Each.Where {
				if own(w.Value) {
					return s, &ProblemError{i18n.F("A condition in step %s names somebody, so the task cannot be saved to a file: change the condition first.",
						i18n.V(n))}
				}
			}
			each := *st.Each
			each.Step, each.Table = steps[each.Step], steps[each.Table]
			each.Steps = slices.Clone(each.Steps)
			for i, inner := range each.Steps {
				var err error
				if each.Steps[i], err = share(inner, stage.Block[i], n); err != nil {
					return s, err
				}
			}
			s.Each = &each
		}
		if namesSomebody(st, own) {
			return s, &ProblemError{i18n.F("A condition, a text or a formula in step %s names somebody, so the task cannot be saved to a file: change it first.",
				i18n.V(n))}
		}
		s.If = slices.Clone(st.If)
		for j, c := range s.If {
			if c.From != nil {
				from := *c.From
				from.Step = steps[from.Step]
				s.If[j].From = &from
			} else if c.Ask != "" {
				s.If[j].Ask = inputs[c.Ask]
			}
		}
		if st.List != nil {
			list := *st.List
			if list.Step, list.Table = steps[list.Step], steps[list.Table]; list.In != nil {
				in := *list.In
				in.Step, in.Table, list.In = steps[in.Step], steps[in.Table], &in
			}
			for _, side := range []**contract.OwnSide{&list.First, &list.Second} {
				if *side != nil {
					x := **side
					x.Step, x.Table = steps[x.Step], steps[x.Table]
					x.Formula = values.RenameFormula(x.Formula, renamed)
					*side = &x
				}
			}
			s.List = &list
		}
		s.Choices, s.Input = nil, nil
		for k, on := range st.Choices {
			slot, key, _ := strings.Cut(k, "/")
			if s.Choices == nil {
				s.Choices = map[string]bool{}
			}
			s.Choices[slots[slot]+"/"+key] = on
		}
		s.Input = details(def, st.Input)
		if st.AskModel != nil {
			m := *st.AskModel
			var of Def
			for i, l := range m.LookAt {
				of.Inputs = append(of.Inputs, contract.TaskInput{Key: contract.LookKey(i), Label: l.Name})
			}
			looks := details(of, m.Looks())
			m.LookAt = slices.Clone(m.LookAt)
			for i := range m.LookAt {
				m.LookAt[i].Value = looks[contract.LookKey(i)]
			}
			s.AskModel = &m
		}
		if st.Message != nil {
			u := *st.Message
			if u.Use = messages[u.Use]; u.Language != nil {
				v := *u.Language
				if v.Ask != "" {
					v.Ask = inputs[v.Ask]
				}
				if v.From != nil {
					from := *v.From
					from.Step = steps[from.Step]
					v.From = &from
				}
				u.Language = &v
			}
			s.Message = &u
		}
		return s, nil
	}
	for k, m := range d.Own.Messages {
		if m.Passwords {
			out.Passwords = append(out.Passwords, m.Name)
		}
		words := m.Texts
		m.Name, m.Passwords, m.Texts = text(m.Name, contract.MaxOwnName), false, map[string]contract.OwnWords{}
		for lang, w := range words {
			part := func(s string) string {
				return values.RewordText(s, func(s string) string {
					clean := scan(s)
					out.Reworded = out.Reworded || clean != s
					return clean
				}, renamed)
			}
			m.Texts[lang] = contract.OwnWords{Subject: part(w.Subject), Text: part(w.Text), HTML: part(w.HTML)}
		}
		t.Messages[messages[k]] = m
	}
	slices.Sort(out.Passwords)
	t.Steps = slices.Clone(t.Steps)
	for i, st := range t.Steps {
		var err error
		if t.Steps[i], err = share(st, d.Stages[i], strconv.Itoa(i+1)); err != nil {
			return out, err
		}
	}
	if t.Result != nil {
		r := *t.Result
		r.Of, r.Columns = slices.Clone(r.Of), slices.Clone(r.Columns)
		for i, k := range r.Of {
			r.Of[i] = steps[k]
		}
		for i, c := range r.Columns {
			c.Name = text(c.Name, contract.MaxOwnLabel)
			if own(c.Value.Always) || namesSomebody(contract.OwnStep{Input: map[string]contract.OwnValue{"": c.Value}}, own) {
				return out, &ProblemError{i18n.F("The column %s of the result names somebody, so the task cannot be saved to a file: change it first.", i18n.V(c.Name))}
			}
			switch v := &c.Value; {
			case v.Ask != "":
				v.Ask = inputs[v.Ask]
			case v.From != nil:
				x := *v.From
				x.Step = steps[x.Step]
				v.From = &x
			case v.Text != "":
				v.Text = values.RenameText(v.Text, renamed)
			case v.Formula != "":
				v.Formula = values.RenameFormula(v.Formula, renamed)
			}
			r.Columns[i] = c
		}
		t.Result = &r
	}
	t.Inputs = asks.inputs
	t.When = sharedWhens(t.When, text)
	out.Task = t
	return out, contract.CheckOwnTask(t)
}

// namesSomebody says a condition, a text, a formula or a list of the step holds something own finds.
func namesSomebody(s contract.OwnStep, own func(any) bool) bool {
	if slices.ContainsFunc(s.If, func(c contract.OwnCondition) bool { return own(c.Value) }) {
		return true
	}
	if s.List != nil && slices.ContainsFunc(s.List.Where, func(w contract.OwnWhere) bool { return own(w.Value) }) {
		return true
	}
	if s.AskModel != nil && modelNames(*s.AskModel, own) {
		return true
	}
	formula := func(text string) bool {
		f, err := values.ParseFormula(text)
		return err != nil || slices.ContainsFunc(f.Texts, func(t string) bool { return own(t) })
	}
	if s.List != nil && slices.ContainsFunc(s.List.Lists(), func(x contract.OwnSide) bool { return x.Formula != "" && formula(x.Formula) }) {
		return true
	}
	for _, v := range s.Details() {
		if v.Text != "" {
			parts, _ := values.ParseText(v.Text)
			if slices.ContainsFunc(parts, func(p values.TextPart) bool { return p.Path == nil && own(p.Words) }) {
				return true
			}
		}
		if v.Formula != "" && formula(v.Formula) {
			return true
		}
	}
	return false
}

// modelNames says own finds something in the fixed texts of a question to a model.
func modelNames(m contract.OwnModelAsk, own func(any) bool) bool {
	choices := func(list []contract.OwnChoice) bool {
		return slices.ContainsFunc(list, func(c contract.OwnChoice) bool { return own(c.Value) || own(c.Means) })
	}
	return own(m.Question) || choices(m.Choose) ||
		slices.ContainsFunc(m.LookAt, func(l contract.OwnLook) bool { return own(l.Name) }) ||
		slices.ContainsFunc(m.Fields, func(f contract.OwnAnswerField) bool { return own(f.Label) || choices(f.Choose) })
}

// holdsOwn says scan finds something in a text v holds.
func holdsOwn(v any, scan func(string) string) bool {
	switch x := v.(type) {
	case string:
		return scan(x) != x
	case float64:
		return scan(plainText(x)) != plainText(x)
	case []any:
		return slices.ContainsFunc(x, func(y any) bool { return holdsOwn(y, scan) })
	case map[string]any:
		for k, y := range x {
			if scan(k) != k || holdsOwn(y, scan) {
				return true
			}
		}
	}
	return false
}

// sharedWhens are the starts of a task that a file for others keeps: those by the clock that say
// nothing of a system, a person or an address. text is a text without what is somebody's own.
func sharedWhens(whens []contract.OwnWhen, text func(s string, most int) string) []contract.OwnWhen {
	var out []contract.OwnWhen
	for _, w := range whens {
		plain := w.On.Schedule != nil && w.If == "" && len(w.Input) == 0 && len(w.Systems) == 0 && len(w.Asks) == 0
		for _, d := range w.Then {
			plain = plain && d.Tell != nil && len(d.Tell.To) == 0 && len(d.Tell.Via) == 0
		}
		if !plain {
			continue
		}
		w.Key, w.Name, w.Description = "start"+strconv.Itoa(len(out)+1), text(w.Name, contract.MaxOwnName), text(w.Description, contract.MaxOwnDescription)
		out = append(out, w)
	}
	return out
}
