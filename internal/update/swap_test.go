// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSwapPutsTheNewBuildInPlace(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "incentru.exe")
	staged := filepath.Join(dir, "staged")
	if err := os.WriteFile(base, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Swap(base, staged); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(base); string(b) != "new" {
		t.Fatalf("installed build = %q, want the new one", b)
	}
	if b, _ := os.ReadFile(base + OldSuffix); string(b) != "old" {
		t.Fatalf("old build = %q, want it kept aside", b)
	}
	RemoveOld(base)
	if _, err := os.Stat(base + OldSuffix); !os.IsNotExist(err) {
		t.Fatal("the old build is still there")
	}
}

func TestStandaloneEnabled(t *testing.T) {
	on := func(string) string { return "" }
	off := func(string) string { return "false" }
	for goos, want := range map[string]bool{"linux": true, "darwin": true, "windows": false} {
		if got := standaloneEnabled(goos, on); got != want {
			t.Errorf("%s: got %v, want %v", goos, got, want)
		}
	}
	if standaloneEnabled("darwin", off) {
		t.Error("INCENTRU_SELF_UPDATE=false should turn it off")
	}
}
