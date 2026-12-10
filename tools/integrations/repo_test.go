// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"slices"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func TestTranslationProblemsFindsStaleAndMissingTexts(t *testing.T) {
	m, err := contract.Parse([]byte(`{"key":"x","kind":"declarative","language":4,"base_url":"conn.base",
		"description":"Manage people.","connection":{"setup":["Open the admin page."]},
		"translations":{"ro":{"Manage people.":"Gestionează oameni.","Old text":"Text vechi"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`translations ro: "Old text" is not a text of the module`,
		`translations ro: no translation for "Open the admin page."`,
	}
	if got := translationProblems(m); !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}
