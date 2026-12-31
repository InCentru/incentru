// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/marketplace"
)

func write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sh(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

func tool(t *testing.T, env map[string]string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(args, &out, func(k string) string { return env[k] })
	return out.String(), err
}

// A whole release in a scratch repository: key, README, report, pack, sign, verify and index.
func TestReleaseRoundTrip(t *testing.T) {
	src := "../../internal/connector/testdata/modules/example_helpdesk/"
	connectorJSON, _ := os.ReadFile(src + "connector.json")
	// The module carries a translation of its description, which the index shows.
	var module map[string]any
	if err := json.Unmarshal(connectorJSON, &module); err != nil {
		t.Fatal(err)
	}
	module["language"] = 13
	module["recognise"] = map[string]any{"is": "a helpdesk", "home": "text.contains('helpdesk')"}
	module["translations"] = map[string]any{"ro": map[string]any{module["description"].(string): "Descriere în română.", "a helpdesk": "un serviciu de suport"}}
	connectorJSON, _ = json.Marshal(module)
	logo, _ := os.ReadFile(src + "logo.svg")
	repo := t.TempDir()
	t.Chdir(repo)
	dir := "integrations/example_helpdesk"
	write(t, dir+"/connector.json", string(connectorJSON))
	write(t, dir+"/logo.svg", string(logo))
	write(t, dir+"/CHANGELOG.md", "# Changelog\n\n## 1.0.0\n\nFirst release.\n")
	write(t, dir+"/compat.json", `{"system": "Example Helpdesk & Desk", "fixtures": {"api": "v2"}}`)
	write(t, dir+"/tests/list.json", `{"action": "list_tickets", "connection": {"base_url": "{{target}}"}, "secrets": {"api_token": "t"},
	  "responses": [{"path": "/api/tickets", "body": {"tickets": []}}], "expect": {"output": {"count": 0}}}`)
	write(t, dir+"/tests/live/comment.json", `{"steps": [{"op": "test"}]}`)
	sh(t, "git", "init", "-q", "-b", "main")
	sh(t, "git", "-c", "user.name=Example", "-c", "user.email=dev@example.org", "add", ".")
	sh(t, "git", "-c", "user.name=Example", "-c", "user.email=dev@example.org", "commit", "-q", "-m", "Add")
	commit := strings.TrimSpace(sh(t, "git", "rev-parse", "HEAD"))

	seed, err := tool(t, nil, "keygen", "-keys", "keys.json")
	if err != nil || len(seed) != 44 {
		t.Fatalf("keygen: %q %v", seed, err)
	}
	env := map[string]string{"INCENTRU_MARKETPLACE_SIGNING_KEY": seed}

	if out, err := tool(t, nil, "matrix", "-all"); err != nil || strings.TrimSpace(out) != `{"check":["example_helpdesk"],"live":[]}` {
		t.Fatalf("matrix: %s %v", out, err)
	}
	if out, err := tool(t, nil, "unreleased"); err != nil || out != "example_helpdesk\n" {
		t.Fatalf("unreleased: %q %v", out, err)
	}
	if _, err := tool(t, nil, "readme", "-check", dir); err == nil {
		t.Fatal("readme -check passed with no README")
	}
	if _, err := tool(t, nil, "readme", dir); err != nil {
		t.Fatal(err)
	}
	if out, err := tool(t, nil, "readme", "-check", dir); err != nil {
		t.Fatalf("readme -check: %s %v", out, err)
	}
	if b, _ := os.ReadFile(dir + "/README.md"); !bytes.Contains(b, []byte("- Example Helpdesk & Desk API v2, with fixtures, not live")) {
		t.Fatalf("README:\n%s", b)
	}

	write(t, "results/example_helpdesk.fixtures.json", `{"incentru": "v0.3.0", "started": "2026-01-02T03:04:05Z", "passed": true}`)
	if _, err := tool(t, nil, "report", "-key", "example_helpdesk", "-results", "results", "-out", "compat.out.json"); err != nil {
		t.Fatal(err)
	}
	pack := []string{"pack", "-dir", dir, "-compat", "compat.out.json", "-repo", "https://github.com/example/integrations",
		"-commit", commit, "-out", "dist"}
	// The fixtures are not in the bundle, and one that fails still stops the release.
	write(t, dir+"/tests/wrong.json", `{"action": "list_tickets", "connection": {"base_url": "{{target}}"}, "secrets": {"api_token": "t"},
	  "responses": [{"path": "/api/tickets", "body": {"tickets": []}}], "expect": {"output": {"count": 1}}}`)
	if out, err := tool(t, nil, pack...); err == nil || !strings.Contains(out, "tests/wrong.json") {
		t.Fatalf("packed with a fixture that fails: %s %v", out, err)
	}
	if err := os.Remove(dir + "/tests/wrong.json"); err != nil {
		t.Fatal(err)
	}
	out, err := tool(t, nil, pack...)
	if err != nil {
		t.Fatalf("pack: %s %v", out, err)
	}
	release := "dist/example_helpdesk-1.0.0.release.json"
	// A release document may hold characters such as & unescaped; the index must keep them so.
	b, _ := os.ReadFile(release)
	write(t, release, strings.ReplaceAll(string(b), `\u0026`, "&"))
	if _, err := tool(t, nil, "verify", "-release", release, "-keys", "keys.json"); err == nil {
		t.Fatal("an unsigned release verified")
	}
	if out, err := tool(t, env, "sign", "-keys", "keys.json", release); err != nil {
		t.Fatalf("sign: %s %v", out, err)
	}
	if _, err := tool(t, env, "sign", release); err == nil {
		t.Fatal("signed with a key the build does not trust")
	}
	out, err = tool(t, nil, "verify", "-release", release, "-bundle", "dist/example_helpdesk-1.0.0.tar.gz", "-keys", "keys.json")
	if err != nil || !strings.HasPrefix(out, "example_helpdesk 1.0.0 verified: 4 files, built from "+commit) {
		t.Fatalf("verify: %s %v", out, err)
	}
	b, _ = os.ReadFile(release)
	var r marketplace.Release
	if err := json.Unmarshal(b, &r); err != nil || r.Compatibility.Results[0].Mode != "fixtures" || r.Compatibility.Results[0].Incentru != "v0.3.0" {
		t.Fatalf("%+v %v", r.Compatibility, err)
	}

	if out, err := tool(t, nil, "index", "-releases", "dist", "-keys", "keys.json", "-out", "pub"); err != nil {
		t.Fatalf("index: %s %v", out, err)
	}
	if _, err := tool(t, env, "sign", "-keys", "keys.json", "pub/index.json"); err != nil {
		t.Fatal(err)
	}
	if out, err := tool(t, nil, "verify", "-index", "pub/index.json", "-keys", "keys.json"); err != nil || out != "index 1 verified: 1 integrations\n" {
		t.Fatalf("verify index: %s %v", out, err)
	}
	// The next index keeps the releases, and withdrawing the only one leaves no latest.
	write(t, "withdrawn.json", `[{"key": "example_helpdesk", "version": "1.0.0", "reason": "Example reason", "date": "2026-01-03"}]`)
	if out, err := tool(t, nil, "index", "-previous", "pub/index.json", "-withdrawn", "withdrawn.json", "-keys", "keys.json", "-out", "next"); err != nil {
		t.Fatalf("index: %s %v", out, err)
	}
	if _, err := tool(t, env, "sign", "-keys", "keys.json", "next/index.json"); err != nil {
		t.Fatal(err)
	}
	doc, _ := os.ReadFile("next/index.json")
	sig, _ := os.ReadFile("next/index.json.sig")
	keys, _ := loadKeys("keys.json")
	ix, err := marketplace.VerifyIndex(doc, sig, keys)
	if err != nil || ix.Serial != 2 || ix.Integrations[0].Latest != "" || ix.Integrations[0].Logo != string(logo) ||
		ix.Integrations[0].Descriptions["ro"] != "Descriere în română." ||
		ix.Integrations[0].Recognise == nil || ix.Integrations[0].Recognise.Home == "" || ix.Integrations[0].Recognise.T("ro", "a helpdesk") != "un serviciu de suport" || ix.Integrations[0].Releases[0].Withdrawn == nil ||
		ix.Integrations[0].Releases[0].URL != "https://github.com/example/integrations/releases/download/example_helpdesk/v1.0.0/example_helpdesk-1.0.0.tar.gz" {
		t.Fatalf("%+v %v", ix, err)
	}
	// Without the bundle, the logo comes from the module's folder; when that is another version,
	// a new release is refused and one already in the index keeps what it has.
	indexed := func(args ...string) (string, error) {
		out, err := tool(t, nil, append([]string{"index", "-keys", "keys.json", "-out", "bare"}, args...)...)
		if err != nil {
			return "", fmt.Errorf("%s %w", out, err)
		}
		doc, _ := os.ReadFile("bare/index.json")
		var ix marketplace.Index
		if err := json.Unmarshal(doc, &ix); err != nil {
			return "", err
		}
		return ix.Integrations[0].Logo + ix.Integrations[0].Descriptions["ro"], nil
	}
	for _, name := range []string{"example_helpdesk-1.0.0.release.json", "example_helpdesk-1.0.0.release.json.sig"} {
		write(t, "docs/"+name, read(t, "dist/"+name))
	}
	source := read(t, dir+"/connector.json")
	if got, err := indexed("-releases", "docs"); err != nil || got != "" {
		t.Fatalf("no bundle and no modules: %q %v", got, err)
	}
	want := string(logo) + "Descriere în română."
	if got, err := indexed("-releases", "docs", "-modules", "integrations"); err != nil || got != want {
		t.Fatalf("from the module's folder: %q %v", got, err)
	}
	if _, err := tool(t, env, "sign", "-keys", "keys.json", "bare/index.json"); err != nil {
		t.Fatal(err)
	}
	write(t, "bare-before/index.json", read(t, "bare/index.json"))
	write(t, "bare-before/index.json.sig", read(t, "bare/index.json.sig"))
	write(t, dir+"/connector.json", strings.Replace(source, `"1.0.0"`, `"1.1.0"`, 1))
	if _, err := indexed("-releases", "docs", "-modules", "integrations"); err == nil {
		t.Fatal("a new release was indexed without its logo")
	}
	if got, err := indexed("-previous", "bare-before/index.json", "-modules", "integrations"); err != nil || got != want {
		t.Fatalf("another version in the folder: %q %v", got, err)
	}
	// A release already in the index is never replaced.
	if _, err := tool(t, nil, "index", "-previous", "pub/index.json", "-releases", "dist", "-keys", "keys.json", "-out", "again"); err == nil {
		t.Fatal("a release was added twice")
	}
}

func TestLint(t *testing.T) {
	src := "../../internal/connector/testdata/modules/example_helpdesk/"
	connectorJSON, _ := os.ReadFile(src + "connector.json")
	repo := t.TempDir()
	t.Chdir(repo)
	dir := "integrations/example_helpdesk"
	write(t, dir+"/connector.json", string(connectorJSON))
	write(t, dir+"/CHANGELOG.md", "## 1.0.0\n\nFirst release.\n")
	write(t, dir+"/compat.json", `{"system": "Example Helpdesk", "fixtures": {"api": "v2"}}`)
	git := func(args ...string) string {
		return sh(t, append([]string{"git", "-c", "user.name=Example", "-c", "user.email=dev@example.org"}, args...)...)
	}
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-q", "-m", "Add")
	git("tag", "example_helpdesk/v1.0.0")
	write(t, dir+"/connector.json", strings.Replace(string(connectorJSON), "list them", "list them all", 1))
	git("commit", "-q", "-am", "Change")
	out, err := tool(t, nil, "lint", "-base", "HEAD~1")
	if err == nil || !strings.Contains(out, "version 1.0.0 is already released") || !strings.Contains(out, "is not newer than 1.0.0") {
		t.Fatalf("lint: %s %v", out, err)
	}
	write(t, dir+"/connector.json", strings.Replace(strings.Replace(string(connectorJSON), "list them", "list them all", 1), `"1.0.0"`, `"1.1.0"`, 1))
	write(t, dir+"/CHANGELOG.md", "## 1.1.0\n\nLists all.\n\n## 1.0.0\n\nFirst release.\n")
	git("commit", "-q", "-am", "Raise")
	if out, err := tool(t, nil, "lint", "-base", "HEAD~2"); err != nil || out != "ok example_helpdesk\n" {
		t.Fatalf("lint: %s %v", out, err)
	}
	if out, err := tool(t, nil, "matrix", "-changed", "HEAD~1"); err != nil || !strings.Contains(out, `"check":["example_helpdesk"]`) {
		t.Fatalf("matrix: %s %v", out, err)
	}
}
