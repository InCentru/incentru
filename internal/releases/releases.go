// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package releases says what each release of incentru can run: the versions of the connector
// contract, the declarative language and the WebAssembly host API it reads, the file limit and
// the bundled connectors. releases.json holds one row for each release, newest first. What is
// built from this source and not released yet has the version Next.
package releases

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/update"
)

// Next is the version of the row for what no release has yet.
const Next = "next"

//go:embed releases.json
var built []byte

// Release is what one release of incentru can run.
type Release struct {
	Version string `json:"version"`
	// Contract, Language and Host are the newest versions of the connector contract, the
	// declarative language and the WebAssembly host API it reads.
	Contract int `json:"contract"`
	Language int `json:"language"`
	Host     int `json:"host"`
	// MaxFiles is the bundle file limit. Releases without this field accept up to 200 files.
	MaxFiles int `json:"max_files,omitempty"`
	// Connectors are the keys of the bundled connectors that came with this release.
	Connectors []string `json:"connectors"`
}

// Table is the releases, newest first.
type Table []Release

// Built is the table this program was built with.
func Built() Table {
	t, err := Parse(built)
	if err != nil {
		panic(err) // the table is compiled in, and a test reads it
	}
	return t
}

// Parse reads a table and checks that it is in order.
func Parse(b []byte) (Table, error) {
	var t Table
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("the table of releases cannot be read: %w", err)
	}
	if len(t) == 0 {
		return nil, errors.New("the table of releases is empty")
	}
	for i, r := range t {
		if i == 0 && r.Version == Next {
			continue
		}
		if !update.Valid(r.Version) {
			return nil, fmt.Errorf("the table of releases has the version %q", r.Version)
		}
		if i > 0 && t[i-1].Version != Next && !update.Newer(t[i-1].Version, r.Version) {
			return nil, fmt.Errorf("the table of releases has %s before %s: the newest comes first", t[i-1].Version, r.Version)
		}
	}
	return t, nil
}

// Public returns the releases people can get when version is the newest public one. The table
// must have a row for version.
func (t Table) Public(version string) (Table, error) {
	for i, r := range t {
		if r.Version != Next && !update.Newer(r.Version, version) {
			if update.Newer(version, r.Version) {
				break
			}
			return t[i:], nil
		}
	}
	return nil, fmt.Errorf("the table of releases has no row for incentru %s", version)
}

// Since returns the oldest release in t that can run r, and false when none can.
func (t Table) Since(r *marketplace.Release) (string, bool) {
	for _, have := range slices.Backward(t) {
		if have.runs(r) {
			return have.Version, true
		}
	}
	return "", false
}

func (have Release) runs(r *marketplace.Release) bool {
	return len(r.Files) <= cmp.Or(have.MaxFiles, 200) &&
		r.Contract <= have.Contract &&
		(r.Kind != contract.KindDeclarative || r.Language <= have.Language) &&
		(r.Kind != contract.KindWasm || r.Host <= have.Host)
}

// Reads returns the oldest release in t that reads version language of the declarative
// language, and false when none does.
func (t Table) Reads(language int) (string, bool) {
	for _, have := range slices.Backward(t) {
		if language <= have.Language {
			return have.Version, true
		}
	}
	return "", false
}

// Has says whether the newest release in t ships with the connector key.
func (t Table) Has(key string) bool {
	return slices.ContainsFunc(t, func(r Release) bool { return slices.Contains(r.Connectors, key) })
}
