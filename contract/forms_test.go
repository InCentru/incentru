// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestParseKeepsTheOrderOfInputsAndOutputs(t *testing.T) {
	m, err := Parse([]byte(`{"key":"x","actions":{"a":{
		"input_schema":{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"object","properties":{"inner":{}}},"mid":{}}},
		"output_schema":{"properties":{"orders":{"type":"array","items":{"properties":{"number":{},"customer":{"properties":{"name":{}}},"id":{}}}},"count":{}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	a := m.Actions["a"]
	if got := a.InputKeys(); !slices.Equal(got, []string{"zeta", "alpha", "mid"}) {
		t.Errorf("inputs: %v", got)
	}
	if want := []string{"orders", "orders.number", "orders.customer", "orders.customer.name", "orders.id", "count"}; !slices.Equal(a.OutputOrder, want) {
		t.Errorf("output: %v", a.OutputOrder)
	}
	a.InputSchema["properties"].(map[string]any)["added"] = map[string]any{}
	if got := a.InputKeys(); got[len(got)-1] != "added" {
		t.Errorf("an input the order does not know: %v", got)
	}
}

func TestAboutAndExpertNeedLanguage10(t *testing.T) {
	for _, key := range []string{`"about":"page"`, `"expert":true`} {
		for language, ok := range map[string]bool{"9": false, "10": true} {
			_, err := Parse([]byte(`{"key":"x","language":` + language + `,"actions":{"a":{` + key + `,"undo":{"action":"b","input":{"id":"out.id"}}},"b":{}}}`))
			if (err == nil) != ok {
				t.Errorf("%s in language %s: %v", key, language, err)
			}
			if err != nil && !strings.Contains(err.Error(), `needs "language": 10`) {
				t.Errorf("%s: %v", key, err)
			}
		}
	}
}

func TestSchemaForAILeavesOutTheFormsWords(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal([]byte(`{"type":"object","title":"Form","properties":{
		"title":{"title":"Title","type":"string","description":"the title","x-help":"What it is called."},
		"list":{"type":"array","x-kind":"order","items":{"title":"One","type":"string","enum":["title","x-a"]}}},
		"required":["title"]}`), &schema); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(SchemaForAI(schema))
	if want := `{"properties":{"list":{"items":{"enum":["title","x-a"],"type":"string"},"type":"array"},"title":{"description":"the title","type":"string"}},"required":["title"],"type":"object"}`; string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if schema["title"] != "Form" || schema["properties"].(map[string]any)["title"].(map[string]any)["title"] != "Title" {
		t.Error("the module's own schema changed")
	}
}
