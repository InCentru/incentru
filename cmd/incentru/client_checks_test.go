// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
)

func TestTestChecksReadsTheConnectorsChecks(t *testing.T) {
	got := testChecks("en", "staff", nil, []byte(`{"ok":true,"checks":[{"key":"up","ok":true,"title":"example.org answers in 0.4 seconds"},
		{"key":"cert","ok":null,"title":"The certificate could not be read"},{"key":"x","ok":false}]}`))
	if len(got) != 2 || got[0].Title != "example.org answers in 0.4 seconds" || got[0].OK == nil || !*got[0].OK || got[1].OK != nil {
		t.Errorf("checks = %+v", got)
	}
}

func TestTestChecksAreInTheRequestLanguage(t *testing.T) {
	out := []byte(`{"checks":[{"key":"reach","ok":true,"title":"Reached the mail server",
		"title_msg":{"key":"Reached the mail server"},
		"detail":"mail.example.org:587, without encryption",
		"detail_msg":{"key":"%s, without encryption","args":[{"value":"mail.example.org:587"}]}}]}`)
	if got := testChecks("ro", "staff", nil, out); len(got) != 1 || got[0].Title != "Serverul de e-mail a fost contactat" ||
		got[0].Detail != "mail.example.org:587, fără criptare" {
		t.Errorf("in Romanian: %+v", got)
	}
	if got := testChecks("en", "staff", nil, out); len(got) != 1 || got[0].Title != "Reached the mail server" ||
		got[0].Detail != "mail.example.org:587, without encryption" {
		t.Errorf("in English: %+v", got)
	}
}

func TestTestChecksUseTheConnectorsTranslations(t *testing.T) {
	mod := &connector.Module{Translations: map[string]map[string]string{"ro": {"Can't change people": "Nu poate modifica persoane", "Use another password.": "Folosește altă parolă."}}}
	out := []byte(`{"checks":[{"key":"allow.accounts","ok":false,"title":"Can't change people","fix":"Use another password."}]}`)
	if got := testChecks("ro", "staff", mod, out); len(got) != 1 || got[0].Title != "Nu poate modifica persoane" || got[0].Fix != "Folosește altă parolă." {
		t.Errorf("in Romanian: %+v", got)
	}
	if got := testChecks("en", "staff", mod, out); len(got) != 1 || got[0].Fix != "Use another password." {
		t.Errorf("in English: %+v", got)
	}
}

func TestRightsASystemSaysNothingAboutAreOneLine(t *testing.T) {
	got := testChecks("en", "staff", nil, []byte(`{"checks":[{"key":"reach","ok":true,"title":"Reached it"},
		{"key":"allow.create","ok":null,"title":"Couldn't tell whether it can create accounts"},
		{"key":"allow.groups","ok":null,"title":"Couldn't tell whether it can change group members"},
		{"key":"allow.password","ok":false,"title":"Can't set passwords","fix":"Ask for the right."}]}`))
	if len(got) != 3 || got[1].Title != "staff doesn't say what incentru may change there. You find out when you try." ||
		got[1].OK != nil || got[2].Fix != "Ask for the right." {
		t.Errorf("checks = %+v", got)
	}
}

func TestCountsAreWordsPeopleKnow(t *testing.T) {
	described := map[string]any{"naming_contexts": []any{"dc=example"}, "containers": []any{1, 2, 3}, "projects": []any{1, 2}}
	if got := plainCounts("en", []byte(`{"ok":true}`), described); len(got) != 1 || got[0] != (client.Count{Label: "Projects", N: 2}) {
		t.Errorf("described = %+v", got)
	}
	got := plainCounts("en", []byte(`{"counts":{"people":12,"groups":5}}`), described)
	if len(got) != 2 || got[0] != (client.Count{Label: "People", N: 12}) {
		t.Errorf("tested = %+v", got)
	}
	got = plainCounts("en", []byte(`{"counts":{"people":36000,"groups":5},"counts_capped":["people"]}`), described)
	if len(got) != 2 || !got[0].More || got[1].More {
		t.Errorf("a count that stopped early = %+v", got)
	}
}

func TestPrivacySampleIsInTheRequestLanguage(t *testing.T) {
	ops := testOps(t, nil)
	p, err := ops.MaskingPreview(i18n.WithLang(context.Background(), "ro"), client.MaskingEdit{Level: "masked"})
	if err != nil {
		t.Fatal(err)
	}
	notes, _ := p.Example[client.ExampleText].(string)
	masked, _ := p.Masked[client.ExampleText].(string)
	if !strings.HasPrefix(notes, "Ada Example a cerut acces") {
		t.Errorf("notes = %q", notes)
	}
	for _, v := range []string{"Ada Example", "+1 555 0100", "Sam Doe"} {
		if strings.Contains(masked, v) {
			t.Errorf("masked notes show %q: %q", v, masked)
		}
	}
}
