// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"strings"
	"sync"
)

// ModuleFields lists the fields module m says its actions return, by lower-case name: the
// properties of every action's output_schema that hold values, and the fields its privacy
// defaults class or name a placeholder kind for. A property marked writeOnly is a credential and
// one with format email gets email placeholders. It returns nil for a nil module. The caller may
// not change the map.
func ModuleFields(m *Module) map[string]FieldClass {
	if m == nil {
		return nil
	}
	if v, ok := moduleFields.Load(m.Key); ok {
		if cached := v.(cachedFields); cached.module == m {
			return cached.fields
		}
	}
	out := moduleFieldsOf(m)
	moduleFields.Store(m.Key, cachedFields{module: m, fields: out})
	return out
}

type cachedFields struct {
	module *Module
	fields map[string]FieldClass
}

// Keep one copy per integration. A running node reloads installed modules to
// report changes, and each load gives the same integration a new pointer.
var moduleFields sync.Map

func moduleFieldsOf(m *Module) map[string]FieldClass {
	out := map[string]FieldClass{}
	var walk func(s map[string]any, depth int)
	walk = func(s map[string]any, depth int) {
		if depth > 32 {
			return
		}
		if props, ok := s["properties"].(map[string]any); ok {
			for name, sub := range props {
				sm, _ := sub.(map[string]any)
				if !container(sm) {
					key := strings.ToLower(name)
					fc := out[key]
					if fc.Type == "" {
						fc.Type, _ = sm["type"].(string)
					}
					if fc.Description == "" {
						fc.Description, _ = sm["description"].(string)
					}
					switch {
					case sm["writeOnly"] == true:
						fc.Class, fc.Why = "credential", "the module's output schema marks it writeOnly"
					case sm["format"] == "email" && fc.Kind == "":
						fc.Kind = "email"
					}
					out[key] = fc
				}
				if sm != nil {
					walk(sm, depth+1)
				}
			}
		}
		for _, key := range []string{"items", "additionalProperties"} {
			if sm, ok := s[key].(map[string]any); ok {
				walk(sm, depth+1)
			}
		}
		for _, key := range []string{"anyOf", "oneOf", "allOf"} {
			if list, ok := s[key].([]any); ok {
				for _, x := range list {
					if sm, ok := x.(map[string]any); ok {
						walk(sm, depth+1)
					}
				}
			}
		}
	}
	for _, a := range m.Actions {
		if a != nil && a.OutputSchema != nil {
			walk(a.OutputSchema, 0)
		}
	}
	for f := range m.FieldClasses() {
		if _, ok := out[f]; !ok {
			out[f] = FieldClass{}
		}
	}
	for f := range m.Privacy.Kinds {
		if _, ok := out[strings.ToLower(f)]; !ok {
			out[strings.ToLower(f)] = FieldClass{}
		}
	}
	return out
}
