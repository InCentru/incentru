// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// FormsLanguage is the declarative language version a module needs for an action's about and
// expert.
const FormsLanguage = 10

// The words of an input schema's property that are for the form a person fills in. AI tools
// never see them.
const (
	// WordTitle is the input's label, a few words.
	WordTitle = "title"
	// WordHelp is the help under the label; without it, the property's description.
	WordHelp = "x-help"
	// WordOptions names the values of an enum for people: {"value": "Label"}. The enum is the
	// property's, or that of a list's items.
	WordOptions = "x-options"
	// WordKind is the kind of thing the input takes, from IndexKinds, or a list of kinds other
	// than person: the person picks it from the index.
	WordKind = "x-kind"
	// WordField is the value of the picked thing to send: id, email or login or, for anything but
	// a person, title or ref (FieldTitle, FieldRef).
	WordField = "x-field"
	// WordWithin is the key of the input of the same action that holds what the picked thing is
	// inside, such as the repository of an issue. What the index says the thing is within has to
	// be the value sent for that input.
	WordWithin = "x-within"
	// WordList is the label of the index list to pick from, for a module that lists several
	// kinds of things as "other".
	WordList = "x-list"
	// WordMore says whether the input is under "More options", when the usual place is wrong.
	WordMore = "x-more"
	// WordQuery says the text is read as a query, or as a name with a grammar of its own, in one of
	// QueryKinds. A value put into it has to be escaped, so that it stays one value.
	WordQuery = "x-query"
	// WordLong says a text is of several lines, such as the body of an email.
	WordLong = "x-long"
)

// WordFact is a word of an output schema's property: the property is a fact that comes only when
// the action is asked for it, and its value is the key of the input that asks, a list whose enum has
// the property's name. A fact that is null is not known, which is neither yes nor no nor an old
// date. The keys of an output's not_kept are the facts that the system keeps for nobody.
const WordFact = "x-fact"

// FactsNotKept is the field of an action's output whose keys are the facts the system doesn't keep.
const FactsNotKept = "not_kept"

// FactsLanguage is the declarative language version a module needs for WordFact.
const FactsLanguage = 24

// The values of WordQuery: an LDAP filter, a distinguished name and an SQL statement.
const (
	QueryLDAP = "ldap"
	QueryDN   = "dn"
	QuerySQL  = "sql"
)

// QueryKinds are the values WordQuery can have.
var QueryKinds = []string{QueryLDAP, QueryDN, QuerySQL}

func checkQueryWord(p map[string]any) error {
	if v, ok := p[WordQuery]; ok {
		if s, _ := v.(string); !slices.Contains(QueryKinds, s) {
			return fmt.Errorf("%s is one of %s", WordQuery, strings.Join(QueryKinds, ", "))
		}
	}
	for _, in := range InnerProperties(p) {
		if err := checkQueryWord(in.Schema); err != nil {
			return err
		}
	}
	return nil
}

// The values of WordField that need RefLanguage: the thing's title, and its ref in the index.
const (
	FieldTitle = "title"
	FieldRef   = "ref"
)

// ForAI says whether the property keyword is one an AI tool should see.
func ForAI(keyword string) bool {
	return keyword != WordTitle && !strings.HasPrefix(keyword, "x-")
}

// SchemaForAI is a copy of a JSON Schema without the words that are only for the form a person fills
// in (ForAI). They are left out where they are keywords: a property that is itself
// named "title" stays.
func SchemaForAI(schema map[string]any) map[string]any {
	out, _ := forAI(schema).(map[string]any)
	return out
}

func forAI(schema any) any {
	switch x := schema.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			if !ForAI(k) {
				continue
			}
			switch props, isMap := v.(map[string]any); {
			case isMap && (k == "properties" || k == "$defs" || k == "patternProperties"):
				named := make(map[string]any, len(props))
				for name, p := range props {
					named[name] = forAI(p)
				}
				out[k] = named
			case k == "default" || k == "enum" || k == "const" || k == "examples":
				out[k] = v // values, not schemas
			default:
				out[k] = forAI(v)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = forAI(v)
		}
		return out
	}
	return schema
}

// InputProperty is the property key of the action's input schema, or nil.
func (a *Action) InputProperty(key string) map[string]any {
	props, _ := a.InputSchema["properties"].(map[string]any)
	p, _ := props[key].(map[string]any)
	return p
}

// InputKeys are the keys of the action's inputs in the order the module's file has them; an
// input the order does not know comes last, by key.
func (a *Action) InputKeys() []string {
	props, _ := a.InputSchema["properties"].(map[string]any)
	return inOrder(props, a.InputOrder)
}

func inOrder(props map[string]any, order []string) []string {
	var out []string
	for _, k := range order {
		if _, ok := props[k]; ok && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(props)) {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// PropertyKinds are the index kinds the property takes: its x-kind, one kind or a list.
func PropertyKinds(p map[string]any) []string {
	var out []string
	add := func(v any) {
		if k, ok := v.(string); ok && IsIndexKind(k) && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	switch x := p[WordKind].(type) {
	case string:
		add(x)
	case []any:
		for _, v := range x {
			add(v)
		}
	}
	return out
}

// PropertyHelp is the help a form shows for the property: its x-help, else its description.
func PropertyHelp(p map[string]any) string {
	if h, _ := p[WordHelp].(string); h != "" {
		return h
	}
	d, _ := p["description"].(string)
	return d
}

// PropertyEnum are the values the property chooses from: its enum or, for a list, that of its
// items.
func PropertyEnum(p map[string]any) []any {
	if enum, ok := p["enum"].([]any); ok {
		return enum
	}
	items, _ := p["items"].(map[string]any)
	enum, _ := items["enum"].([]any)
	return enum
}

// PropertyOption is the property's name for one of the values it chooses from, or "". A list can
// have the names beside its items' enum as well.
func PropertyOption(p map[string]any, value string) string {
	names, _ := p[WordOptions].(map[string]any)
	if s, _ := names[value].(string); s != "" {
		return s
	}
	items, _ := p["items"].(map[string]any)
	names, _ = items[WordOptions].(map[string]any)
	s, _ := names[value].(string)
	return s
}

// PropertyTexts are the texts of the action's inputs that were written for people, in the form's
// order: titles, x-help and the names of x-options, each input's own before those of the
// properties inside it.
func (a *Action) PropertyTexts() []string {
	var out []string
	for _, k := range a.InputKeys() {
		out = append(out, propertyTexts(a.InputProperty(k))...)
	}
	return out
}

func propertyTexts(p map[string]any) []string {
	var out []string
	for _, w := range []string{WordTitle, WordHelp} {
		if s, _ := p[w].(string); s != "" {
			out = append(out, s)
		}
	}
	names, _ := p[WordOptions].(map[string]any)
	for _, v := range slices.Sorted(maps.Keys(names)) {
		if s, _ := names[v].(string); s != "" {
			out = append(out, s)
		}
	}
	for _, in := range InnerProperties(p) {
		out = append(out, propertyTexts(in.Schema)...)
	}
	return out
}

// InnerProperty is a schema inside a property. Path says where, as "items.properties.note".
type InnerProperty struct {
	Path   string
	Schema map[string]any
}

// InnerProperties are the schemas directly inside the property: those of a list's items and of an
// object's properties, by key.
func InnerProperties(p map[string]any) []InnerProperty {
	var out []InnerProperty
	if items, ok := p["items"].(map[string]any); ok {
		out = append(out, InnerProperty{"items", items})
	}
	props, _ := p["properties"].(map[string]any)
	for _, k := range slices.Sorted(maps.Keys(props)) {
		if in, ok := props[k].(map[string]any); ok {
			out = append(out, InnerProperty{"properties." + k, in})
		}
	}
	return out
}

// refField is the first x-field, of the property or of one inside it, that needs RefLanguage, or
// "".
func refField(p map[string]any) string {
	if f, _ := p[WordField].(string); f == FieldTitle || f == FieldRef {
		return f
	}
	for _, in := range InnerProperties(p) {
		if f := refField(in.Schema); f != "" {
			return f
		}
	}
	return ""
}

// hasWord says the property, or one inside it, has the word.
func hasWord(p map[string]any, word string) bool {
	if _, ok := p[word]; ok {
		return true
	}
	return slices.ContainsFunc(InnerProperties(p), func(in InnerProperty) bool { return hasWord(in.Schema, word) })
}

// readOrders fills in the order in which the module's file writes each action's inputs and the
// fields of its output, which decoding into maps loses.
func (m *Module) readOrders(raw []byte) {
	var file struct {
		Actions map[string]struct {
			Input  json.RawMessage `json:"input_schema"`
			Output json.RawMessage `json:"output_schema"`
		} `json:"actions"`
	}
	if json.Unmarshal(raw, &file) != nil {
		return
	}
	for key, a := range m.Actions {
		if a == nil {
			continue
		}
		f := file.Actions[key]
		for _, p := range propertyPaths(f.Input) {
			if !strings.Contains(p, ".") {
				a.InputOrder = append(a.InputOrder, p)
			}
		}
		a.OutputOrder = propertyPaths(f.Output)
	}
}

// propertyPaths are the properties a JSON Schema describes, in the order it writes them, those
// of an object or of a list's items after the property that holds them, as "orders.id".
func propertyPaths(schema json.RawMessage) []string {
	var node struct {
		Properties json.RawMessage `json:"properties"`
		Items      json.RawMessage `json:"items"`
	}
	if len(schema) == 0 || json.Unmarshal(schema, &node) != nil {
		return nil
	}
	out := propertyPaths(node.Items)
	dec := json.NewDecoder(bytes.NewReader(node.Properties))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return out
	}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		var v json.RawMessage
		if err != nil || !ok || dec.Decode(&v) != nil {
			return out
		}
		out = append(out, key)
		for _, p := range propertyPaths(v) {
			out = append(out, key+"."+p)
		}
	}
	return out
}

// OnlyForWatch says the action exists only for a watch to read: its key starts with "watch_"
// and a watch reads it. No person or list of actions needs it.
func (m *Module) OnlyForWatch(action string) bool {
	return strings.HasPrefix(action, "watch_") && slices.ContainsFunc(m.Watches, func(w Watch) bool {
		return w.Read != nil && w.Read.Action == action
	})
}

// List is the entry of the module's index with the label, or nil.
func (x *Index) List(label string) *IndexKind {
	if x == nil {
		return nil
	}
	for i := range x.Kinds {
		if x.Kinds[i].Label == label {
			return &x.Kinds[i]
		}
	}
	return nil
}
