// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
)

// checkTexts checks each text of p in another form shows the same English, and that the
// summary, the first row's field and the undo note read differently in Romanian.
func checkTexts(t *testing.T, name string, p *approval.Preview) {
	t.Helper()
	same := func(what string, m *i18n.Msg, text string) {
		if m != nil && m.English() != text {
			t.Errorf("%s: %s reads %q in English, the preview %q", name, what, m.English(), text)
		}
	}
	same("summary", p.SummaryMsg, p.Summary)
	same("undo", p.UndoMsg, p.UndoHow)
	for _, r := range p.Rows {
		same("field", r.FieldMsg, r.Field)
		same("before", r.BeforeMsg, r.Before)
		same("after", r.AfterMsg, r.After)
	}
	module := func(s string) string { return i18n.T("ro", s) }
	for what, m := range map[string]*i18n.Msg{"summary": p.SummaryMsg, "undo": p.UndoMsg, "field": p.Rows[0].FieldMsg} {
		if m == nil || m.In("ro", module) == m.English() {
			t.Errorf("%s: the %s is not translated: %+v", name, what, m)
		}
	}
}

func TestPreviewsCanBeShownInOtherLanguages(t *testing.T) {
	now := time.Now()
	read := entry(map[string]any{"lockoutTime": []any{"1"}, "displayName": []any{"Priya Nair"}})
	group := "cn=Finance,ou=groups,dc=example,dc=org"
	checkTexts(t, "unlock", ldapChange("unlock", map[string]any{"dn": priya}).Make(read, false, now, nil))
	checkTexts(t, "group", ldapChange("group_add_member", map[string]any{"group_dn": group, "member_dn": priya}).
		Make(entry(nil), false, now, nil))
	checkTexts(t, "password", ldapChange("set_password", map[string]any{"dn": priya}).Make(read, false, now, nil))
	del := For(Change{Connector: connector.HTTP{}, Connection: "Example API", Action: "request",
		Input: map[string]any{"method": "DELETE", "path": "/users/7"}}).Make(nil, false, now, nil)
	checkTexts(t, "delete", del)

	got := ldapChange("unlock", map[string]any{"dn": priya}).Make(read, false, now, nil)
	if s := got.SummaryMsg.In("ro", nil); s != "Deblochează contul lui Priya Nair (Example Directory)" {
		t.Errorf("summary in Romanian: %q", s)
	}
	if r := got.Rows[0]; r.BeforeMsg.In("ro", nil) != "blocat" || r.AfterMsg.In("ro", nil) != "deblocat" {
		t.Errorf("row in Romanian: %q → %q", r.BeforeMsg.In("ro", nil), r.AfterMsg.In("ro", nil))
	}
}

func TestPreviewTextsHoldOnlyWhatThePreviewShows(t *testing.T) {
	read := entry(map[string]any{"lockoutTime": []any{"1"}, "displayName": []any{"Priya Nair"}})
	hide := func(s string) string { return strings.ReplaceAll(s, "Priya Nair", "[PERSON_1]") }
	got := ldapChange("unlock", map[string]any{"dn": priya}).Make(read, false, time.Now(), hide)
	if s := got.SummaryMsg.In("ro", nil); !strings.Contains(s, "[PERSON_1]") || strings.Contains(s, "Priya") {
		t.Fatalf("summary in Romanian: %q", s)
	}
	// A text whose parts hide no value on their own, though the whole holds one, is dropped.
	m := i18n.F("Change %s %s", i18n.V("Priya"), i18n.V("Nair"))
	if kept(&m, hide, "Change [PERSON_1]") != nil || kept(&m, nil, "Change Priya") != nil {
		t.Fatal("a text that reads differently is kept")
	}
	if v := i18n.V("Priya Nair"); kept(&v, nil, "Priya Nair") != nil {
		t.Fatal("a plain value is kept twice")
	}
}
