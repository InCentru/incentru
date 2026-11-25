// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/update"
)

func TestKeygenSignVerify(t *testing.T) {
	dir := t.TempDir()
	keysFile := filepath.Join(dir, "release_keys.json")
	var seed bytes.Buffer
	if err := run([]string{"keygen", "-keys", keysFile}, &seed, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(keysFile)
	keys, err := update.ParseKeys(b)
	if err != nil || len(keys) != 1 {
		t.Fatalf("keys = %v, %v", keys, err)
	}
	key, err := seedKey(seed.String())
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join(dir, "rel")
	_ = os.Mkdir(rel, 0o755)
	for _, n := range []string{"incentru_linux_amd64", "incentru_linux_arm64", "notes.txt"} {
		_ = os.WriteFile(filepath.Join(rel, n), []byte(n), 0o755)
	}
	if err := sign(rel, "0.0.0-main.3", "abc", key, time.Now()); err != nil {
		t.Fatal(err)
	}
	m, err := verify(rel, keys)
	if err != nil || m.Version != "0.0.0-main.3" || len(m.Files) != 2 {
		t.Fatalf("verify = %+v, %v", m, err)
	}
	_ = os.WriteFile(filepath.Join(rel, "incentru_linux_arm64"), []byte("changed"), 0o755)
	if _, err := verify(rel, keys); err == nil {
		t.Error("a changed build verified")
	}
}
