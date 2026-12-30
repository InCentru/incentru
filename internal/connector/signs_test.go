// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSignsAreForTheColumnsOfATable(t *testing.T) {
	const expr = "signs(row.login, text(get(row, 'name')))"
	got, err := EvalColumn(expr, map[string]any{"row": map[string]any{"login": "promo2207", "name": nil}})
	raw, _ := json.Marshal(got)
	if err != nil || string(raw) != `["promotional word","no display name"]` {
		t.Errorf("column: %s %v", raw, err)
	}
	if got, err := EvalColumn("signs(row.login)", map[string]any{"row": map[string]any{"login": "lee"}}); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Errorf("no signs: %#v %v", got, err)
	}
	if _, err := EvalTask(expr, map[string]any{"row": map[string]any{"login": "promo2207"}}); err == nil {
		t.Error("an expression outside a table's columns gives signs")
	}
}
