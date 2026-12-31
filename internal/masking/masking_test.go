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

// directory is the connection whose connector classes fields as the LDAP module does.
const directory = "dir"

// directorySchemas give connection directory what the LDAP module says of its fields.
var directorySchemas = fixedSchemas{directory: {
	"cn": {Kind: "name"}, "uid": {Kind: "name"},
	"o":                {Class: Organisational, Source: SourceConnector},
	"ou":               {Class: Organisational, Source: SourceConnector},
	"departmentnumber": {Class: Organisational, Source: SourceConnector},
	"employeetype":     {Class: Organisational, Source: SourceConnector},
}}

// directorySettings are settings(level, ex...) with directorySchemas.
func directorySettings(level string, ex ...Exception) Settings {
	s := settings(level, ex...)
	s.Schemas = directorySchemas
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
	for field, want := range map[string]string{"displayName": "[name 1]", "object_id": "[id 1]", "team": "[group 1]", "office": "[value 1]", "mobile": "[phone 1]"} {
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
	tb.Token("Ada", "givenName")
	tb.Token("Ada Example", "displayName")
	tb.Token("ab", "givenName")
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

func TestOrganisationalUnitsAreSent(t *testing.T) {
	tb := NewTable()
	got := Mask(map[string]any{"departmentNumber": "Engineering", "cn": "Some Person"}, tb, directorySettings(Masked), directory, "", 0)
	want := map[string]any{"departmentNumber": "Engineering", "cn": "[name 1]"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestHiddenValuesStayHiddenInPlainFields(t *testing.T) {
	tb := NewTable()
	Mask(map[string]any{"mail": "ada@example.org", "cn": "Ion Example", "givenName": "Ion",
		"employeeNumber": json.Number("52000")}, tb, directorySettings(Masked), directory, "", 0)
	if tb.Len() != 4 {
		t.Fatalf("the table holds %v", tb.Map())
	}
	cases := []struct {
		field string
		in    any
		want  any
	}{
		{"department", "ada@example.org", "[email 1]"},
		{"department", "x ada@example.org y", "x [email 1] y"},
		{"department", "xADA@Example.orgy", "x[email 1]y"},
		{"o", "Team of Ion", "Team of [name 2]"},
		{"o", "Ion Example, Office", "[name 1], Office"},
		{"status", "pay 52000 EUR", "pay [value 1] EUR"},
		{"total", json.Number("52000"), "[value 1]"},
		{"total", 52000.0, "[value 1]"},
		// A one-word value matches as a whole word only.
		{"department", "Operations", "Operations"},
		{"total", json.Number("152000"), json.Number("152000")},
		{"status", "Engineering", "Engineering"},
	}
	for _, c := range cases {
		got := Mask(map[string]any{c.field: c.in}, tb, directorySettings(Masked), directory, "", 0)
		if want := map[string]any{c.field: c.want}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s %v: got %v, want %v", c.field, c.in, got, want)
		}
	}
	// Where values go out as they are, such as the platform's own words, the same holds.
	got := Mask(map[string]any{"error": "no entry for ada@example.org"}, tb, settings(Real), "", "", 0)
	if want := map[string]any{"error": "no entry for [email 1]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("at level real: got %v", got)
	}
}

func TestAValueHiddenInAResultIsHiddenAllOverIt(t *testing.T) {
	tb := NewTable()
	in := []any{
		map[string]any{"department": "ada@example.org", "status": "Ada Example"},
		map[string]any{"mail": "ada@example.org", "department": "Engineering"},
	}
	got := Mask(in, tb, settings(Masked), "", "", 0)
	want := []any{
		map[string]any{"department": "[email 1]", "status": "Ada Example"},
		map[string]any{"mail": "[email 1]", "department": "Engineering"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if tb.Len() != 1 {
		t.Fatalf("a value seen only in a plain field went into the table: %v", tb.Map())
	}
}

func TestAHiddenValueInAPlainFieldRecordsItsConnection(t *testing.T) {
	tb := NewTable()
	Mask(map[string]any{"mail": "ada@example.org"}, tb, settings(Masked), "crm", "", 0)
	got := Mask(map[string]any{"department": "ada@example.org"}, tb, settings(Masked), "hr", "", 0)
	if want := map[string]any{"department": "[email 1]"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if from := tb.From("[email 1]"); !reflect.DeepEqual(from, []string{"crm", "hr"}) {
		t.Fatalf("from %v", from)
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

func TestMaskRecordsWhereValuesCameFrom(t *testing.T) {
	tab := NewTable()
	s := Default("")
	Mask(map[string]any{"mail": "ann@example.com", "phone": "555-0100"}, tab, s, "dir", "", 0)
	Mask(map[string]any{"requester": "ann@example.com"}, tab, s, "desk", "", 0)
	if got := tab.From("[email 1]"); !reflect.DeepEqual(got, []string{"desk", "dir"}) {
		t.Fatalf("email from %v", got)
	}
	if got := tab.From("[phone 1]"); !reflect.DeepEqual(got, []string{"dir"}) {
		t.Fatalf("phone from %v", got)
	}
	if KindOf("[phone 1]") != "phone" || KindOf("x [phone 1]") != "" || KindOf("[nope 1]") != "" {
		t.Fatal("KindOf")
	}
}

func TestRevealForFillsInOnlyWhereAllowed(t *testing.T) {
	tab := NewTable()
	s := Default("")
	Mask(map[string]any{"mail": "ann@example.com", "phone": "555-0100"}, tab, s, "dir", "", 0)
	orphan := tab.Token("Bo Example", "name") // a value with no recorded origin
	emailsToDesk := func(from, to, kind string) bool { return from == "dir" && to == "desk" && kind == "email" }
	in := map[string]any{"note": "call [phone 1] or mail [email 1]", "list": []any{"[email 1]", map[string]any{"p": "[phone 1]"}},
		"other": "[value 9]"}

	out, stopped := tab.RevealFor(in, "dir", nil)
	if len(stopped) != 0 || out.(map[string]any)["note"] != "call 555-0100 or mail ann@example.com" {
		t.Fatalf("own connection: %v %v", out, stopped)
	}
	out, stopped = tab.RevealFor(in, "desk", emailsToDesk)
	want := []Stopped{{Token: "[phone 1]", Kind: "phone", From: []string{"dir"}, To: []string{"desk"}}}
	if !reflect.DeepEqual(stopped, want) {
		t.Fatalf("stopped %+v", stopped)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "555-0100") || !strings.Contains(string(raw), "ann@example.com") ||
		!strings.Contains(string(raw), "[value 9]") {
		t.Fatalf("revealed %s", raw)
	}
	if _, stopped = tab.RevealFor(map[string]any{"x": "[email 1]"}, "desk", emailsToDesk); len(stopped) != 0 {
		t.Fatalf("allowed kind stopped: %+v", stopped)
	}
	if _, stopped = tab.RevealFor(orphan, "dir", emailsToDesk); len(stopped) != 1 || stopped[0].From != nil {
		t.Fatalf("a value of unknown origin: %+v", stopped)
	}
}

func TestTokensAndSubset(t *testing.T) {
	tab := NewTable()
	a := tab.Token("Ada Example", "name")
	b := tab.Token("ada@example.org", "email")
	text := "Write to " + a + " at " + b + ", then " + a + " again; [name 99] is unknown."
	got := Tokens(text)
	if len(got) != 3 || got[0] != a || got[1] != b || got[2] != "[name 99]" {
		t.Fatalf("Tokens = %v", got)
	}
	sub := tab.Subset(got)
	if len(sub) != 2 || sub[a] != "Ada Example" || sub[b] != "ada@example.org" {
		t.Fatalf("Subset = %v", sub)
	}
}

func TestRevealWhereNeedsEveryReachedConnection(t *testing.T) {
	tab := NewTable()
	mail := tab.token("ada@example.org", "mail", "A")
	tab.AddOrigins(mail, []string{"B"})
	phone := tab.token("+1 555 0100", "phone", "A")
	reach := func(ptr string) ([]string, bool) {
		if Covers("/x", ptr) {
			return []string{"A", "B"}, true
		}
		return []string{"A"}, true
	}
	emailsAB := func(from, to, kind string) bool { return from == "A" && to == "B" && kind == "email" }
	out, stopped := tab.RevealWhere(map[string]any{"x": []any{mail, phone}, "y": phone}, reach, emailsAB)
	want := []Stopped{{Token: phone, Kind: "phone", From: []string{"A"}, To: []string{"B"}}}
	if !reflect.DeepEqual(stopped, want) {
		t.Fatalf("stopped %+v", stopped)
	}
	got := out.(map[string]any)
	if x := got["x"].([]any); x[0] != "ada@example.org" || x[1] != phone || got["y"] != "+1 555 0100" {
		t.Fatalf("out %v", out)
	}
}

func TestRevealWhereFillsInNothingWhereTheReachIsUnknown(t *testing.T) {
	tab := NewTable()
	mail := tab.token("ada@example.org", "mail", "A")
	reach := func(ptr string) ([]string, bool) {
		if ptr == "/known" {
			return []string{"A"}, true
		}
		return nil, false
	}
	out, stopped := tab.RevealWhere(map[string]any{"known": mail, "other": "to " + mail}, reach, nil)
	if len(stopped) != 1 || stopped[0].Token != mail || stopped[0].To != nil {
		t.Fatalf("stopped %+v", stopped)
	}
	if got := out.(map[string]any); got["other"] != "to "+mail {
		t.Fatalf("out %v", out)
	}
}

func TestRevealWhereFillsInWhereNoConnectionIsReached(t *testing.T) {
	tab := NewTable()
	mail := tab.token("ada@example.org", "mail", "A")
	orphan := tab.Token("run_42", "id")
	none := func(string) ([]string, bool) { return []string{}, true }
	out, stopped := tab.RevealWhere([]any{mail, orphan}, none, nil)
	if len(stopped) != 0 || !reflect.DeepEqual(out, []any{"ada@example.org", "run_42"}) {
		t.Fatalf("out %v, stopped %+v", out, stopped)
	}
	somewhere := func(string) ([]string, bool) { return []string{"A"}, true }
	if _, stopped = tab.RevealWhere(orphan, somewhere, nil); len(stopped) != 1 || stopped[0].From != nil {
		t.Fatalf("a value with no origin went to a connection: %+v", stopped)
	}
}

func TestAttributeTakesTheLongestPointer(t *testing.T) {
	tab := NewTable()
	s := Settings{Level: Masked}
	data := map[string]any{"output": map[string]any{"a/b": "ada@example.org", "who": "Ada Example"},
		"list": []any{map[string]any{"mail": "x1@example.org"}, map[string]any{"mail": "x2@example.org"}}}
	Mask(data, tab, s, "", "", 1)
	tab.Attribute(map[string]any{"data": data}, map[string][]string{
		"":                  {"9"},
		"/data/output":      {"7"},
		"/data/output/a~1b": {"3"},
	})
	mail, name := tab.byVal[valueKey("ada@example.org")], tab.byVal[valueKey("Ada Example")]
	if got := tab.From(mail); !reflect.DeepEqual(got, []string{"3"}) {
		t.Fatalf("a~1b %v", got)
	}
	if got := tab.From(name); !reflect.DeepEqual(got, []string{"7"}) {
		t.Fatalf("who %v", got)
	}
	if got := tab.From(tab.byVal[valueKey("x1@example.org")]); !reflect.DeepEqual(got, []string{"9"}) {
		t.Fatalf("list row %v", got)
	}
	if _, sent := tab.byVal[valueKey("x2@example.org")]; sent {
		t.Fatal("a row the model was not sent got a placeholder")
	}
}

func TestAttributeFindsValuesInsideText(t *testing.T) {
	tab := NewTable()
	mail := tab.token("ada@example.org", "mail", "")
	name := tab.token("Ann Example", "name", "")
	tab.Attribute(map[string]any{"data": map[string]any{
		"note": "Write to ADA@example.org about the annual report",
		"who":  "Ann Examples",
	}}, map[string][]string{"/data/note": {"3"}, "/data/who": {"7"}})
	if got := tab.From(mail); !reflect.DeepEqual(got, []string{"3"}) {
		t.Fatalf("value inside text %v", got)
	}
	if got := tab.From(name); len(got) != 0 {
		t.Fatalf("a value that is only part of a word got origins %v", got)
	}
}

func TestOriginsRoundTrip(t *testing.T) {
	tab := NewTable()
	tab.token("ada@example.org", "mail", "7")
	tab.token("run_42", "id", "")
	raw, _ := json.Marshal(tab.Map())
	back, err := ParseTable(raw)
	if err != nil {
		t.Fatal(err)
	}
	for tok, from := range tab.Origins() {
		back.AddOrigins(tok, from)
	}
	back.AddOrigins("[email 9]", []string{"1"})
	if !reflect.DeepEqual(back.Origins(), map[string][]string{"[email 1]": {"7"}}) {
		t.Fatalf("origins %v", back.Origins())
	}
}

func TestCopyHidesEveryPersonalValue(t *testing.T) {
	s := Default("")
	s.Level = Real
	s.Copy = true
	s.LeftOut = "[left out]"
	got := maskOne(s, "a", map[string]any{
		"mail": "ana@example.org", "status": "active", "password": "hunter22",
		"comment": "Ana Pop asked for a new laptop", "name": "Ana Pop",
	})
	if got["mail"] != "[email 1]" || got["status"] != "active" || got["password"] != "[left out]" {
		t.Fatalf("got %v", got)
	}
	if c, _ := got["comment"].(string); strings.Contains(c, "Ana") || !strings.Contains(c, "laptop") {
		t.Fatalf("comment %q", got["comment"])
	}
}

func TestForkHidesTheSameAndLearnsApart(t *testing.T) {
	table := NewTable()
	record := func(mail, note string) map[string]any { return map[string]any{"email": mail, "note": note} }
	Mask(record("ann@example.org", ""), table, Default(""), "a", "", 0)
	before := len(table.Map())

	fork := table.Fork()
	out := text(Mask(record("bob@example.org", "ask ann@example.org"), fork, Default(""), "b", "", 0))
	if strings.Contains(out, "ann@") || strings.Contains(out, "bob@") {
		t.Fatalf("the copy shows a value: %s", out)
	}
	if len(fork.Map()) <= before {
		t.Fatal("the copy learned nothing")
	}
	if len(table.Map()) != before {
		t.Fatalf("the table learned from its copy: %v", table.Map())
	}
}

func text(v any) string { b, _ := json.Marshal(v); return string(b) }
