// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// fixedSchemas gives the same classes per connection.
type fixedSchemas map[string]map[string]Classed

func (f fixedSchemas) Classes(conn string) map[string]Classed { return f[conn] }

func maskOne(s Settings, conn string, rec map[string]any) map[string]any {
	return Mask(rec, NewTable(), s, conn, "", 0).(map[string]any)
}

func TestBuiltInPlainIsOrganisational(t *testing.T) {
	s := settings(Masked)
	if c := s.Class("Status", "a"); c.Class != Organisational || c.Source != SourceBuiltIn {
		t.Fatalf("status: %+v", c)
	}
	if c := s.Class("nationalId", "a"); c.Class != Personal || c.Source != "" {
		t.Fatalf("an unknown field: %+v", c)
	}
	if got := maskOne(s, "a", map[string]any{"nationalId": "12345"})["nationalId"]; got != "[value 1]" {
		t.Fatalf("an unknown field went out: %v", got)
	}
}

func TestOwnerClassPerConnection(t *testing.T) {
	s := settings(Masked)
	s.Classes = []ClassChoice{{Field: "status", Conn: "a", Class: Personal}}
	rec := map[string]any{"status": "on leave after surgery"}
	if got := maskOne(s, "a", rec)["status"]; got == rec["status"] {
		t.Fatalf("status went out on a: %v", got)
	}
	if got := maskOne(s, "b", rec)["status"]; got != rec["status"] {
		t.Fatalf("status hidden on b: %v", got)
	}
	if c := s.Class("status", "a"); c.Source != SourceYou {
		t.Fatalf("source: %+v", c)
	}
}

func TestOwnerMakesFieldOrganisational(t *testing.T) {
	rec := map[string]any{"extensionAttribute5": "Sales EMEA"}
	s := settings(Masked)
	s.Classes = []ClassChoice{{Field: "extensionattribute5", Class: Organisational}}
	if got := maskOne(s, "a", rec)["extensionAttribute5"]; got != "Sales EMEA" {
		t.Fatalf("masked: %v", got)
	}
	s.Level = Layout
	if got := maskOne(s, "a", rec)["extensionAttribute5"]; got == "Sales EMEA" {
		t.Fatal("sent at layout")
	}
	s.Level, s.Floor = Masked, Layout
	if got := maskOne(s, "a", rec)["extensionAttribute5"]; got == "Sales EMEA" {
		t.Fatal("sent under a layout floor")
	}
}

func TestCredentialBeatsEverything(t *testing.T) {
	s := settings(Real, Exception{"pin", "", Real})
	s.Schemas = fixedSchemas{"a": {"pin": {Class: Credential, Source: SourceSchema, Why: "the directory marks it confidential"}}}
	s.Classes = []ClassChoice{{Field: "pin", Class: Organisational}}
	if got := maskOne(s, "a", map[string]any{"pin": "4711"})["pin"]; got != Withheld {
		t.Fatalf("pin: %v", got)
	}
	if c := s.Class("pin", "a"); c.Class != Credential || c.Source != SourceSchema {
		t.Fatalf("class: %+v", c)
	}
	if got := maskOne(s, "b", map[string]any{"pin": "4711"})["pin"]; got != "4711" {
		t.Fatalf("pin on another connection: %v", got)
	}
}

func TestIdentifierPlaceholder(t *testing.T) {
	s := settings(Masked)
	s.Schemas = fixedSchemas{"a": {"badge": {Class: Identifier, Source: SourceConnector, Why: ""}}}
	if got := maskOne(s, "a", map[string]any{"badge": "B-1001"})["badge"]; got != "[id 1]" {
		t.Fatalf("badge: %v", got)
	}
}

func TestOwnerTextClass(t *testing.T) {
	rec := map[string]any{"remarks": "Call Ada Example about the order.", "name": "Ada Example"}
	s := settings(Masked)
	s.Classes = []ClassChoice{{Field: "remarks", Conn: "a", Class: FreeText}}
	got := maskOne(s, "a", rec)["remarks"].(map[string]any)
	if got["text"] != "[text 1]" {
		t.Fatalf("remarks: %v", got)
	}
	s.Exceptions = []Exception{{"remarks", "a", Record}}
	if got := maskOne(s, "a", rec)["remarks"]; got != "Call [name 1] about the order." {
		t.Fatalf("remarks with record: %v", got)
	}
}

func TestStrictestSourceWins(t *testing.T) {
	s := settings(Masked)
	s.Schemas = fixedSchemas{"a": {"title": {Class: Identifier, Source: SourceConnector, Why: ""}}}
	s.Classes = []ClassChoice{{Field: "title", Class: Organisational}, {Field: "title", Conn: "a", Class: Personal}}
	if c := s.Class("title", "a"); c.Class != Personal || c.Source != SourceYou {
		t.Fatalf("a: %+v", c)
	}
	if c := s.Class("title", "b"); c.Class != Organisational {
		t.Fatalf("b: %+v", c)
	}
}

func TestFromReadsClasses(t *testing.T) {
	s := From(&agentv2.Masking{Level: Masked, Classes: []*agentv2.MaskingClass{
		{Field: " Remarks ", ConnectionId: "a", Class: "text"},
		{Field: "x", Class: "secretish"},
		{Field: "", Class: "personal"},
	}}, "")
	if len(s.Classes) != 1 || s.Classes[0] != (ClassChoice{"remarks", "a", FreeText}) {
		t.Fatalf("classes: %+v", s.Classes)
	}
}

func TestLoosenedUsesClasses(t *testing.T) {
	s := settings(Real, Exception{"region", "", Real})
	s.Floor = Masked
	s.Classes = []ClassChoice{{Field: "region", Class: Organisational}}
	for _, o := range s.Loosened() {
		if o == "region=real" {
			t.Fatalf("an organisational field is real under a masked floor: %v", s.Loosened())
		}
	}
	s.Classes = nil
	found := false
	for _, o := range s.Loosened() {
		found = found || o == "region=real"
	}
	if !found {
		t.Fatalf("Loosened = %v", s.Loosened())
	}
}
