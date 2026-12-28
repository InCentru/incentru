// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/connector"
)

func TestAChangeIsSaidWithNames(t *testing.T) {
	scim, _ := connector.Builtin().Get("scim")
	in := map[string]any{"user_id": "u-77", "group_id": "g-5"}
	for _, c := range []struct {
		name, title string
		names       map[string]string
		en, ro      string
	}{
		{"every name known", "", map[string]string{"user_id": "Felix Novak", "group_id": "Sales"},
			"Remove Felix Novak from Sales", "Scoate Felix Novak din Sales"},
		{"a group without a name", "Take them out", map[string]string{"user_id": "Felix Novak"}, "", ""},
	} {
		p := For(Change{Connector: scim, Connection: "people", Action: "remove_from_group", Title: c.title, Input: in, Names: c.names}).Make(nil, false, time.Now(), nil)
		if c.en == "" {
			// The sentence is not used: the title and what is known are.
			if want := "Take them out: Felix Novak"; len(p.Does) <= len(want) || p.Does[:len(want)] != want {
				t.Errorf("%s: %q", c.name, p.Does)
			}
			continue
		}
		ro := p.DoesMsg.In("ro", func(s string) string { return connector.ModuleOf(scim).T("ro", s) })
		if p.Does != c.en || ro != c.ro || p.Summary != c.en+" in people" {
			t.Errorf("%s: %q, %q, %q", c.name, p.Does, ro, p.Summary)
		}
	}
}

func TestAnIdWithoutANameShowsWithAWord(t *testing.T) {
	p := For(Change{Action: "remove_user", Title: "Remove someone", Input: map[string]any{"user_id": "u-77", "quantity": 5.0}}).Make(nil, false, time.Now(), nil)
	if p.Does != "Remove someone: User u-77" {
		t.Errorf("%q", p.Does)
	}
}

func TestTheFirstSentenceThatFitsIsUsed(t *testing.T) {
	d, err := connector.NewDeclarative([]byte(`{"key":"x","kind":"declarative","language":20,"base_url":"conn.base","actions":{"let":{
		"input_schema":{"type":"object","properties":{"user_id":{"type":"string"},"on":{"type":"boolean"},"tags":{"type":"array","items":{"type":"string"}}}},
		"says":[{"if":"input.on","text":"Let {user_id} in with {tags}"},{"text":"Keep {user_id} out"}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for on, want := range map[bool]string{true: "Let {Ann} in with a, b, c and 1 more", false: "Keep {Ann} out"} {
		got := For(Change{Connector: d, Action: "let", Input: map[string]any{"user_id": "u1", "on": on, "tags": []any{"a", "b", "c", "d"}},
			Names: map[string]string{"user_id": "{Ann}"}}).Does().English()
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestANumberIsOnlyNamedWhereItIsTheId(t *testing.T) {
	c := Change{Action: "change", Input: map[string]any{"product_id": 5.0, "quantity": 5.0}, Names: map[string]string{"product_id": "Blue vase"}}
	byID := c.byID()
	for field, want := range map[string]string{"Product": "Blue vase", "In stock": "", "Quantity": ""} {
		if got := c.inRow(field, "5", byID); got != want {
			t.Errorf("%s: %q, want %q", field, got, want)
		}
	}
	c.Input["order_id"] = 5.0
	if got := named("Order 5", c.byID()); got != "Order 5" {
		t.Errorf("the order is called %q", got)
	}
}

func TestDifferentIDsWithTheSameNameRemainDistinct(t *testing.T) {
	p := For(Change{Action: "assign", Input: map[string]any{"old_id": "user-a", "new_id": "user-b"}, Names: map[string]string{"old_id": "Sam", "new_id": "Sam"}})
	p.Build = func(map[string]any) (string, []connector.PreviewRow, error) {
		return "", []connector.PreviewRow{{Field: "Assignee", HasBefore: true, Before: "user-a", After: "user-b"}}, nil
	}
	row := p.Make(map[string]any{}, false, time.Now(), nil).Rows[0]
	if row.Before == row.After {
		t.Errorf("different accounts shown as equal: %+v", row)
	}
}

func TestSentencesUsePickedTitlesEmailsAndLogins(t *testing.T) {
	d, err := connector.NewDeclarative([]byte(`{"key":"x","kind":"declarative","language":20,"base_url":"conn.base","actions":{"assign":{
		"input_schema":{"type":"object","properties":{
			"ticket_ids":{"type":"array","items":{"type":"integer"},"x-kind":"ticket"},
			"group":{"type":"string","x-kind":"group","x-field":"title"},
			"login":{"type":"string","x-kind":"person","x-field":"login"},
			"emails":{"type":"array","items":{"type":"string"},"x-kind":"person","x-field":"email"}}},
		"preview":{"target":"string(size(input.ticket_ids))","rows":"[]"},
		"says":[{"if":"text(input.group) != ''","text":"Assign {target} tickets to {group}"},
			{"text":"Assign to {login} and notify {emails}"}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		input map[string]any
		want  string
	}{
		{map[string]any{"group": "Support"}, "Assign 4 tickets to Support"},
		{map[string]any{"group": "", "login": "alex", "emails": []any{"sam@example.org", "lee@example.org"}}, "Assign to alex and notify sam@example.org, lee@example.org"},
	} {
		tc.input["ticket_ids"] = []any{1, 2, 3, 4}
		got := For(Change{Connector: d, Action: "assign", Input: tc.input}).Does().English()
		if got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}
