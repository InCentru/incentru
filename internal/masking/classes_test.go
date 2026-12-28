// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"fmt"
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

// profiled is a Schemas that profiles what it observes, as the agent does.
type profiled struct {
	classes  map[string]Classed
	profiles map[string]FieldProfile
	isNew    map[string]bool
	model    map[string]Classed
}

func (p *profiled) Classes(string) map[string]Classed { return p.classes }

func (p *profiled) Observe(_ string, v any) {
	if p.profiles == nil {
		p.profiles = map[string]FieldProfile{}
	}
	for f, fp := range ProfileResult(v) {
		p.profiles[f] = p.profiles[f].Add(fp)
	}
}

func (p *profiled) Evidence(string) map[string]Found {
	out := map[string]Found{}
	for f, fp := range p.profiles {
		c, kind, suggest := fp.Signal()
		found := Found{Values: c, Kind: kind, Suggest: suggest}
		if fp.NonEmpty >= 5 && fp.Found[DetectEmail] == 0 {
			found.NotKinds = []string{"email"}
		}
		out[f] = found
	}
	for f := range p.isNew {
		found := out[f]
		found.New = true
		out[f] = found
	}
	for f, c := range p.model {
		found := out[f]
		found.Model = c
		out[f] = found
	}
	return out
}

func TestValuesTightenABuiltInPlainFieldOnTheFirstResult(t *testing.T) {
	s := settings(Masked)
	s.Schemas = &profiled{}
	rec := map[string]any{"state": "ana@example.org"}
	if got := maskOne(s, "a", rec)["state"]; got != "[email 1]" {
		t.Fatalf("state went out as %v", got)
	}
	c := s.Class("state", "a")
	if c.Class != Personal || c.Source != SourceValues {
		t.Fatalf("%+v", c)
	}
	if ex := s.Explain("state", "a"); len(ex) != 2 || ex[0].Source != SourceValues || ex[1].Source != SourceBuiltIn {
		t.Fatalf("explain: %+v", ex)
	}
}

func TestValuesNeverLoosen(t *testing.T) {
	s := settings(Masked)
	p := &profiled{}
	s.Schemas = p
	for range 2 {
		maskOne(s, "a", map[string]any{"items": records(25, func(i int) any { return []string{"Main", "Annex"}[i%2] })})
	}
	if c := s.Class("f", "a"); c.Class != Personal {
		t.Fatalf("%+v", c)
	}
	if got := p.Evidence("a")["f"].Suggest; got != Organisational {
		t.Fatalf("suggest %q", got)
	}
}

func TestOwnerChoiceSwitchesValuesOff(t *testing.T) {
	s := settings(Masked)
	s.Schemas = &profiled{profiles: map[string]FieldProfile{"site": {Values: 3, NonEmpty: 3, Found: map[string]int{DetectEmail: 3}}},
		model: map[string]Classed{"site": {Class: Credential, Source: SourceModel}}}
	if c := s.Class("site", "a"); c.Class != Credential || c.Source != SourceModel {
		t.Fatalf("before: %+v", c)
	}
	s.Classes = []ClassChoice{{Field: "site", Conn: "a", Class: Organisational}}
	if c := s.Class("site", "a"); c.Class != Organisational || c.Source != SourceYou {
		t.Fatalf("after: %+v", c)
	}
	if c := s.Class("site", "b"); c.Class != Credential {
		t.Fatalf("another connection: %+v", c)
	}
}

func TestNewFieldIgnoresTheBuiltInLists(t *testing.T) {
	s := settings(Masked)
	s.Schemas = &profiled{isNew: map[string]bool{"status": true, "notes": true}}
	for _, f := range []string{"status", "notes"} {
		if c := s.Class(f, "a"); c.Class != Personal || c.Why != NewFieldWhy {
			t.Fatalf("%s: %+v", f, c)
		}
	}
	s.Classes = []ClassChoice{{Field: "status", Class: Organisational}}
	if c := s.Class("status", "a"); c.Class != Organisational {
		t.Fatalf("reviewed: %+v", c)
	}
}

func TestKindFromValues(t *testing.T) {
	s := settings(Masked)
	s.Schemas = &profiled{}
	if got := maskOne(s, "a", map[string]any{"contact": "ana@example.org"})["contact"]; got != "[email 1]" {
		t.Fatalf("contact: %v", got)
	}
	// a field named like an email that holds none gets no email placeholder
	rec := map[string]any{"items": records(6, func(i int) any { return fmt.Sprint("room ", i) })}
	for _, r := range rec["items"].([]any) {
		m := r.(map[string]any)
		m["mailbox"] = m["F"]
	}
	out := maskOne(s, "a", rec)["items"].([]any)
	if got := out[0].(map[string]any)["mailbox"]; got != "[value 1]" {
		t.Fatalf("mailbox: %v", got)
	}
}

func TestSchemaReportedOverModelOnATie(t *testing.T) {
	s := settings(Masked)
	s.Schemas = &profiled{classes: map[string]Classed{"x": {Class: Identifier, Source: SourceSchema}},
		model: map[string]Classed{"x": {Class: Identifier, Source: SourceModel}}}
	if c := s.Class("x", "a"); c.Source != SourceSchema {
		t.Fatalf("%+v", c)
	}
}

func TestDefaultRule(t *testing.T) {
	want := map[Class]string{Credential: Never, Personal: Standin, Identifier: Standin, FreeText: Standin, Organisational: Standin}
	for _, c := range ClassNames {
		if got := DefaultRule(c); got != want[c] {
			t.Errorf("DefaultRule(%s) = %s, want %s", c, got, want[c])
		}
	}
}

func TestANumberIsNotFreeTextByItsNameAlone(t *testing.T) {
	schemas := fixedSchemas{"site": {"comments": {Class: Organisational, Source: SourceConnector}}}
	set := func(change func(*Settings)) Settings {
		s := settings(Masked)
		s.Text = TextSet()
		s.Schemas = schemas
		if change != nil {
			change(&s)
		}
		return s
	}
	text := "Ana Pop called about her order"
	for _, c := range []struct {
		name, conn, field string
		value             any
		change            func(*Settings)
		shown             bool
	}{
		{"a number the connector says identifies nobody", "site", "comments", 7.0, nil, true},
		{"text in the same field", "site", "comments", text, nil, false},
		{"a number written as text", "site", "comments", "7", nil, false},
		{"a list of texts", "site", "comments", []any{text}, nil, false},
		{"the same name on a connection that does not class it", "other", "comments", 7.0, nil, false},
		{"a number in a field nothing classes", "site", "note", 7.0, nil, false},
		{"the owner chose free text", "site", "comments", 7.0, func(s *Settings) {
			s.Classes = []ClassChoice{{Field: "comments", Class: FreeText}}
		}, false},
		{"the owner hides the field", "site", "comments", 7.0, func(s *Settings) {
			s.Exceptions = []Exception{{Field: "comments", Rule: Standin}}
		}, false},
		{"the owner never sends the field", "site", "comments", 7.0, func(s *Settings) {
			s.Exceptions = []Exception{{Field: "comments", Rule: Never}}
		}, false},
		{"level layout", "site", "comments", 7.0, func(s *Settings) { s.Level = Layout }, false},
	} {
		got := maskOne(set(c.change), c.conn, map[string]any{c.field: c.value})[c.field]
		if shown := fmt.Sprint(got) == fmt.Sprint(c.value); shown != c.shown {
			t.Errorf("%s: sent %v", c.name, got)
		}
	}
}

func TestCounts(t *testing.T) {
	org := Classed{Class: Organisational, Source: SourceConnector}
	s := settings(Masked)
	s.Schemas = fixedSchemas{"shop": {"quantity": org, "comments": org, "number": org, "order_id": org, "orderId": org,
		"postcode": org, "sku": org, "phone": org, "customer": {Class: Personal, Source: SourceConnector}}}
	s.Text = TextSet()
	for field, want := range map[string]bool{"quantity": true, "comments": true, "number": false, "order_id": false, "orderId": false,
		"postcode": false, "sku": false, "phone": false, "customer": false, "sold": false} {
		if got := s.Counts(field, "shop"); got != want {
			t.Errorf("%s: %v", field, got)
		}
	}
	if s.Counts("quantity", "other") {
		t.Error("a field nothing classes counts")
	}
	hidden := s
	hidden.Exceptions = []Exception{{Field: "quantity", Rule: Standin}}
	if hidden.Counts("quantity", "shop") {
		t.Error("a field the owner hides counts")
	}
	s.Level = Layout
	if s.Counts("quantity", "shop") {
		t.Error("a field counts at level layout")
	}
}
