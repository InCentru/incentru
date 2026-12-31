// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing/fstest"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/update"
)

// buildSpec is a wasm module's build.json: the container image, pinned by digest, and the
// command that writes /out/connector.wasm. The directory Context names (relative to the
// module's, default the module's own) is mounted read-only at /src, and the command runs in
// /src/<workdir>.
type buildSpec struct {
	Image   string            `json:"image"`
	Context string            `json:"context,omitempty"`
	Workdir string            `json:"workdir,omitempty"`
	Command []string          `json:"command"`
	Env     map[string]string `json:"env,omitempty"`
}

var pinnedImage = regexp.MustCompile(`^[^\s@]+@sha256:[0-9a-f]{64}$`)

func readBuild(dir string) (*buildSpec, error) {
	b, err := os.ReadFile(filepath.Join(dir, "build.json"))
	if err != nil {
		return nil, err
	}
	var s buildSpec
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("%s/build.json: %w", dir, err)
	}
	if !pinnedImage.MatchString(s.Image) || len(s.Command) == 0 {
		return nil, fmt.Errorf("%s/build.json names an image pinned by digest (name@sha256:...) and a command", dir)
	}
	if s.Workdir != "" && (filepath.IsAbs(s.Workdir) || strings.Contains(s.Workdir, "..")) {
		return nil, fmt.Errorf("%s/build.json: workdir is a path inside the context", dir)
	}
	return &s, nil
}

// build builds a wasm module's code from its source in a container: the source is mounted
// read-only, and only /out is writable. A container started on a machine that sets
// CONTAINER_LABEL carries that label.
func build(stdout io.Writer, dir, out string, getenv func(string) string) error {
	spec, err := readBuild(dir)
	if err != nil {
		return err
	}
	src, err := filepath.Abs(filepath.Join(dir, cmpOr(spec.Context, ".")))
	if err != nil {
		return err
	}
	outDir, err := os.MkdirTemp("", "integrations-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(outDir)
	args := []string{"run", "--rm", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-e", "HOME=/tmp", "-e", "GOCACHE=/tmp/go-cache", "-e", "GOPATH=/tmp/go",
		"-v", src + ":/src:ro", "-v", outDir + ":/out", "-w", "/src/" + filepath.ToSlash(spec.Workdir)}
	if label := getenv("CONTAINER_LABEL"); label != "" {
		args = append(args, "--label", label)
	}
	for _, k := range slices.Sorted(maps.Keys(spec.Env)) {
		args = append(args, "-e", k+"="+spec.Env[k])
	}
	args = append(append(args, spec.Image), spec.Command...)
	cmd := exec.Command("docker", args...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("the build failed: %w", err)
	}
	wasm, err := os.ReadFile(filepath.Join(outDir, contract.WasmFile))
	if err != nil {
		return fmt.Errorf("the build wrote no /out/%s: %w", contract.WasmFile, err)
	}
	if err := os.WriteFile(out, wasm, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "built %s: sha256 %s\n", out, sha(wasm))
	return nil
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// testResult is the part of `incentru connector test --json` a report reads.
type testResult struct {
	Incentru string `json:"incentru"`
	Started  string `json:"started"`
	Passed   bool   `json:"passed"`
	Problems []struct {
		Where   string `json:"where"`
		Message string `json:"message"`
	} `json:"problems"`
	Fixtures []connector.FixtureResult `json:"fixtures"`
	Live     []connector.LiveResult    `json:"live"`
}

// report reads the test results of key from dir, <key>.fixtures.json and
// <key>.live.<version>.json, and writes its compatibility. It fails when a result is not the
// one compat.json expects.
func report(stdout io.Writer, key, dir, out string) error {
	if key == "" || dir == "" {
		return errors.New("report needs -key and -results")
	}
	c, err := readCompat(filepath.Join(integrationsDir, key))
	if err != nil {
		return err
	}
	comp := marketplace.Compatibility{System: c.System, Results: []marketplace.Result{}}
	var unexpected []string
	add := func(r marketplace.Result, file, expect string) {
		t, err := readResult(filepath.Join(dir, file))
		if err != nil {
			r.Result, r.Failed, r.Date = "fail", []string{err.Error()}, time.Now().UTC().Format(time.DateOnly)
		} else {
			r.Incentru = t.Incentru
			r.Date = cmpOr(strings.SplitN(t.Started, "T", 2)[0], time.Now().UTC().Format(time.DateOnly))
			r.Result = "pass"
			if !t.Passed {
				r.Result, r.Failed = "fail", failures(t)
			}
		}
		if expect != "pass" {
			r.Expected = expect
		}
		if r.Result != expect {
			unexpected = append(unexpected, fmt.Sprintf("%s %s: %s, expected %s", c.System, cmpOr(r.SystemVersion, "API "+r.API), r.Result, expect))
		}
		comp.Results = append(comp.Results, r)
	}
	if c.Live != nil {
		for _, v := range c.Live.Versions {
			add(marketplace.Result{SystemVersion: v.Version, Mode: "live"}, key+".live."+v.Version+".json", cmpOr(v.Expect, "pass"))
		}
	}
	if c.Fixtures != nil {
		add(marketplace.Result{API: c.Fixtures.API, Mode: "fixtures"}, key+".fixtures.json", "pass")
	}
	b, _ := json.MarshalIndent(comp, "", "  ")
	b = append(b, '\n')
	if out == "" {
		_, err = stdout.Write(b)
	} else {
		err = os.WriteFile(out, b, 0o644)
	}
	if err != nil {
		return err
	}
	if len(unexpected) > 0 {
		for _, u := range unexpected {
			fmt.Fprintln(os.Stderr, u)
		}
		return exitError(1)
	}
	return nil
}

func readResult(name string) (*testResult, error) {
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("no result: %s", filepath.Base(name))
	}
	var t testResult
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return &t, nil
}

// failures names what failed: problems, fixtures, and live steps.
func failures(t *testResult) []string {
	var out []string
	for _, p := range t.Problems {
		out = append(out, strings.TrimPrefix(p.Where+": "+p.Message, ": "))
	}
	for _, f := range t.Fixtures {
		if !f.OK {
			out = append(out, f.File)
		}
	}
	for _, l := range t.Live {
		if l.Error != "" {
			out = append(out, l.File+": "+l.Error)
		}
		for _, s := range l.Steps {
			if !s.OK {
				out = append(out, fmt.Sprintf("%s step %d %s", l.File, s.N, cmpOr(s.Action, s.Op)))
			}
		}
	}
	return out
}

type packArgs struct{ dir, compat, repo, commit, wasm, out string }

var commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// pack checks the module as it will ship, and writes its bundle and its release document,
// unsigned, into out.
func pack(stdout io.Writer, p packArgs) error {
	if p.dir == "" || p.compat == "" || p.repo == "" || p.out == "" || !commitRE.MatchString(p.commit) {
		return errors.New("pack needs -dir, -compat, -repo, -out and a full -commit hash")
	}
	if u, err := url.Parse(p.repo); err != nil || u.Scheme != "https" {
		return fmt.Errorf("-repo %q is not an https address", p.repo)
	}
	var comp marketplace.Compatibility
	b, err := os.ReadFile(p.compat)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &comp); err != nil {
		return fmt.Errorf("%s: %w", p.compat, err)
	}
	for _, r := range comp.Results {
		if r.Result != cmpOr(r.Expected, "pass") {
			return fmt.Errorf("%s: %s %s did not give the expected result", p.compat, comp.System, cmpOr(r.SystemVersion, r.API))
		}
	}
	var wasm []byte
	if p.wasm != "" {
		if wasm, err = os.ReadFile(p.wasm); err != nil {
			return err
		}
	}
	bundle, files, err := marketplace.Pack(os.DirFS(p.dir), wasm)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(p.dir, contract.File))
	if err != nil {
		return err
	}
	m, err := contract.Parse(raw)
	if err != nil {
		return err
	}
	r := &marketplace.Release{Schema: marketplace.ReleaseSchema, Key: m.Key, Version: m.Version, Name: m.Name,
		Kind: m.Kind, Contract: m.Contract, Language: m.Language, Host: m.Host, Category: m.Category,
		Description: m.Description, Publisher: m.Publisher,
		Source: marketplace.Source{Repository: p.repo, Tag: tagOf(m.Key, m.Version), Commit: p.commit},
		Bundle: marketplace.BundleRef{Name: marketplace.BundleName(m.Key, m.Version), SHA256: sha(bundle), Size: int64(len(bundle))},
		Files:  files, Compatibility: comp, Released: time.Now().UTC().Format(time.RFC3339)}
	if m.Kind == contract.KindWasm {
		spec, err := readBuild(p.dir)
		if err != nil {
			return err
		}
		r.Build = &marketplace.Build{Image: spec.Image}
	}
	// Check what ships: the bundle's own files, as a node would load them, with the fixtures, which
	// stay out of the bundle.
	shipped, err := marketplace.OpenBundle(bundle, r)
	if err != nil {
		return err
	}
	checked, err := withFixtures(shipped, files, os.DirFS(p.dir))
	if err != nil {
		return err
	}
	problems := connector.CheckModule(checked)
	for _, pr := range problems {
		fmt.Fprintf(stdout, "%s: %s\n", m.Key, pr)
	}
	if connector.Failed(problems) {
		return exitError(1)
	}
	loaded, err := contract.Load(shipped, ".")
	if err != nil {
		return err
	}
	conn, err := connector.FromModule(loaded)
	if err != nil {
		return err
	}
	r.Digest = hex.EncodeToString(connector.NewRegistry(conn).Declared()[0].GetDigest())
	if err := r.Check(); err != nil {
		return err
	}
	doc, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.out, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(p.out, r.Bundle.Name), bundle, 0o644); err != nil {
		return err
	}
	name := filepath.Join(p.out, m.Key+"-"+m.Version+".release.json")
	if err := os.WriteFile(name, append(doc, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "packed %s %s: %s\n", m.Key, m.Version, name)
	return nil
}

// withFixtures returns the files a bundle holds together with the fixtures of the module's
// directory dir.
func withFixtures(shipped fs.FS, files []marketplace.File, dir fs.FS) (fs.FS, error) {
	out := fstest.MapFS{}
	add := func(from fs.FS, p string) error {
		b, err := fs.ReadFile(from, p)
		out[p] = &fstest.MapFile{Data: b, Mode: 0o644}
		return err
	}
	for _, f := range files {
		if err := add(shipped, f.Path); err != nil {
			return nil, err
		}
	}
	tests, _ := fs.Glob(dir, "tests/*.json")
	for _, p := range tests {
		if err := add(dir, p); err != nil {
			return nil, err
		}
	}
	return out, nil
}

type indexArgs struct {
	releases, previous, withdrawn, modules, out string
	keys                                        map[string]ed25519.PublicKey
}

// withdrawal is one entry of withdrawn.json.
type withdrawal struct {
	Key     string `json:"key"`
	Version string `json:"version"`
	Reason  string `json:"reason"`
	Date    string `json:"date"`
}

// writeIndex writes index.json, unsigned: the releases of the previous index, the signed new
// releases in the releases directory, and the withdrawals. Its serial is one more than the
// previous index's.
func writeIndex(stdout io.Writer, a indexArgs) error {
	if a.out == "" {
		return errors.New("index needs -out")
	}
	ix := marketplace.Index{Schema: marketplace.IndexSchema, Serial: 1}
	if a.previous != "" {
		doc, err := os.ReadFile(a.previous)
		if err != nil {
			return err
		}
		sig, err := os.ReadFile(a.previous + ".sig")
		if err != nil {
			return err
		}
		prev, err := marketplace.VerifyIndex(doc, sig, a.keys)
		if err != nil {
			return fmt.Errorf("the previous index: %w", err)
		}
		ix.Integrations, ix.Serial = prev.Integrations, prev.Serial+1
	}
	if a.releases != "" {
		names, _ := filepath.Glob(filepath.Join(a.releases, "*.release.json"))
		for _, name := range names {
			doc, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			sig, err := os.ReadFile(name + ".sig")
			if err != nil {
				return err
			}
			r, err := marketplace.VerifyRelease(doc, sig, a.keys)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			var s marketplace.Signature
			if err := json.Unmarshal(sig, &s); err != nil {
				return err
			}
			var compact bytes.Buffer
			_ = json.Compact(&compact, doc)
			info, known, err := readBundleInfo(a.releases, r)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			if a.modules != "" && !known {
				if info, known, err = readSourceInfo(a.modules, r.Key, r.Version); err != nil {
					return err
				}
				if !known {
					return fmt.Errorf("%s: put %s next to it, or that version in %s: without either the index would lose the integration's logo",
						name, r.Bundle.Name, a.modules)
				}
			}
			if err := addRelease(&ix, r, compact.Bytes(), s, info, known); err != nil {
				return err
			}
		}
	}
	if a.withdrawn != "" {
		b, err := os.ReadFile(a.withdrawn)
		if err != nil {
			return err
		}
		var list []withdrawal
		if err := json.Unmarshal(b, &list); err != nil {
			return fmt.Errorf("%s: %w", a.withdrawn, err)
		}
		for _, w := range list {
			if !withdraw(&ix, w) {
				return fmt.Errorf("%s: there is no release %s %s to withdraw", a.withdrawn, w.Key, w.Version)
			}
		}
	}
	for i := range ix.Integrations {
		e := &ix.Integrations[i]
		slices.SortFunc(e.Releases, func(x, y marketplace.IndexRelease) int {
			if update.Newer(x.Version, y.Version) {
				return -1
			}
			if update.Newer(y.Version, x.Version) {
				return 1
			}
			return 0
		})
		e.Latest = ""
		for _, rel := range e.Releases {
			if rel.Withdrawn == nil {
				e.Latest = rel.Version
				break
			}
		}
		if a.modules != "" && len(e.Releases) > 0 {
			info, known, err := readSourceInfo(a.modules, e.Key, e.Releases[0].Version)
			if err != nil {
				return err
			}
			if known {
				e.Logo, e.Descriptions = info.Logo, info.Descriptions
				e.Describe(info.Module)
			}
		}
	}
	slices.SortFunc(ix.Integrations, func(x, y marketplace.IndexEntry) int { return strings.Compare(x.Key, y.Key) })
	ix.Generated = time.Now().UTC().Format(time.RFC3339)
	// The encoder must not escape HTML characters: it would rewrite them inside the embedded
	// release documents, whose signatures cover their exact characters.
	var doc bytes.Buffer
	enc := json.NewEncoder(&doc)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(ix); err != nil {
		return err
	}
	if err := os.MkdirAll(a.out, 0o755); err != nil {
		return err
	}
	name := filepath.Join(a.out, "index.json")
	if err := os.WriteFile(name, doc.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "wrote %s: serial %d, %d integrations\n", name, ix.Serial, len(ix.Integrations))
	return nil
}

// bundleInfo is what the index shows of a release that only its bundle holds.
type bundleInfo struct {
	// Logo is the SVG logo, or "" when the module has none.
	Logo string
	// Descriptions are the module's description in other languages, by language code.
	Descriptions map[string]string
	// Module is the module itself, for how it is recognised and signed in to.
	Module *contract.Module
}

// readBundleInfo reads the logo and the translated descriptions of release r from its bundle in
// dir. Known is false when the bundle is not there.
func readBundleInfo(dir string, r *marketplace.Release) (info bundleInfo, known bool, err error) {
	b, err := os.ReadFile(filepath.Join(dir, r.Bundle.Name))
	if errors.Is(err, fs.ErrNotExist) {
		return info, false, nil
	}
	if err != nil {
		return info, false, err
	}
	fsys, err := marketplace.OpenBundle(b, r)
	if err != nil {
		return info, false, err
	}
	return readModuleInfo(fsys, r.Version)
}

// readSourceInfo reads the same from the module's folder in dir. Known is false when there is no
// such folder, or it holds another version.
func readSourceInfo(dir, key, version string) (info bundleInfo, known bool, err error) {
	info, known, err = readModuleInfo(os.DirFS(filepath.Join(dir, key)), version)
	if errors.Is(err, fs.ErrNotExist) {
		return info, false, nil
	}
	if err != nil {
		return info, false, fmt.Errorf("%s: %w", filepath.Join(dir, key), err)
	}
	return info, known, nil
}

// readModuleInfo reads the logo and the translated descriptions of the module in fsys. Known is
// false when it is not the version wanted.
func readModuleInfo(fsys fs.FS, version string) (info bundleInfo, known bool, err error) {
	raw, err := fs.ReadFile(fsys, contract.File)
	if err != nil {
		return info, false, err
	}
	m, err := contract.Parse(raw)
	if err != nil {
		return info, false, err
	}
	if m.Version != version {
		return info, false, nil
	}
	info.Module = m
	for lang, catalog := range m.Translations {
		if s := catalog[m.Description]; s != "" && m.Description != "" {
			if info.Descriptions == nil {
				info.Descriptions = map[string]string{}
			}
			info.Descriptions[lang] = s
		}
	}
	if m.Logo == "" {
		return info, true, nil
	}
	p, ok := contract.LocalPath(m.Logo)
	if !ok {
		return info, false, fmt.Errorf("the logo %q is not a file inside the module", m.Logo)
	}
	svg, err := fs.ReadFile(fsys, p)
	if err != nil {
		return info, false, fmt.Errorf("the logo %s cannot be read: %v", p, err)
	}
	if err := connector.CheckLogo(svg); err != nil {
		return info, false, err
	}
	info.Logo = string(svg)
	return info, true, nil
}

// addRelease adds release r to the index. Info is what the release's bundle holds, used when r
// is the newest release and known is set.
func addRelease(ix *marketplace.Index, r *marketplace.Release, doc []byte, sig marketplace.Signature, info bundleInfo, known bool) error {
	i := slices.IndexFunc(ix.Integrations, func(e marketplace.IndexEntry) bool { return e.Key == r.Key })
	if i < 0 {
		ix.Integrations = append(ix.Integrations, marketplace.IndexEntry{Key: r.Key})
		i = len(ix.Integrations) - 1
	}
	e := &ix.Integrations[i]
	if slices.ContainsFunc(e.Releases, func(x marketplace.IndexRelease) bool { return x.Version == r.Version }) {
		return fmt.Errorf("%s %s is already in the index: a release is never replaced", r.Key, r.Version)
	}
	// The entry describes the integration as its newest release does.
	newest := len(e.Releases) == 0 || slices.IndexFunc(e.Releases, func(x marketplace.IndexRelease) bool {
		return !update.Newer(r.Version, x.Version)
	}) < 0
	if newest {
		e.Name, e.Category, e.Description, e.Publisher = r.Name, r.Category, r.Description, r.Publisher
		if known {
			e.Logo, e.Descriptions = info.Logo, info.Descriptions
			e.Describe(info.Module)
		}
	}
	link := strings.TrimSuffix(r.Source.Repository, "/") + "/releases/download/" + r.Source.Tag + "/" + r.Bundle.Name
	e.Releases = append(e.Releases, marketplace.IndexRelease{Version: r.Version, URL: link, Release: doc, Signature: sig})
	return nil
}

func withdraw(ix *marketplace.Index, w withdrawal) bool {
	for i := range ix.Integrations {
		if ix.Integrations[i].Key != w.Key {
			continue
		}
		for j := range ix.Integrations[i].Releases {
			if rel := &ix.Integrations[i].Releases[j]; rel.Version == w.Version {
				rel.Withdrawn = &marketplace.Withdrawn{Reason: w.Reason, Date: w.Date}
				return true
			}
		}
	}
	return false
}
