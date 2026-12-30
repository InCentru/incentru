// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

func TestNoConditionHoldsOnAFactThatIsNotKnown(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	facts := map[string]Fact{"f": {Name: "f", Label: i18n.F("Last sign-in")}, "in.f": {Name: "f", Label: i18n.F("Last sign-in")}}
	things := map[string]map[string]any{"null": {"f": nil, "in": nil}, "missing": {}, "among others": {"in": []any{map[string]any{"f": nil}}}}
	for _, is := range contract.OwnConditions {
		if is == contract.WhereEmpty {
			continue
		}
		var value any = "yes"
		switch is {
		case contract.WhereMoreThan, contract.WhereLessThan, contract.WhereNewer, contract.WhereOlder:
			value = 0.0
		case contract.WhereNotEmpty:
			value = nil
		}
		for name, thing := range things {
			for field := range facts {
				k := &picker{where: []contract.OwnWhere{{Field: field, Is: is, Value: value}}, facts: facts, now: now}
				if k.meets(both{thing, thing}) {
					t.Errorf("%s: %s %s holds", name, field, is)
				}
				if len(k.out) != 1 || k.out[0].Count != 1 {
					t.Errorf("%s: %s %s: counted %v", name, field, is, k.out)
				}
			}
		}
	}

	// One of several that is not known decides "is not", and none that is known does the rest.
	mixed := map[string]any{"in": []any{map[string]any{"f": false}, map[string]any{"f": nil}}}
	if k := (&picker{where: []contract.OwnWhere{{Field: "in.f", Is: contract.WhereIsNot, Value: true}}, facts: facts, now: now}); k.meets(both{mixed, mixed}) {
		t.Error("is_not holds while one is not known")
	}
	// Picking the ones not known is possible, by asking for just that.
	if k := (&picker{where: []contract.OwnWhere{{Field: "f", Is: contract.WhereEmpty}}, facts: facts, now: now}); !k.meets(both{things["null"], things["null"]}) {
		t.Error("empty does not hold")
	}
	// A field that is no fact stays as it is.
	if k := (&picker{where: []contract.OwnWhere{{Field: "f", Is: contract.WhereIsNot, Value: "yes"}}, now: now}); !k.meets(both{things["null"], things["null"]}) {
		t.Error("is_not on an ordinary field")
	}
	// What another condition leaves out anyway is not counted.
	k := &picker{where: []contract.OwnWhere{{Field: "f", Is: contract.WhereOlder, Value: 180.0}, {Field: "off", Is: contract.WhereIs, Value: "no"}}, facts: facts, now: now}
	for _, x := range []map[string]any{{"f": nil, "off": true}, {"f": nil, "off": false}, {"f": "2026-01-01T00:00:00Z", "off": false}, {"f": "2026-12-01T00:00:00Z", "off": false}} {
		if got, want := k.meets(both{x, x}), x["f"] == "2026-01-01T00:00:00Z"; got != want {
			t.Errorf("%v: %v", x, got)
		}
	}
	if len(k.out) != 1 || k.out[0].Count != 1 {
		t.Errorf("counted %v", k.out)
	}
}

func TestUnknownFactsStopALookupBeforeRemoval(t *testing.T) {
	w := newTeams()
	w.groups["a1"], w.groups["a2"] = &team{name: "ana"}, &team{name: "bo"}
	w.people = []any{
		map[string]any{"login": "ana", "active": true},
		map[string]any{"login": "bo", "active": nil},
	}
	doc := tableTask(usersTable, `{"key":"people","system":"dir","action":"by_cursor","input":{"facts":{"always":["active"]}}},
		{"key":"active","list":{"step":"people","list":"people","do":"filter","where":[{"field":"active","is":"is","value":true}]}},
		{"key":"with","list":{"table":"users","do":"lookup","by":"uid","in":{"step":"active","list":"items","by":"login"}}},
		{"key":"gone","list":{"step":"with","list":"items","do":"filter","where":[{"field":"match","is":"empty"}]}},`+
		strings.Replace(dropOld, `"step":"diff","list":"only_second"`, `"step":"gone","list":"items"`, 1))
	e, _ := w.tables(t, withStop(strings.TrimSuffix(doc, "}")+"STOP}", stopRemoved))
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"users": {Text: "uid,cn,seats\nana,,\nbo,,\n"}}})
	if got := p.source("active").NotKnown; len(got) != 1 || got[0].Count != 1 {
		t.Fatalf("unknown facts: %v", got)
	}
	if r, err := e.Start(context.Background(), p.ID, By{}, time.Time{}); err == nil {
		wait(t, e, r.ID)
		t.Error("the task started")
	}
	if got := w.names(); got != "ana=, bo=" {
		t.Errorf("the task left %s", got)
	}
	if b := p.source("with").Blocked; b == nil || !strings.Contains(b.English(), "would seem to be missing") {
		t.Errorf("lookup blocked: %v", b)
	}
}
