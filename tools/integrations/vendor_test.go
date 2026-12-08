// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/InCentru/incentru/internal/integrations/testmarket"
	"github.com/InCentru/incentru/internal/marketplace"
)

// keycloak reads the bundled Keycloak module and sets its version.
func keycloak(t *testing.T, version string) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{}
	for _, name := range []string{"connector.json", "logo.svg"} {
		b, err := os.ReadFile(filepath.Join("../../internal/connector/modules/keycloak", name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "connector.json" {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			b = []byte(strings.Replace(string(b), `"version": "`+m["version"].(string)+`"`, `"version": "`+version+`"`, 1))
		}
		fsys[name] = &fstest.MapFile{Data: b}
	}
	fsys["README.md"] = &fstest.MapFile{Data: []byte("# Keycloak\n")}
	return fsys
}

// snapshot reads every file under dir.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			out[p] = string(b)
		}
		return nil
	})
	return out
}

func TestVendor(t *testing.T) {
	m := testmarket.New(t)
	v10, v11 := m.Publish(t, keycloak(t, "1.0.0")), m.Publish(t, keycloak(t, "1.1.0"))
	m.PublishIndex(1, nil, v11, v10)
	keys := keysFile(t, "keys.json", m.Keys)
	dir := t.TempDir()
	lock, modules := filepath.Join(dir, "lock.json"), filepath.Join(dir, "modules")
	vendorCmd := func(args ...string) (string, error) {
		return tool(t, nil, append([]string{"vendor", "-lock", lock, "-modules", modules, "-index", m.URL(), "-keys", keys}, args...)...)
	}
	check := func(want testmarket.Published) {
		t.Helper()
		got := snapshot(t, filepath.Join(modules, "keycloak"))
		if len(got) != 2 {
			t.Fatalf("vendored files: %v", got)
		}
		for _, f := range want.Release.Files {
			p := filepath.Join(modules, "keycloak", f.Path)
			if f.Path == "README.md" {
				if _, ok := got[p]; ok {
					t.Errorf("the README was vendored")
				}
				continue
			}
			if _, ok := got[p]; !ok {
				t.Errorf("%s is missing", p)
			}
		}
		var entries []lockEntry
		if err := json.Unmarshal([]byte(read(t, lock)), &entries); err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 {
			t.Fatalf("lock: %v", entries)
		}
		sig, _ := json.Marshal(entries[0].Signature)
		r, err := marketplace.VerifyRelease(entries[0].Release, sig, m.Keys)
		if err != nil || r.Version != want.Release.Version || entries[0].Version != r.Version {
			t.Fatalf("lock entry %s: %v %v", entries[0].Version, r, err)
		}
	}

	out, err := vendorCmd("-set", "keycloak")
	if err != nil || out != "keycloak 1.1.0 (added)\n" {
		t.Fatalf("%q %v", out, err)
	}
	check(v11)
	before := snapshot(t, dir)
	if out, err = vendorCmd(); err != nil || out != "keycloak 1.1.0 (unchanged)\n" {
		t.Fatalf("%q %v", out, err)
	}
	if after := snapshot(t, dir); len(after) != len(before) {
		t.Fatal("a second run changed the files")
	} else {
		for p, s := range before {
			if after[p] != s {
				t.Fatalf("a second run changed %s", p)
			}
		}
	}
	if out, err = vendorCmd("-set", "keycloak@1.0.0"); err != nil || out != "keycloak 1.0.0 (updated from 1.1.0)\n" {
		t.Fatalf("%q %v", out, err)
	}
	check(v10)
	if out, err = vendorCmd("-latest"); err != nil || out != "keycloak 1.1.0 (updated from 1.0.0)\n" {
		t.Fatalf("%q %v", out, err)
	}
	check(v11)

	// Each failure leaves the files and the lock as they were.
	before = snapshot(t, dir)
	fails := map[string]func() (string, error){
		"unknown key": func() (string, error) { return vendorCmd("-set", "example_desk") },
		"core module": func() (string, error) { return vendorCmd("-set", "http") },
		"other keys": func() (string, error) {
			return tool(t, nil, "vendor", "-lock", lock, "-modules", modules, "-index", m.URL(), "-set", "keycloak@1.0.0")
		},
		"withdrawn": func() (string, error) {
			m.PublishIndex(2, map[string]string{"1.0.0": "It lost users."}, v11, v10)
			defer m.PublishIndex(3, nil, v11, v10)
			return vendorCmd("-set", "keycloak@1.0.0")
		},
		"tampered bundle": func() (string, error) {
			m.Lock()
			name := v10.Release.Bundle.Name
			good := m.Bundles[name]
			m.Bundles[name] = append(append([]byte{}, good...), 0)
			m.Unlock()
			defer func() { m.Lock(); m.Bundles[name] = good; m.Unlock() }()
			return vendorCmd("-set", "keycloak@1.0.0")
		},
	}
	for name, f := range fails {
		if out, err := f(); err == nil {
			t.Errorf("%s: vendored: %q", name, out)
		}
		after := snapshot(t, dir)
		for p, s := range before {
			if after[p] != s {
				t.Errorf("%s: changed %s", name, p)
			}
		}
		if len(after) != len(before) {
			t.Errorf("%s: added files", name)
		}
	}
}
