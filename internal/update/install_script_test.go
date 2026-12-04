// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"os"
	"testing"
)

// install.sh checks a release with the key it carries, so that key must be a release key.
func TestInstallScriptTrustsAReleaseKey(t *testing.T) {
	script, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(script, []byte("-----BEGIN PUBLIC KEY-----"))
	if at < 0 {
		t.Fatal("install.sh carries no public key")
	}
	block, _ := pem.Decode(script[at:])
	if block == nil {
		t.Fatal("install.sh's public key is not PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	pub, ok := parsed.(ed25519.PublicKey)
	if !ok {
		t.Fatalf("install.sh's key is a %T, not Ed25519", parsed)
	}
	keys, err := ParseKeys(releaseKeys)
	if err != nil {
		t.Fatal(err)
	}
	if k, ok := keys[KeyID(pub)]; !ok || !k.Equal(pub) {
		t.Fatalf("install.sh's key %s is not in release_keys.json", KeyID(pub))
	}
}
