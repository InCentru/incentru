// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
)

func TestTestChecksReadsTheConnectorsChecks(t *testing.T) {
	got := testChecks("en", []byte(`{"ok":true,"checks":[{"key":"up","ok":true,"title":"example.org answers in 0.4 seconds"},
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
	if got := testChecks("ro", out); len(got) != 1 || got[0].Title != "Serverul de e-mail a fost contactat" ||
		got[0].Detail != "mail.example.org:587, fără criptare" {
		t.Errorf("in Romanian: %+v", got)
	}
	if got := testChecks("en", out); len(got) != 1 || got[0].Title != "Reached the mail server" ||
		got[0].Detail != "mail.example.org:587, without encryption" {
		t.Errorf("in English: %+v", got)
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
