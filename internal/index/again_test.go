// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"context"
	"errors"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func TestAThingAskedForAgainStandsInTheComparisonAsItIsNow(t *testing.T) {
	kind := contract.IndexKind{Kind: KindPerson, Label: "People", Action: "people", Rows: "out.rows",
		Fields: map[string]string{"id": "row.id", "title": "row.name"}, Facts: []contract.IndexFact{{Label: "Department", Value: "row.department"}},
		Find: &contract.IndexFind{Input: map[string]string{"name": "q"}}}
	person := func(id, department string) Account {
		return Account{ID: id, Name: "Ann Example", Email: "ann@example.org", Facts: []Fact{{Label: "Department", Value: department}}}
	}
	crm := &Snapshot{Conn: "c1", ConnName: "crm", Accounts: []Account{person("1", "Sales")}}
	hr := &Snapshot{Conn: "c2", ConnName: "hr", Accounts: []Account{person("2", "Sales")}}
	c := &Comparer{Searcher: &Searcher{Snaps: []*Snapshot{crm, hr}}}
	before := c.Person(&Person{Accounts: []Ref{{Snap: crm, Account: &crm.Accounts[0]}, {Snap: hr, Account: &hr.Accounts[0]}}})

	rows := []any{map[string]any{"id": "9", "name": "Ann Example"}, map[string]any{"id": "1", "name": "Ann Example", "department": "Marketing"}}
	r := &Refresher{Read: func(context.Context, Conn, string, map[string]any) (map[string]any, error) {
		return map[string]any{"rows": rows}, nil
	}}
	conn := Conn{ID: "c1", Name: "crm", Spec: &contract.Index{Kinds: []contract.IndexKind{kind}}}
	now, err := r.Again(context.Background(), conn, before.Sides[0])
	if err != nil || now.Account.Facts[0].Value != "Marketing" {
		t.Fatalf("asked again: %+v %v", now.Account, err)
	}
	state := func(out *Comparison) string {
		for _, l := range out.Lines {
			if l.Label == "Department" {
				return l.State
			}
		}
		return "no line"
	}
	after := c.Renewed(before, []Side{now})
	if state(before) != LineSame || state(after) != LineDifferent || crm.Accounts[0].Facts[0].Value != "Sales" {
		t.Errorf("before %s, after %s, the list says %s", state(before), state(after), crm.Accounts[0].Facts[0].Value)
	}

	rows = rows[:1]
	if _, err := r.Again(context.Background(), conn, before.Sides[0]); !errors.Is(err, ErrGone) {
		t.Errorf("somebody else with the name: %v", err)
	}
	conn.Spec.Kinds[0].Find.Action = "search"
	if _, err := r.Again(context.Background(), conn, before.Sides[0]); !errors.Is(err, ErrNoFind) {
		t.Errorf("an action that may tell less than the list: %v", err)
	}
}
