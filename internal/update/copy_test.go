// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A copy is made only of a build whose release is signed with a trusted key, whatever else is in
// the store, and it stays as it is when the store changes.
func TestCopyVerified(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	keys := map[string]ed25519.PublicKey{KeyID(pub): pub}
	_, stranger, _ := ed25519.GenerateKey(nil)

	// stage puts a build in s as version v, whose manifest names version named and is signed with key.
	stage := func(s *Store, v, named string, key ed25519.PrivateKey) {
		t.Helper()
		build := []byte("build " + named)
		sum := sha256.Sum256(build)
		manifest, _ := json.Marshal(Manifest{Schema: Schema, Version: named, Files: []File{{OS: runtime.GOOS, Arch: runtime.GOARCH,
			Name: "incentru_" + runtime.GOOS + "_" + runtime.GOARCH, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(build))}}})
		sig, err := Sign(key, manifest)
		if err != nil {
			t.Fatal(err)
		}
		tmp, err := s.TempFile()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = tmp.Write(build)
		tmp.Close()
		if err := s.Stage(tmp.Name(), v, "1.0.0", manifest, sig, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	s, dir := Open(t.TempDir()), t.TempDir()
	stage(s, "2.0.0", "2.0.0", priv)
	path, err := s.CopyVerified("2.0.0", dir, keys)
	if err != nil || path != filepath.Join(dir, "2.0.0", binaryName) {
		t.Fatalf("a signed release: %q, %v", path, err)
	}
	if err := os.WriteFile(s.Binary("2.0.0"), []byte("something else"), 0o700); err != nil {
		t.Fatal(err)
	}
	if again, err := s.CopyVerified("2.0.0", dir, keys); err != nil || again != path {
		t.Errorf("a copy that is there: %q, %v", again, err)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, []byte("build 2.0.0")) {
		t.Errorf("the copy holds %q", b)
	}

	stage(s, "3.0.0", "3.0.0", priv)
	if _, err := s.CopyVerified("3.0.0", dir, keys); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the copy of the version before stays")
	}

	for name, change := range map[string]func(){
		"a key it does not trust":   func() { stage(s, "4.0.0", "4.0.0", stranger) },
		"another version's release": func() { stage(s, "4.0.0", "2.5.0", priv) },
		"a changed build": func() {
			stage(s, "4.0.0", "4.0.0", priv)
			if err := os.WriteFile(s.Binary("4.0.0"), []byte("build 4.0.1"), 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"a build with more after it": func() {
			stage(s, "4.0.0", "4.0.0", priv)
			if err := os.WriteFile(s.Binary("4.0.0"), []byte("build 4.0.0 and more"), 0o700); err != nil {
				t.Fatal(err)
			}
		},
	} {
		change()
		if got, err := s.CopyVerified("4.0.0", dir, keys); err == nil {
			t.Errorf("%s: copied to %s", name, got)
		}
		if files, _ := filepath.Glob(filepath.Join(dir, "4.0.0", "*")); len(files) > 0 {
			t.Errorf("%s: %q is left behind", name, files)
		}
	}
	if _, err := s.CopyVerified("../4.0.0", dir, keys); err == nil {
		t.Error("a version that is a path was accepted")
	}
}
