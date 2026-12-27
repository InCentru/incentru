// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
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

// The app tells an integration this incentru is too old for from one that can't be had at all.
func TestIntegrationEntryNeedsANewerIncentru(t *testing.T) {
	const ntfy = "../../internal/connector/modules/ntfy"
	m := testmarket.New(t)
	next := m.PublishWith(t, testmarket.Module(t, ntfy, "9.1.0"), func(r *marketplace.Release) { r.Language = contract.LanguageVersion + 1 })
	now := m.Publish(t, testmarket.Module(t, ntfy, "9.0.0"))
	entry := func(withdrawn map[string]string, rels ...testmarket.Published) client.IntegrationEntry {
		t.Helper()
		m.PublishIndex(1, withdrawn, rels...)
		src := &integrations.Source{URL: m.URL(), Keys: m.Keys, CacheDir: t.TempDir()}
		ix, _, err := src.Index(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return integrationEntry(ix, &ix.Integrations[0], nil, connector.NewRegistry(), "en")
	}
	if e := entry(nil, next); !e.NeedsNewer || e.Latest != "" {
		t.Errorf("only a release for a newer incentru: %+v", e)
	}
	if e := entry(nil, next, now); e.NeedsNewer || e.Latest != "9.0.0" {
		t.Errorf("an older release runs: %+v", e)
	}
	if e := entry(map[string]string{"9.0.0": "It failed."}, now); e.NeedsNewer {
		t.Errorf("every release was withdrawn: %+v", e)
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
