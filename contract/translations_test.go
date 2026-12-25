// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"slices"
	"strings"
	"testing"
)

const translated = `{"key":"x","kind":"declarative","language":4,"base_url":"conn.base",
	"description":"Manage people.",
	"connection":{"fields":[{"key":"token","label":"Access token","help":"Paste it.","link":{"label":"Create one","url":"https://example.org"}}],
		"setup":["Open {name}."]},
	"tasks":[{"key":"list","title":"List people","request":"In {system}, list the people."}],
	"actions":{"a":{"title":"Add a person","description":"Adds a person.","undo_note":"Remove them by hand."}},
	%s}`

func parseTranslated(t *testing.T, translations string) (*Module, error) {
	t.Helper()
	return Parse([]byte(strings.Replace(translated, "%s", translations, 1)))
}

func TestParseReadsTranslations(t *testing.T) {
	m, err := parseTranslated(t, `"translations":{"ro":{"Manage people.":"Gestionează oameni.",
		"In {system}, list the people.":"În {system}, listează oamenii.","Gone text":"Text vechi"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.T("ro", "Manage people."); got != "Gestionează oameni." {
		t.Errorf("ro: %q", got)
	}
	for _, c := range [][2]string{{"ro", "Access token"}, {"de", "Manage people."}, {"en", "Manage people."}, {"", "Manage people."}} {
		if got := m.T(c[0], c[1]); got != c[1] {
			t.Errorf("%s %q: %q", c[0], c[1], got)
		}
	}
	if got := (*Module)(nil).T("ro", "x"); got != "x" {
		t.Errorf("nil module: %q", got)
	}
}

func TestParseRefusesBadTranslations(t *testing.T) {
	for translations, want := range map[string]string{
		`"translations":{"EN":{"a":"b"}}`:                                       "not a language code",
		`"translations":{"english":{"a":"b"}}`:                                  "not a language code",
		`"translations":{"en":{"a":"b"}}`:                                       `no "en" catalog`,
		`"translations":{"ro":{"Manage people.":""}}`:                           "empty translation",
		`"translations":{"ro":{"In {system}, list.":"În {sistem}, listează."}}`: "must keep the placeholders",
	} {
		if _, err := parseTranslated(t, translations); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", translations, err, want)
		}
	}
	raw := strings.Replace(translated, `"language":4,`, ``, 1)
	if _, err := Parse([]byte(strings.Replace(raw, "%s", `"translations":{"ro":{"a":"b"}}`, 1))); err == nil ||
		err.Error() != `translations needs "language": 4` {
		t.Errorf("no language: %v", err)
	}
	if _, err := Parse([]byte(`{"key":"x","kind":"wasm","translations":{"ro":{"a":"b"}}}`)); err == nil ||
		!strings.Contains(err.Error(), "declarative and built-in") {
		t.Errorf("wasm: %v", err)
	}
}

func TestTextsAreWhatAPersonReads(t *testing.T) {
	m, err := parseTranslated(t, `"translations":{}`)
	if err != nil {
		t.Fatal(err)
	}
	texts := m.Texts()
	for _, want := range []string{"Manage people.", "Access token", "Paste it.", "Create one", "Open {name}.",
		"List people", "In {system}, list the people.", "Add a person", "Remove them by hand."} {
		if !slices.Contains(texts, want) {
			t.Errorf("Texts has no %q: %q", want, texts)
		}
	}
	if slices.Contains(texts, "Adds a person.") {
		t.Errorf("Texts has the action's description, which the model reads")
	}
}

func TestTextsHaveTheWordsAPreviewShows(t *testing.T) {
	got := previewWords(`[{'field': 'Account', 'before': before.suspended ? 'suspended' : 'active', 'after': 'suspended'},
		{'field': 'Groups', 'after': [input.group, 'Staff'], 'before': input.op == 'replace' ? input.name : null}]`)
	if !slices.Equal(got, []string{"Account", "suspended", "active", "suspended", "Groups", "Staff"}) {
		t.Fatalf("previewWords: %q", got)
	}
	if previewWords("[{'field': ") != nil {
		t.Fatal("an expression that does not parse has words")
	}
}

func TestAlsoShownHasTheWordsOfTheChecks(t *testing.T) {
	m := &Module{Test: &Action{Output: `{'ok': true, 'note': 'Not shown', 'checks': [
		{'key': 'reach', 'ok': true, 'title': 'Reached it', ?'detail': optional.none()}, {'key': 'in', 'ok': true, 'title': 'Signed in as ' + who},
		probe('allow.accounts', can, 'Can change people', app ? "Can't: an app password" : "Can't change people", 'Ask for the right.', ['create_user'])]}`}}
	want := []string{"Ask for the right.", "Can change people", "Can't change people", "Can't: an app password", "Reached it"}
	if got := m.AlsoShown(); !slices.Equal(got, want) {
		t.Fatalf("AlsoShown: %q", got)
	}
}

func TestTextsHaveThoseInsideAnInput(t *testing.T) {
	m := &Module{Actions: map[string]*Action{"refund": {InputSchema: map[string]any{"properties": map[string]any{
		"lines": map[string]any{"title": "Lines", "items": map[string]any{"properties": map[string]any{
			"back": map[string]any{"title": "Put back", "x-help": "Returns it to stock.", "enum": []any{"no"}, "x-options": map[string]any{"no": "Leave out"}},
		}}},
	}}}}}
	for _, want := range []string{"Lines", "Put back", "Returns it to stock.", "Leave out"} {
		if !slices.Contains(m.Texts(), want) {
			t.Errorf("Texts has no %q: %q", want, m.Texts())
		}
	}
}
