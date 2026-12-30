// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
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
		got := e.namesFor(t.Context(), p, s, contract.Step{Key: "x", Action: "none", Input: map[string]string{"k": c.expr}}, c.item, map[string]any{"k": c.v})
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
		if got := nameIn(snap, nil, "id", nil, v); got != want {
			t.Errorf("%s: %q, want %q", v, got, want)
		}
	}
}

func TestAnInputIsNamedByTheRefTheIndexReadsFromTheSameField(t *testing.T) {
	m := &contract.Module{Index: &contract.Index{Kinds: []contract.IndexKind{
		{Kind: "device", Label: "Devices", Fields: map[string]string{"ref": "row.asset_tag"}},
		{Kind: "group", Label: "Teams", Fields: map[string]string{"ref": "row.team_key"}},
		{Kind: "ticket", Label: "Issues", Fields: map[string]string{"ref": "row.number", "within": "row.repository"}},
	}}}
	snap := &index.Snapshot{
		Labels: map[string]string{"device": "Devices", "group": "Teams", "ticket": "Issues"},
		Records: []index.Record{
			{Kind: "device", ID: "113", Ref: "LAP-0013", Title: "Spare laptop 1"},
			{Kind: "device", ID: "114", Ref: "00014", Title: "00014"},
			{Kind: "device", ID: "115", Ref: "twice", Title: "One"},
			{Kind: "device", ID: "116", Ref: "twice", Title: "Two"},
			{Kind: "ticket", ID: "9001", Ref: "15", Title: "The printer is out of paper"},
		},
		Groups: []index.Group{{ID: "7", Ref: "sales", Name: "Sales"}},
	}
	for _, c := range []struct{ key, value, want string }{
		{"asset_tag", "LAP-0013", "Spare laptop 1"},
		{"asset_tag", "00014", "00014"}, // a device without a name is called by its tag
		{"asset_tag", "LAP-0099", ""},
		{"asset_tag", "twice", ""},
		{"asset_tag", "", ""},
		{"serial", "LAP-0013", ""},
		{"team_key", "sales", "Sales"},
		{"tag", "15", ""}, // a release is not the issue with that number
		{"number", "15", ""},
	} {
		if got := nameIn(snap, m, c.key, nil, c.value); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.key, c.value, got, c.want)
		}
	}
}

func TestUndoNamesWhatTheStepNamedOrMade(t *testing.T) {
	store, _, _ := joiningStore(t)
	e, _ := stockEngine(t, 5, store)
	s := &System{Conn: "shop"}
	it := &Item{UndoAction: "none", Input: map[string]any{"user": "u1", "group": "g1", "title": "Spring sale"}, Names: map[string]string{"user": "Felix Novak", "group": "Sales"},
		Out: map[string]any{"id": "n9"}}
	got := e.undoNames(t.Context(), &Plan{}, s, contract.Step{}, it, map[string]any{"user_id": "u1", "group": "g1", "id": "n9", "amount": 5.0})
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
		{"jira", "assign_issue", map[string]any{"issue_key": "A-1", "account_id": "u1"}, false},
		{"jira", "assign_issues", map[string]any{"issue_keys": []any{"A-1", "A-2"}, "account_id": "u1"}, false},
		{"jira", "assign_issues", map[string]any{"issue_keys": "A-1", "account_id": "u1"}, false},
		{"redmine", "update_issues", map[string]any{"issue_ids": "7", "assigned_to_id": "3"}, false},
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

func TestOnlyIndexedNamesDescribePicks(t *testing.T) {
	e, _ := stockEngine(t, 1, nil)
	p, err := e.Plan(t.Context(), stockTask, Request{Inputs: map[string]any{"product_id": map[string]any{"id": "7", "system": "shop", "title": "Product 1"}, "quantity": 11.0}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Systems[0].LeftOut.English(); got != "7 is not in shop." {
		t.Error(got)
	}
	if _, name := whoIs(map[string]any{"person": "unknown", "title": "Sam"}, nil); name != "unknown" {
		t.Error(name)
	}
}

func TestUndoUsesTheCurrentNameOnItsConnection(t *testing.T) {
	e, _ := stockEngine(t, 2, nil)
	cs, err := e.Conns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s := &System{Conn: "shop", conn: cs[0]}
	it := &Item{UndoAction: "set_stock", Input: map[string]any{"product_id": 1.0}, Names: map[string]string{"product_id": "Product 2"}}
	got := e.undoNames(t.Context(), &Plan{}, s, contract.Step{}, it, it.Input)
	if got["product_id"] != "Product 1" {
		t.Errorf("undo %v", got)
	}
}

func TestPickedProductUsesTheShopsName(t *testing.T) {
	e, _ := stockEngine(t, 2, nil)
	p, err := e.Plan(t.Context(), stockTask, Request{Inputs: map[string]any{"product_id": map[string]any{"id": "1", "system": "shop", "title": "Product 2", "name": "Product 2"}, "quantity": 11.0}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	it := p.Systems[0].Steps[0].Items[0]
	if it.Names["product_id"] != "Product 1" {
		t.Errorf("names %v", it.Names)
	}
	if v := p.Inputs["product_id"].(map[string]any); v["title"] == "Product 2" || v["name"] == "Product 2" {
		t.Errorf("saved %v", v)
	}
}

func TestLaterSentenceOmitsPassword(t *testing.T) {
	e, _ := stockEngine(t, 1, nil)
	for _, secret := range []string{"Secret123", strings.Repeat("Secret123", 16)} {
		p := &Plan{Inputs: map[string]any{"secret": secret}, Passwords: []string{"secret"}}
		s := &System{Bound: p.Inputs}
		st := &Step{Title: "Remove someone", Names: []string{secret}}
		st.Does = e.laterDoes(t.Context(), p, s, st, contract.Step{Action: "remove_user", Input: map[string]string{"user_id": "input.secret"}}, nil)
		raw, err := json.Marshal(st)
		if err != nil || len(st.Does) == 0 || strings.Contains(string(raw), "Secret123") {
			t.Errorf("step %s: %v", raw, err)
		}
	}
}

// A pick keeps the name its own system gives it, also when the task runs on others or on none of
// its own, as a task of steps does.
func TestAPickIsNamedByTheSystemItIsIn(t *testing.T) {
	e := tracker(t)
	conns, err := e.Conns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	other := Part{Conn: Conn{Connection: local.Connection{ID: "c2", Name: "other"}}}
	inputs := []contract.TaskInput{{Key: "team", Type: "group"}, {Key: "loose", Type: "group"}}
	for _, parts := range [][]Part{nil, {other}} {
		values := map[string]any{"team": map[string]any{"id": "12", "system": "tracker", "title": "admins"}, "loose": map[string]any{"id": "12", "title": "admins"}}
		namePicks(inputs, values, parts, conns, e.searcher(t.Context()))
		if got := values["team"].(map[string]any)["title"]; got != "maintainers" {
			t.Errorf("%d parts: named %v", len(parts), got)
		}
		if got := values["loose"].(map[string]any)["title"]; got != nil {
			t.Errorf("%d parts: a pick in no system is named %v", len(parts), got)
		}
	}
}
