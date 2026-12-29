// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import "testing"

func TestShowingAPlainFieldPreservesPersonalPlaceholders(t *testing.T) {
	s := Default("")
	s.Level = Layout
	table := NewTable()
	read := func(field string) any { return Mask("open", table, s, "c", field, 0) }
	tok := read("status")
	if tok == "open" {
		t.Fatal(tok)
	}
	s.Exceptions = []Exception{{Field: "status", Rule: Real}}
	if read("status") != "open" || table.Reveal(tok) != "open" {
		t.Fatal("the status should be visible and the old placeholder usable")
	}
	if read("name") != tok || read("status") != tok {
		t.Fatal("a name was shown")
	}
}

func TestSuggestible(t *testing.T) {
	s := Default("")
	s.Level = Layout
	for _, f := range []string{"status", "department"} {
		if !s.Suggestible(f, "c") {
			t.Fatal(f)
		}
	}
	for _, f := range []string{"name", "email", "id", "user_id", "comment", "password", "api_key", "order_number"} {
		if s.Suggestible(f, "c") {
			t.Fatal(f)
		}
	}
	// A connector can say that a number holds a department.
	s.Schemas = fixedSchemas{"c": {"departmentnumber": {Class: Organisational}, "ordernumber": {Class: Organisational}}}
	if !s.Suggestible("departmentNumber", "c") || s.Suggestible("orderNumber", "c") {
		t.Fatal("numbers")
	}
	s.Floor = Layout
	if s.Suggestible("status", "c") {
		t.Fatal("floor")
	}
	s.Floor = ""
	s.Exceptions = []Exception{{Field: "status", Rule: Standin}}
	if s.Suggestible("status", "c") {
		t.Fatal("exception")
	}
}

func TestSuggestibleByValues(t *testing.T) {
	s := Default("")
	s.Level = Layout
	s.Schemas = fixedSchemas{"c": {"nota": {Class: FreeText, Source: SourceConnector}, "marca": {Class: Personal, Source: SourceConnector}}}
	for _, f := range []string{"stare_cont", "c3", "hobby"} {
		if !s.SuggestibleByValues(f, "c") || s.Suggestible(f, "c") {
			t.Error(f)
		}
	}
	for _, f := range []string{"nota", "marca", "status", "owner", "created_by", "closedBy", "user", "email", "phone", "id", "account_id", "order_number", "password"} {
		if s.SuggestibleByValues(f, "c") {
			t.Error(f)
		}
	}
	s.Exceptions = []Exception{{Field: "c3", Conn: "c", Rule: Standin}}
	if s.SuggestibleByValues("c3", "c") {
		t.Error("exception")
	}
	s.Floor = Layout
	if s.SuggestibleByValues("stare_cont", "c") {
		t.Error("floor")
	}
}

func TestOnlyPlainFieldsCanLoseTheirPlaceholder(t *testing.T) {
	s := Default("")
	s.Level = Layout
	s.Exceptions = []Exception{{Field: "status", Rule: Real}, {Field: "state", Rule: Standin}}
	// A generic kind supplied by a connector cannot clear a personal field name.
	s.Schemas = fixedSchemas{"one": {"user_id": {Class: Organisational, Kind: "value"}}}
	for _, other := range []string{"type", "state", "name", "id", "user_id", "note", "computed", "restored"} {
		t.Run(other, func(t *testing.T) {
			table := NewTable()
			switch other {
			case "computed":
				table.Token("open", "value")
			case "restored":
				var err error
				table, err = ParseTable([]byte(`{"[value 1]":"open"}`))
				if err != nil {
					t.Fatal(err)
				}
			default:
				Mask("open", table, s, "one", other, 0)
			}
			if table.HideKnown("open") == "open" {
				t.Fatal("unmasked error text")
			}
			Mask("open", table, s, "two", "kind", 0)
			if got := Mask("open", table, s, "two", "status", 0); (got == "open") != (other == "type") {
				t.Fatalf("status = %v", got)
			}
		})
	}
}
