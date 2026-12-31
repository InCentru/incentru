// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package marketplace

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"testing/fstest"
	"time"

	"github.com/InCentru/incentru/contract"
)

const (
	// MaxBundle is the largest bundle, compressed or not.
	MaxBundle = 40 << 20
	// MaxFiles is the most files a bundle or installed integration holds, including fixtures.
	MaxFiles = 1_000
)

// Pack makes the bundle of the module whose directory is dir: connector.json, its logo,
// README.md, CHANGELOG.md and the fixtures in tests/*.json, plus wasm as connector.wasm for a
// wasm module. Live scenarios (tests/live) and anything else in the directory stay out. The
// bundle is the same bytes whenever the files are: its entries are sorted and carry no times,
// owners or modes of their own.
func Pack(dir fs.FS, wasm []byte) ([]byte, []File, error) {
	raw, err := fs.ReadFile(dir, contract.File)
	if err != nil {
		return nil, nil, err
	}
	m, err := contract.Parse(raw)
	if err != nil {
		return nil, nil, err
	}
	if m.Kind != contract.KindDeclarative && m.Kind != contract.KindWasm {
		return nil, nil, fmt.Errorf("an integration is a declarative or wasm module, not %s", m.Kind)
	}
	if (m.Kind == contract.KindWasm) != (wasm != nil) {
		return nil, nil, errors.New("a wasm module is packed with its built code, and only a wasm module")
	}
	files := map[string][]byte{}
	read := func(p string, required bool) error {
		b, err := fs.ReadFile(dir, p)
		if errors.Is(err, fs.ErrNotExist) && !required {
			return nil
		}
		if err != nil {
			return err
		}
		files[p] = b
		return nil
	}
	if err := read(contract.File, true); err != nil {
		return nil, nil, err
	}
	if p, ok := contract.LocalPath(m.Logo); ok {
		if !allowedPath(p) {
			return nil, nil, fmt.Errorf("the logo %s is not an .svg file next to %s", p, contract.File)
		}
		if err := read(p, true); err != nil {
			return nil, nil, err
		}
	}
	for _, p := range []string{"README.md", "CHANGELOG.md"} {
		if err := read(p, false); err != nil {
			return nil, nil, err
		}
	}
	tests, _ := fs.Glob(dir, "tests/*.json")
	for _, p := range tests {
		if !allowedPath(p) {
			return nil, nil, fmt.Errorf("%s: name fixtures with letters, digits, _, . and -", p)
		}
		if err := read(p, true); err != nil {
			return nil, nil, err
		}
	}
	if wasm != nil {
		files[contract.WasmFile] = wasm
	}
	return pack(files)
}

func pack(files map[string][]byte) ([]byte, []File, error) {
	if len(files) > MaxFiles {
		return nil, nil, fmt.Errorf("a bundle holds at most %d files", MaxFiles)
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	var buf bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	tw := tar.NewWriter(gz)
	var list []File
	var total int64
	for _, p := range paths {
		b := files[p]
		total += int64(len(b))
		hdr := &tar.Header{Typeflag: tar.TypeReg, Name: p, Mode: 0o644, Size: int64(len(b)),
			ModTime: time.Unix(0, 0), Format: tar.FormatPAX}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, nil, err
		}
		if _, err := tw.Write(b); err != nil {
			return nil, nil, err
		}
		list = append(list, File{Path: p, SHA256: sum(b), Size: int64(len(b))})
	}
	if err := tw.Close(); err != nil {
		return nil, nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, nil, err
	}
	if total > MaxBundle || buf.Len() > MaxBundle {
		return nil, nil, fmt.Errorf("a bundle is at most %d MiB", MaxBundle>>20)
	}
	return buf.Bytes(), list, nil
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// OpenBundle checks a bundle against its release document, which must already be verified:
// the bundle's hash, and that it holds exactly the files the release lists, with their hashes.
// It returns the module's directory.
func OpenBundle(bundle []byte, r *Release) (fs.FS, error) {
	if int64(len(bundle)) != r.Bundle.Size || sum(bundle) != r.Bundle.SHA256 {
		return nil, errors.New("the bundle is not the one the release names")
	}
	gz, err := gzip.NewReader(bytes.NewReader(bundle))
	if err != nil {
		return nil, fmt.Errorf("the bundle is not a gzip file: %w", err)
	}
	tr := tar.NewReader(gz)
	out := fstest.MapFS{}
	var total int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the bundle cannot be read: %w", err)
		}
		i := slices.IndexFunc(r.Files, func(f File) bool { return f.Path == hdr.Name })
		if hdr.Typeflag != tar.TypeReg || i < 0 || out[hdr.Name] != nil {
			return nil, fmt.Errorf("the bundle holds %q, which the release does not list", hdr.Name)
		}
		want := r.Files[i]
		total += want.Size
		if total > MaxBundle {
			return nil, errors.New("the bundle is too large")
		}
		b, err := io.ReadAll(io.LimitReader(tr, want.Size+1))
		if err != nil {
			return nil, err
		}
		if int64(len(b)) != want.Size || sum(b) != want.SHA256 {
			return nil, fmt.Errorf("%s is not the file the release names", hdr.Name)
		}
		out[hdr.Name] = &fstest.MapFile{Data: b, Mode: 0o644}
	}
	if len(out) != len(r.Files) {
		return nil, errors.New("the bundle does not hold every file the release lists")
	}
	return out, nil
}
