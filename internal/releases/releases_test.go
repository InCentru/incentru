// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package releases_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/releases"
)

// The first row says what this source reads and ships with.
func TestTheTableSaysWhatThisSourceReads(t *testing.T) {
	table := releases.Built()
	first := table[0]
	if first.Contract != contract.Version || first.Language != contract.LanguageVersion || first.Host != contract.HostVersion || first.MaxFiles != marketplace.MaxFiles {
		t.Errorf("internal/releases/releases.json starts with %s: contract %d, language %d, host %d, file limit %d.\n"+
			"Never change the row of a published release. If the first row is %q, change its numbers. If not, add this row above it:\n"+
			`  {"version": %q, "contract": %d, "language": %d, "host": %d, "max_files": %d, "connectors": []},`,
			first.Version, first.Contract, first.Language, first.Host, first.MaxFiles,
			releases.Next, releases.Next, contract.Version, contract.LanguageVersion, contract.HostVersion, marketplace.MaxFiles)
	}
	var listed []string
	for _, r := range table {
		listed = append(listed, r.Connectors...)
	}
	slices.Sort(listed)
	bundled := connector.Builtin().Keys()
	for _, k := range bundled {
		if !slices.Contains(listed, k) {
			t.Errorf("internal/releases/releases.json lacks the bundled connector %s: add it to \"connectors\" of the row %q (add that row on top when there is none)", k, releases.Next)
		}
	}
	for i, k := range listed {
		if !slices.Contains(bundled, k) {
			t.Errorf("internal/releases/releases.json lists the connector %s, which is not bundled", k)
		}
		if i > 0 && listed[i-1] == k {
			t.Errorf("internal/releases/releases.json lists the connector %s twice: only the release it came with has it", k)
		}
	}
}

// The newest release in the changelog has a row, and nothing is left under "next" once the
// changelog has nothing unreleased.
func TestTheTableFollowsTheChangelog(t *testing.T) {
	b, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^## (\d+\.\d+\.\d+)\b`).FindSubmatchIndex(b)
	if m == nil {
		t.Fatal("CHANGELOG.md has no release")
	}
	newest := string(b[m[2]:m[3]])
	table := releases.Built()
	if !slices.ContainsFunc(table, func(r releases.Release) bool { return r.Version == newest }) {
		t.Errorf("internal/releases/releases.json has no row for %s, the newest release in CHANGELOG.md: rename the row %q to it, or add one", newest, releases.Next)
	}
	_, unreleased, _ := strings.Cut(string(b[:m[0]]), "## Unreleased")
	if strings.TrimSpace(unreleased) == "" && table[0].Version != newest {
		t.Errorf("CHANGELOG.md has nothing unreleased, so the first row of internal/releases/releases.json must be %s, not %s", newest, table[0].Version)
	}
}

func TestPublicAndSince(t *testing.T) {
	table, err := releases.Parse([]byte(`[
		{"version": "next", "contract": 1, "language": 14, "host": 2, "connectors": ["c"]},
		{"version": "0.9.0", "contract": 1, "language": 13, "host": 1, "max_files": 1000, "connectors": ["b"]},
		{"version": "0.3.0", "contract": 1, "language": 2, "host": 1, "connectors": ["a"]}]`))
	if err != nil {
		t.Fatal(err)
	}
	public, err := table.Public("v0.9.0")
	if err != nil || len(public) != 2 {
		t.Fatalf("public: %v %v", public, err)
	}
	for _, c := range []struct {
		r    marketplace.Release
		want string
	}{
		{marketplace.Release{Kind: contract.KindDeclarative, Contract: 1, Language: 2}, "0.3.0"},
		{marketplace.Release{Kind: contract.KindDeclarative, Contract: 1, Language: 2, Files: make([]marketplace.File, 200)}, "0.3.0"},
		{marketplace.Release{Kind: contract.KindDeclarative, Contract: 1, Language: 2, Files: make([]marketplace.File, 201)}, "0.9.0"},
		{marketplace.Release{Kind: contract.KindDeclarative, Contract: 1, Language: 3}, "0.9.0"},
		{marketplace.Release{Kind: contract.KindDeclarative, Contract: 1, Language: 14}, ""},
		{marketplace.Release{Kind: contract.KindDeclarative, Contract: 2, Language: 1}, ""},
		{marketplace.Release{Kind: contract.KindWasm, Contract: 1, Host: 1}, "0.3.0"},
		{marketplace.Release{Kind: contract.KindWasm, Contract: 1, Host: 2}, ""},
	} {
		if got, ok := public.Since(&c.r); got != c.want || ok != (c.want != "") {
			t.Errorf("%+v runs on %q, want %q", c.r, got, c.want)
		}
	}
	if !public.Has("a") || !public.Has("b") || public.Has("c") {
		t.Error("the public release has the wrong connectors")
	}
	for _, v := range []string{"1.0.0", "0.4.0", "0.1.0"} {
		if _, err := table.Public(v); err == nil {
			t.Errorf("%s has no row, and Public returned one", v)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, s := range []string{`[]`, `{`, `[{"version": "soon"}]`, `[{"version": "0.3.0"}, {"version": "0.4.1"}]`,
		`[{"version": "0.4.1"}, {"version": "next"}]`} {
		if _, err := releases.Parse([]byte(s)); err == nil {
			t.Errorf("%s was read", s)
		}
	}
}
