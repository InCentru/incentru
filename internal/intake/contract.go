// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package intake applies a workflow's input contract to run inputs the control plane cannot read
// (contracts/run-inputs.md). It is a port of the control plane's Python, so a
// sealed run starts with exactly the inputs a clear one would:
//
//   - Prepare is engine/inputs.py prepare_inputs;
//   - Resolve is services/modules.py _resolve_inputs;
//   - MapPayload is services/webhooks.py map_payload;
//   - ApplyColumnMap and ShapeRows are services/bulk_runs.py apply_column_map and shape_rows;
//   - SearchPairs is services/run_search.py index_values.
//
// The package does no I/O and never logs. Its errors name declared inputs, types and row numbers,
// and the keys a caller sent, never a value.
package intake

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/InCentru/incentru/internal/fingerprint"
	"github.com/InCentru/incentru/internal/values"
)

// Error is a failure of the input contract. Its message is the control plane's own text.
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func fail(format string, args ...any) error { return &Error{msg: fmt.Sprintf(format, args...)} }

// declared is Python's _declared: the entries of a definition's `inputs` that are objects with a
// string name, in order.
func declared(inputs []any) []map[string]any {
	var out []map[string]any
	for _, raw := range inputs {
		if spec, ok := raw.(map[string]any); ok {
			if _, ok := spec["name"].(string); ok {
				out = append(out, spec)
			}
		}
	}
	return out
}

func names(decl []map[string]any) []string {
	out := make([]string, 0, len(decl))
	for _, spec := range decl {
		out = append(out, spec["name"].(string))
	}
	return out
}

func inputType(spec map[string]any) string {
	t, ok := spec["type"]
	if !ok {
		return "string"
	}
	return values.Str(t)
}

// truthy is Python's bool() of a decoded JSON value.
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case int64:
		return t != 0
	case float64:
		return t != 0
	case string:
		return t != ""
	case []any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	}
	return true
}

func blank(v any) bool {
	if v == nil {
		return true
	}
	s, ok := v.(string)
	return ok && values.Strip(s) == ""
}

// absent is Python's _absent: None always; a blank string for every non-string type and for a
// required string.
func absent(v any, typ string, required bool) bool {
	if v == nil {
		return true
	}
	_, isStr := v.(string)
	return isStr && blank(v) && (typ != "string" || required)
}

// inputName is engine/inputs.INPUT_NAME: the keys an unknown-input message may name. Any other
// key may be a value put in the wrong place, so it is only counted.
var inputName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// unknownKeys is engine/inputs.unknown_keys: the unknown keys that are valid input names, sorted
// and quoted, then "<n> other key(s)" for the rest.
func unknownKeys(keys []string) string {
	var named []string
	others := 0
	for _, k := range keys {
		if len(k) <= 128 && inputName.MatchString(k) {
			named = append(named, k)
		} else {
			others++
		}
	}
	sort.Strings(named)
	parts := []string{}
	if len(named) > 0 {
		parts = append(parts, quoted(named))
	}
	if others > 0 {
		parts = append(parts, fmt.Sprintf("%d other key(s)", others))
	}
	return strings.Join(parts, ", ")
}

func quoted(keys []string) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = values.Repr(k)
	}
	return strings.Join(parts, ", ")
}

// whole is Python's int() of a float that is_integer, where it fits in an int64; a larger one
// stays a float (Python's would be a big int, which JSON here cannot carry).
func whole(f float64) any {
	if f >= -(1<<63) && f < 1<<63 {
		return int64(f)
	}
	return f
}

// coerce is Python's _coerce.
func coerce(name string, v any, typ string) (any, error) {
	bad := func() error {
		article := "a"
		if strings.ContainsRune("aeiou", rune(typ[0])) {
			article = "an"
		}
		return fail("input %s must be %s %s", values.Repr(name), article, typ)
	}
	switch typ {
	case "string":
		switch t := v.(type) {
		case string:
			return t, nil
		case int64, float64:
			return values.Str(t), nil
		}
		return nil, bad()
	case "integer":
		switch t := v.(type) {
		case int64:
			return t, nil
		case float64:
			if !math.IsInf(t, 0) && !math.IsNaN(t) && t == math.Trunc(t) {
				return whole(t), nil
			}
		case string:
			if n, ok := values.PyInt(t); ok {
				return int64(n), nil
			}
		}
		return nil, bad()
	case "number":
		switch t := v.(type) {
		case int64:
			return t, nil
		case float64:
			if math.IsInf(t, 0) || math.IsNaN(t) {
				return nil, bad()
			}
			return t, nil
		case string:
			f, ok := values.PyFloat(values.Strip(t))
			if !ok || math.IsInf(f, 0) || math.IsNaN(f) {
				return nil, bad()
			}
			if f == math.Trunc(f) && !strings.Contains(t, ".") {
				return whole(f), nil
			}
			return f, nil
		}
		return nil, bad()
	case "boolean":
		switch t := v.(type) {
		case bool:
			return t, nil
		case string:
			switch strings.ToLower(values.Strip(t)) {
			case "true", "1", "yes", "on":
				return true, nil
			case "false", "0", "no", "off":
				return false, nil
			}
		}
		return nil, bad()
	case "object":
		if _, ok := v.(map[string]any); ok {
			return v, nil
		}
		return nil, bad()
	case "array":
		if _, ok := v.([]any); ok {
			return v, nil
		}
		return nil, bad()
	}
	return nil, fail("input %s has an unknown type %s", values.Repr(name), values.Repr(typ))
}

// Prepare is Python's prepare_inputs: the inputs a run of a workflow declaring `inputs` starts
// with. A key the workflow does not declare fails, except those in passthrough; an absent value
// takes its declared default; a required input with neither fails; every value is checked, and
// where unambiguous converted, against its declared type.
func Prepare(inputs []any, given map[string]any, passthrough ...string) (map[string]any, error) {
	decl := declared(inputs)
	known := map[string]bool{}
	for _, n := range names(decl) {
		known[n] = true
	}
	pass := map[string]bool{}
	for _, p := range passthrough {
		pass[p] = true
	}
	var unknown []string
	for k := range given {
		if !known[k] && !pass[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		declares := "no inputs"
		if len(known) > 0 {
			all := make([]string, 0, len(known))
			for n := range known {
				all = append(all, n)
			}
			sort.Strings(all)
			declares = quoted(all)
		}
		return nil, fail("unknown input(s) %s; this workflow declares %s", unknownKeys(unknown), declares)
	}
	out := map[string]any{}
	for k, v := range given {
		if pass[k] && !known[k] {
			out[k] = v
		}
	}
	for _, spec := range decl {
		name, typ := spec["name"].(string), inputType(spec)
		required := truthy(spec["required"])
		value := given[name]
		if absent(value, typ, required) {
			if def := spec["default"]; def != nil {
				v, err := coerce(name, def, typ)
				if err != nil {
					return nil, err
				}
				out[name] = v
			} else if required {
				return nil, fail("missing required input %s", values.Repr(name))
			}
			continue
		}
		v, err := coerce(name, value, typ)
		if err != nil {
			return nil, err
		}
		out[name] = v
	}
	return out, nil
}

// Resolve is Python's _resolve_inputs: a module submission merged with its presets, before
// Prepare. Keys starting with `$` are dropped; any other undeclared key fails. A locked input
// takes its preset and ignores the submission; any other takes the submission, else its preset.
// A blank value (null or whitespace) counts as not given.
func Resolve(inputs []any, presets, submitted map[string]any, locked map[string]bool) (map[string]any, error) {
	decl := names(declared(inputs))
	known := map[string]bool{}
	for _, n := range decl {
		known[n] = true
	}
	var unknown []string
	for k := range submitted {
		if !strings.HasPrefix(k, "$") && !known[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		return nil, fail("unknown input(s): %s", unknownKeys(unknown))
	}
	out := map[string]any{}
	for _, name := range decl {
		if v, ok := submitted[name]; ok && !locked[name] && !blank(v) {
			out[name] = v
		} else if p, ok := presets[name]; ok && !blank(p) {
			out[name] = p
		}
	}
	return out, nil
}

// PayloadInput is the input a webhook body is passed under when the trigger has no input map.
const PayloadInput = "payload"

// MapPayload is Python's map_payload: the trigger's input map (input name → dotted path into the
// body) resolved against the body. With no map, or an empty one, the whole body is passed under
// "payload".
func MapPayload(inputMap any, payload any) map[string]any {
	m, ok := inputMap.(map[string]any)
	if !ok || len(m) == 0 {
		return map[string]any{PayloadInput: payload}
	}
	out := map[string]any{}
	for name, raw := range m {
		if path, ok := raw.(string); ok {
			out[name] = dig(payload, relative(payload, path))
		}
	}
	return out
}

// dig is webhooks._dig: a dotted path into objects and arrays (an array index may be negative, as
// in Python), nil on any miss.
func dig(obj any, path string) any {
	cur := obj
	for _, part := range strings.Split(path, ".") {
		switch t := cur.(type) {
		case map[string]any:
			cur = t[part]
		case []any:
			i, ok := values.PyInt(part)
			if !ok {
				return nil
			}
			if i < 0 {
				i += len(t)
			}
			if i < 0 || i >= len(t) {
				return nil
			}
			cur = t[i]
		default:
			return nil
		}
	}
	return cur
}

// relative is webhooks._relative: a leading "payload." or "item." is dropped, unless the body's
// own top level has that key.
func relative(payload any, path string) string {
	head, rest, dot := strings.Cut(path, ".")
	if dot && (head == "payload" || head == "item") {
		if m, ok := payload.(map[string]any); ok {
			if _, has := m[head]; has {
				return path
			}
		}
		return rest
	}
	return path
}

// ShapeRows is Python's shape_rows: undeclared keys are dropped from each row, every fixed key is
// locked (a row's value for it is discarded), and each non-blank fixed value overlays every row.
func ShapeRows(inputs []any, rows []map[string]any, fixed map[string]any) []map[string]any {
	known := map[string]bool{}
	for _, n := range names(declared(inputs)) {
		known[n] = true
	}
	out := make([]map[string]any, len(rows))
	for i, row := range rows {
		shaped := map[string]any{}
		for k, v := range row {
			if _, isFixed := fixed[k]; known[k] && !isFixed {
				shaped[k] = v
			}
		}
		for k, v := range fixed {
			if known[k] && !blank(v) {
				shaped[k] = v
			}
		}
		out[i] = shaped
	}
	return out
}

// MaxSearchPairs is run_search.BATCH_VALUES: the pairs one run indexes at most.
const MaxSearchPairs = 1000

// SearchPairs is Python's index_values: a run's (field, normalised value) pairs to index, from
// its inputs marked `"searchable": true`, each pair once, at most MaxSearchPairs.
func SearchPairs(inputs []any, prepared map[string]any) [][2]string {
	var names []string
	for _, spec := range declared(inputs) {
		if spec["searchable"] == true {
			names = append(names, spec["name"].(string))
		}
	}
	return SearchFieldPairs(names, prepared)
}

// SearchFieldPairs is the run-search pairs of the named values: for each name in order, the
// normalised texts of vals[name] (see searchValue), each (name, text) pair once, at most
// MaxSearchPairs. A missing name gives nothing.
func SearchFieldPairs(names []string, vals map[string]any) [][2]string {
	var pairs [][2]string
	seen := map[[2]string]bool{}
	for _, name := range names {
		for _, v := range searchValue(vals[name]) {
			p := [2]string{name, v}
			if !seen[p] {
				seen[p] = true
				pairs = append(pairs, p)
			}
		}
	}
	if len(pairs) > MaxSearchPairs {
		pairs = pairs[:MaxSearchPairs]
	}
	return pairs
}

// searchValue is Python's search_value: a string is itself, a number its str(), a list each of
// its items that is not itself a list; booleans, objects and nulls give nothing.
func searchValue(v any) []string {
	switch t := v.(type) {
	case []any:
		var out []string
		for _, item := range t {
			if _, nested := item.([]any); nested {
				continue
			}
			for _, s := range searchValue(item) {
				if !contains(out, s) {
					out = append(out, s)
				}
			}
		}
		return out
	case string:
		if s, ok := fingerprint.NormaliseSearch(t); ok {
			return []string{s}
		}
	case int64, float64:
		if s, ok := fingerprint.NormaliseSearch(values.Str(t)); ok {
			return []string{s}
		}
	}
	return nil
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
