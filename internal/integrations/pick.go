// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package integrations

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/update"
)

// Entry returns the index's entry for key.
func Entry(ix *marketplace.Index, key string) (*marketplace.IndexEntry, bool) {
	for i := range ix.Integrations {
		if ix.Integrations[i].Key == key {
			return &ix.Integrations[i], true
		}
	}
	return nil, false
}

// Releases returns the releases of e, newest first.
func Releases(e *marketplace.IndexEntry) []marketplace.IndexRelease {
	out := slices.Clone(e.Releases)
	slices.SortStableFunc(out, func(a, b marketplace.IndexRelease) int {
		switch {
		case update.Newer(a.Version, b.Version):
			return -1
		case update.Newer(b.Version, a.Version):
			return 1
		}
		return 0
	})
	return out
}

// Pick chooses the release of key to install: version, or with no version the newest release
// that is not withdrawn and that this build of incentru can run. The note says when a newer
// release needs a newer incentru.
func Pick(ix *marketplace.Index, key, version string) (r *marketplace.Release, ir *marketplace.IndexRelease, note string, err error) {
	e, ok := Entry(ix, key)
	if !ok {
		return nil, nil, "", fmt.Errorf("the marketplace has no integration %s (incentru integrations search lists them)", key)
	}
	if version != "" {
		r, ir, ok := ix.Find(key, strings.TrimPrefix(version, "v"))
		if !ok {
			return nil, nil, "", fmt.Errorf("the marketplace has no release %s of %s; it has %s", version, key, versionList(e))
		}
		if ir.Withdrawn != nil {
			return nil, nil, "", fmt.Errorf("%s %s was withdrawn: %s", key, r.Version, ir.Withdrawn.Reason)
		}
		if err := Runnable(r); err != nil {
			return nil, nil, "", mark(ErrNeedsNewer, fmt.Errorf("%s %s: %w", key, r.Version, err))
		}
		return r, ir, "", nil
	}
	var skipped string
	for _, rel := range Releases(e) {
		if rel.Withdrawn != nil {
			continue
		}
		r, ir, ok := ix.Find(key, rel.Version)
		if !ok {
			continue
		}
		if Runnable(r) != nil {
			if skipped == "" {
				skipped = r.Version
			}
			continue
		}
		if skipped != "" {
			note = fmt.Sprintf("%s %s needs a newer incentru; update incentru, or wait for its next version if you have the newest", key, skipped)
		}
		return r, ir, note, nil
	}
	if skipped != "" {
		return nil, nil, "", mark(ErrNeedsNewer, fmt.Errorf("every release of %s needs a newer incentru; update incentru, or wait for its next version if you have the newest", key))
	}
	return nil, nil, "", fmt.Errorf("every release of %s was withdrawn", key)
}

func versionList(e *marketplace.IndexEntry) string {
	var vs []string
	for _, r := range Releases(e) {
		v := r.Version
		if r.Withdrawn != nil {
			v += " (withdrawn)"
		}
		vs = append(vs, v)
	}
	if len(vs) == 0 {
		return "none"
	}
	return strings.Join(vs, ", ")
}

// Runnable reports what keeps this build of incentru from running a release's module.
func Runnable(r *marketplace.Release) error {
	switch {
	case r.Contract > contract.Version:
		return fmt.Errorf("it is written to version %d of the connector contract, and this incentru reads version %d", r.Contract, contract.Version)
	case r.Kind == contract.KindDeclarative && (r.Language < contract.MinLanguage || r.Language > contract.LanguageVersion):
		return fmt.Errorf("it is written in version %d of the declarative language, and this incentru reads versions %d to %d",
			r.Language, contract.MinLanguage, contract.LanguageVersion)
	case r.Kind == contract.KindWasm && r.Host > contract.HostVersion:
		return fmt.Errorf("it needs version %d of the WebAssembly host API, and this incentru offers version %d", r.Host, contract.HostVersion)
	}
	return nil
}

// Match is how a system's version compares with the versions a release was tested against.
type Match struct {
	System string `json:"system"`
	// Version is the system's version, as the connector's test reported it.
	Version string `json:"version"`
	// Tested is the tested version closest to Version, and Result that test's result.
	Tested string `json:"tested,omitempty"`
	Result string `json:"result,omitempty"`
	// How is exact, minor (same major and minor version), major (same major version), or none.
	How string `json:"how"`
	// All are the versions tested against a live system.
	All []string `json:"all,omitempty"`
	// Release is the release whose tests these are.
	Release string `json:"release"`
}

var versionPartsRE = regexp.MustCompile(`^v?(\d+)(?:\.(\d+))?(?:\.(\d+))?`)

// Compare matches a system's version with the live tests of release r.
func Compare(r *marketplace.Release, version string) Match {
	m := Match{System: r.Compatibility.System, Version: version, How: "none", Release: r.Version}
	want := versionPartsRE.FindStringSubmatch(strings.TrimSpace(version))
	best := 0
	for _, res := range r.Compatibility.Results {
		if res.SystemVersion == "" {
			continue
		}
		if !slices.Contains(m.All, res.SystemVersion) {
			m.All = append(m.All, res.SystemVersion)
		}
		got := versionPartsRE.FindStringSubmatch(res.SystemVersion)
		level := 0
		switch {
		case strings.TrimSpace(version) == res.SystemVersion:
			level = 4
		case want == nil || got == nil:
		case want[1] == got[1] && want[2] == got[2] && want[3] == got[3] && want[3] != "":
			level = 4
		case want[1] == got[1] && want[2] == got[2] && want[2] != "":
			level = 2
		case want[1] == got[1]:
			level = 1
		}
		if level > best {
			best, m.Tested, m.Result = level, res.SystemVersion, res.Result
		}
	}
	m.How = map[int]string{0: "none", 1: "major", 2: "minor", 4: "exact"}[best]
	return m
}

// Tested lists the system versions release r was tested against live, as "26.0.4 (pass)".
func Tested(r *marketplace.Release) []string {
	var out []string
	for _, res := range r.Compatibility.Results {
		if res.SystemVersion != "" {
			out = append(out, res.SystemVersion+" ("+res.Result+")")
		}
	}
	return out
}
