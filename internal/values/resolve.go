// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"regexp"
	"strconv"
	"strings"
)

// Scope is what references resolve against: the run's inputs, its variables and the records of
// the steps that succeeded, each `{"output": <value>}` under its node id.
type Scope struct {
	Inputs map[string]any
	Vars   map[string]any
	Steps  map[string]any
	// Loop is set inside a for_each body.
	Loop *Loop
}

// Loop is one for_each iteration.
type Loop struct {
	Item  any
	Index int64
}

// WithLoop is the scope of one for_each iteration: `item` and `index` become run variables, and
// bare names in expressions and templates.
func (s *Scope) WithLoop(item any, index int64) *Scope {
	vars := make(map[string]any, len(s.Vars)+2)
	for k, v := range s.Vars {
		vars[k] = v
	}
	vars["item"] = item
	vars["index"] = index
	return &Scope{Inputs: s.Inputs, Steps: s.Steps, Vars: vars, Loop: &Loop{Item: item, Index: index}}
}

// namespace is what expressions and templates see. It never holds secrets.
func (s *Scope) namespace() map[string]any {
	ns := map[string]any{
		"input": orEmpty(s.Inputs),
		"steps": orEmpty(s.Steps),
		"vars":  orEmpty(s.Vars),
	}
	if s.Loop != nil {
		ns["item"] = s.Loop.Item
		ns["index"] = s.Loop.Index
	}
	return ns
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// SecretPart is one piece of a secret slot: literal text, a secret the agent holds by name, or a
// value sealed for the agent's org.
type SecretPart struct {
	Kind  string // text, secret_name or sealed
	Value string
}

// SecretSlot puts the concatenation of its parts, as a string, at a JSON pointer into the
// resolved value, which holds null there.
type SecretSlot struct {
	Pointer string
	Parts   []SecretPart
}

const (
	maxRefDepth    = 64
	maxConfigDepth = 32
)

// Resolve resolves one parsed reference. A secret anywhere in it is an error.
func Resolve(r *Ref, s *Scope) (any, error) {
	return resolveRef(r, s, 0)
}

// ResolveValue resolves a raw value: a reference, or an object, list or scalar holding them.
// Secrets are refused.
func ResolveValue(raw any, s *Scope) (any, error) {
	v, _, err := resolveWalk(raw, s, false)
	return v, err
}

// ResolveForAgent resolves a raw value for the agent itself: data is resolved, and each secret
// becomes a slot, with null in its place.
//
// Resolution is a single pass. A resolved value is never walked again, so data read from a
// target can never become a reference or make the agent resolve a secret, whatever it contains.
func ResolveForAgent(raw any, s *Scope) (any, []SecretSlot, error) {
	return resolveWalk(raw, s, true)
}

func resolveWalk(raw any, s *Scope, allowSecrets bool) (any, []SecretSlot, error) {
	var slots []SecretSlot
	v, err := walk(raw, s, "", &slots, allowSecrets, 0)
	if err != nil {
		return nil, nil, err
	}
	return v, slots, nil
}

func walk(v any, s *Scope, pointer string, slots *[]SecretSlot, allowSecrets bool, depth int) (any, error) {
	if depth > maxConfigDepth {
		return nil, errorf("config nesting exceeds the %d-level limit", maxConfigDepth)
	}
	switch t := v.(type) {
	case map[string]any:
		if IsRef(t) {
			r, err := ParseRef(t)
			if err != nil {
				return nil, err
			}
			if r.containsSecret() {
				if !allowSecrets {
					return nil, errorf("a secret cannot be used here")
				}
				parts, err := secretParts(r, s)
				if err != nil {
					return nil, err
				}
				*slots = append(*slots, SecretSlot{Pointer: pointer, Parts: parts})
				return nil, nil
			}
			return resolveRef(r, s, 0)
		}
		out := make(map[string]any, len(t))
		for _, k := range sortedKeys(t) {
			x, err := walk(t[k], s, pointer+"/"+escapePointer(k), slots, allowSecrets, depth+1)
			if err != nil {
				return nil, err
			}
			out[k] = x
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			y, err := walk(x, s, pointer+"/"+strconv.Itoa(i), slots, allowSecrets, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = y
		}
		return out, nil
	}
	return v, nil
}

func secretParts(r *Ref, s *Scope) ([]SecretPart, error) {
	switch r.Kind {
	case "secret":
		return []SecretPart{{Kind: "secret_name", Value: r.Name}}, nil
	case "secret_ref":
		opaque, err := resolveRef(r.Source, s, 1)
		if err != nil {
			return nil, err
		}
		str, ok := opaque.(string)
		if !ok || str == "" {
			return nil, errorf("a secret_ref source must be the encrypted value a step produced")
		}
		return []SecretPart{{Kind: "sealed", Value: str}}, nil
	case "concat":
		if len(r.Transform) > 0 {
			return nil, errorf("a value that includes a secret cannot be transformed")
		}
		var parts []SecretPart
		for _, p := range r.Parts {
			if p.containsSecret() {
				sub, err := secretParts(p, s)
				if err != nil {
					return nil, err
				}
				parts = append(parts, sub...)
				continue
			}
			v, err := resolveRef(p, s, 1)
			if err != nil {
				return nil, err
			}
			parts = append(parts, SecretPart{Kind: "text", Value: stringify(v)})
		}
		return parts, nil
	}
	return nil, errorf("a secret cannot be used inside a %s reference", r.Kind)
}

func escapePointer(key string) string {
	return strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

var (
	segmentRe = regexp.MustCompile(`^([^.\[\]]*)((?:\[\d+\])*)$`)
	indexRe   = regexp.MustCompile(`\[(\d+)\]`)
)

// navigate follows a step path: dotted keys and `[n]` list indexes, e.g. `output.entries[0].mail`.
func navigate(root any, path string) (any, error) {
	cur := root
	if path == "" {
		return cur, nil
	}
	for _, seg := range strings.Split(path, ".") {
		m := segmentRe.FindStringSubmatch(seg)
		if m == nil {
			return nil, errorf("malformed step path segment %s in %s", pyRepr(seg), pyRepr(path))
		}
		if key := m[1]; key != "" {
			obj, ok := cur.(map[string]any)
			if !ok {
				return nil, errorf("step path %s: cannot index %s on a non-object", pyRepr(path), pyRepr(key))
			}
			next, ok := obj[key]
			if !ok {
				return nil, errorf("step path %s: no key %s", pyRepr(path), pyRepr(key))
			}
			cur = next
		}
		for _, im := range indexRe.FindAllStringSubmatch(m[2], -1) {
			i, err := strconv.Atoi(im[1])
			list, ok := cur.([]any)
			if !ok {
				return nil, errorf("step path %s: cannot index [%s] on a non-list", pyRepr(path), im[1])
			}
			if err != nil || i >= len(list) {
				return nil, errorf("step path %s: index %d out of range", pyRepr(path), i)
			}
			cur = list[i]
		}
	}
	return cur, nil
}

func withTransforms(v any, names []string) (any, error) {
	if len(names) == 0 {
		return v, nil
	}
	s, ok := v.(string)
	if !ok {
		return nil, errorf("transforms %s require a string value, got %s", pyRepr(stringsToAny(names)), typeName(v))
	}
	return ApplyTransforms(s, names)
}

func stringsToAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func lookup(m map[string]any, name, what string) (any, error) {
	v, ok := m[name]
	if !ok {
		return nil, errorf("unknown %s %s", what, pyRepr(name))
	}
	return v, nil
}

func resolveRef(r *Ref, s *Scope, depth int) (any, error) {
	if depth > maxRefDepth {
		return nil, errorf("value-ref nesting exceeds the %d-level limit", maxRefDepth)
	}
	switch r.Kind {
	case "literal":
		return withTransforms(r.Value, r.Transform)
	case "input":
		v, err := lookup(s.Inputs, r.Name, "workflow input")
		if err != nil {
			return nil, err
		}
		return withTransforms(v, r.Transform)
	case "var":
		v, err := lookup(s.Vars, r.Name, "run variable")
		if err != nil {
			return nil, err
		}
		return withTransforms(v, r.Transform)
	case "step":
		rec, err := lookup(s.Steps, r.Node, "step (not yet run, or no such node)")
		if err != nil {
			return nil, err
		}
		v, err := navigate(rec, r.Path)
		if err != nil {
			return nil, err
		}
		return withTransforms(v, r.Transform)
	case "secret", "secret_ref":
		return nil, errorf("a secret cannot be used here")
	case "concat":
		var b strings.Builder
		for _, p := range r.Parts {
			v, err := resolveRef(p, s, depth+1)
			if err != nil {
				return nil, err
			}
			b.WriteString(stringify(v))
		}
		return withTransforms(b.String(), r.Transform)
	case "template":
		if r.containsSecret() {
			return nil, errorf("a 'secret' ref may not appear in a template's vars")
		}
		ns := s.namespace()
		if len(r.Vars) > 0 {
			merged := make(map[string]any, len(ns)+len(r.Vars))
			for k, v := range ns {
				merged[k] = v
			}
			for _, k := range sortedRefKeys(r.Vars) {
				v, err := resolveRef(r.Vars[k], s, depth+1)
				if err != nil {
					return nil, err
				}
				merged[k] = v
			}
			ns = merged
		}
		out, err := RenderTemplate(r.Template, ns)
		if err != nil {
			return nil, err
		}
		return withTransforms(out, r.Transform)
	case "expr":
		return EvaluateExpr(r.Expr, s.namespace())
	}
	return nil, errorf("unsupported value reference %s", r.Kind)
}

func sortedRefKeys(m map[string]*Ref) []string {
	plain := make(map[string]any, len(m))
	for k := range m {
		plain[k] = nil
	}
	return sortedKeys(plain)
}

// stringify is how concat joins parts: null is empty, booleans are true/false, anything else is
// Python's str().
func stringify(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case bool:
		if t {
			return "true"
		}
		return "false"
	}
	return pyStr(v)
}

// Truthy reports whether an `if` condition holds. Booleans are themselves; a string is true
// unless it is empty, `false` or `0` (any case, surrounding spaces ignored); null, zero and empty
// collections are false.
func Truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		switch pyLower(pyStrip(t)) {
		case "", "false", "0":
			return false
		}
		return true
	case int64:
		return t != 0
	case int:
		return t != 0
	case float64:
		return t != 0
	case []any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	}
	return true
}

// BranchLabel is the edge label a selector picks: true/false for booleans, else Python's str().
func BranchLabel(v any) string {
	if b, ok := v.(bool); ok {
		if b {
			return "true"
		}
		return "false"
	}
	return pyStr(v)
}

// PreviewMask is what a secret shows as in a preview.
const PreviewMask = "•••"

// Preview resolves a value against author-pinned sample data for the builder:
// `{"value": <display string>, "masked": <whether a secret was in it>}`. A secret shows as the
// mask and is never looked up. sample is `{"input", "steps", "vars"}`, with `item` and `index`
// for a for_each body.
func Preview(raw any, sample map[string]any) (map[string]any, error) {
	mapping := func(v any) map[string]any {
		m, _ := v.(map[string]any)
		return orEmpty(m)
	}
	s := &Scope{Inputs: mapping(sample["input"]), Steps: mapping(sample["steps"]), Vars: mapping(sample["vars"])}
	if item, ok := sample["item"]; ok {
		index, _ := sample["index"].(int64)
		s = s.WithLoop(item, index)
	}
	v, slots, err := ResolveForAgent(raw, s)
	if err != nil {
		return nil, err
	}
	for _, slot := range slots {
		var b strings.Builder
		for _, p := range slot.Parts {
			if p.Kind == "text" {
				b.WriteString(p.Value)
			} else {
				b.WriteString(PreviewMask)
			}
		}
		v = putPointer(v, slot.Pointer, b.String())
	}
	var display string
	switch v.(type) {
	case map[string]any, []any:
		display = pyJSON(v)
	default:
		display = stringify(v)
	}
	return map[string]any{"value": display, "masked": len(slots) > 0}, nil
}

// putPointer sets the target of a JSON pointer that walk produced, in containers walk built.
func putPointer(doc any, pointer string, v any) any {
	if pointer == "" {
		return v
	}
	tokens := strings.Split(pointer, "/")[1:]
	for i, t := range tokens {
		tokens[i] = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
	}
	target := doc
	for _, t := range tokens[:len(tokens)-1] {
		target = child(target, t)
	}
	last := tokens[len(tokens)-1]
	switch c := target.(type) {
	case []any:
		if i, err := strconv.Atoi(last); err == nil && i >= 0 && i < len(c) {
			c[i] = v
		}
	case map[string]any:
		c[last] = v
	}
	return doc
}

func child(v any, token string) any {
	switch c := v.(type) {
	case []any:
		if i, err := strconv.Atoi(token); err == nil && i >= 0 && i < len(c) {
			return c[i]
		}
	case map[string]any:
		return c[token]
	}
	return nil
}

// SwitchLabel is the label a switch reports: BranchLabel(v) when it is one of cases, else "".
// The selector's own text never leaves the node unless the flow named it as a case.
func SwitchLabel(v any, cases []string) string {
	label := BranchLabel(v)
	for _, c := range cases {
		if c == label {
			return label
		}
	}
	return ""
}

// MaxForEach is the most items one for_each maps over unless the task sets its own maximum.
const MaxForEach = 10000

// ResolveItems resolves a for_each collection, which must be a list of at most max items.
func ResolveItems(raw any, s *Scope, max int) ([]any, error) {
	if max <= 0 {
		max = MaxForEach
	}
	v, err := ResolveValue(raw, s)
	if err != nil {
		return nil, err
	}
	items, ok := v.([]any)
	if !ok {
		return nil, errorf("for_each items must be a list, got %s", typeName(v))
	}
	if len(items) > max {
		return nil, errorf("for_each exceeds the %d-item cap", max)
	}
	return items, nil
}
