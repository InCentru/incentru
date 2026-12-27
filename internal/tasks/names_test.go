// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
)

func TestNamesForAStepsInputs(t *testing.T) {
	const long = "3gqws4rbdmet2edrixi343q6uu"
	store, _, _ := joiningStore(t)
	e, _ := stockEngine(t, 5, store)
	person := map[string]any{"id": long, "name": "Felix Novak", "email": "felix@example.org"}
	s := &System{Conn: "shop", Bound: map[string]any{
		"person": person, "typed": map[string]any{"id": "someone", "name": "someone"}, "order": map[string]any{"id": "5", "title": "Order 5"}},
		Spec: contract.Task{Steps: []contract.Step{{Key: "create", Action: "set_stock"}}}}
	p := &Plan{Person: &NewPerson{FirstName: "Ana", LastName: "Pop"}}
	for _, c := range []struct {
		name, expr string
		item, v    any
		want       string
	}{
		{"a picked person", "input.person.id", nil, long, "Felix Novak"},
		{"by their address", "input.person.email", nil, "felix@example.org", "Felix Novak"},
		{"inside a conversion", "int(input.order.id)", nil, 5.0, "Order 5"},
		{"a name that is what was typed", "input.typed.id", nil, "someone", ""},
		{"an item with a name", "item.asset_tag", map[string]any{"asset_tag": "LAP-0009", "name": "Sales laptop 3"}, "LAP-0009", "Sales laptop 3"},
		{"an item without one", "item.id", map[string]any{"id": "g1"}, "g1", ""},
		{"what an earlier step made", "steps.create.out.user_id", nil, "77", "Ana Pop"},
		{"a value that tells nothing apart", "item.quantity", map[string]any{"quantity": 5.0, "name": "Vase"}, 5.0, ""},
		{"someone else the person has", "input.person.manager_id", nil, "88", ""},
		{"a quantity like the order's number", "input.quantity", nil, 5.0, ""},
	} {
		got := e.namesFor(p, s, contract.Step{Key: "x", Action: "none", Input: map[string]string{"k": c.expr}}, c.item, map[string]any{"k": c.v})
		if got["k"] != c.want {
			t.Errorf("%s: %q, want %q", c.name, got["k"], c.want)
		}
	}
}

func TestAnIdWithoutAKindIsOnlyNamedWhenItCanBeNothingElse(t *testing.T) {
	const long = "3gqws4rbdmet2edrixi343q6uu"
	snap := &index.Snapshot{Accounts: []index.Account{{ID: long, Name: "Felix Novak"}, {ID: "12", Name: "Mei Chen"}, {ID: "123456789012", Name: "Hana Sato"}},
		Records: []index.Record{{ID: "twice-the-same-id", Title: "One"}, {ID: "twice-the-same-id", Title: "Two"}}}
	for v, want := range map[string]string{long: "Felix Novak", "12": "", "123456789012": "", "twice-the-same-id": ""} {
		if got := nameIn(snap, nil, v); got != want {
			t.Errorf("%s: %q, want %q", v, got, want)
		}
	}
}

func TestUndoNamesWhatTheStepNamedOrMade(t *testing.T) {
	store, _, _ := joiningStore(t)
	e, _ := stockEngine(t, 5, store)
	s := &System{Conn: "shop"}
	it := &Item{UndoAction: "none", Input: map[string]any{"user": "u1", "group": "g1", "title": "Spring sale"}, Names: map[string]string{"user": "Felix Novak", "group": "Sales"},
		Out: map[string]any{"id": "n9"}}
	got := e.undoNames(&Plan{}, s, contract.Step{}, it, map[string]any{"user_id": "u1", "group": "g1", "id": "n9", "amount": 5.0})
	if got["user_id"] != "Felix Novak" || got["group"] != "Sales" || got["id"] != "Spring sale" || got["amount"] != "" {
		t.Errorf("undo names: %v", got)
	}
}

func TestOnlyAPreviewThatShowsEverythingTellsThatNothingChanges(t *testing.T) {
	phones := []any{map[string]any{"type": "work", "value": "555-0100"}}
	for _, c := range []struct {
		module, action string
		in             map[string]any
		want           bool
	}{
		{"keycloak", "disable_user", map[string]any{"user_id": "u1"}, true},
		{"keycloak", "update_user", map[string]any{"user_id": "u1", "changes": map[string]any{"firstName": "Ana", "attributes": map[string]any{"team": []any{"sales"}}}}, true},
		{"google_workspace", "update_user", map[string]any{"user_key": "u1", "changes": map[string]any{"phones": phones}}, false},
		{"jira", "assign_issues", map[string]any{"issue_keys": []any{"A-1", "A-2"}, "account_id": "u1"}, false},
		{"gitlab", "add_to_group", map[string]any{"user_id": "1", "group_id": "2", "access_level": "guest", "expires_at": "2030-01-01"}, false},
	} {
		conn, ok := connector.Builtin().Get(c.module)
		if !ok {
			t.Fatalf("no %s", c.module)
		}
		if got := showsAll(conn, c.action, c.in); got != c.want {
			t.Errorf("%s %s %v: %v", c.module, c.action, c.in, got)
		}
	}
}

func TestWhatALaterStepTakesIsStillAskedFor(t *testing.T) {
	first, other := &System{Stage: "first"}, &System{Stage: "other"}
	p := &Plan{Systems: []*System{first, other, {Stage: "last", Given: []Given{{OwnValue: contract.OwnValue{From: &contract.OwnFrom{Step: "first"}}}}}}}
	if !p.takesOut(first) || p.takesOut(other) {
		t.Errorf("first: %v, other: %v", p.takesOut(first), p.takesOut(other))
	}
}
