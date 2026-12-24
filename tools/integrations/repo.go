// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/update"
)

// integrationsDir holds one directory per integration, named by its key.
const integrationsDir = "integrations"

// Compat is an integration's compat.json: the system it talks to, the versions of it the tests
// start live, and the API version its fixtures were written for.
type Compat struct {
	System string `json:"system"`
	Live   *struct {
		// Setup names the directory under systems/ whose start.sh starts the system.
		Setup    string        `json:"setup"`
		Versions []LiveVersion `json:"versions"`
	} `json:"live,omitempty"`
	Fixtures *struct {
		API string `json:"api"`
	} `json:"fixtures,omitempty"`
}

// LiveVersion is one version of a system the live tests run against.
type LiveVersion struct {
	Version string `json:"version"`
	Image   string `json:"image"`
	// Expect is the result the tests expect, "pass" when empty: a version known not to work is
	// listed with "fail", so the report shows it.
	Expect string `json:"expect,omitempty"`
}

func readCompat(dir string) (*Compat, error) {
	b, err := os.ReadFile(filepath.Join(dir, "compat.json"))
	if err != nil {
		return nil, err
	}
	var c Compat
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s/compat.json: %w", dir, err)
	}
	if c.System == "" || (c.Live == nil && c.Fixtures == nil) {
		return nil, fmt.Errorf("%s/compat.json names the system, and its live versions or its fixtures' API", dir)
	}
	if c.Live != nil {
		for _, v := range c.Live.Versions {
			if v.Version == "" || v.Image == "" || (v.Expect != "" && v.Expect != "pass" && v.Expect != "fail") {
				return nil, fmt.Errorf("%s/compat.json: a live version has a version, an image, and an expect of pass or fail", dir)
			}
		}
	}
	return &c, nil
}

func keys() ([]string, error) {
	entries, err := os.ReadDir(integrationsDir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func changedFiles(base string) ([]string, error) {
	out, err := git("diff", "--name-only", base+"...HEAD")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

type liveJob struct {
	Key     string `json:"key"`
	Setup   string `json:"setup"`
	Version string `json:"version"`
	Image   string `json:"image"`
	Expect  string `json:"expect"`
}

// matrix prints which integrations to check, and which live systems to test them against.
func matrix(stdout io.Writer, all bool, list, changed string) error {
	every, err := keys()
	if err != nil {
		return err
	}
	var selected []string
	switch {
	case all:
		selected = every
	case list != "":
		selected = strings.Split(list, ",")
	case changed != "":
		files, err := changedFiles(changed)
		if err != nil {
			return err
		}
		if selected, err = selectChanged(files, every); err != nil {
			return err
		}
	default:
		return errors.New("matrix needs -all, -keys or -changed")
	}
	out := struct {
		Check []string  `json:"check"`
		Live  []liveJob `json:"live"`
	}{Check: []string{}, Live: []liveJob{}}
	for _, k := range selected {
		if !slices.Contains(every, k) {
			return fmt.Errorf("there is no integration %q", k)
		}
		out.Check = append(out.Check, k)
		c, err := readCompat(filepath.Join(integrationsDir, k))
		if err != nil {
			return err
		}
		if c.Live == nil {
			continue
		}
		for _, v := range c.Live.Versions {
			out.Live = append(out.Live, liveJob{Key: k, Setup: c.Live.Setup, Version: v.Version, Image: v.Image,
				Expect: cmpOr(v.Expect, "pass")})
		}
	}
	b, _ := json.Marshal(out)
	_, err = fmt.Fprintf(stdout, "%s\n", b)
	return err
}

// selectChanged picks the integrations a change touches: those whose directory changed, those
// tested on a system whose setup changed, and all of them when the incentru version or the
// workflows changed.
func selectChanged(files, every []string) ([]string, error) {
	pick := map[string]bool{}
	setups := map[string]bool{}
	for _, f := range files {
		parts := strings.Split(f, "/")
		switch {
		case f == "incentru.version" || parts[0] == ".github":
			return every, nil
		case parts[0] == integrationsDir && len(parts) > 2:
			pick[parts[1]] = true
		case parts[0] == "systems" && len(parts) > 2:
			setups[parts[1]] = true
		}
	}
	if len(setups) > 0 {
		for _, k := range every {
			c, err := readCompat(filepath.Join(integrationsDir, k))
			if err != nil {
				return nil, err
			}
			if c.Live != nil && setups[c.Live.Setup] {
				pick[k] = true
			}
		}
	}
	var out []string
	for _, k := range every {
		if pick[k] {
			out = append(out, k)
		}
	}
	return out, nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func moduleAt(dir string) (*connector.Module, error) {
	b, err := os.ReadFile(filepath.Join(dir, contract.File))
	if err != nil {
		return nil, err
	}
	return contract.Parse(b)
}

func tagOf(key, version string) string { return key + "/v" + version }

// unreleased lists the integrations whose version has no tag yet.
func unreleased() ([]string, error) {
	every, err := keys()
	if err != nil {
		return nil, err
	}
	out, err := git("tag", "--list")
	if err != nil {
		return nil, err
	}
	tags := strings.Fields(out)
	var list []string
	for _, k := range every {
		m, err := moduleAt(filepath.Join(integrationsDir, k))
		if err != nil {
			return nil, err
		}
		if !slices.Contains(tags, tagOf(k, m.Version)) {
			list = append(list, k)
		}
	}
	return list, nil
}

// lint checks each named integration, or each one changed since base: that a change to what
// ships comes with a new version, that the changelog describes the version, and that a wasm
// module's code is built by the release workflow rather than committed.
func lint(stdout io.Writer, base string, names []string) error {
	if base == "" {
		return errors.New("lint needs -base, the git ref to compare with")
	}
	files, err := changedFiles(base)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		every, err := keys()
		if err != nil {
			return err
		}
		for _, k := range every {
			if slices.ContainsFunc(files, func(f string) bool { return strings.HasPrefix(f, integrationsDir+"/"+k+"/") }) {
				names = append(names, k)
			}
		}
	}
	tagList, err := git("tag", "--list")
	if err != nil {
		return err
	}
	tags := strings.Fields(tagList)
	var problems []string
	for _, k := range names {
		problems = append(problems, lintOne(k, base, files, tags)...)
	}
	for _, p := range problems {
		fmt.Fprintln(stdout, p)
	}
	if len(problems) > 0 {
		return exitError(1)
	}
	for _, k := range names {
		fmt.Fprintf(stdout, "ok %s\n", k)
	}
	return nil
}

// translationProblems are the gaps in module m's translations: in each language it has, a
// translation of a text the module does not have, and a text with no translation.
func translationProblems(m *contract.Module) []string {
	var out []string
	texts := m.Texts()
	for _, lang := range slices.Sorted(maps.Keys(m.Translations)) {
		catalog := m.Translations[lang]
		for _, key := range slices.Sorted(maps.Keys(catalog)) {
			if !slices.Contains(texts, key) && !slices.Contains(m.AlsoShown(), key) {
				out = append(out, fmt.Sprintf("translations %s: %q is not a text of the module", lang, key))
			}
		}
		for _, text := range texts {
			if catalog[text] == "" {
				out = append(out, fmt.Sprintf("translations %s: no translation for %q", lang, text))
			}
		}
	}
	return out
}

func lintOne(k, base string, files, tags []string) []string {
	dir := filepath.Join(integrationsDir, k)
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, k+": "+fmt.Sprintf(format, args...)) }
	m, err := moduleAt(dir)
	if err != nil {
		add("%v", err)
		return problems
	}
	if m.Key != k {
		add("the directory is named %s and the module's key is %s", k, m.Key)
	}
	if _, err := readCompat(dir); err != nil {
		add("%v", err)
	}
	for _, p := range translationProblems(m) {
		add("%s", p)
	}
	changelog, _ := os.ReadFile(filepath.Join(dir, "CHANGELOG.md"))
	if !regexp.MustCompile(`(?m)^## ` + regexp.QuoteMeta(m.Version) + `\s*$`).Match(changelog) {
		add("CHANGELOG.md has no \"## %s\" section", m.Version)
	}
	if m.Kind == contract.KindWasm {
		if _, err := os.Stat(filepath.Join(dir, contract.WasmFile)); err == nil {
			add("commit the source and build.json, not %s: the release workflow builds it", contract.WasmFile)
		}
	}
	shipped := func(f string) bool {
		rel, ok := strings.CutPrefix(f, integrationsDir+"/"+k+"/")
		if !ok {
			return false
		}
		logo, _ := contract.LocalPath(m.Logo)
		return rel == contract.File || rel == logo || strings.HasPrefix(rel, "src/") || rel == "build.json"
	}
	if !slices.ContainsFunc(files, shipped) {
		return problems
	}
	if slices.Contains(tags, tagOf(k, m.Version)) {
		add("version %s is already released: raise the version in %s", m.Version, contract.File)
	}
	if prev, err := git("show", base+":"+filepath.ToSlash(filepath.Join(dir, contract.File))); err == nil {
		if old, err := contract.Parse([]byte(prev)); err == nil && !update.Newer(m.Version, old.Version) {
			add("the module changed and its version %s is not newer than %s", m.Version, old.Version)
		}
	}
	return problems
}

// generatedMark divides a README into the part people write and the part readme writes.
const generatedMark = "<!-- generated below: do not edit -->"

// readme writes the part of dir/README.md below generatedMark from the module and its
// compat.json, or with check, fails when it is not up to date.
func readme(stdout io.Writer, dir string, check bool) error {
	m, err := contract.Load(os.DirFS(dir), ".")
	if err != nil {
		if raw, rerr := os.ReadFile(filepath.Join(dir, contract.File)); rerr == nil && errors.Is(err, fs.ErrNotExist) {
			m, err = contract.Parse(raw) // a wasm module's directory holds its source, not its code
		}
		if err != nil {
			return err
		}
	}
	c, err := readCompat(dir)
	if err != nil {
		return err
	}
	name := filepath.Join(dir, "README.md")
	current, err := os.ReadFile(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	head := fmt.Sprintf("# %s\n\n%s\n\n", m.Name, m.Description)
	if i := bytes.Index(current, []byte(generatedMark)); i >= 0 {
		head = string(current[:i])
	}
	var b strings.Builder
	b.WriteString(head + generatedMark + "\n")
	b.WriteString(strings.Replace(connector.ModuleDoc(m), "\n## "+m.Name+"\n", "\n## Reference\n", 1))
	b.WriteString("\n## Tested with\n\n")
	if c.Live != nil {
		for _, v := range c.Live.Versions {
			note := ""
			if v.Expect == "fail" {
				note = " (known not to work)"
			}
			fmt.Fprintf(&b, "- %s %s, live%s\n", c.System, v.Version, note)
		}
	}
	if c.Fixtures != nil {
		fmt.Fprintf(&b, "- %s API %s, with fixtures, not live\n", c.System, c.Fixtures.API)
	}
	b.WriteString("\nThe compatibility report of each release lists the results with their dates.\n")
	if check {
		if string(current) != b.String() {
			fmt.Fprintf(stdout, "%s is not up to date: run integrations readme %s\n", name, dir)
			return exitError(1)
		}
		return nil
	}
	return os.WriteFile(name, []byte(b.String()), 0o644)
}
