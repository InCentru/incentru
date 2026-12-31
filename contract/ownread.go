// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// misplaced finds the first place in an own task's file with a field a task does not have, or with a
// value of another kind than it takes there, and says what belongs there. encoding/json names Go's
// types, and leaves out where an unknown field stands. It is nil when the fault is another one.
func misplaced(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil
	}
	return misplacedIn(v, reflect.TypeFor[OwnTask](), "")
}

// one is what one thing of these lists is called.
var one = map[string]string{"steps": "step", "inputs": "input", "if": "condition", "where": "condition", "stop_if": "rule", "columns": "column", "tables": "table"}

// listShape is a step that works on a list, and listWords what is often put on the step instead.
const listShape = `{"key":"some","list":{"step":"find","list":"users","do":"filter","where":[{"field":"title","is":"is","value":"Sales"}]}}`

var listWords = []string{"do", "where", "filter", "by", "fields"}

func misplacedIn(v any, t reflect.Type, where string) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeFor[OwnField]() {
		if _, ok := v.(string); ok {
			return nil
		}
		t = reflect.TypeFor[fieldPair]()
	}
	wrong := func(needs string) error {
		return fmt.Errorf("%sthis is %s and has to be %s", where, kindOf(v), needs)
	}
	switch t.Kind() {
	case reflect.Struct:
		fields := fieldsOf(t)
		names := make([]string, len(fields))
		for i, f := range fields {
			names[i] = f.name
		}
		m, ok := v.(map[string]any)
		if !ok {
			if t == reflect.TypeFor[OwnList]() {
				return wrong("an object. A step that works on a list is " + listShape)
			}
			if t == reflect.TypeFor[OwnValue]() {
				return wrong(`an object: {"always": the value as it is}, or one with ` + strings.Join(names[1:], ", "))
			}
			return wrong("an object with " + strings.Join(names, ", "))
		}
		for _, k := range ownKeys(m) {
			i := slices.IndexFunc(fields, func(f field) bool { return strings.EqualFold(f.name, k) })
			if i < 0 {
				hint := ""
				if t == reflect.TypeFor[OwnStep]() && slices.Contains(listWords, k) {
					hint = ". A step that works on a list is " + listShape
				}
				return fmt.Errorf("%sunknown field %q: it can have %s%s", where, k, strings.Join(names, ", "), hint)
			}
			if err := misplacedIn(m[k], fields[i].is, within(where, k, m[k])); err != nil {
				return err
			}
		}
	case reflect.Map:
		m, ok := v.(map[string]any)
		if !ok {
			return wrong("an object")
		}
		for _, k := range ownKeys(m) {
			if err := misplacedIn(m[k], t.Elem(), where+k+": "); err != nil {
				return err
			}
		}
	case reflect.Slice:
		list, ok := v.([]any)
		if !ok {
			return wrong("a list")
		}
		for i, x := range list {
			if err := misplacedIn(x, t.Elem(), fmt.Sprintf("%s %d: ", strings.TrimSuffix(where, ": "), i+1)); err != nil {
				return err
			}
		}
	case reflect.String:
		if _, ok := v.(string); !ok {
			return wrong("a text")
		}
	case reflect.Bool:
		if _, ok := v.(bool); !ok {
			return wrong("true or false")
		}
	case reflect.Int:
		if _, ok := v.(json.Number); !ok {
			return wrong("a number")
		}
	}
	return nil
}

// within is where a field stands: "step 2: each: " and then its name.
func within(where, name string, v any) string {
	if _, ok := v.([]any); ok && one[name] != "" {
		name = one[name]
	}
	return where + name + ": "
}

type field struct {
	name string
	is   reflect.Type
}

func fieldsOf(t reflect.Type) []field {
	var out []field
	for i := range t.NumField() {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" && name != "-" && name != "worded" {
			out = append(out, field{name, t.Field(i).Type})
		}
	}
	return out
}

func kindOf(v any) string {
	switch v.(type) {
	case nil:
		return "nothing"
	case string:
		return "a text"
	case bool:
		return "true or false"
	case json.Number:
		return "a number"
	case []any:
		return "a list"
	}
	return "an object"
}
