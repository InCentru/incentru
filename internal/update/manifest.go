// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package update lets a node move itself to a newer signed release.
//
// A release is a manifest listing one build per OS and architecture, signed with Ed25519 by the
// release key, whose public half every build carries (TrustedKeys). The control plane only
// relays releases: it can withhold one, but never make a node run a build the key did not sign
// or move a node back to an older version.
//
// The installed binary (the base) is never modified. Releases are staged under
// <state>/releases/<version>/, and when `up` starts, the base runs the staged build if it is
// newer than itself (Decide). A staged build that does not reach the control plane in three
// starts is marked bad, and the node goes back to the build before it.
package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

// Schema names the manifest format and is the signature's context. It is a
// protocol constant shared with the control plane and release signing, not a
// product name: renaming it needs a lockstep change and re-signing.
const Schema = "incentru-agent-release-v1"

// MaxBinary is the largest build a node downloads.
const MaxBinary = 256 << 20

const (
	ManifestFile  = "manifest.json"
	SignatureFile = "manifest.sig"
)

// DesktopSchema names the manifest of the desktop app's builds (incentru-tray) in a release.
// It is signed by the same keys as the main manifest, with its own schema as the signature's
// context, so neither manifest can pass for the other.
const DesktopSchema = "incentru-app-release-v1"

const (
	DesktopManifestFile  = "desktop-manifest.json"
	DesktopSignatureFile = "desktop-manifest.sig"
)

// File is one build in a release.
type File struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Manifest describes a release. Readers ignore fields they do not know.
type Manifest struct {
	Schema  string `json:"schema"`
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`
	BuiltAt string `json:"built_at,omitempty"`
	Files   []File `json:"files"`
}

// Signature is the manifest.sig file.
type Signature struct {
	KeyID     string `json:"key_id"`
	Signature string `json:"signature"`
}

// KeyID names a public key: the first 8 bytes of its SHA-256, in hex.
func KeyID(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return hex.EncodeToString(h[:8])
}

func signed(schema string, manifest []byte) []byte {
	return append([]byte(schema+"\n"), manifest...)
}

// Sign signs manifest bytes with an Ed25519 private key and returns the manifest.sig bytes.
func Sign(key ed25519.PrivateKey, manifest []byte) ([]byte, error) {
	return signAs(Schema, key, manifest)
}

// SignDesktop signs a desktop manifest and returns the desktop-manifest.sig bytes.
func SignDesktop(key ed25519.PrivateKey, manifest []byte) ([]byte, error) {
	return signAs(DesktopSchema, key, manifest)
}

func signAs(schema string, key ed25519.PrivateKey, manifest []byte) ([]byte, error) {
	pub, ok := key.Public().(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("not an Ed25519 key")
	}
	return json.MarshalIndent(Signature{
		KeyID:     KeyID(pub),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, signed(schema, manifest))),
	}, "", "  ")
}

var (
	hexSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
	safeName  = regexp.MustCompile(`^incentru_[a-z0-9]+_[a-z0-9]+(\.exe)?$`)
	trayName  = regexp.MustCompile(`^incentru-tray_[a-z0-9]+_[a-z0-9]+(\.exe)?$`)
)

// Verify checks the signature over manifest with keys (key id → public key) and returns the
// parsed manifest. It refuses an unknown key, a bad signature and a manifest that is not well
// formed.
func Verify(manifest, sig []byte, keys map[string]ed25519.PublicKey) (*Manifest, error) {
	return verifyAs(Schema, safeName, manifest, sig, keys)
}

// VerifyDesktop is Verify for a desktop manifest, whose entries are incentru-tray builds.
func VerifyDesktop(manifest, sig []byte, keys map[string]ed25519.PublicKey) (*Manifest, error) {
	return verifyAs(DesktopSchema, trayName, manifest, sig, keys)
}

func verifyAs(schema string, names *regexp.Regexp, manifest, sig []byte, keys map[string]ed25519.PublicKey) (*Manifest, error) {
	var s Signature
	if err := json.Unmarshal(sig, &s); err != nil {
		return nil, fmt.Errorf("the signature cannot be read: %w", err)
	}
	pub, ok := keys[s.KeyID]
	if !ok {
		return nil, fmt.Errorf("the release is signed by key %q, which this build does not trust", s.KeyID)
	}
	raw, err := base64.StdEncoding.DecodeString(s.Signature)
	if err != nil || !ed25519.Verify(pub, signed(schema, manifest), raw) {
		return nil, errors.New("the release's signature is not valid")
	}
	var m Manifest
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil, fmt.Errorf("the manifest cannot be read: %w", err)
	}
	if m.Schema != schema {
		return nil, fmt.Errorf("the manifest's schema is %q, not %q", m.Schema, schema)
	}
	if !Valid(m.Version) {
		return nil, fmt.Errorf("the manifest's version %q is not a semantic version", m.Version)
	}
	for _, f := range m.Files {
		if !names.MatchString(f.Name) || !hexSHA256.MatchString(f.SHA256) || f.Size <= 0 || f.Size > MaxBinary {
			return nil, fmt.Errorf("the manifest's entry for %s/%s is not well formed", f.OS, f.Arch)
		}
	}
	return &m, nil
}

// Entry returns the build for goos/goarch.
func (m *Manifest) Entry(goos, goarch string) (File, bool) {
	for _, f := range m.Files {
		if f.OS == goos && f.Arch == goarch {
			return f, true
		}
	}
	return File{}, false
}
