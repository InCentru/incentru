// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

// The conformance fixtures are shared with the control plane, whose Python engine generated
// every expectation. Both sides must agree on all of them.

type fixtureCase map[string]any

func loadCases(t *testing.T, dir string) map[string][]fixtureCase {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", "conformance", dir, "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures in %s", dir)
	}
	out := map[string][]fixtureCase{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		v, err := Decode(raw)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, c := range v.([]any) {
			out[filepath.Base(f)] = append(out[filepath.Base(f)], c.(map[string]any))
		}
	}
	return out
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

// fill puts each slot's value in place, as the agent does from its own secrets.
func fill(v any, slots []SecretSlot, ctx map[string]any) (any, error) {
	for _, slot := range slots {
		s := ""
		for _, p := range slot.Parts {
			switch p.Kind {
			case "text":
				s += p.Value
			case "secret_name":
				x, ok := obj(ctx["secrets"])[p.Value].(string)
				if !ok {
					return nil, fmt.Errorf("no secret %s", p.Value)
				}
				s += x
			case "sealed":
				x, ok := obj(ctx["secret_refs"])[p.Value].(string)
				if !ok {
					return nil, fmt.Errorf("no sealed value")
				}
				s += x
			}
		}
		v = putPointer(v, slot.Pointer, s)
	}
	return v, nil
}

func scopeOf(ctx map[string]any) *Scope {
	return &Scope{Inputs: obj(ctx["inputs"]), Vars: obj(ctx["vars"]), Steps: obj(ctx["steps"])}
}

// check compares a result with the case's expectation. A case may carry a `node` object with its
// own `expect` or `expect_error`, where the node deliberately differs from the Python reference
// (its `note` says why); the node checks against that.
func check(t *testing.T, c fixtureCase, got any, err error) {
	t.Helper()
	if node, ok := c["node"].(map[string]any); ok {
		c = fixtureCase{"name": c["name"], "expect": node["expect"], "expect_error": node["expect_error"]}
	}
	if c["expect_error"] == true {
		if err == nil {
			t.Errorf("%s: want an error, got %s", c["name"], pyJSON(got))
		}
		return
	}
	if err != nil {
		t.Errorf("%s: %v", c["name"], err)
		return
	}
	if !reflect.DeepEqual(got, c["expect"]) {
		t.Errorf("%s:\n got %s\nwant %s", c["name"], pyJSON(got), pyJSON(c["expect"]))
	}
}

func TestConformanceValues(t *testing.T) {
	for _, dir := range []string{"value_resolution", "config_resolution"} {
		for file, cases := range loadCases(t, dir) {
			for _, c := range cases {
				ctx := obj(c["context"])
				raw, isRef := c["ref"]
				if !isRef {
					raw = c["config"]
				}
				t.Run(dir+"/"+file+"/"+c["name"].(string), func(t *testing.T) {
					got, err := func() (any, error) {
						if isRef {
							if _, err := ParseRef(raw); err != nil {
								return nil, err
							}
						}
						v, slots, err := ResolveForAgent(raw, scopeOf(ctx))
						if err != nil {
							return nil, err
						}
						return fill(v, slots, ctx)
					}()
					check(t, c, got, err)
				})
			}
		}
	}
}

func TestConformanceBranching(t *testing.T) {
	for file, cases := range loadCases(t, "branching") {
		for _, c := range cases {
			t.Run(file+"/"+c["name"].(string), func(t *testing.T) {
				if _, ok := c["items"]; ok {
					got, err := expandLoop(c)
					check(t, c, got, err)
					return
				}
				v, err := ResolveValue(c["value"], &Scope{Inputs: obj(c["inputs"])})
				if err != nil {
					t.Fatal(err)
				}
				var label string
				if c["control"] == "if" {
					label = BranchLabel(Truthy(v))
				} else {
					var cases []string
					for _, e := range c["edges"].([]any) {
						cases = append(cases, e.(string))
					}
					label = SwitchLabel(v, cases)
				}
				if label != c["expect_label"] {
					t.Errorf("label %q, want %q", label, c["expect_label"])
				}
			})
		}
	}
}

func expandLoop(c fixtureCase) (any, error) {
	ctx := obj(c["context"])
	s := scopeOf(ctx)
	limit, _ := c["max_items"].(int64)
	items, err := ResolveItems(c["items"], s, int(limit))
	if err != nil {
		return nil, err
	}
	out := []any{}
	for i, item := range items {
		v, slots, err := ResolveForAgent(c["config"], s.WithLoop(item, int64(i)))
		if err != nil {
			return nil, err
		}
		if len(slots) > 0 {
			return nil, fmt.Errorf("unexpected secret slots")
		}
		out = append(out, v)
	}
	return out, nil
}

func TestConformanceOutputs(t *testing.T) {
	for file, cases := range loadCases(t, "outputs") {
		for _, c := range cases {
			ctx := obj(c["context"])
			t.Run(file+"/"+c["name"].(string), func(t *testing.T) {
				var got any
				var err error
				if c["kind"] == "run_outputs" {
					got, err = ResolveRunOutputs(c["outputs"].([]any), obj(ctx["inputs"]), obj(ctx["steps"]))
				} else {
					got, err = ResolveOutputRef(c["ref"], obj(ctx["inputs"]), obj(ctx["steps"]))
				}
				check(t, c, got, err)
			})
		}
	}
}

func TestTransformNamesMatchContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "transforms.json"))
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Transforms []string `json:"transforms"`
	}
	if err := json.Unmarshal(raw, &contract); err != nil {
		t.Fatal(err)
	}
	sort.Strings(contract.Transforms)
	if got := TransformNames(); !reflect.DeepEqual(got, contract.Transforms) {
		t.Errorf("transforms %v, contract %v", got, contract.Transforms)
	}
}

// A resolved value is never walked again, so data that looks like a reference stays data.
func TestResolvedDataStaysData(t *testing.T) {
	planted := map[string]any{"ref": "secret", "name": "admin_pw"}
	s := &Scope{Inputs: map[string]any{"row": planted}}
	v, slots, err := ResolveForAgent(map[string]any{"x": map[string]any{"ref": "input", "name": "row"}}, s)
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) != 0 {
		t.Fatalf("a value from the run made a secret slot: %v", slots)
	}
	if !reflect.DeepEqual(v, map[string]any{"x": planted}) {
		t.Fatalf("got %v", v)
	}
}

func TestPreviewMasksSecrets(t *testing.T) {
	raw := map[string]any{"ref": "concat", "parts": []any{
		map[string]any{"ref": "input", "name": "u"},
		map[string]any{"ref": "literal", "value": ":"},
		map[string]any{"ref": "secret", "name": "pw"},
	}}
	got, err := Preview(raw, map[string]any{"input": map[string]any{"u": "ana"}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"value": "ana:" + PreviewMask, "masked": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	got, _ = Preview(map[string]any{"a": []any{int64(1), "x"}}, map[string]any{})
	if got["value"] != `{"a": [1, "x"]}` || got["masked"] != false {
		t.Fatalf("got %v", got)
	}
}
