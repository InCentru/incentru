// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveDownloadKeepsEveryFile(t *testing.T) {
	dir := t.TempDir()
	first, err := saveDownload(dir, "../../incentru-setup.json", "one")
	if err != nil || first != filepath.Join(dir, "incentru-setup.json") {
		t.Fatalf("first: %s %v", first, err)
	}
	second, err := saveDownload(dir, "incentru-setup.json", "two")
	if err != nil || second != filepath.Join(dir, "incentru-setup (2).json") {
		t.Fatalf("second: %s %v", second, err)
	}
	if b, _ := os.ReadFile(first); string(b) != "one" {
		t.Fatalf("the first file changed: %q", b)
	}
	if odd, _ := saveDownload(dir, "a/b:c*?.txt", "x"); filepath.Dir(odd) != dir || filepath.Base(odd) != "b-c-.txt" {
		t.Fatalf("odd name: %s", odd)
	}
}
