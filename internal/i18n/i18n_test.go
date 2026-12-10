// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package i18n

import (
	"context"
	"testing"
)

func TestRomanianPluralForms(t *testing.T) {
	want := map[int]string{0: "few", 1: "one", 2: "few", 19: "few", 20: "other", 101: "few", 102: "few", 120: "other"}
	for n, f := range want {
		if got := Form("ro", n); got != f {
			t.Errorf("Form(ro, %d) = %q, want %q", n, got, f)
		}
	}
}

func TestTranslates(t *testing.T) {
	once.Do(func() {})
	catalogs = map[string]map[string]entry{"ro": {
		"Settings":   {text: "Setări"},
		"%d systems": {forms: map[string]string{"one": "%d sistem", "few": "%d sisteme", "other": "%d de sisteme"}},
		"Hello %s":   {text: "Salut %s"},
	}}
	if got := T("ro", "Settings"); got != "Setări" {
		t.Errorf("T = %q", got)
	}
	if got := T("ro", "Hello %s", "Ana"); got != "Salut Ana" {
		t.Errorf("T with args = %q", got)
	}
	if got := T("ro", "Not translated"); got != "Not translated" {
		t.Errorf("missing key = %q", got)
	}
	if got := T("de", "Settings"); got != "Settings" {
		t.Errorf("unknown language = %q", got)
	}
	for n, want := range map[int]string{1: "1 sistem", 3: "3 sisteme", 25: "25 de sisteme"} {
		if got := N("ro", n, "%d system", "%d systems", n); got != want {
			t.Errorf("N(ro, %d) = %q, want %q", n, got, want)
		}
	}
	if got := N("en", 1, "%d system", "%d systems", 1); got != "1 system" {
		t.Errorf("N(en, 1) = %q", got)
	}
	if got := Tc(WithLang(context.Background(), "ro"), "Settings"); got != "Setări" {
		t.Errorf("Tc = %q", got)
	}
	if Pick("fr-FR, ro-RO;q=0.8, en;q=0.5") != "ro" || Pick("fr") != "" {
		t.Error("Pick chose the wrong language")
	}
}
