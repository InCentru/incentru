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
		if p.Does != c.en || ro != c.ro || p.Summary != c.en+" (people)" {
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

func TestSentencesShowTitlesLoginsAndEmailsButNotIDs(t *testing.T) {
	d, err := connector.NewDeclarative([]byte(`{"key":"x","kind":"declarative","language":20,"base_url":"conn.base","actions":{"assign":{
		"input_schema":{"type":"object","properties":{
			"title":{"type":"string","x-kind":"group","x-field":"title"},
			"login":{"type":"string","x-kind":"person","x-field":"login"},
			"email":{"type":"string","x-kind":"group","x-field":"email"},
			"person":{"type":"string","x-kind":"person"},
			"people":{"type":"array","items":{"type":"string"},"x-kind":"person"},
			"logins":{"type":"array","items":{"type":"string"},"x-kind":"person","x-field":"login"},
			"group_ids":{"type":"array","items":{"type":"string","x-kind":"group","x-field":"title"}},
			"groups":{"type":"array","items":{"type":"string","x-kind":"group"}}}},
		"preview":{"target":"text(input.about)","rows":"[]"},
		"says":[
			{"if":"text(input.about) != ''","text":"Assign to {target}"},
			{"if":"text(input.title) != ''","text":"Assign to {title}"},
			{"if":"text(input.login) != ''","text":"Assign to {login}"},
			{"if":"text(input.email) != ''","text":"Assign to {email}"},
			{"if":"size(input.people) > 0","text":"Assign to {people}"},
			{"if":"size(input.logins) > 0","text":"Assign to {logins}"},
			{"if":"size(input.group_ids) > 0","text":"Assign to {group_ids}"},
			{"text":"Assign to {groups}"}],
		"defaults":{"about":"","title":"","login":"","email":"","people":[],"logins":[],"group_ids":[],"groups":[]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		input map[string]any
		want  string // "" when the sentence is not used
	}{
		{map[string]any{"title": "Support"}, "Assign to Support"},
		{map[string]any{"title": "2027"}, "Assign to 2027"},
		{map[string]any{"login": "alex"}, "Assign to alex"},
		{map[string]any{"login": "4711"}, ""},
		{map[string]any{"email": "sales@example.org"}, "Assign to sales@example.org"},
		{map[string]any{"email": "01abcde"}, ""},
		{map[string]any{"people": []any{"sam@example.org", "lee@example.org"}}, "Assign to sam@example.org, lee@example.org"},
		{map[string]any{"people": []any{"sam@example.org", "u-7"}}, ""},
		{map[string]any{"logins": []any{"sam", "lee"}}, "Assign to sam, lee"},
		{map[string]any{"group_ids": []any{"Support", "Sales"}}, "Assign to Support, Sales"},
		{map[string]any{"groups": []any{"g-1"}}, ""},
		{map[string]any{"about": "Support", "title": "Support"}, "Assign to Support"},
		{map[string]any{"about": "sam@example.org", "person": "sam@example.org"}, "Assign to sam@example.org"},
		{map[string]any{"about": "u-7", "person": "u-7"}, ""},
	} {
		c := Change{Connector: d, Action: "assign", Input: tc.input}
		got := ""
		if m, ok := c.sentence(Text(tc.input["about"])); ok {
			got = m.English()
		}
		if got != tc.want {
			t.Errorf("%v: %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestARowShowsTheNameOfAChoice(t *testing.T) {
	d, err := connector.NewDeclarative([]byte(`{"key":"x","kind":"declarative","language":20,"base_url":"conn.base","actions":{"add":{
		"input_schema":{"type":"object","properties":{"role":{"type":"string","title":"New role","enum":["end-user","agent"],
			"x-options":{"end-user":"End user","agent":"Agent"}},"note":{"type":"string","title":"Note"}}},
		"preview":{"target":"'Ann'","rows":"[{'field':'Role','before':'agent','after':text(input.role)},{'field':'Note','before':'','after':text(input.note)}]"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	p := For(Change{Connector: d, Action: "add", Input: map[string]any{"role": "end-user", "note": "agent"}}).Make(nil, false, time.Now(), nil)
	if len(p.Rows) != 2 || p.Rows[0].Before != "Agent" || p.Rows[0].After != "End user" || p.Rows[1].After != "agent" {
		t.Fatalf("rows: %+v", p.Rows)
	}
	if m := p.Rows[0].AfterMsg; m == nil || m.In("ro", func(string) string { return "Utilizator final" }) != "Utilizator final" {
		t.Errorf("the choice cannot be shown in another language: %+v", m)
	}
}
