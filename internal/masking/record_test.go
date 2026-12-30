// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func textSettings(level string, ex ...Exception) Settings {
	s := settings(level, ex...)
	s.Text = map[string]bool{"notes": true, "description": true, "note": true}
	return s
}

const englishNote = "The printer stops after the update and it is not working for the team."

func TestFreeTextIsHeldBack(t *testing.T) {
	tb := NewTable()
	got := Mask(map[string]any{"note": englishNote, "again": map[string]any{"note": englishNote}, "empty": map[string]any{"note": "  "}, "subject": "Printer"},
		tb, textSettings(Masked), "1", "", 0).(map[string]any)
	want := map[string]any{"text": "[text 1]", "characters": 70, "language": "en"}
	if !reflect.DeepEqual(got["note"], want) {
		t.Fatalf("note = %#v, want %#v", got["note"], want)
	}
	if !reflect.DeepEqual(got["again"].(map[string]any)["note"], want) {
		t.Errorf("the same text got another placeholder: %#v", got["again"])
	}
	if got["empty"].(map[string]any)["note"] != "  " {
		t.Errorf("empty text = %#v, want it as it is", got["empty"])
	}
	if got["subject"] != "[value 1]" {
		t.Errorf("a field that is not text = %#v, want [value 1]", got["subject"])
	}
	if tb.Reveal("[text 1]") != englishNote {
		t.Errorf("[text 1] does not give the text back")
	}
	if out, stopped := tb.RevealFor("[text 1]", "2", nil); len(stopped) != 1 || out != "[text 1]" {
		t.Errorf("the text was filled in on another connection")
	}
	if n := CountTexts(`{"text":"[text 1]","x":"[name 1]"}`); n != 1 {
		t.Errorf("CountTexts = %d, want 1", n)
	}
}

func TestFreeTextByRule(t *testing.T) {
	rec := map[string]any{"note": englishNote}
	floor := textSettings(Masked, Exception{"note", "", Real})
	floor.Floor = Masked
	cases := []struct {
		name string
		s    Settings
		sent bool
	}{
		{"layout holds it back", textSettings(Layout), false},
		{"real sends it", textSettings(Real), true},
		{"a real exception sends it", textSettings(Masked, Exception{"note", "", Real}), true},
		{"free text listed as plain stays free text", func() Settings { s := textSettings(Masked); s.Plain["note"] = true; return s }(), false},
		{"the floor holds it back", floor, false},
	}
	for _, c := range cases {
		got := Mask(rec, NewTable(), c.s, "", "", 0).(map[string]any)["note"]
		if sent := got == englishNote; sent != c.sent {
			t.Errorf("%s: got %#v", c.name, got)
		}
	}
}

func person() map[string]any {
	return map[string]any{
		"name": "Ada Example", "email": "ada@example.org", "phone": "+1 555 0100", "department": "Finance",
		"password": "x-secret-1",
		"notes": "Ada Example called from +1 555 0100. Ada says hi; mail ada@example.org. " +
			"Canada office in Finance. x-secret-1",
	}
}

func TestNamesHiddenReplacesTheRecordsOwnValues(t *testing.T) {
	s := textSettings(Masked, Exception{"notes", "", Record})
	got := Mask(person(), NewTable(), s, "1", "", 0).(map[string]any)
	want := "[name 1] called from [phone 1]. [name 1 part 1] says hi; mail [email 1]. " +
		"Canada office in Finance. " + Withheld
	if got["notes"] != want {
		t.Fatalf("notes =\n%q, want\n%q", got["notes"], want)
	}
	if got["name"] != "[name 1]" || got["email"] != "[email 1]" {
		t.Errorf("the fields do not share the text's placeholders: %#v", got)
	}
}

func TestNamesHiddenOnAFieldThatIsNotTextIsAPlaceholder(t *testing.T) {
	s := textSettings(Masked, Exception{"name", "", Record}, Exception{"notes", "", Record})
	got := Mask(person(), NewTable(), s, "1", "", 0).(map[string]any)
	if got["name"] != "[name 1]" {
		t.Errorf("name = %#v, want [name 1]", got["name"])
	}
	if n, _ := got["notes"].(string); !strings.HasPrefix(n, "[name 1] called from") {
		t.Errorf("notes = %q, want the name hidden", n)
	}
}

func TestNamesHiddenStaysInItsRecord(t *testing.T) {
	s := textSettings(Masked, Exception{"notes", "", Record})
	rows := []any{
		map[string]any{"name": "Ada Example", "notes": "Ada and Sam met."},
		map[string]any{"name": "Sam Doe", "notes": "Ada and Sam met."},
	}
	got := Mask(rows, NewTable(), s, "", "", 0).([]any)
	if n := got[0].(map[string]any)["notes"]; n != "[name 1 part 1] and Sam met." {
		t.Errorf("first record: %q", n)
	}
	if n := got[1].(map[string]any)["notes"]; n != "Ada and [name 2 part 1] met." {
		t.Errorf("second record: %q", n)
	}
}

// A person's value the chat already holds behind a placeholder keeps it in a text whose record
// does not hold it, such as a ticket's note that names its previous assignee.
func TestNamesHiddenKeepsTheChatsPlaceholders(t *testing.T) {
	s := textSettings(Masked, Exception{"note", "", Record})
	tb := NewTable()
	Mask(map[string]any{"assignee_email": "sam.doe@example.com", "status": "Sam Doe"}, tb, s, "1", "", 0)
	got := Mask(map[string]any{"assignee_email": "ada@example.com",
		"note": "Passed on by sam.doe@example.com; Sam Doe agreed. Status ok."}, tb, s, "1", "", 0).(map[string]any)
	if want := "Passed on by [email 1]; Sam Doe agreed. Status ok."; got["note"] != want {
		t.Errorf("note = %q, want %q", got["note"], want)
	}
}

func TestNamesHiddenInListValues(t *testing.T) {
	s := textSettings(Masked, Exception{"description", "", Record})
	s.Schemas = directorySchemas
	entry := map[string]any{
		"dn": "uid=ada,ou=people,dc=example,dc=org",
		"attributes": map[string]any{
			"cn":          []any{"Ada Example"},
			"mail":        []any{"ada@example.org"},
			"description": []any{"Account of Ada", "Mail ada@example.org for keys"},
		},
	}
	got := Mask(entry, NewTable(), s, directory, "", 0).(map[string]any)
	desc := got["attributes"].(map[string]any)["description"]
	want := []any{"Account of [name 1 part 1]", "Mail [email 1] for keys"}
	if !reflect.DeepEqual(desc, want) {
		t.Errorf("description = %#v, want %#v", desc, want)
	}
}

func TestNamesHiddenUnderTheFloorIsHeldBack(t *testing.T) {
	s := textSettings(Masked, Exception{"notes", "", Record})
	s.Floor = Masked
	got := Mask(person(), NewTable(), s, "", "", 0).(map[string]any)
	if _, ok := got["notes"].(map[string]any); !ok {
		t.Errorf("notes = %#v, want the text held back", got["notes"])
	}
	if l := s.Loosened(); !slices.Contains(l, "notes=record") {
		t.Errorf("Loosened = %v, want notes=record", l)
	}
}

func TestFromKeepsRecord(t *testing.T) {
	s := From(&agentv2.Masking{Level: Masked, Exceptions: []*agentv2.MaskingException{
		{Field: "notes", Rule: Record}, {Field: "x", Rule: "sometimes"},
	}}, "")
	if len(s.Exceptions) != 1 || s.Exceptions[0].Rule != Record {
		t.Errorf("exceptions = %#v", s.Exceptions)
	}
}

func TestWholeWordMatching(t *testing.T) {
	got := replaceKnown("Ada, Canada and ADA.", []string{"Ada"}, map[string]bool{fold("Ada"): true},
		func(_, _ string) string { return "[x]" })
	if got != "[x], Canada and [x]." {
		t.Errorf("got %q", got)
	}
}

func TestLanguage(t *testing.T) {
	cases := map[string]string{
		englishNote: "en",
		"Der Drucker funktioniert nach dem Update nicht und die Kollegen sind auch betroffen.": "de",
		"Le client ne peut pas se connecter depuis la mise à jour et il attend une réponse.":   "fr",
		"El cliente no puede entrar desde la actualización y espera una respuesta para hoy.":   "es",
		"Принтер не работает после обновления, и пользователи уже ждут ответа.":                "ru",
		"プリンターが更新後に動きません。":                                                                     "ja",
		"업데이트 후 프린터가 작동하지 않습니다.":                                                               "ko",
		"Printer broken":       "",
		"Привет hello friends": "",
	}
	for text, want := range cases {
		if got := Language(text); got != want {
			t.Errorf("Language(%q) = %q, want %q", text, got, want)
		}
	}
}

// Passing back a text with part placeholders writes the text as it was: each part fills in to
// the word as written, case included.
func TestNamesHiddenPartsFillInAsWritten(t *testing.T) {
	s := textSettings(Masked, Exception{"note", "", Record})
	note := "Ada asked sam@test.org; Ada Example agreed; ADA and ada again"
	tb := NewTable()
	got := Mask(map[string]any{"name": "Ada Example", "email": "ada.example@example.org", "note": note},
		tb, s, "1", "", 0).(map[string]any)
	masked := got["note"].(string)
	if strings.Contains(strings.ToLower(masked), "ada") {
		t.Fatalf("note = %q, still names the person", masked)
	}
	if back := tb.Reveal(masked); back != note {
		t.Errorf("revealed = %q, want %q", back, note)
	}
	parts := map[string]bool{}
	for _, tok := range Tokens(masked) {
		if whole, _, ok := partOf(tok); ok {
			if whole != "[name 1]" {
				t.Errorf("part %s is not under [name 1]", tok)
			}
			parts[tok] = true
		}
	}
	if len(parts) != 3 {
		t.Errorf("note = %q, want three part placeholders (Ada, ADA, ada)", masked)
	}
}

// A word of an email stands for that word, not for the whole email.
func TestNamesHiddenEmailPartIsTheWord(t *testing.T) {
	s := textSettings(Masked, Exception{"note", "", Record})
	tb := NewTable()
	note := "Ada asked about the invoice"
	got := Mask(map[string]any{"requester_email": "ada.example@example.org", "note": note}, tb, s, "1", "", 0).(map[string]any)
	if got["note"] != "[email 1 part 1] asked about the invoice" {
		t.Fatalf("note = %q", got["note"])
	}
	if back := tb.Reveal(got["note"]); back != note {
		t.Errorf("revealed = %q, want %q", back, note)
	}
}

// A table read back keeps its parts: the same word gets the same part, a new value the next
// number, and a field whose whole value equals a part gets a placeholder of its own.
func TestPartsSurviveParseTable(t *testing.T) {
	s := textSettings(Masked, Exception{"note", "", Record})
	tb := NewTable()
	Mask(map[string]any{"email": "ada.example@example.org", "note": "Ada asked"}, tb, s, "1", "", 0)
	raw, err := json.Marshal(tb.Map())
	if err != nil {
		t.Fatal(err)
	}
	tb, err = ParseTable(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := Mask(map[string]any{"email": "ada.example@example.org", "note": "Ada again"}, tb, s, "1", "", 0).(map[string]any)
	if got["note"] != "[email 1 part 1] again" {
		t.Errorf("note = %q, want the part reused", got["note"])
	}
	if tok := tb.Token("sam@example.org", "email"); tok != "[email 2]" {
		t.Errorf("new email = %s, want [email 2]", tok)
	}
	if tok := tb.Token("Ada", "name"); tok != "[name 1]" {
		t.Errorf("a field holding Ada = %s, want [name 1]", tok)
	}
}

// A part is never looked for outside its record's text.
func TestHideKnownSkipsParts(t *testing.T) {
	s := textSettings(Masked, Exception{"note", "", Record})
	tb := NewTable()
	Mask(map[string]any{"name": "Sam Doe", "note": "Sam wrote"}, tb, s, "1", "", 0)
	if got := tb.HideKnown("the same Sam"); got != "the same Sam" {
		t.Errorf("HideKnown = %q", got)
	}
}

func TestPartPlaceholders(t *testing.T) {
	if k := KindOf("[email 2 part 1]"); k != "email" {
		t.Errorf("KindOf = %q", k)
	}
	if got := Tokens("x [email 2 part 1] y"); !reflect.DeepEqual(got, []string{"[email 2 part 1]"}) {
		t.Errorf("Tokens = %v", got)
	}
	s := textSettings(Masked, Exception{"note", "", Record})
	tb := NewTable()
	Mask(map[string]any{"email": "ada.example@example.org", "note": "Ada asked"}, tb, s, "1", "", 0)
	_, stopped := tb.RevealFor("[email 1 part 1]", "2", nil)
	if len(stopped) != 1 || stopped[0].Kind != "email" {
		t.Errorf("stopped = %#v", stopped)
	}
}

func TestNamesHiddenReplacesValuesSentWithHints(t *testing.T) {
	s := textSettings(Masked, Exception{"email", "", Hints}, Exception{"name", "", Hints}, Exception{"notes", "", Record})
	got := Mask(person(), NewTable(), s, "1", "", 0).(map[string]any)
	want := "[name 1] called from [phone 1]. [name 1 part 1] says hi; mail [email 1]. " +
		"Canada office in Finance. " + Withheld
	if got["notes"] != want {
		t.Errorf("notes =\n%q, want\n%q", got["notes"], want)
	}
	if e, _ := got["email"].(map[string]any); e["value"] != "[email 1]" {
		t.Errorf("email = %#v, want its placeholder [email 1] with hints", got["email"])
	}
}

func TestScriptOriginsDoNotGrowWithReadsOrFlows(t *testing.T) {
	table := NewTable()
	table.Adopt("[mail 1]", "person@example.org", []string{"a"})
	table.AddOrigins("[mail 1]", []string{"b"})
	table.Adopt("[mail 1]", "someone@example.org", []string{"b"})
	table.Adopt("[password 1]", "secret", []string{"a"})
	if table.Len() != 1 || table.Reveal("[mail 1]") != "person@example.org" {
		t.Fatal(table.Map())
	}
	if _, stopped := table.RevealFor("[mail 1]", "b", func(string, string, string) bool { return true }); len(stopped) != 1 {
		t.Fatal(stopped)
	}
	if tok := table.Token("person@example.org", "email"); tok != "[email 1]" {
		t.Fatal(tok)
	}
}
