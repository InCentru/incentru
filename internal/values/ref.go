// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"fmt"
	"sort"
	"strings"
)

// Ref is one parsed value reference: a literal, a reference into the run (input, var, step), a
// secret, or a composed value (concat, template, expr). It mirrors the control plane's valueref
// module, which validates the same shapes when a flow is saved.
type Ref struct {
	Kind      string // one of refTags
	Value     any    // literal
	Name      string // input, var, secret
	Node      string // step
	Path      string // step
	Source    *Ref   // secret_ref: always a step reference
	Parts     []*Ref // concat
	Template  string // template
	Vars      map[string]*Ref
	Expr      string   // expr
	Transform []string // literal, input, var, step, concat, template
}

var refTags = map[string]bool{
	"literal": true, "input": true, "step": true, "var": true, "secret": true,
	"secret_ref": true, "concat": true, "template": true, "expr": true,
}

// The fields each kind takes besides `ref`, and whether it takes `transform`.
var refFields = map[string][]string{
	"literal":    {"value", "transform"},
	"input":      {"name", "transform"},
	"var":        {"name", "transform"},
	"step":       {"node", "path", "transform"},
	"secret":     {"name"},
	"secret_ref": {"source"},
	"concat":     {"parts", "transform"},
	"template":   {"template", "vars", "transform"},
	"expr":       {"expr"},
}

var refRequired = map[string][]string{
	"literal":    {"value"},
	"input":      {"name"},
	"var":        {"name"},
	"step":       {"node", "path"},
	"secret":     {"name"},
	"secret_ref": {"source"},
	"concat":     {"parts"},
	"template":   {"template"},
	"expr":       {"expr"},
}

// IsRef reports whether v is an object whose `ref` is a known tag. Such an object is a value
// reference and must parse; any other object is plain data.
func IsRef(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	tag, ok := m["ref"].(string)
	return ok && refTags[tag]
}

// ParseRef validates a raw object as a value reference. Messages name fields and kinds, never
// the values they hold.
func ParseRef(raw any) (*Ref, error) {
	r, err := parseRef(raw, "")
	if err != nil {
		return nil, errorf("malformed value reference: %s", err)
	}
	return r, nil
}

func parseRef(raw any, at string) (*Ref, error) {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%sexpected an object, got %s", at, typeName(raw))
	}
	tag, _ := m["ref"].(string)
	if !refTags[tag] {
		return nil, fmt.Errorf("%s'ref' must be one of %s", at, strings.Join(sortedTags(), ", "))
	}
	allowed := map[string]bool{"ref": true}
	for _, f := range refFields[tag] {
		allowed[f] = true
	}
	var extra []string
	for k := range m {
		if !allowed[k] {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		return nil, fmt.Errorf("%sa %s reference does not take %s", at, tag, strings.Join(extra, ", "))
	}
	for _, f := range refRequired[tag] {
		if _, ok := m[f]; !ok {
			return nil, fmt.Errorf("%sa %s reference needs %s", at, tag, f)
		}
	}
	r := &Ref{Kind: tag}
	str := func(f string) (string, error) {
		s, ok := m[f].(string)
		if !ok {
			return "", fmt.Errorf("%s%s must be a string", at, f)
		}
		return s, nil
	}
	var err error
	switch tag {
	case "literal":
		r.Value = m["value"]
	case "input", "var", "secret":
		r.Name, err = str("name")
	case "step":
		if r.Node, err = str("node"); err == nil {
			r.Path, err = str("path")
		}
	case "secret_ref":
		r.Source, err = parseRef(m["source"], at+"source: ")
		if err == nil && r.Source.Kind != "step" {
			err = fmt.Errorf("%sthe source of a secret_ref must be a step reference", at)
		}
	case "concat":
		parts, ok := m["parts"].([]any)
		if !ok {
			return nil, fmt.Errorf("%sparts must be a list", at)
		}
		for i, p := range parts {
			part, err := parseRef(p, fmt.Sprintf("%sparts[%d]: ", at, i))
			if err != nil {
				return nil, err
			}
			r.Parts = append(r.Parts, part)
		}
	case "template":
		if r.Template, err = str("template"); err != nil {
			return nil, err
		}
		if raw, ok := m["vars"]; ok {
			vars, ok := raw.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%svars must be an object", at)
			}
			r.Vars = map[string]*Ref{}
			for _, k := range sortedKeys(vars) {
				v, err := parseRef(vars[k], fmt.Sprintf("%svars.%s: ", at, k))
				if err != nil {
					return nil, err
				}
				if v.containsSecret() {
					return nil, fmt.Errorf("%sa 'secret' ref may not appear in a template's vars — "+
						"secrets must never enter the expression/template namespace; reference the "+
						"secret directly at the sink", at)
				}
				r.Vars[k] = v
			}
		}
	case "expr":
		r.Expr, err = str("expr")
	}
	if err != nil {
		return nil, err
	}
	if raw, ok := m["transform"]; ok {
		list, ok := raw.([]any)
		if !ok {
			return nil, fmt.Errorf("%stransform must be a list", at)
		}
		var unknown []string
		for _, t := range list {
			s, ok := t.(string)
			if !ok {
				return nil, fmt.Errorf("%stransform must be a list of names", at)
			}
			if !IsTransform(s) {
				unknown = append(unknown, s)
			}
			r.Transform = append(r.Transform, s)
		}
		if len(unknown) > 0 {
			return nil, fmt.Errorf("%sunknown transform(s): %s (allowed: %s)", at,
				strings.Join(unknown, ", "), strings.Join(TransformNames(), ", "))
		}
	}
	return r, nil
}

func sortedTags() []string {
	tags := make([]string, 0, len(refTags))
	for t := range refTags {
		tags = append(tags, t)
	}
	sort.Strings(tags)
	return tags
}

// containsSecret reports whether r is, or holds through concat parts or template vars, a secret.
// A secret never enters the expression namespace.
func (r *Ref) containsSecret() bool {
	switch r.Kind {
	case "secret", "secret_ref":
		return true
	case "concat":
		for _, p := range r.Parts {
			if p.containsSecret() {
				return true
			}
		}
	case "template":
		for _, v := range r.Vars {
			if v.containsSecret() {
				return true
			}
		}
	}
	return false
}
