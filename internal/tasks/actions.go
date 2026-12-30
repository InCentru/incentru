// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/preview"
)

// shownAtOnce is how many inputs a form shows before "More options", unless more are required.
const shownAtOnce = 4

// ActionInfo is one action a person can run on a system, for a list of them.
type ActionInfo struct {
	// ID is the action's task id, "action:<connection>:<action>".
	ID   string
	Key  string
	Conn Conn
	// Title and Description are the module's own words.
	Title       string
	Description string
	About       About
	Changes     bool
	// Expert says the action asks for something only a specialist knows.
	Expert bool
	// AlwaysApprove says each of its changes waits for the person's approval.
	AlwaysApprove bool
	// Own says the user added it; incentru has not checked it.
	Own bool
	// Blocked says the owner's locks let nothing change on this machine.
	Blocked bool
	// Picks are the inputs that take a person or a thing, in the form's order.
	Picks []Pick
}

// About is what an action is about: a kind of thing, and the module's list of them when it has
// one. Both are empty when nothing says.
type About struct {
	Kind string
	// Label is the label of the module's index list, or "".
	Label string
}

// Pick is an input that takes a person or a thing of one of the kinds, from the module's index
// list with the label List when it is set.
type Pick struct {
	Key   string
	Kinds []string
	List  string
}

// Actions lists what a person can do on each connection, or on system when it is not "", in the
// order of the connections and of the actions' titles.
func (e *Engine) Actions(ctx context.Context, system string) ([]ActionInfo, error) {
	cs, err := e.conns(ctx)
	if err != nil {
		return nil, err
	}
	readOnly := e.cfg.ReadOnly != nil && e.cfg.ReadOnly()
	out := []ActionInfo{}
	for _, c := range cs {
		m := c.Module()
		if m == nil || system != "" && c.Name != system {
			continue
		}
		var here []ActionInfo
		for _, x := range c.C.Manifest().Actions {
			a := m.Actions[x.Key]
			if a == nil || m.OnlyForWatch(x.Key) {
				continue
			}
			info := ActionInfo{ID: PrefixAction + c.Name + ":" + x.Key, Key: x.Key, Conn: c, Title: actionTitle(a, x.Key),
				Description: a.Description, About: aboutOf(m, x.Key), Changes: !a.ReadOnly, Expert: a.Expert,
				AlwaysApprove: a.AlwaysApprove, Blocked: readOnly && !a.ReadOnly, Own: a.Own}
			for _, in := range actionInputs(a) {
				if contract.IsIndexKind(in.Type) {
					info.Picks = append(info.Picks, Pick{Key: in.Key, Kinds: in.Kinds, List: in.List})
				}
			}
			here = append(here, info)
		}
		slices.SortStableFunc(here, func(a, b ActionInfo) int { return strings.Compare(a.Title, b.Title) })
		out = append(out, here...)
	}
	return out, nil
}

func actionTitle(a *contract.Action, key string) string {
	if a.Title != "" {
		return a.Title
	}
	return preview.Humanize(key)
}

// aboutOf is what the action is about: what the module says, else the list it reads, else the
// first person or thing it takes, else the list whose things its key names.
func aboutOf(m *contract.Module, key string) About {
	a := m.Actions[key]
	if a == nil {
		return About{}
	}
	if a.About != "" {
		if k := m.Index.List(a.About); k != nil {
			return About{k.Kind, k.Label}
		}
		return aboutKind(m, a.About)
	}
	if m.Index != nil {
		for _, k := range m.Index.Kinds {
			if k.Action == key {
				return About{k.Kind, k.Label}
			}
		}
	}
	for _, in := range a.InputKeys() {
		p := a.InputProperty(in)
		if l, _ := p[contract.WordList].(string); m.Index.List(l) != nil {
			return About{m.Index.List(l).Kind, l}
		}
		if kinds := contract.PropertyKinds(p); len(kinds) > 0 {
			return aboutKind(m, kinds[0])
		}
	}
	if m.Index != nil {
		for _, k := range m.Index.Kinds {
			if namesList(key, k) {
				return About{k.Kind, k.Label}
			}
		}
	}
	return About{}
}

// aboutKind is the module's first list of the kind, or the kind on its own.
func aboutKind(m *contract.Module, kind string) About {
	if m.Index != nil {
		for _, k := range m.Index.Kinds {
			if k.Kind == kind {
				return About{k.Kind, k.Label}
			}
		}
	}
	return About{Kind: kind}
}

// peopleWords are the words of an action's key that name people.
var peopleWords = []string{"user", "account", "person", "people", "employee"}

// namesList says the action's key has the name of the list's things as whole words: one of
// "create_coupon" is a coupon.
func namesList(key string, k contract.IndexKind) bool {
	var words []string
	for _, w := range strings.Split(strings.ToLower(key), "_") {
		words = append(words, singular(w))
	}
	in := "_" + strings.Join(words, "_") + "_"
	names := []string{k.Label, k.Kind}
	switch k.Kind {
	case index.KindPerson:
		names = append(names, peopleWords...)
	case index.KindOther:
		names = names[:1]
	}
	return slices.ContainsFunc(names, func(name string) bool {
		var ws []string
		for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == ' ' || r == '_' || r == '-' }) {
			ws = append(ws, singular(w))
		}
		return len(ws) > 0 && strings.Contains(in, "_"+strings.Join(ws, "_")+"_")
	})
}

// singular is an English word without its plural ending.
func singular(w string) string {
	switch {
	case len(w) < 4 || strings.HasSuffix(w, "ss") || strings.HasSuffix(w, "us"):
		return w
	case strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "sses") || strings.HasSuffix(w, "xes") || strings.HasSuffix(w, "ches"):
		return w[:len(w)-2]
	}
	return strings.TrimSuffix(w, "s")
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
	title := actionTitle(a, key)
	step := contract.Step{Key: "run", Title: title, Action: key}
	t := contract.Task{Key: key, Title: title, Steps: []contract.Step{step}}
	d := Def{ID: PrefixAction + c.Name + ":" + key, Title: title, Description: a.Description, Action: true,
		Inputs: actionInputs(a), Parts: []Part{{Conn: c, Task: t}}}
	return d, nil
}

// actionInputs are the inputs of a form for an action: one per property of its input schema, in
// the schema's order, the required ones first. The label is the property's title, else its key
// in words. The default is the schema's, else the one the action applies when the input is not
// sent.
func actionInputs(a *contract.Action) []contract.TaskInput {
	required := requiredInputs(a.InputSchema)
	var out []contract.TaskInput
	for _, key := range a.InputKeys() {
		p := a.InputProperty(key)
		in := contract.TaskInput{Key: key, Required: slices.Contains(required, key), Help: contract.PropertyHelp(p)}
		if in.Label, _ = p[contract.WordTitle].(string); in.Label == "" {
			in.Label = preview.Humanize(key)
		}
		in.Type = schemaType(key, p)
		in.Plain = p[contract.WordLong] == true
		if contract.IsIndexKind(in.Type) {
			in.Kinds = contract.PropertyKinds(p)
			in.List, _ = p[contract.WordList].(string)
			in.Many = hasType(p, "array")
			in.Field = pickField(p)
			in.Within, _ = p[contract.WordWithin].(string)
		}
		if in.Type == "choice" || in.Type == "list" {
			for _, v := range contract.PropertyEnum(p) {
				s := fmt.Sprint(v)
				if s == "" {
					continue // leaving the choice empty says the same
				}
				label := contract.PropertyOption(p, s)
				if label == "" {
					label = preview.Humanize(s)
				}
				in.Options = append(in.Options, contract.Option{Value: s, Label: label})
			}
		}
		if in.Default = p["default"]; in.Default == nil {
			in.Default = formDefault(in, a.Defaults[key])
		}
		out = append(out, in)
	}
	slices.SortStableFunc(out, func(a, b contract.TaskInput) int {
		switch {
		case a.Required == b.Required:
			return 0
		case a.Required:
			return -1
		}
		return 1
	})
	shown := 0
	for i, in := range out {
		p := a.InputProperty(in.Key)
		more, said := p[contract.WordMore].(bool)
		switch {
		case in.Required:
		case said:
			out[i].More = more
		default:
			out[i].More = shown >= shownAtOnce || aside(in.Key, p)
		}
		if !out[i].More {
			shown++
		}
	}
	return out
}

func requiredInputs(schema map[string]any) []string {
	var out []string
	if r, ok := schema["required"].([]any); ok {
		for _, k := range r {
			if s, ok := k.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// aside says an optional input is one few people need: which part of a list to read, or a value
// written as an object.
func aside(key string, p map[string]any) bool {
	return slices.Contains(limitInputs, key) || slices.Contains(pageInputs, key) || key == "modified_after" || hasType(p, "object")
}

// ofObjects says the property is a list whose items are not plain values, which a person can
// only write as JSON.
func ofObjects(p map[string]any) bool {
	items, ok := p["items"].(map[string]any)
	return ok && !hasType(items, "string") && !hasType(items, "integer") && !hasType(items, "number")
}

// hasType says the property's schema names the type, alone or among others.
func hasType(p map[string]any, typ string) bool {
	switch t := p["type"].(type) {
	case string:
		return t == typ
	case []any:
		return slices.Contains(t, any(typ))
	}
	return false
}

func schemaType(key string, p map[string]any) string {
	if kinds := contract.PropertyKinds(p); len(kinds) > 0 {
		return kinds[0]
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
	case p[contract.WordLong] == true:
		return "long_text"
	case hasType(p, "array") && !ofObjects(p) && !hasType(p, "object"):
		return "list"
	case typ == "object" || hasType(p, "array"):
		return "long_text"
	case format == "date":
		return "date"
	case format == "date-time":
		return "datetime"
	}
	return "text"
}

// byName says whether field is one the system names a thing by rather than its id: its title or
// its ref.
func byName(field string) bool { return field == contract.FieldTitle || field == contract.FieldRef }

// pickField is the value of a picked thing an action input takes: its schema's x-field, else
// email for a person and id for anything else.
func pickField(p map[string]any) string {
	if field, _ := p[contract.WordField].(string); field != "" {
		return field
	}
	if slices.Contains(contract.PropertyKinds(p), index.KindPerson) {
		return "email"
	}
	return "id"
}
