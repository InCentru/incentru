// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

// The structural subset: a workflow's outputs, set_var values and data-operation settings may use
// only literal, input, step and concat references, so they never resolve a secret and never run
// an expression. A transform stringifies its value first; a literal and a concat ignore theirs, as
// on the control plane.

// ResolveOutputRef resolves one reference with the structural rules. inputs are the run's inputs
// and steps maps a node id to `{"output": <value>}`.
func ResolveOutputRef(raw any, inputs, steps map[string]any) (any, error) {
	r, err := ParseRef(raw)
	if err != nil {
		return nil, err
	}
	return resolveOutput(r, inputs, steps)
}

func resolveOutput(r *Ref, inputs, steps map[string]any) (any, error) {
	switch r.Kind {
	case "literal":
		return r.Value, nil
	case "input":
		v, ok := inputs[r.Name]
		if !ok {
			return nil, errorf("output references input %s not in run inputs", pyRepr(r.Name))
		}
		return outputTransformed(v, r.Transform)
	case "step":
		rec, ok := steps[r.Node]
		if !ok {
			return nil, errorf("output references step %s (no output yet)", pyRepr(r.Node))
		}
		v, err := navigate(rec, r.Path)
		if err != nil {
			return nil, err
		}
		return outputTransformed(v, r.Transform)
	case "concat":
		out := ""
		for _, p := range r.Parts {
			v, err := resolveOutput(p, inputs, steps)
			if err != nil {
				return nil, err
			}
			out += stringify(v)
		}
		return out, nil
	}
	return nil, errorf("unsupported output ref kind %s", pyRepr(r.Kind))
}

func outputTransformed(v any, names []string) (any, error) {
	if len(names) == 0 {
		return v, nil
	}
	return ApplyTransforms(stringify(v), names)
}

// ResolveRunOutputs assembles a run's outputs from the flow's declarations, each
// `{"name": ..., "value": <reference>}`. An output that does not resolve is null; the others
// still resolve. A malformed reference fails them all.
func ResolveRunOutputs(outputs []any, inputs, steps map[string]any) (map[string]any, error) {
	result := map[string]any{}
	for _, o := range outputs {
		decl, ok := o.(map[string]any)
		if !ok {
			return nil, errorf("each output is an object with a name and a value")
		}
		name, ok := decl["name"].(string)
		if !ok {
			return nil, errorf("each output is an object with a name and a value")
		}
		r, err := ParseRef(decl["value"])
		if err != nil {
			return nil, err
		}
		v, err := resolveOutput(r, inputs, steps)
		if err != nil {
			v = nil // that output is null; the run still completes
		}
		result[name] = v
	}
	return result, nil
}
