// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package testmarket serves a marketplace for tests: signed releases and a signed index, from
// a key made for the test.
package testmarket

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/update"
)

// manifestVersion matches the first "version" member of a manifest: the module's own version.
var manifestVersion = regexp.MustCompile(`"version": "[^"]*"`)

// Module reads a module directory and sets its version.
func Module(t *testing.T, dir, version string) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{}
	for _, name := range []string{"connector.json", "logo.svg"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if name == contract.File {
			done := false
			b = manifestVersion.ReplaceAllFunc(b, func(m []byte) []byte {
				if done {
					return m
				}
				done = true
				return []byte(`"version": "` + version + `"`)
			})
		}
		fsys[name] = &fstest.MapFile{Data: b}
	}
	return fsys
}

// Published is a signed release: its bundle, release document and signature.
type Published struct {
	Bundle, Doc, Sig []byte
	Release          *marketplace.Release
	// Logo is the module's logo, which the index lists for its newest release.
	Logo string
	// Module is the module the bundle holds.
	Module *contract.Module
}

// Publish builds a release of the module in fsys, signed with the market's key.
func (m *Market) Publish(t *testing.T, fsys fstest.MapFS) Published {
	t.Helper()
	return m.PublishWith(t, fsys, nil)
}

// PublishWith is Publish with edit changing the release document before it is signed.
func (m *Market) PublishWith(t *testing.T, fsys fstest.MapFS, edit func(*marketplace.Release)) Published {
	priv := m.priv
	t.Helper()
	bundle, files, err := marketplace.Pack(fsys, nil)
	h := sha256.Sum256(bundle)
	if err != nil {
		t.Fatal(err)
	}
	mod, err := contract.Load(fsys, ".")
	if err != nil {
		t.Fatal(err)
	}
	c, err := connector.FromModule(mod)
	if err != nil {
		t.Fatal(err)
	}
	r := &marketplace.Release{Schema: marketplace.ReleaseSchema, Key: mod.Key, Version: mod.Version, Name: mod.Name,
		Kind: "declarative", Contract: 1, Language: 1, Category: "helpdesk", Description: "Tickets.", Publisher: "Example Org",
		Source: marketplace.Source{Repository: "https://example.com/integrations", Tag: mod.Key + "/v" + mod.Version,
			Commit: strings.Repeat("a", 40)},
		Bundle: marketplace.BundleRef{Name: marketplace.BundleName(mod.Key, mod.Version), SHA256: hex.EncodeToString(h[:]), Size: int64(len(bundle))},
		Files:  files, Digest: hex.EncodeToString(connector.NewRegistry(c).Declared()[0].GetDigest()),
		Compatibility: marketplace.Compatibility{System: "Example Helpdesk", Results: []marketplace.Result{
			{SystemVersion: "26.0.4", Mode: "live", Result: "pass", Date: "2026-01-02", Incentru: "v0.3.0"},
			{SystemVersion: "24.0.5", Mode: "live", Result: "pass", Date: "2026-01-02", Incentru: "v0.3.0"}}},
		Released: "2026-01-02T03:04:05Z"}
	if edit != nil {
		edit(r)
	}
	doc, _ := json.MarshalIndent(r, "", "  ")
	sig, err := marketplace.Sign(priv, marketplace.ReleaseSchema, doc)
	if err != nil {
		t.Fatal(err)
	}
	var logo string
	if p, ok := contract.LocalPath(mod.Logo); ok && fsys[p] != nil {
		logo = string(fsys[p].Data)
	}
	return Published{bundle, doc, sig, r, logo, mod}
}

// Market is a marketplace served over HTTP, with its own signing key.
type Market struct {
	t    *testing.T
	priv ed25519.PrivateKey
	// Keys holds the market's public key.
	Keys    map[string]ed25519.PublicKey
	Srv     *httptest.Server
	mu      sync.Mutex
	serial  int
	index   []byte
	sig     []byte
	Bundles map[string][]byte
	Down    bool
}

// New starts a market with a new key.
func New(t *testing.T) *Market {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m := &Market{t: t, priv: priv, Keys: map[string]ed25519.PublicKey{update.KeyID(pub): pub}, Bundles: map[string][]byte{}}
	m.Srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.Down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		switch {
		case r.URL.Path == "/index/index.json":
			_, _ = w.Write(m.index)
		case r.URL.Path == "/index/index.json.sig":
			_, _ = w.Write(m.sig)
		case strings.HasPrefix(r.URL.Path, "/bundles/") && m.Bundles[strings.TrimPrefix(r.URL.Path, "/bundles/")] != nil:
			_, _ = w.Write(m.Bundles[strings.TrimPrefix(r.URL.Path, "/bundles/")])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(m.Srv.Close)
	return m
}

// PublishIndex publishes an index of releases, newest first, with withdrawn giving the reason
// for each withdrawn version.
func (m *Market) PublishIndex(serial int, withdrawn map[string]string, rels ...Published) {
	m.t.Helper()
	ix := marketplace.Index{Schema: marketplace.IndexSchema, Serial: serial, Generated: "2026-01-02T03:04:05Z"}
	byKey := map[string]*marketplace.IndexEntry{}
	for _, p := range rels {
		e := byKey[p.Release.Key]
		if e == nil {
			ix.Integrations = append(ix.Integrations, marketplace.IndexEntry{Key: p.Release.Key, Name: p.Release.Name,
				Category: p.Release.Category, Description: p.Release.Description, Publisher: p.Release.Publisher, Logo: p.Logo})
			e = &ix.Integrations[len(ix.Integrations)-1]
			e.Describe(p.Module)
			byKey[p.Release.Key] = e
		}
		var sig marketplace.Signature
		_ = json.Unmarshal(p.Sig, &sig)
		ir := marketplace.IndexRelease{Version: p.Release.Version, URL: "../bundles/" + p.Release.Bundle.Name, Release: p.Doc, Signature: sig}
		if reason, ok := withdrawn[p.Release.Version]; ok {
			ir.Withdrawn = &marketplace.Withdrawn{Reason: reason, Date: "2026-01-03"}
		} else if e.Latest == "" {
			e.Latest = p.Release.Version
		}
		e.Releases = append(e.Releases, ir)
		m.mu.Lock()
		m.Bundles[p.Release.Bundle.Name] = p.Bundle
		m.mu.Unlock()
	}
	doc, _ := json.Marshal(ix)
	sig, err := marketplace.Sign(m.priv, marketplace.IndexSchema, doc)
	if err != nil {
		m.t.Fatal(err)
	}
	m.mu.Lock()
	m.serial, m.index, m.sig = serial, doc, sig
	m.mu.Unlock()
}

// URL is the index's address.
func (m *Market) URL() string { return m.Srv.URL + "/index/index.json" }

// Lock locks the market's state, for a test that changes what it serves.
func (m *Market) Lock() { m.mu.Lock() }

// Unlock unlocks it.
func (m *Market) Unlock() { m.mu.Unlock() }
