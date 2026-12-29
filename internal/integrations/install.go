// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package integrations

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/update"
)

// Result says what an install did.
type Result struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Version string `json:"version"`
	// Previous is the version installed before, if any.
	Previous string `json:"previous,omitempty"`
	// Replaces is the version of the copy that ships with incentru, when the integration takes
	// its place, and Behind is that version when the copy that ships stays in use, being newer.
	Replaces string `json:"replaces,omitempty"`
	Behind   string `json:"behind,omitempty"`
	// Chosen is true when the version was asked for by its number, so it stays until another is
	// chosen.
	Chosen bool `json:"chosen,omitempty"`
	// KeyID is the marketplace key that signed the release.
	KeyID string `json:"key_id,omitempty"`
	// Switched is true when that release was already installed, and asking for it by its number, or
	// no longer doing so, changed which copy is used: it or the one that ships with incentru.
	Switched bool `json:"switched,omitempty"`
	// Unchanged is true when that release was already installed.
	Unchanged bool `json:"unchanged,omitempty"`
	// Note is something worth telling, such as a newer release that needs a newer incentru.
	Note string `json:"note,omitempty"`
}

// Install installs the release of key at version from the marketplace into dir, or with no
// version the newest one it can. The release must be signed by a trusted key and its bundle
// must match it; nothing is written otherwise. A version given is one somebody asked for by its
// number: it stays until another is chosen.
func Install(ctx context.Context, src *Source, dir, key, version string) (Result, error) {
	return Restore(ctx, src, dir, key, version, version != "")
}

// Restore is Install for a version that comes from a record of another machine, not from
// somebody's choice now: chosen says whether it was asked for by its number there.
func Restore(ctx context.Context, src *Source, dir, key, version string, chosen bool) (Result, error) {
	ix, state, err := src.Index(ctx)
	if err != nil {
		return Result{}, err
	}
	res, err := installFrom(ctx, src, ix, dir, key, version, chosen)
	if err == nil && res.Note == "" && !res.Unchanged && state.Problem != "" {
		res.Note = "the marketplace index kept on this machine was used: " + state.Problem
	}
	return res, err
}

// InstallNewest installs the newest release of key it can, as Install does, by an index src has
// read already. Several updates then read it once.
func InstallNewest(ctx context.Context, src *Source, ix *marketplace.Index, dir, key string) (Result, error) {
	return installFrom(ctx, src, ix, dir, key, "", false)
}

func installFrom(ctx context.Context, src *Source, ix *marketplace.Index, dir, key, version string, chosen bool) (Result, error) {
	r, ir, note, err := Pick(ix, key, version)
	if err != nil {
		return Result{}, err
	}
	if res, done, err := installed(dir, r, src.Keys); done || err != nil {
		if err != nil {
			return res, err
		}
		was, _ := Read(dir, key)
		res.Chosen = chosen
		if _, behind := besideBundled(key, r.Version, chosen); behind != "" {
			res.Behind, res.Switched = behind, was.Chosen
		} else if _, behind := besideBundled(key, r.Version, was.Chosen); behind != "" {
			res.Switched = true
		}
		return res, setChosen(dir, key, chosen)
	}
	fsys, err := src.Bundle(ctx, ir, r)
	if err != nil {
		return Result{}, err
	}
	res, err := installRelease(dir, r, ir.Release, ir.Signature, fsys, src.URL, chosen)
	res.Note = note
	return res, err
}

// InstallFile installs a release from a bundle file, <key>-<version>.tar.gz, with its release
// document and signature beside it (<key>-<version>.release.json and .release.json.sig), for a
// machine that cannot reach the marketplace. When ix, an index kept on this machine, lists the
// release as withdrawn, it refuses it.
func InstallFile(dir, bundlePath string, keys map[string]ed25519.PublicKey, ix *marketplace.Index) (Result, error) {
	if !strings.HasSuffix(bundlePath, ".tar.gz") {
		return Result{}, fmt.Errorf("%s is not a bundle (<key>-<version>.tar.gz)", bundlePath)
	}
	docPath := strings.TrimSuffix(bundlePath, ".tar.gz") + ".release.json"
	doc, err := readCapped(docPath, 1<<20)
	if err != nil {
		return Result{}, fmt.Errorf("the release document beside the bundle: %w", err)
	}
	sigBytes, err := readCapped(docPath+".sig", maxSig)
	if err != nil {
		return Result{}, fmt.Errorf("the release signature beside the bundle: %w", err)
	}
	r, err := marketplace.VerifyRelease(doc, sigBytes, keys)
	if err != nil {
		return Result{}, err
	}
	if ix != nil {
		if _, ir, ok := ix.Find(r.Key, r.Version); ok && ir.Withdrawn != nil {
			return Result{}, fmt.Errorf("%s %s was withdrawn: %s", r.Key, r.Version, ir.Withdrawn.Reason)
		}
	}
	if err := Runnable(r); err != nil {
		return Result{}, fmt.Errorf("%s %s: %w", r.Key, r.Version, err)
	}
	if res, done, err := installed(dir, r, keys); done || err != nil {
		return res, err
	}
	bundle, err := readCapped(bundlePath, marketplace.MaxBundle)
	if err != nil {
		return Result{}, err
	}
	fsys, err := marketplace.OpenBundle(bundle, r)
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", bundlePath, err)
	}
	var sig marketplace.Signature
	_ = json.Unmarshal(sigBytes, &sig) // VerifyRelease read it
	abs, _ := filepath.Abs(bundlePath)
	return installRelease(dir, r, doc, sig, fsys, abs, false)
}

// installed checks what is installed under r's key: one installed from a folder is refused, and
// the same release from the marketplace needs nothing done, unless its files no longer match the
// release, in which case it is installed again.
func installed(dir string, r *marketplace.Release, keys map[string]ed25519.PublicKey) (Result, bool, error) {
	in, ok := Read(dir, r.Key)
	switch {
	case !ok:
		return Result{}, false, nil
	case in.Source != connector.SourceMarketplace:
		return Result{}, true, fmt.Errorf("%s is installed from the folder %s: remove it first (incentru integrations remove %s)", r.Key, in.From, r.Key)
	case in.Version != r.Version:
		return Result{}, false, nil
	}
	if _, err := loadOne(filepath.Join(dir, r.Key), r.Key, keys); err != nil {
		return Result{}, false, nil
	}
	return Result{Key: r.Key, Name: r.Name, Version: r.Version, Unchanged: true}, true, nil
}

// installRelease writes a release's module, whose files fsys holds and match r, after checking
// it meets the contract and is the module r describes.
func installRelease(dir string, r *marketplace.Release, doc json.RawMessage, sig marketplace.Signature, fsys fs.FS, from string, chosen bool) (Result, error) {
	problems := connector.Released(connector.CheckModule(fsys))
	if connector.Failed(problems) {
		var msgs []string
		for _, p := range problems {
			if p.Severity == "error" {
				msgs = append(msgs, p.String())
			}
		}
		return Result{}, mark(ErrNotVerified, fmt.Errorf("%s %s does not pass the module check: %s", r.Key, r.Version, strings.Join(msgs, "; ")))
	}
	c, err := CheckModule(fsys, r)
	if err != nil {
		return Result{}, mark(ErrNotVerified, fmt.Errorf("%s %s: %w", r.Key, r.Version, err))
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, doc); err != nil {
		return Result{}, err
	}
	files := make([]string, 0, len(r.Files))
	for _, f := range r.Files {
		files = append(files, f.Path)
	}
	res := Result{Key: r.Key, Name: r.Name, Version: r.Version, KeyID: sig.KeyID, Chosen: chosen}
	if prev, ok := Read(dir, r.Key); ok {
		res.Previous = prev.Version
	}
	res.Replaces, res.Behind = besideBundled(r.Key, r.Version, chosen)
	in := Installation{Source: connector.SourceMarketplace, From: from, Version: r.Version,
		Installed: time.Now().UTC().Truncate(time.Second), Chosen: chosen, Digest: Digest(c),
		Release: compact.Bytes(), Signature: &sig}
	if err := write(dir, r.Key, fsys, files, in); err != nil {
		return Result{}, err
	}
	return res, nil
}

// besideBundled gives the version of the copy of key that ships with incentru, if one does: as
// replaces when the release version takes its place, and as behind when that copy is newer and
// stays in use.
func besideBundled(key, version string, chosen bool) (replaces, behind string) {
	b, ok := connector.Builtin().Get(key)
	if !ok {
		return "", ""
	}
	v := b.Manifest().Version
	if !chosen && update.Newer(v, version) {
		return "", v
	}
	return v, ""
}

// InstallDev checks the module in the folder from, one someone is writing, and installs it
// into dir. It is not verified. It returns what the check found.
func InstallDev(dir, from string) (Result, []connector.Problem, error) {
	from, err := filepath.Abs(from)
	if err != nil {
		return Result{}, nil, err
	}
	fsys := named.DirFS(from)
	problems := connector.CheckModule(fsys)
	if connector.Failed(problems) {
		return Result{}, problems, fmt.Errorf("the module in %s does not pass the check; nothing was installed", from)
	}
	m, err := contract.Load(fsys, ".")
	if err != nil {
		return Result{}, problems, err
	}
	if m.TheKind() == contract.KindBuiltin {
		return Result{}, problems, errors.New("a builtin module describes a connector compiled into incentru, and cannot be installed")
	}
	if _, ships := connector.Builtin().Get(m.Key); ships {
		return Result{}, problems, fmt.Errorf("a connector that ships with incentru has the key %q: give the module another key", m.Key)
	}
	if in, ok := Read(dir, m.Key); ok && in.Source == connector.SourceMarketplace {
		return Result{}, problems, fmt.Errorf("%s %s is installed from the marketplace: give the module another key, or remove it first (incentru integrations remove %s)",
			m.Key, in.Version, m.Key)
	}
	c, err := connector.FromModule(m)
	if err != nil {
		return Result{}, problems, err
	}
	files := []string{contract.File}
	if p, ok := contract.LocalPath(m.Logo); ok {
		files = append(files, p)
	}
	if m.TheKind() == contract.KindWasm {
		files = append(files, contract.WasmFile)
	}
	tests, _ := fs.Glob(fsys, "tests/*.json")
	files = append(files, tests...)
	res := Result{Key: m.Key, Name: m.Name, Version: m.Version}
	if prev, ok := Read(dir, m.Key); ok {
		res.Previous = prev.Version
	}
	in := Installation{Source: connector.SourceDev, From: from, Version: m.Version,
		Installed: time.Now().UTC().Truncate(time.Second), Digest: Digest(c)}
	return res, problems, write(dir, m.Key, fsys, files, in)
}

func readCapped(p string, limit int64) ([]byte, error) {
	f, err := named.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", p, limit)
	}
	b := make([]byte, info.Size())
	if _, err := io.ReadFull(f, b); err != nil {
		return nil, err
	}
	return b, nil
}
