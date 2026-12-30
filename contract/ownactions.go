// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// OwnPrefix starts the key an action the user added beside a module goes by. No module's own
// action has a key that starts with it, so an added action never takes the place of the module's.
const OwnPrefix = "own_"

// WithActions is m with the actions extra beside its own, each marked Own. The module's own
// actions, its text (Raw) and its code stay as they are, and m is not changed. A module's classes
// hold for all its actions, so an added action can make a field stricter and never says that one
// identifies nobody: its organisational classes are left out.
func (m *Module) WithActions(extra map[string]*Action) *Module {
	out := *m
	out.official = m.Official()
	out.Actions = maps.Clone(out.official.Actions)
	if out.Actions == nil {
		out.Actions = map[string]*Action{}
	}
	for key, a := range extra {
		added := *a
		added.Own = true
		added.Classes = maps.Clone(a.Classes)
		maps.DeleteFunc(added.Classes, func(_, class string) bool { return class == ClassOrganisational })
		out.Actions[key] = &added
	}
	return &out
}

// Official is the module without the actions the user added beside it.
func (m *Module) Official() *Module {
	if m.official != nil {
		return m.official
	}
	return m
}

// ParseAction decodes one action, written as an entry of a module's actions. Like Parse it refuses
// unknown keys, unknown class names and values the language does not have. What the action names in
// its module, such as the action that undoes it, is checked with CheckActions.
func ParseAction(raw []byte) (*Action, error) {
	var a *Action
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("there is more after the action's JSON object")
	}
	if a == nil {
		return nil, errors.New("the action is empty")
	}
	for field, class := range a.Classes {
		if !slices.Contains(Classes, class) {
			return nil, fmt.Errorf("field %q: unknown class %q: one of %s", field, class, strings.Join(Classes, ", "))
		}
	}
	file, err := json.Marshal(map[string]any{"actions": map[string]json.RawMessage{"a": raw}})
	if err != nil {
		return nil, err
	}
	(&Module{Actions: map[string]*Action{"a": a}}).readOrders(file)
	return a, nil
}

// CheckActions refuses actions the language cannot have, and ones that name an action the module
// does not have, as Parse does for a module's file.
func (m *Module) CheckActions() error { return m.checkLanguage() }
