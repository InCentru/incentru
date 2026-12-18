// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import "testing"

func TestRoutineExpressions(t *testing.T) {
	for in, want := range map[string]float64{"740.00 EUR": 740, "€1.234,50": 1234.5, "1,234.50 USD": 1234.5, "12,5 lei": 12.5, "none": 0} {
		if got := Amount(in); got != want {
			t.Errorf("Amount(%q) = %v, want %v", in, got, want)
		}
	}
	item := map[string]any{"title": "Order 1042", "facts": map[string]any{"Total": "740.00 EUR"}}
	got, err := EvalTask(`amount(fact(item, "total")) >= 500.0 && event.kind == "added"`, map[string]any{
		"item": item, "event": map[string]any{"kind": "added"}})
	if err != nil || got != true {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestDay(t *testing.T) {
	vars := map[string]any{"now": "2026-12-01T00:30:00+02:00"}
	for expr, want := range map[string]string{
		`day("2026-12-18T09:30:00+02:00")`: "2026-12-18",
		`day(now, -1)`:                     "2026-11-30",
		`day("2026-12-18", 30)`:            "2027-01-17",
		`day(timestamp("2026-12-18T01:00:00Z") - duration("24h"))`: "2026-12-17",
		`day(timestamp(now), 1)`:                                   "2026-12-01",
	} {
		got, err := EvalTask(expr, vars)
		if err != nil || got != want {
			t.Errorf("%s = %v, %v; want %s", expr, got, err, want)
		}
	}
	if _, err := EvalTask(`day("nonsense")`, vars); err == nil {
		t.Error(`day("nonsense") gave no error`)
	}
}
