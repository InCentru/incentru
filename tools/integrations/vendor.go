// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/marketplace"
)

// coreModules are the modules that belong to incentru itself. They are never vendored.
var coreModules = []string{"echo", "http", "ldap", "llm", "noop", "scim", "secret", "smtp", "sql"}

// lockEntry pins one vendored integration to a signed release. The release document and its
// signature are kept as published, so the lock can be checked offline.
type lockEntry struct {
	Key       string                `json:"key"`
	Version   string                `json:"version"`
	Release   json.RawMessage       `json:"release"`
	Signature marketplace.Signature `json:"signature"`
}

// setFlag collects -set values: key or key@version, repeated or comma-separated.
type setFlag map[string]string

func (s setFlag) String() string { return "" }

func (s setFlag) Set(v string) error {
	for _, item := range strings.Split(v, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key, version, _ := strings.Cut(item, "@")
		if key == "" {
			return fmt.Errorf("-set %q has no key", item)
		}
		s[key] = version
	}
	return nil
}

type vendorArgs struct {
	lock, modules string
	set           setFlag
	latest        bool
	source        *integrations.Source
}

// vendored is a release checked and ready to be written.
type vendored struct {
	entry lockEntry
	files map[string][]byte
	old   string
}

// vendor copies the modules of signed releases into the modules directory and pins them in the
// lock. It verifies every release and bundle before it writes anything.
func vendor(ctx context.Context, stdout io.Writer, a vendorArgs) error {
	if a.lock == "" || a.modules == "" {
		return errors.New("vendor needs -lock and -modules")
	}
	lock, err := readLock(a.lock)
	if err != nil {
		return err
	}
	old := map[string]string{}
	want := map[string]string{}
	for _, e := range lock {
		old[e.Key] = e.Version
		want[e.Key] = e.Version
		if a.latest {
			want[e.Key] = ""
		}
	}
	for k, v := range a.set {
		want[k] = v
	}
	if len(want) == 0 {
		return errors.New("nothing to vendor: the lock is empty and no -set was given")
	}
	keys := make([]string, 0, len(want))
	for k := range want {
		if slices.Contains(coreModules, k) {
			return fmt.Errorf("%s is part of incentru and is not vendored", k)
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	ix, _, err := a.source.Index(ctx)
	if err != nil {
		return err
	}
	var out []vendored
	for _, k := range keys {
		r, ir, _, err := integrations.Pick(ix, k, want[k])
		if err != nil {
			return err
		}
		fsys, err := a.source.Bundle(ctx, ir, r)
		if err != nil {
			return err
		}
		if _, err := integrations.CheckModule(fsys, r); err != nil {
			return fmt.Errorf("%s %s: %w", k, r.Version, err)
		}
		files, err := moduleFiles(fsys)
		if err != nil {
			return fmt.Errorf("%s %s: %w", k, r.Version, err)
		}
		out = append(out, vendored{
			entry: lockEntry{Key: k, Version: r.Version, Release: ir.Release, Signature: ir.Signature},
			files: files, old: old[k]})
	}

	// Every release checked: now write.
	for _, v := range out {
		if err := writeModuleDir(filepath.Join(a.modules, v.entry.Key), v.files); err != nil {
			return err
		}
	}
	byKey := map[string]lockEntry{}
	for _, e := range lock {
		byKey[e.Key] = e
	}
	for _, v := range out {
		byKey[v.entry.Key] = v.entry
	}
	next := make([]lockEntry, 0, len(byKey))
	for _, e := range byKey {
		next = append(next, e)
	}
	sort.Slice(next, func(i, j int) bool { return next[i].Key < next[j].Key })
	if err := writeLock(a.lock, next); err != nil {
		return err
	}
	for _, v := range out {
		status := "unchanged"
		switch {
		case v.old == "":
			status = "added"
		case v.old != v.entry.Version:
			status = "updated from " + v.old
		}
		fmt.Fprintf(stdout, "%s %s (%s)\n", v.entry.Key, v.entry.Version, status)
	}
	return nil
}

// moduleFiles picks from a bundle the files incentru loads: connector.json, the logos and the
// WebAssembly module. The README, changelog and tests stay in the integrations repository.
func moduleFiles(fsys fs.FS) (map[string][]byte, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !(name == "connector.json" || name == "connector.wasm" || path.Ext(name) == ".svg") {
			continue
		}
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		out[name] = b
	}
	if out["connector.json"] == nil {
		return nil, errors.New("the bundle has no connector.json")
	}
	return out, nil
}

// writeModuleDir replaces the files in dir with files.
func writeModuleDir(dir string, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Type().IsRegular() && files[e.Name()] == nil {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func readLock(name string) ([]lockEntry, error) {
	b, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var lock []lockEntry
	if err := json.Unmarshal(b, &lock); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return lock, nil
}

// writeLock writes the lock without HTML escaping, so the release documents keep their bytes.
func writeLock(name string, lock []lockEntry) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(lock); err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}
