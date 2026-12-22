// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/mod/semver"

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

// verify030 checks a manifest the way incentru 0.3.0 does before it updates itself. Installed
// 0.3.0 nodes keep these rules, so they are written out here rather than taken from the update
// package: a release the current tools sign must still pass them.
func verify030(t *testing.T, manifest, sig []byte, pub ed25519.PublicKey) (files map[string]string) {
	t.Helper()
	var s struct {
		KeyID     string `json:"key_id"`
		Signature string `json:"signature"`
	}
	if err := json.Unmarshal(sig, &s); err != nil {
		t.Fatalf("the signature cannot be read: %v", err)
	}
	h := sha256.Sum256(pub)
	if s.KeyID != hex.EncodeToString(h[:8]) {
		t.Fatalf("key id %q", s.KeyID)
	}
	raw, err := base64.StdEncoding.DecodeString(s.Signature)
	if err != nil || !ed25519.Verify(pub, append([]byte("incentru-agent-release-v1\n"), manifest...), raw) {
		t.Fatal("the signature is not valid under 0.3.0's context")
	}
	var m struct {
		Schema  string `json:"schema"`
		Version string `json:"version"`
		Files   []struct {
			OS, Arch, Name, SHA256 string
			Size                   int64
		} `json:"files"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		t.Fatalf("the manifest cannot be read: %v", err)
	}
	if m.Schema != "incentru-agent-release-v1" || !semver.IsValid("v"+m.Version) {
		t.Fatalf("schema %q, version %q", m.Schema, m.Version)
	}
	safeName := regexp.MustCompile(`^incentru_[a-z0-9]+_[a-z0-9]+(\.exe)?$`)
	hexSHA256 := regexp.MustCompile(`^[0-9a-f]{64}$`)
	files = map[string]string{}
	for _, f := range m.Files {
		if !safeName.MatchString(f.Name) || !hexSHA256.MatchString(f.SHA256) || f.Size <= 0 || f.Size > 256<<20 {
			t.Fatalf("0.3.0 refuses the entry %+v", f)
		}
		files[f.OS+"/"+f.Arch] = f.Name
	}
	return files
}

func TestASignedReleaseVerifiesOn030(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	rel := t.TempDir()
	for _, n := range []string{"incentru_linux_amd64", "incentru_linux_arm64", "incentru_darwin_arm64",
		"incentru_windows_amd64.exe", "incentru-tray_linux_amd64", "incentru_1.2.3_linux_amd64.tar.gz"} {
		_ = os.WriteFile(filepath.Join(rel, n), []byte(n), 0o755)
	}
	if err := sign(rel, "1.2.3", "abc", key, time.Now(), false); err != nil {
		t.Fatal(err)
	}
	manifest, _ := os.ReadFile(filepath.Join(rel, update.ManifestFile))
	sig, _ := os.ReadFile(filepath.Join(rel, update.SignatureFile))
	files := verify030(t, manifest, sig, pub)
	want := map[string]string{"linux/amd64": "incentru_linux_amd64", "linux/arm64": "incentru_linux_arm64",
		"darwin/arm64": "incentru_darwin_arm64", "windows/amd64": "incentru_windows_amd64.exe"}
	if !maps.Equal(files, want) {
		t.Fatalf("files %v, want %v", files, want)
	}
}
