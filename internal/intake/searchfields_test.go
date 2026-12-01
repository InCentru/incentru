// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"fmt"
	"reflect"
	"testing"
)

func TestSearchFieldPairs(t *testing.T) {
	vals := map[string]any{
		"b":    "  Ana@Example.ORG ",
		"a":    []any{"x", "X ", int64(7), []any{"nested"}, true},
		"on":   true,
		"obj":  map[string]any{"k": "v"},
		"null": nil,
		"mark": map[string]any{"$sealed": "id"},
		"n":    1.5,
	}
	got := SearchFieldPairs([]string{"b", "a", "missing", "on", "obj", "null", "mark", "n", "b"}, vals)
	want := [][2]string{{"b", "ana@example.org"}, {"a", "x"}, {"a", "7"}, {"n", "1.5"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pairs %v, want %v", got, want)
	}

	many := make([]any, MaxSearchPairs+1)
	for i := range many {
		many[i] = fmt.Sprintf("v%d", i)
	}
	if got := SearchFieldPairs([]string{"many"}, map[string]any{"many": many}); len(got) != MaxSearchPairs {
		t.Fatalf("%d pairs, want %d", len(got), MaxSearchPairs)
	}
	if got := SearchFieldPairs(nil, vals); len(got) != 0 {
		t.Fatalf("no names gave %v", got)
	}
}
