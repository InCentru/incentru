// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/json"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func TestFieldUses(t *testing.T) {
	var m contract.Module
	if err := json.Unmarshal([]byte(`{
		"actions": {
			"list": {"read_only": true,
				"input_schema": {"properties": {
					"stare": {"type": "string", "title": "Stare"},
					"page": {"type": "integer"}, "sheet": {"type": "string"},
					"since": {"type": "string", "format": "date"},
					"group": {"type": "string", "x-kind": "group"},
					"open": {"type": "boolean"}}},
				"output_schema": {"properties": {"sheet": {"type": "string"}, "rows": {"type": "array", "items": {"properties": {
					"stare": {"type": "string"}, "since": {"type": "string"}, "group": {"type": "string"}, "open": {"type": "boolean"},
					"fel": {"type": "string", "enum": ["a", "b"], "title": "Kind of work"}, "zone": {"type": "string"}, "loc": {"type": "string"}}}}}}},
			"change": {
				"input_schema": {"properties": {"stare": {"type": "string", "title": "New state", "enum": ["", "nou", "gata"]}, "zone": {"type": "string"}}}}
		},
		"index": {"kinds": [{"kind": "other", "label": "Jobs", "action": "list", "rows": "out.rows", "fields": {},
			"facts": [{"label": "Place", "value": "row.loc"}, {"label": "First", "value": "row.x.y"}]}]},
		"tasks": [{"key": "t", "title": "T", "steps": [
			{"key": "a", "title": "A", "action": "list", "when": "input.zone == 'x' && conn.fel != 'y'"},
			{"key": "b", "title": "B", "action": "list", "each": "steps.a.out.rows.filter(r, text(r.loc) in ['north'] || get(r, 'more.level') == 2)"}]}]
	}`), &m); err != nil {
		t.Fatal(err)
	}
	got := FieldUses(&m)
	for name, want := range map[string]FieldUse{
		"stare": {Named: true, Narrows: true, Actions: 2, Label: "Stare"},
		"fel":   {Named: true, Actions: 1, Label: "Kind of work"},
		"loc":   {Task: true, Label: "Place"},
		"level": {Task: true},
		"zone":  {}, "page": {}, "sheet": {}, "since": {}, "group": {}, "open": {},
	} {
		if got[name] != want {
			t.Errorf("%s: %+v, want %+v", name, got[name], want)
		}
	}
	if FieldUses(nil) != nil {
		t.Error("no module")
	}
}
