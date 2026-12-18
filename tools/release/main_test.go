// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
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
	if err := sign(rel, "0.0.0-main.3", "abc", key, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	m, err := verify(rel, keys, false)
	if err != nil || m.Version != "0.0.0-main.3" || len(m.Files) != 2 {
		t.Fatalf("verify = %+v, %v", m, err)
	}
	_ = os.WriteFile(filepath.Join(rel, "incentru_linux_arm64"), []byte("changed"), 0o755)
	if _, err := verify(rel, keys, false); err == nil {
		t.Error("a changed build verified")
	}
}

func TestSignVerifyDesktop(t *testing.T) {
	dir := t.TempDir()
	keysFile := filepath.Join(dir, "release_keys.json")
	var seed bytes.Buffer
	if err := run([]string{"keygen", "-keys", keysFile}, &seed, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(keysFile)
	keys, err := update.ParseKeys(b)
	if err != nil {
		t.Fatal(err)
	}
	key, err := seedKey(seed.String())
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join(dir, "rel")
	_ = os.Mkdir(rel, 0o755)
	for _, n := range []string{"incentru_linux_amd64", "incentru_windows_amd64.exe",
		"incentru-tray_linux_amd64", "incentru-tray_windows_amd64.exe", "notes.txt"} {
		_ = os.WriteFile(filepath.Join(rel, n), []byte(n), 0o755)
	}
	if err := sign(rel, "1.2.3", "abc", key, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	if err := sign(rel, "1.2.3", "abc", key, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	dm, err := verify(rel, keys, true)
	if err != nil || len(dm.Files) != 2 || dm.Schema != update.DesktopSchema {
		t.Fatalf("desktop verify = %+v, %v", dm, err)
	}
	for _, f := range dm.Files {
		if !strings.HasPrefix(f.Name, "incentru-tray_") {
			t.Errorf("desktop manifest lists %s", f.Name)
		}
	}
	mm, err := verify(rel, keys, false)
	if err != nil || len(mm.Files) != 2 {
		t.Fatalf("verify = %+v, %v", mm, err)
	}
	for _, f := range mm.Files {
		if !strings.HasPrefix(f.Name, "incentru_") {
			t.Errorf("main manifest lists %s", f.Name)
		}
	}
	if err := run([]string{"verify", "-dir", rel, "-keys", keysFile, "-desktop"}, io.Discard, nil); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(rel, "incentru-tray_linux_amd64"), []byte("changed"), 0o755)
	if _, err := verify(rel, keys, true); err == nil {
		t.Error("a changed desktop build verified")
	}
}
