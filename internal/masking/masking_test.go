// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func settings(level string, ex ...Exception) Settings {
	s := Default("")
	s.Level = level
	s.Exceptions = ex
	return s
}

func TestRules(t *testing.T) {
	cases := []struct {
		name        string
		s           Settings
		field, conn string
		want        string
	}{
		{"layout hides a plain field", settings(Layout), "status", "", Standin},
		{"masked sends a plain field", settings(Masked), "Status", "", Real},
		{"masked hides another field", settings(Masked), "mail", "", Standin},
		{"real sends everything", settings(Real), "mail", "", Real},
		{"a secret is never sent", settings(Real, Exception{"password", "", Real}), "password", "", Never},
		{"a secret-shaped name too", settings(Real), "api_key", "", Never},
		{"the strictest exception wins", settings(Real, Exception{"mail", "", Real}, Exception{"mail", "", Never}), "mail", "", Never},
		{"an exception on its connection", settings(Masked, Exception{"mail", "7", Real}), "mail", "7", Real},
		{"not on another", settings(Masked, Exception{"mail", "7", Real}), "mail", "8", Standin},
		{"floor masked keeps level real masked", func() Settings { s := settings(Real); s.Floor = Masked; return s }(), "mail", "", Standin},
		{"floor masked still sends a plain field", func() Settings { s := settings(Real); s.Floor = Masked; return s }(), "status", "", Real},
		{"floor layout overrides a real exception", func() Settings { s := settings(Masked, Exception{"mail", "", Real}); s.Floor = Layout; return s }(), "mail", "", Standin},
	}
	for _, c := range cases {
		if got := c.s.Rule(c.field, c.conn); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestFrom(t *testing.T) {
	s := From(&agentv2.Masking{
		Level:       "nonsense",
		PlainFields: []string{"Office"},
		Exceptions: []*agentv2.MaskingException{
			{Field: "Mail", Rule: "real"}, {Field: "cn", Rule: "maybe"},
		},
	}, Masked)
	if s.Level != Layout || !s.Plain["office"] || len(s.Exceptions) != 1 || s.Exceptions[0].Field != "mail" {
		t.Fatalf("got %+v", s)
	}
	if got := s.Loosened(); !reflect.DeepEqual(got, []string{"mail=real"}) {
		t.Fatalf("loosened %v", got)
	}
}

func TestTokens(t *testing.T) {
	tb := NewTable()
	a := tb.Token("ada@example.org", "mail")
	if a != "[email 1]" || tb.Token("ada@example.org", "otherMail") != a {
		t.Fatalf("not stable: %s", a)
	}
	for field, want := range map[string]string{"cn": "[name 1]", "object_id": "[id 1]", "department": "[group 1]", "office": "[value 1]", "mobile": "[phone 1]"} {
		if got := tb.Token(field+"-value", field); got != want {
			t.Errorf("%s: got %s, want %s", field, got, want)
		}
	}
	// A table read back keeps numbering, and numbers come back as numbers.
	raw, _ := json.Marshal(tb.Map())
	tb2, err := ParseTable(raw)
	if err != nil {
		t.Fatal(err)
	}
	n := tb2.Token(json.Number("4021"), "employee_id")
	if n != "[id 2]" {
		t.Fatalf("got %s", n)
	}
	if got := tb2.Reveal(n); got != json.Number("4021") {
		t.Fatalf("revealed %#v", got)
	}
	if got := tb2.Reveal("write to [email 1] about [id 2]"); got != "write to ada@example.org about 4021" {
		t.Fatalf("revealed %q", got)
	}
}

func TestHideKnown(t *testing.T) {
	tb := NewTable()
	tb.Token("Ada", "cn")
	tb.Token("Ada Example", "displayName")
	tb.Token("ab", "cn")
	got := tb.HideKnown("Is ADA EXAMPLE the same as ada? ab")
	if got != "Is [name 2] the same as [name 1]? ab" {
		t.Fatalf("got %q", got)
	}
}

func TestHideKnownNeverRewritesAPlaceholder(t *testing.T) {
	tb := NewTable()
	tb.Token("ada@example.org", "mail")
	tb.Token("mail", "service")
	got := tb.HideKnown("ada@example.org uses mail")
	if got != "[email 1] uses [value 1]" {
		t.Fatalf("got %q", got)
	}
}

func TestMask(t *testing.T) {
	tb := NewTable()
	in := map[string]any{"mail": "ada@example.org", "password": "x", "enabled": true, "manager": nil, "status": "on"}
	got := Mask(in, tb, settings(Masked), "", "", 0)
	want := map[string]any{"mail": "[email 1]", "password": Withheld, "enabled": true, "manager": nil, "status": "on"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestMembersAreMasked(t *testing.T) {
	tb := NewTable()
	got := Mask(map[string]any{"members": []any{"cn=a,ou=x", "cn=b,ou=x"}, "count": 2}, tb, settings(Masked), "", "", 5).(map[string]any)
	m := got["members"].([]any)
	for i, v := range m {
		if s, _ := v.(string); !strings.HasPrefix(s, "[") || strings.Contains(s, "cn=") {
			t.Fatalf("member %d sent as %v", i, v)
		}
	}
	if m[0] == m[1] || got["count"] != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestLongListsAreCompact(t *testing.T) {
	var members []any
	for i := range 12 {
		m := map[string]any{"mail": "u" + strings.Repeat("x", i) + "@example.org", "cn": "user " + string(rune('a'+i))}
		if i == 3 {
			m["title"] = "lead"
		}
		members = append(members, m)
	}
	tb := NewTable()
	got := Mask(map[string]any{"members": members}, tb, settings(Masked), "", "", 5).(map[string]any)["members"].(map[string]any)
	if got["count"] != 12 || !reflect.DeepEqual(got["fields"], []string{"cn", "mail", "title"}) || len(got["rows"].([]any)) != 5 {
		t.Fatalf("got %v", got)
	}
	if tb.Len() != 11 { // 5 mails, 5 names and one title
		t.Fatalf("table has %d entries", tb.Len())
	}
}

func TestHideValuesNumbersTheValuesAsTheTextNamesThem(t *testing.T) {
	values := []string{"Jane Doe", "jdoe", "Jane", "ab", "unused"}
	got := HideValues("JDOE (Jane Doe) clashes with jdoe; ab is short", values)
	if want := "[value 1] ([value 2]) clashes with [value 1]; ab is short"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTrimPartialCutsTheStartOfAValue(t *testing.T) {
	values := []string{"jdoe@example.org", "other"}
	if got := TrimPartial("entry already exists: mail=JDOE@exa", values); got != "entry already exists: mail=" {
		t.Fatalf("got %q", got)
	}
	if got := TrimPartial("entry already exists", values); got != "entry already exists" {
		t.Fatalf("a text that ends in no value is kept, got %q", got)
	}
}
