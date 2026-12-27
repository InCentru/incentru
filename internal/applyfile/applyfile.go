// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package applyfile reads the file `incentru apply` takes: the systems and routines a machine
// should have, written as YAML or JSON.
package applyfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/InCentru/incentru/internal/named"
)

// File is what one or more files describe.
type File struct {
	Systems  []System
	Routines []Routine
}

// System is a connection to a system: its connector, its plain settings and where its secrets
// are read from.
type System struct {
	Name     string
	Type     string
	Settings map[string]any
	Secrets  map[string]SecretSource
	// Client is the name of the client the system is under, "" for none, or nil when the file does
	// not say.
	Client *string
}

// SecretSource says where a secret is read from when the file is applied: an environment
// variable or a file. A secret is never written in the file itself.
type SecretSource struct {
	Env  string
	File string
}

// Routine is one routine: its id and the routine's JSON as a routine file holds it (without the
// id, which is the file's name).
type Routine struct {
	ID   string
	Body map[string]any
}

var systemName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// ReadPath reads path: a file, a directory (every .yaml, .yml and .json file in it, in name
// order) or "-" for stdin. The result merges them all.
func ReadPath(path string, stdin io.Reader) (File, error) {
	if path == "-" {
		raw, err := io.ReadAll(stdin)
		if err != nil {
			return File{}, err
		}
		return Parse(raw)
	}
	// The path is opened once, as it can be a pipe.
	at, err := named.Open(path)
	if err != nil {
		return File{}, err
	}
	defer at.Close()
	info, err := at.Stat()
	if err != nil {
		return File{}, err
	}
	if !info.IsDir() {
		raw, err := io.ReadAll(at)
		if err != nil {
			return File{}, err
		}
		f, err := Parse(raw)
		if err != nil {
			return File{}, fmt.Errorf("%s: %w", path, err)
		}
		return f, nil
	}
	entries, err := at.ReadDir(-1)
	if err != nil {
		return File{}, err
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	var all File
	found := false
	for _, e := range entries {
		if !Reads(e.Name()) {
			continue
		}
		if e.IsDir() {
			continue
		}
		found = true
		name := filepath.Join(path, e.Name())
		raw, err := named.ReadFile(name)
		if err != nil {
			return File{}, err
		}
		f, err := Parse(raw)
		if err != nil {
			return File{}, fmt.Errorf("%s: %w", name, err)
		}
		all.Systems = append(all.Systems, f.Systems...)
		all.Routines = append(all.Routines, f.Routines...)
	}
	if !found {
		return File{}, fmt.Errorf("%s holds no .yaml, .yml or .json file", path)
	}
	return all, check(all)
}

// Reads reports whether ReadPath reads a file called name when it is given the folder it is in.
func Reads(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".yaml", ".yml", ".json":
		return true
	}
	return false
}

// Parse reads one YAML or JSON document and checks it.
func Parse(raw []byte) (File, error) {
	var doc map[string]any
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return File{}, nil
		}
		return File{}, err
	}
	var f File
	for key := range doc {
		if key != "systems" && key != "routines" {
			return File{}, fmt.Errorf("unknown key %q: a file has systems and routines", key)
		}
	}
	systems, err := list(doc, "systems")
	if err != nil {
		return File{}, err
	}
	for i, s := range systems {
		sys, err := parseSystem(s)
		if err != nil {
			return File{}, fmt.Errorf("systems[%d]: %w", i, err)
		}
		f.Systems = append(f.Systems, sys)
	}
	routines, err := list(doc, "routines")
	if err != nil {
		return File{}, err
	}
	for i, r := range routines {
		id, _ := r["id"].(string)
		if id == "" {
			return File{}, fmt.Errorf("routines[%d]: a routine needs an id", i)
		}
		body := map[string]any{}
		for k, v := range r {
			if k != "id" {
				body[k] = v
			}
		}
		f.Routines = append(f.Routines, Routine{ID: id, Body: body})
	}
	return f, check(f)
}

// list returns doc[key] as a list of maps.
func list(doc map[string]any, key string) ([]map[string]any, error) {
	v, ok := doc[key]
	if !ok || v == nil {
		return nil, nil
	}
	items, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a list", key)
	}
	var out []map[string]any
	for i, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s[%d] must be a mapping", key, i)
		}
		out = append(out, m)
	}
	return out, nil
}

func parseSystem(m map[string]any) (System, error) {
	var s System
	for k := range m {
		if !slices.Contains([]string{"name", "type", "settings", "secrets", "client"}, k) {
			return s, fmt.Errorf("unknown key %q: a system has name, type, settings, secrets and client", k)
		}
	}
	s.Name, _ = m["name"].(string)
	s.Type, _ = m["type"].(string)
	if s.Name == "" || s.Type == "" {
		return s, errors.New("a system needs a name and a type")
	}
	if !systemName.MatchString(s.Name) {
		return s, fmt.Errorf("the name %q is not lower-case letters, digits, - and _", s.Name)
	}
	if v, ok := m["client"]; ok {
		name, ok := v.(string)
		if !ok && v != nil {
			return s, fmt.Errorf("system %s: client must be a name", s.Name)
		}
		s.Client = &name
	}
	if v, ok := m["settings"]; ok && v != nil {
		settings, ok := v.(map[string]any)
		if !ok {
			return s, fmt.Errorf("system %s: settings must be a mapping", s.Name)
		}
		s.Settings = settings
	}
	if v, ok := m["secrets"]; ok && v != nil {
		secrets, ok := v.(map[string]any)
		if !ok {
			return s, fmt.Errorf("system %s: secrets must be a mapping", s.Name)
		}
		s.Secrets = map[string]SecretSource{}
		for field, raw := range secrets {
			src, err := parseSecret(raw)
			if err != nil {
				return s, fmt.Errorf("system %s: secret %s: %w", s.Name, field, err)
			}
			s.Secrets[field] = src
		}
	}
	return s, nil
}

func parseSecret(raw any) (SecretSource, error) {
	m, ok := raw.(map[string]any)
	if !ok {
		return SecretSource{}, errors.New("a secret is never written in the file: give {env: NAME} or {file: PATH}")
	}
	env, _ := m["env"].(string)
	file, _ := m["file"].(string)
	if len(m) != 1 || (env == "") == (file == "") {
		return SecretSource{}, errors.New("give exactly one of {env: NAME} or {file: PATH}")
	}
	return SecretSource{Env: env, File: file}, nil
}

// check refuses a name or id used twice.
func check(f File) error {
	seen := map[string]bool{}
	for _, s := range f.Systems {
		if seen[s.Name] {
			return fmt.Errorf("system %s is described twice", s.Name)
		}
		seen[s.Name] = true
	}
	seen = map[string]bool{}
	for _, r := range f.Routines {
		if seen[r.ID] {
			return fmt.Errorf("routine %s is described twice", r.ID)
		}
		seen[r.ID] = true
	}
	return nil
}

// JSON is the routine as a routine file holds it.
func (r Routine) JSON() ([]byte, error) {
	b, err := json.MarshalIndent(r.Body, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
