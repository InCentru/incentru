// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/marketplace"
)

// The gallery shows an integration's description in the request's language when the index has it.
func TestIntegrationEntryDescriptionInTheRequestsLanguage(t *testing.T) {
	ix := &marketplace.Index{}
	e := &marketplace.IndexEntry{Key: "example_people", Name: "Example People", Description: "Manage people.",
		Descriptions: map[string]string{"ro": "Gestionează oameni."}}
	for lang, want := range map[string]string{"ro": "Gestionează oameni.", "en": "Manage people.", "de": "Manage people."} {
		if got := integrationEntry(ix, e, nil, connector.NewRegistry(), lang).Description; got != want {
			t.Errorf("%s: %q", lang, got)
		}
	}
}
