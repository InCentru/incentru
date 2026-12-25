// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "write testdata/listings again")

const setupSums = "1111111111111111111111111111111111111111111111111111111111111111  incentru_setup_windows_amd64.exe\n" +
	"abcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcd  incentru_setup_windows_arm64.exe\n"

func sumsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "checksums.txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestListings(t *testing.T) {
	const golden = "testdata/listings"
	out := t.TempDir()
	sums := sumsFile(t, setupSums+"2222222222222222222222222222222222222222222222222222222222222222  install.sh\n")
	if err := run([]string{"listings", "-version", "v1.2.3", "-checksums", sums, "-date", "2026-01-02", "-out", out}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if *updateGolden {
		if err := os.RemoveAll(golden); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(golden, os.DirFS(out)); err != nil {
			t.Fatal(err)
		}
	}
	got, want := tree(t, out), tree(t, golden)
	if len(got) != 4 || len(want) != len(got) {
		t.Fatalf("wrote %d files, %s has %d", len(got), golden, len(want))
	}
	for name, b := range got {
		if b != want[name] {
			t.Errorf("%s differs from %s; run the test with -update if that is right:\n%s", name, golden, b)
		}
	}
}

func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(filepath.Join(dir, p))
		files[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestListingsRefuse(t *testing.T) {
	good := sumsFile(t, setupSums)
	amd64Only, _, _ := strings.Cut(setupSums, "\n")
	for name, c := range map[string]struct{ version, sums, date string }{
		"a pre-release":        {"1.2.3-rc.1", good, "2026-01-02"},
		"no version":           {"", good, "2026-01-02"},
		"no date":              {"1.2.3", good, ""},
		"a setup missing":      {"1.2.3", sumsFile(t, amd64Only+"\n"), "2026-01-02"},
		"a line with no hash":  {"1.2.3", sumsFile(t, "Not Found\n"), "2026-01-02"},
		"no file of checksums": {"1.2.3", filepath.Join(t.TempDir(), "none"), "2026-01-02"},
	} {
		if err := writeListings(c.version, c.sums, c.date, t.TempDir()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// The MCP registry refuses an entry whose image carries another name.
func TestImageCarriesRegistryName(t *testing.T) {
	b, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if want := "io.modelcontextprotocol.server.name: " + registryName + "\n"; !strings.Contains(string(b), want) {
		t.Errorf(".goreleaser.yaml has no label %q", want)
	}
}
