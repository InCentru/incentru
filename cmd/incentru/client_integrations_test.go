// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/integrations/testmarket"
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

func TestTheAppFindsAndInstallsAnUpdate(t *testing.T) {
	const ntfy = "../../internal/connector/modules/ntfy"
	m := testmarket.New(t)
	v9 := m.Publish(t, testmarket.Module(t, ntfy, "9.0.0"))
	v91 := m.Publish(t, testmarket.Module(t, ntfy, "9.1.0"))
	m.PublishIndex(1, nil, v9)
	getenv := useMarket(t, m)
	dir := getenv("INCENTRU_STATE_DIR")
	ops := &nodeOps{directory: dir, explicitDir: true, getenv: getenv, log: quietLog()}
	entry := func() client.IntegrationEntry {
		t.Helper()
		v, err := ops.Integrations(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(v.Entries, func(e client.IntegrationEntry) bool { return e.Key == "ntfy" })
		if i < 0 {
			t.Fatalf("ntfy is not listed: %+v", v)
		}
		return v.Entries[i]
	}

	if e := entry(); e.Update != "9.0.0" || e.Bundled == "" {
		t.Fatalf("no update offered over the bundled copy: %+v", e)
	}
	if _, err := ops.InstallIntegration(t.Context(), "ntfy", ""); err != nil {
		t.Fatal(err)
	}
	if e := entry(); e.Update != "" || e.Installed != "9.0.0" {
		t.Fatalf("after the update: %+v", e)
	}
	list, err := ops.Connectors(t.Context())
	if err != nil || !slices.ContainsFunc(list, func(c client.ConnectorInfo) bool { return c.Key == "ntfy" && c.Version == "9.0.0" }) {
		t.Fatalf("the app does not use the new version at once: %v", err)
	}

	// The kept index serves for a day; after that a newer release shows.
	m.PublishIndex(2, nil, v91, v9)
	if e := entry(); e.Update != "" {
		t.Fatalf("a fresh index was fetched again: %+v", e)
	}
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(filepath.Join(integrations.CacheDir(dir), "index.json"), old, old); err != nil {
		t.Fatal(err)
	}
	if e := entry(); e.Update != "9.1.0" {
		t.Fatalf("an old index was not fetched again: %+v", e)
	}
}
