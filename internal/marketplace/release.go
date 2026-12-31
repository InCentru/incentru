// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package marketplace

import (
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/update"
)

// ReleaseSchema names the release document's format and is part of what its signature covers.
const ReleaseSchema = "incentru-integration-release/1"

// Release is a release document, <key>-<version>.release.json. Readers ignore fields they do not
// know.
type Release struct {
	Schema      string `json:"schema"`
	Key         string `json:"key"`
	Version     string `json:"version"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Contract    int    `json:"contract"`
	Language    int    `json:"language,omitempty"`
	Host        int    `json:"host,omitempty"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Publisher   string `json:"publisher"`
	Source      Source `json:"source"`
	// Build is how a WebAssembly module's code was built from its source.
	Build  *Build    `json:"build,omitempty"`
	Bundle BundleRef `json:"bundle"`
	Files  []File    `json:"files"`
	// Digest is the hex digest a node declares for the module, so a control plane can tell
	// which release a node runs.
	Digest        string        `json:"digest"`
	Compatibility Compatibility `json:"compatibility"`
	Released      string        `json:"released"`
}

// Source is the tagged commit a release was built from.
type Source struct {
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Commit     string `json:"commit"`
}

// Build names the container image, by digest, that built a WebAssembly module.
type Build struct {
	Image string `json:"image"`
}

// BundleRef names the bundle file.
type BundleRef struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// File is one file of a bundle.
type File struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Compatibility says which versions of the system an integration was tested against.
type Compatibility struct {
	System  string   `json:"system"`
	Results []Result `json:"results"`
}

// Result is one test run: against a live system of a version (mode "live"), or against the
// fixtures written for an API version (mode "fixtures").
type Result struct {
	SystemVersion string `json:"system_version,omitempty"`
	API           string `json:"api,omitempty"`
	Mode          string `json:"mode"`
	Result        string `json:"result"`
	// Expected is the result the integration's compat.json expects, when it is not "pass": a
	// version known not to work is listed with "fail".
	Expected string `json:"expected,omitempty"`
	Date     string `json:"date"`
	// Incentru is the incentru version the tests ran with.
	Incentru string   `json:"incentru"`
	Failed   []string `json:"failed,omitempty"`
}

var (
	keyRE     = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)
	hexSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
	commitRE  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// BundleName is the bundle file of a release.
func BundleName(key, version string) string { return key + "-" + version + ".tar.gz" }

// VerifyRelease checks the signature over a release document with keys and returns the
// document. It refuses an unknown key, a bad signature and a document that is not well formed.
func VerifyRelease(doc, sig []byte, keys map[string]ed25519.PublicKey) (*Release, error) {
	s, err := parseSig(sig)
	if err != nil {
		return nil, err
	}
	return verifyRelease(doc, s, keys)
}

func verifyRelease(doc []byte, sig Signature, keys map[string]ed25519.PublicKey) (*Release, error) {
	if err := verify(ReleaseSchema, doc, sig, keys); err != nil {
		return nil, fmt.Errorf("release: %w", err)
	}
	var r Release
	if err := json.Unmarshal(doc, &r); err != nil {
		return nil, fmt.Errorf("release: %w", err)
	}
	if err := r.Check(); err != nil {
		return nil, fmt.Errorf("release %s %s: %w", r.Key, r.Version, err)
	}
	return &r, nil
}

// Check reports what makes the release document not well formed.
func (r *Release) Check() error {
	switch {
	case r.Schema != ReleaseSchema:
		return fmt.Errorf("the schema is %q, not %q", r.Schema, ReleaseSchema)
	case !keyRE.MatchString(r.Key):
		return fmt.Errorf("%q is not a module key", r.Key)
	case !update.Valid(r.Version) || r.Version[0] == 'v':
		return fmt.Errorf("%q is not a semantic version", r.Version)
	case r.Kind != contract.KindDeclarative && r.Kind != contract.KindWasm:
		return fmt.Errorf("an integration is declarative or wasm, not %q", r.Kind)
	case r.Kind == contract.KindWasm && r.Host == 0:
		return fmt.Errorf("a wasm module names its host API")
	case r.Kind == contract.KindDeclarative && (r.Language == 0 || r.Host != 0):
		return fmt.Errorf("a declarative module names its language, and no host API")
	case r.Source.Tag != r.Key+"/v"+r.Version || !commitRE.MatchString(r.Source.Commit):
		return fmt.Errorf("the source is not the tag %s/v%s at a commit", r.Key, r.Version)
	case r.Bundle.Name != BundleName(r.Key, r.Version) || !hexSHA256.MatchString(r.Bundle.SHA256) ||
		r.Bundle.Size <= 0 || r.Bundle.Size > MaxBundle:
		return fmt.Errorf("the bundle entry is not well formed")
	case len(r.Files) == 0:
		return fmt.Errorf("the release lists no files")
	case len(r.Files) > MaxFiles:
		return fmt.Errorf("the release lists %d files, but a bundle holds at most %d files", len(r.Files), MaxFiles)
	case !hexSHA256.MatchString(r.Digest):
		return fmt.Errorf("the digest is not a hex SHA-256")
	}
	var seen []string
	for _, f := range r.Files {
		if !allowedPath(f.Path) || !hexSHA256.MatchString(f.SHA256) || f.Size < 0 || slices.Contains(seen, f.Path) {
			return fmt.Errorf("the file entry %q is not well formed", f.Path)
		}
		seen = append(seen, f.Path)
	}
	if !slices.Contains(seen, contract.File) {
		return fmt.Errorf("the bundle has no %s", contract.File)
	}
	if (r.Kind == contract.KindWasm) != slices.Contains(seen, contract.WasmFile) {
		return fmt.Errorf("only a wasm module, and every wasm module, has %s", contract.WasmFile)
	}
	return nil
}

// allowedPath reports whether a bundle may hold a file at p: the module's files only. Pack leaves
// fixtures out, but a release may list them.
func allowedPath(p string) bool {
	if !fs.ValidPath(p) || p == "." {
		return false
	}
	switch p {
	case contract.File, contract.WasmFile, "README.md", "CHANGELOG.md":
		return true
	}
	return logoRE.MatchString(p) || fixtureRE.MatchString(p)
}

var (
	logoRE    = regexp.MustCompile(`^[A-Za-z0-9_.-]+\.svg$`)
	fixtureRE = regexp.MustCompile(`^tests/[A-Za-z0-9_.-]+\.json$`)
)
