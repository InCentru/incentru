// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package integrations

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/integrations/testmarket"
	"github.com/InCentru/incentru/internal/marketplace"
)

const helpdesk = "../connector/testdata/modules/example_helpdesk"

func source(t *testing.T, m *testmarket.Market) *Source {
	return &Source{URL: m.URL(), CacheDir: filepath.Join(t.TempDir(), "cache"), Keys: m.Keys}
}

func TestInstallVerifiesAndLoads(t *testing.T) {
	m := testmarket.New(t)
	v1 := m.Publish(t, testmarket.Module(t, helpdesk, "1.0.0"))
	v2 := m.Publish(t, testmarket.Module(t, helpdesk, "1.1.0"))
	m.PublishIndex(1, nil, v2, v1)
	src, dir := source(t, m), t.TempDir()

	res, err := Install(context.Background(), src, dir, "example_helpdesk", "")
	if err != nil || res.Version != "1.1.0" || res.KeyID == "" {
		t.Fatalf("install latest: %+v %v", res, err)
	}
	got, errs := Load(dir, m.Keys)
	if len(errs) != 0 || len(got) != 1 || got[0].Source != connector.SourceMarketplace || got[0].Version != "1.1.0" || got[0].Release == nil {
		t.Fatalf("load: %+v %v", got, errs)
	}
	res, err = Install(context.Background(), src, dir, "example_helpdesk", "1.0.0")
	if err != nil || res.Version != "1.0.0" || res.Previous != "1.1.0" {
		t.Fatalf("install 1.0.0: %+v %v", res, err)
	}
	res, err = Install(context.Background(), src, dir, "example_helpdesk", "1.0.0")
	if err != nil || !res.Unchanged {
		t.Fatalf("install again: %+v %v", res, err)
	}
	// Loading with keys that do not include the marketplace key leaves it out.
	if got, errs := Load(dir, map[string]ed25519.PublicKey{}); len(got) != 0 || len(errs) != 1 {
		t.Fatalf("load with other keys: %d loaded, %v", len(got), errs)
	}
}

func withFixtures(t *testing.T, files int) fstest.MapFS {
	t.Helper()
	mod := testmarket.Module(t, helpdesk, "1.0.0")
	fixture := &fstest.MapFile{Data: []byte(`{"action":"list_tickets","connection":{"base_url":"{{target}}"},
		"secrets":{"api_token":"t"},"responses":[{"path":"/api/tickets","body":{"tickets":[]}}],
		"expect":{"output":{"count":0}}}`)}
	for i := 0; len(mod) < files; i++ {
		mod[fmt.Sprintf("tests/list-%d.json", i)] = fixture
	}
	return mod
}

func TestInstallWithManyFixtures(t *testing.T) {
	mod := withFixtures(t, 400)
	m := testmarket.New(t)
	pub := m.Publish(t, mod)
	m.PublishIndex(1, nil, pub)
	signed, dev := t.TempDir(), t.TempDir()
	if _, err := Install(t.Context(), source(t, m), signed, "example_helpdesk", ""); err != nil {
		t.Fatal(err)
	}
	from := t.TempDir()
	if err := os.CopyFS(from, mod); err != nil {
		t.Fatal(err)
	}
	if _, _, err := InstallDev(dev, from); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{signed, dev} {
		if got, errs := Load(dir, m.Keys); len(got) != 1 || len(errs) != 0 {
			t.Fatalf("load %s: %v", dir, errs)
		}
		files, err := readTree(filepath.Join(dir, "example_helpdesk"))
		if err != nil || len(files) != len(mod) {
			t.Fatalf("installed %d of %d files: %v", len(files), len(mod), err)
		}
	}
}

func TestIntegrationFileLimit(t *testing.T) {
	m := testmarket.New(t)
	mod := withFixtures(t, marketplace.MaxFiles)
	pub := m.Publish(t, mod)
	m.PublishIndex(1, nil, pub)
	dir := t.TempDir()
	if _, err := Install(t.Context(), source(t, m), dir, "example_helpdesk", ""); err != nil {
		t.Fatal(err)
	}
	if got, errs := Load(dir, m.Keys); len(got) != 1 || len(errs) != 0 {
		t.Fatalf("load at the file limit: %v", errs)
	}
	want := fmt.Sprintf("at most %d files", marketplace.MaxFiles)
	over := m.PublishWith(t, mod, func(r *marketplace.Release) {
		extra := r.Files[len(r.Files)-1]
		extra.Path = "tests/extra.json"
		r.Files = append(r.Files, extra)
	})
	m.PublishIndex(2, nil, over)
	if _, err := Install(t.Context(), source(t, m), t.TempDir(), "example_helpdesk", ""); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("marketplace install: %v", err)
	}
	mod["tests/extra.json"] = mod["tests/list-0.json"]
	if _, _, err := marketplace.Pack(mod, nil); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("pack: %v", err)
	}
	from := t.TempDir()
	if err := os.CopyFS(from, mod); err != nil {
		t.Fatal(err)
	}
	if _, _, err := InstallDev(t.TempDir(), from); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("folder install: %v", err)
	}
}

// A signed release whose undo can't get its input is installed: everything but that undo works.
// A folder someone is writing is refused, so they see it before they release.
func TestInstallWithAnUndoThatCannotRun(t *testing.T) {
	mod := testmarket.Module(t, helpdesk, "1.0.0")
	var doc map[string]any
	if err := json.Unmarshal(mod["connector.json"].Data, &doc); err != nil {
		t.Fatal(err)
	}
	doc["language"] = 3
	actions := doc["actions"].(map[string]any)
	reopen := maps.Clone(actions["add_comment"].(map[string]any))
	reopen["undo"] = "add_comment"
	reopen["require"] = []string{"ticket_id"}
	reopen["output"] = "{'ok': true}"
	reopen["input_schema"] = map[string]any{"type": "object", "required": []string{"ticket_id"},
		"properties": map[string]any{"ticket_id": map[string]any{"type": "string"}}}
	delete(reopen, "requests")
	delete(reopen, "vars")
	actions["reopen_ticket"] = reopen
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	mod["connector.json"] = &fstest.MapFile{Data: b}

	m := testmarket.New(t)
	m.PublishIndex(1, nil, m.Publish(t, mod))
	if res, err := Install(context.Background(), source(t, m), t.TempDir(), "example_helpdesk", ""); err != nil || res.Version != "1.0.0" {
		t.Fatalf("install the release: %+v %v", res, err)
	}

	from := t.TempDir()
	if err := os.CopyFS(from, mod); err != nil {
		t.Fatal(err)
	}
	_, problems, err := InstallDev(t.TempDir(), from)
	if err == nil || !strings.Contains(fmt.Sprint(problems), `has no "body"`) || connector.Failed(connector.Released(problems)) {
		t.Fatalf("install the folder: %v %v", problems, err)
	}
}

func TestInstallRefusals(t *testing.T) {
	ctx := context.Background()
	m := testmarket.New(t)
	v1 := m.Publish(t, testmarket.Module(t, helpdesk, "1.0.0"))
	v2 := m.Publish(t, testmarket.Module(t, helpdesk, "1.1.0"))
	m.PublishIndex(1, map[string]string{"1.1.0": "It deletes tickets it should only read."}, v2, v1)
	src, dir := source(t, m), t.TempDir()

	if _, err := Install(ctx, src, dir, "example_helpdesk", "1.1.0"); err == nil || !strings.Contains(err.Error(), "withdrawn") {
		t.Fatalf("withdrawn version: %v", err)
	}
	if _, err := Install(ctx, src, dir, "nothing", ""); err == nil {
		t.Fatal("an unknown key was installed")
	}
	// Latest skips the withdrawn release.
	if res, err := Install(ctx, src, dir, "example_helpdesk", ""); err != nil || res.Version != "1.0.0" {
		t.Fatalf("latest: %+v %v", res, err)
	}
	_ = Remove(dir, "example_helpdesk")

	// A changed bundle is refused.
	m.Lock()
	changed := append([]byte{}, v1.Bundle...)
	changed[len(changed)/2] ^= 1
	m.Bundles[v1.Release.Bundle.Name] = changed
	m.Unlock()
	if _, err := Install(ctx, src, dir, "example_helpdesk", "1.0.0"); err == nil {
		t.Fatal("a changed bundle was installed")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("something was written: %v", entries)
	}

	// An index signed by a key this build does not trust is refused.
	other := testmarket.New(t)
	other.PublishIndex(1, nil, other.Publish(t, testmarket.Module(t, helpdesk, "1.0.0")))
	foreign := &Source{URL: other.URL(), CacheDir: t.TempDir(), Keys: m.Keys}
	if _, err := Install(ctx, foreign, dir, "example_helpdesk", ""); err == nil || !strings.Contains(err.Error(), "does not trust") {
		t.Fatalf("foreign index: %v", err)
	}

	// A release document changed after signing is refused, even in a well-signed index.
	bad := v1
	bad.Doc = []byte(strings.Replace(string(v1.Doc), `"Tickets."`, `"Tickets!"`, 1))
	m.PublishIndex(2, nil, bad)
	if _, err := Install(ctx, source(t, m), dir, "example_helpdesk", ""); err == nil {
		t.Fatal("a changed release document was accepted")
	}
}

func TestIndexRollbackAndOffline(t *testing.T) {
	ctx := context.Background()
	m := testmarket.New(t)
	v1 := m.Publish(t, testmarket.Module(t, helpdesk, "1.0.0"))
	m.PublishIndex(5, nil, v1)
	src := source(t, m)
	if ix, st, err := src.Index(ctx); err != nil || st.Cached || ix.Serial != 5 {
		t.Fatalf("first: %v %+v", err, st)
	}
	m.PublishIndex(4, nil, v1)
	ix, st, err := src.Index(ctx)
	if err != nil || !st.Cached || ix.Serial != 5 || !strings.Contains(st.Problem, "older index") {
		t.Fatalf("older: %v %+v", err, st)
	}
	m.Lock()
	m.Down = true
	m.Unlock()
	if ix, st, err := src.Index(ctx); err != nil || !st.Cached || ix.Serial != 5 {
		t.Fatalf("offline: %v %+v", err, st)
	}
	empty := source(t, m)
	if _, _, err := empty.Index(ctx); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("offline without a kept index: %v", err)
	}
	// A kept index that was changed is not trusted.
	raw, _ := os.ReadFile(filepath.Join(src.CacheDir, "index.json"))
	_ = os.WriteFile(filepath.Join(src.CacheDir, "index.json"), []byte(strings.Replace(string(raw), `"serial":5`, `"serial":9`, 1)), 0o600)
	if ix, err := src.Cached(); err == nil || ix != nil {
		t.Fatal("a changed kept index was trusted")
	}
}

func TestLoadRefusesChangedInstalls(t *testing.T) {
	m := testmarket.New(t)
	v1 := m.Publish(t, testmarket.Module(t, helpdesk, "1.0.0"))
	m.PublishIndex(1, nil, v1)
	dir := t.TempDir()
	if _, err := Install(context.Background(), source(t, m), dir, "example_helpdesk", ""); err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(dir, "example_helpdesk")
	raw, _ := os.ReadFile(filepath.Join(mod, contract.File))

	// A changed file.
	_ = os.WriteFile(filepath.Join(mod, contract.File), []byte(strings.Replace(string(raw), "Example", "Exampel", 1)), 0o600)
	if got, errs := Load(dir, m.Keys); len(got) != 0 || len(errs) != 1 || !strings.Contains(errs[0].Error(), "changed") {
		t.Fatalf("changed file: %d loaded, %v", len(got), errs)
	}
	_ = os.WriteFile(filepath.Join(mod, contract.File), raw, 0o600)
	// An extra file.
	_ = os.WriteFile(filepath.Join(mod, "extra.svg"), []byte("<svg/>"), 0o600)
	if got, _ := Load(dir, m.Keys); len(got) != 0 {
		t.Fatal("an extra file was accepted")
	}
	_ = os.Remove(filepath.Join(mod, "extra.svg"))
	if got, errs := Load(dir, m.Keys); len(got) != 1 {
		t.Fatalf("restored: %v", errs)
	}
	// Installing the same release again repairs a changed install.
	_ = os.WriteFile(filepath.Join(mod, contract.File), []byte(strings.Replace(string(raw), "Example", "Exampel", 1)), 0o600)
	if res, err := Install(context.Background(), source(t, m), dir, "example_helpdesk", ""); err != nil || res.Unchanged {
		t.Fatalf("install over a changed copy: %+v %v", res, err)
	}
	if got, errs := Load(dir, m.Keys); len(got) != 1 {
		t.Fatalf("repaired: %v", errs)
	}

	// A folder install whose record claims the marketplace is left out, not loaded as verified.
	dev := filepath.Join(t.TempDir(), "mod")
	_ = os.MkdirAll(dev, 0o700)
	for name, f := range testmarket.Module(t, helpdesk, "2.0.0") {
		_ = os.WriteFile(filepath.Join(dev, name), f.Data, 0o600)
	}
	dir2 := t.TempDir()
	if _, _, err := InstallDev(dir2, dev); err != nil {
		t.Fatal(err)
	}
	if got, errs := Load(dir2, m.Keys); len(got) != 1 || got[0].Source != connector.SourceDev || len(errs) != 0 {
		t.Fatalf("dev: %+v %v", got, errs)
	}
	rec := filepath.Join(dir2, "example_helpdesk", InstalledFile)
	b, _ := os.ReadFile(rec)
	_ = os.WriteFile(rec, []byte(strings.Replace(string(b), `"dev"`, `"marketplace"`, 1)), 0o600)
	if got, errs := Load(dir2, m.Keys); len(got) != 0 || len(errs) != 1 {
		t.Fatalf("dev claiming marketplace: %+v %v", got, errs)
	}
	// A marketplace install refuses a key installed from a folder, and the other way round.
	_ = os.WriteFile(rec, b, 0o600)
	if _, err := Install(context.Background(), source(t, m), dir2, "example_helpdesk", ""); err == nil || !strings.Contains(err.Error(), "remove it first") {
		t.Fatalf("over dev: %v", err)
	}
	if _, _, err := InstallDev(dir, dev); err == nil || !strings.Contains(err.Error(), "marketplace") {
		t.Fatalf("dev over marketplace: %v", err)
	}
}

func TestInstallReplacesBundledAndFromFile(t *testing.T) {
	m := testmarket.New(t)
	p := m.Publish(t, testmarket.Module(t, "../connector/modules/ntfy", "1.9.0"))
	dir, files := t.TempDir(), t.TempDir()
	base := filepath.Join(files, "ntfy-1.9.0")
	_ = os.WriteFile(base+".tar.gz", p.Bundle, 0o600)
	_ = os.WriteFile(base+".release.json", p.Doc, 0o600)
	_ = os.WriteFile(base+".release.json.sig", p.Sig, 0o600)

	// Withdrawn in the kept index: refused.
	m.PublishIndex(1, map[string]string{"1.9.0": "Broken."}, p)
	ix, _, err := source(t, m).Index(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := InstallFile(dir, base+".tar.gz", m.Keys, ix); err == nil {
		t.Fatal("a withdrawn release was installed from a file")
	}
	res, err := InstallFile(dir, base+".tar.gz", m.Keys, nil)
	if err != nil || res.Replaces == "" || res.Version != "1.9.0" {
		t.Fatalf("from file: %+v %v", res, err)
	}
	got, errs := Load(dir, m.Keys)
	if len(errs) != 0 || len(got) != 1 {
		t.Fatal(errs)
	}
	reg := connector.Builtin().WithVerified(got[0].Connector)
	if reg.Source("ntfy") != connector.SourceMarketplace || !reg.Verified("ntfy") || reg.Module("ntfy").Version != "1.9.0" {
		t.Fatal("the marketplace copy did not replace the bundled one")
	}
	if _, errs := reg.With(got[0].Connector); len(errs) != 1 {
		t.Fatal("a folder install of the same key was added")
	}
	// A changed bundle file is refused.
	b := append([]byte{}, p.Bundle...)
	b[10] ^= 1
	_ = os.WriteFile(base+".tar.gz", b, 0o600)
	if _, err := InstallFile(t.TempDir(), base+".tar.gz", m.Keys, nil); err == nil {
		t.Fatal("a changed bundle file was installed")
	}
}

func TestCompare(t *testing.T) {
	r := &marketplace.Release{Version: "1.0.0", Compatibility: marketplace.Compatibility{System: "Keycloak", Results: []marketplace.Result{
		{SystemVersion: "26.0.4", Result: "pass"}, {SystemVersion: "24.0.5", Result: "pass"}, {API: "v2", Result: "pass"}}}}
	for version, want := range map[string]string{"26.0.4": "exact 26.0.4", "26.0.7": "minor 26.0.4", "24.1.0": "major 24.0.5",
		"25.0.0": "none ", "v26.0.4": "exact 26.0.4", "": "none "} {
		got := Compare(r, version)
		if got.How+" "+got.Tested != want {
			t.Errorf("%q: %s %s, want %s", version, got.How, got.Tested, want)
		}
	}
	if got := Compare(r, "26"); len(got.All) != 2 {
		t.Fatal(got.All)
	}
}
