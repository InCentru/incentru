// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/InCentru/incentru/internal/integrations/testmarket"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/update"
)

func keysFile(t *testing.T, name string, keys map[string]ed25519.PublicKey) string {
	t.Helper()
	var list []update.PublicKey
	for id, k := range keys {
		list = append(list, update.PublicKey{KeyID: id, Public: base64.StdEncoding.EncodeToString(k)})
	}
	b, _ := json.Marshal(list)
	p := filepath.Join(t.TempDir(), name)
	write(t, p, string(b))
	return p
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// withTasks gives the module at raw a job, a part in a task across systems, a report section and
// a watch.
func withTasks(t *testing.T, raw []byte) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var more map[string]any
	if err := json.Unmarshal([]byte(`{
		"language": 14,
		"tasks": [
			{"key": "waiting", "title": "See waiting tickets", "description": "List the open tickets.",
			 "request": "In {system}, list the open tickets. Change nothing.", "actions": ["list_tickets"],
			 "steps": [{"key": "list", "title": "List them", "action": "list_tickets", "input": {"status": "'open'"},
			            "show": {"label": "Tickets", "rows": "out.tickets", "columns": [{"label": "Subject", "value": "row.subject"}]}}]},
			{"key": "leaving", "title": "Hand over their tickets", "recipe": "someone_leaving",
			 "steps": [{"key": "list", "title": "List them", "action": "list_tickets"}]},
			{"key": "month", "title": "Tickets this month", "recipe": "report",
			 "steps": [{"key": "list", "title": "List them", "action": "list_tickets",
			            "show": {"label": "Tickets", "rows": "out.tickets", "columns": [{"label": "Subject", "value": "row.subject"}]}}]}
		],
		"watches": [{"key": "waiting", "title": "Tickets waiting", "says": "{count} tickets wait in {system}.",
			"read": {"action": "list_tickets", "items": "out.tickets"}}]
	}`), &more); err != nil {
		t.Fatal(err)
	}
	for k, v := range more {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// inOrder checks that page has each of the texts, one after the other.
func inOrder(t *testing.T, page string, texts ...string) {
	t.Helper()
	for _, s := range texts {
		_, rest, ok := strings.Cut(page, s)
		if !ok {
			t.Fatalf("the page lacks %q, or has it too early", s)
		}
		page = rest
	}
}

// The site from a market of two integrations: one with a withdrawn older version, one tested
// against fixtures only.
func TestSite(t *testing.T) {
	m := testmarket.New(t)
	src := "../../internal/connector/testdata/modules/example_helpdesk"
	a1 := testmarket.Module(t, src, "1.0.0")
	a2 := testmarket.Module(t, src, "1.1.0")
	a2["CHANGELOG.md"] = &fstest.MapFile{Data: []byte("# Changelog\n\n## 1.1.0\n\n- Lists `closed` tickets. See [the docs](https://example.com/docs).\n- <b>bold</b>\n")}
	a2["connector.json"].Data = withTasks(t, a2["connector.json"].Data)
	b := testmarket.Module(t, src, "2.0.0")
	b["connector.json"].Data = []byte(strings.Replace(string(b["connector.json"].Data), `"key": "example_helpdesk"`, `"key": "example_desk"`, 1))
	b["connector.json"].Data = []byte(strings.Replace(string(b["connector.json"].Data), `"name": "Example Helpdesk"`, `"name": "Example Desk"`, 1))
	fixtures := func(r *marketplace.Release) {
		r.Category = "issues"
		r.Compatibility.Results = []marketplace.Result{{API: "v2", Mode: "fixtures", Result: "pass", Date: "2026-01-02", Incentru: "v0.3.0"}}
	}
	m.PublishIndex(1, map[string]string{"1.0.0": "It posted comments twice."},
		m.Publish(t, a2), m.Publish(t, a1), m.PublishWith(t, b, fixtures))
	keys := keysFile(t, "keys.json", m.Keys)
	out := filepath.Join(t.TempDir(), "site")
	table := filepath.Join(t.TempDir(), "releases.json")
	write(t, table, `[{"version": "0.9.0", "contract": 1, "language": 14, "host": 1, "connectors": []}]`)

	res, err := tool(t, nil, "site", "-public", "0.9.0", "-table", table, "-out", out, "-index", m.URL(), "-keys", keys, "-base", "https://marketplace.example.org")
	if err != nil || !strings.HasPrefix(res, "site: 2 integrations,") {
		t.Fatalf("site: %q %v", res, err)
	}
	home := read(t, out+"/index.html")
	for _, want := range []string{`href="/example_helpdesk/"`, `href="/example_desk/"`, `/category/issues/`} {
		if !strings.Contains(home, want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
	page := read(t, out+"/example_helpdesk/index.html")
	for _, want := range []string{"Verified by InCentru", "incentru integrations install example_helpdesk", "<h3>Reads</h3>",
		"List tickets", "Comment on a ticket", "Example Helpdesk 26.0.4", "live system", "Withdrawn: It posted comments twice.",
		`src="data:image/svg&#43;xml;base64,`, "<code>closed</code>", `<a href="https://example.com/docs" rel="nofollow noopener">`,
		"&lt;b&gt;bold&lt;/b&gt;", "replaced by a placeholder", `<link rel="canonical" href="https://marketplace.example.org/example_helpdesk/">`} {
		if !strings.Contains(page, want) {
			t.Errorf("the integration page lacks %s", want)
		}
	}
	inOrder(t, page, `href="incentru://connect/example_helpdesk"`, `id="jobs"`, "See waiting tickets", "Someone is leaving",
		"Hand over their tickets", `id="watches"`, "Tickets waiting", `id="reports"`, "Tickets this month", "Weekly helpdesk report",
		`id="ai"`, "In Example Helpdesk, list the open tickets.", "Every action: 1 reads, 1 changes something")
	if strings.Contains(page, `id="actions" open`) {
		t.Error("the list of actions is open on a page with jobs")
	}
	desk := read(t, out+"/example_desk/index.html")
	for _, not := range []string{`id="jobs"`, `id="watches"`, `id="reports"`, `id="ai"`} {
		if strings.Contains(desk, not) {
			t.Errorf("the page of an integration without tasks has %s", not)
		}
	}
	if !strings.Contains(desk, `id="actions" open`) {
		t.Error("the list of actions is folded on a page without jobs")
	}
	inOrder(t, home, `href="#for-helpdesk"`, `id="for-helpdesk"`, "1 job without AI", `id="for-more"`, "By category")
	if !strings.Contains(desk, "fixtures from the API documentation") ||
		!strings.Contains(desk, "API v2") {
		t.Error("the fixtures-only integration's compatibility is missing")
	}
	sitemap := read(t, out+"/sitemap.xml")
	for _, p := range []string{"/", "/example_helpdesk/", "/example_desk/", "/about/", "/category/helpdesk/", "/category/issues/"} {
		if !strings.Contains(sitemap, "<loc>https://marketplace.example.org"+p+"</loc>") {
			t.Errorf("sitemap.xml lacks %s", p)
		}
	}
	if !strings.Contains(read(t, out+"/robots.txt"), "Sitemap: https://marketplace.example.org/sitemap.xml") {
		t.Error("robots.txt has no sitemap")
	}
	scripts := regexp.MustCompile(`<script[^>]*>`)
	_ = filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".html") {
			for _, s := range scripts.FindAllString(read(t, p), -1) {
				if s != `<script src="/assets/site.js" defer>` {
					t.Errorf("%s has the script %s", p, s)
				}
			}
		}
		return err
	})

	again := filepath.Join(t.TempDir(), "site")
	if _, err := tool(t, nil, "site", "-public", "0.9.0", "-table", table, "-out", again, "-index", m.URL(), "-keys", keys, "-base", "https://marketplace.example.org"); err != nil {
		t.Fatal(err)
	}
	if diff := sh(t, "diff", "-r", out, again); diff != "" {
		t.Fatalf("two runs differ:\n%s", diff)
	}

	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	other := keysFile(t, "other.json", map[string]ed25519.PublicKey{update.KeyID(pub): pub})
	if _, err := tool(t, nil, "site", "-public", "0.9.0", "-table", table, "-out", out, "-index", m.URL(), "-keys", other); err == nil {
		t.Fatal("a site was built from an index signed with a key not trusted")
	}
	if read(t, out+"/index.html") != home {
		t.Fatal("a failed build changed the site")
	}
}

// The pages of three integrations: one no public incentru runs, one it runs an older version of,
// and one it runs.
func TestSiteSaysWhichIncentru(t *testing.T) {
	m := testmarket.New(t)
	module := func(key, name, version, changelog string) fstest.MapFS {
		fsys := testmarket.Module(t, "../../internal/connector/testdata/modules/example_helpdesk", version)
		b := strings.Replace(string(fsys["connector.json"].Data), `"key": "example_helpdesk"`, `"key": "`+key+`"`, 1)
		fsys["connector.json"].Data = []byte(strings.Replace(b, `"name": "Example Helpdesk"`, `"name": "`+name+`"`, 1))
		fsys["CHANGELOG.md"] = &fstest.MapFile{Data: []byte("# Changelog\n\n" + changelog)}
		return fsys
	}
	in := func(language int) func(*marketplace.Release) {
		return func(r *marketplace.Release) { r.Language = language }
	}
	const first = "## 1.0.0\n\n- The first version. Needs an incentru release that reads declarative language 2.\n"
	m.PublishIndex(1, nil,
		m.PublishWith(t, module("example_new", "Example New", "1.0.0",
			"## 1.0.0\n\n- Needs an incentru release that reads\n  declarative language 14.\n"), in(14)),
		m.PublishWith(t, module("example_both", "Example Both", "1.1.0", "## 1.1.0\n\n- Closes tickets.\n\n"+first), in(14)),
		m.PublishWith(t, module("example_both", "Example Both", "1.0.0", first), in(2)),
		m.PublishWith(t, module("example_old", "Example Old", "1.0.0",
			"## 1.0.0\n\n- Needs an incentru release that reads declarative language 13.\n"), in(13)))
	keys := keysFile(t, "keys.json", m.Keys)
	table := filepath.Join(t.TempDir(), "releases.json")
	write(t, table, `[
		{"version": "1.0.0", "contract": 1, "language": 14, "host": 1, "connectors": ["example_old"]},
		{"version": "0.9.0", "contract": 1, "language": 13, "host": 1, "connectors": ["example_both"]},
		{"version": "0.3.0", "contract": 1, "language": 2, "host": 1, "connectors": []}]`)
	build := func(public string) func(string) string {
		out := filepath.Join(t.TempDir(), "site")
		if _, err := tool(t, nil, "site", "-out", out, "-index", m.URL(), "-keys", keys, "-public", public, "-table", table); err != nil {
			t.Fatal(err)
		}
		return func(p string) string { return read(t, out+"/"+p+"index.html") }
	}
	check := func(page string, has, not []string) {
		t.Helper()
		for _, s := range has {
			if !strings.Contains(page, s) {
				t.Errorf("the page lacks %q", s)
			}
		}
		for _, s := range not {
			if strings.Contains(page, s) {
				t.Errorf("the page has %q", s)
			}
		}
	}
	const soon, button, command = "Comes with the next version of incentru.", "incentru://connect/", "incentru integrations install"

	page := build("0.9.0")
	check(page("example_new/"), []string{soon, "The newest incentru today is 0.9.0", "Needs the next version of incentru.", "List tickets"},
		[]string{button, command, "Nothing opened?", "or newer", "declarative language", "Also ships"})
	check(page("example_both/"), []string{button, command, "Needs incentru 0.3.0 or newer.", "Also ships with incentru.",
		"You get 1.0.0 today. 1.1.0 comes with the next version of incentru.", "Version 1.0.0, tested against"},
		[]string{soon, "declarative language"})
	inOrder(t, page("example_both/"), "What 1.1.0 brings", "Closes tickets.", "</details>", `id="versions"`,
		"Comes with the next version of incentru</span>", "Needs incentru 0.3.0 or newer</span>", `id="changelog"`, "Closes tickets.", "The first version.")
	if brings, _, _ := strings.Cut(page("example_both/"), `id="actions"`); strings.Contains(brings, "The first version.") {
		t.Error("what the newer version brings has the changelog of the one people get")
	}
	check(page("example_old/"), []string{button, command, "Needs incentru 0.9.0 or newer."},
		[]string{soon, "Also ships", "next version of incentru", "You get"})
	if n := strings.Count(page("category/helpdesk/"), `<span class="tag">Next version</span>`); n != 1 {
		t.Errorf("%d cards say Next version, want 1", n)
	}

	page = build("1.0.0")
	check(page("example_new/"), []string{button, command, "Needs incentru 1.0.0 or newer."}, []string{"next version of incentru"})
	check(page("example_both/"), []string{button, "Needs incentru 1.0.0 or newer."}, []string{"You get"})
	check(page("example_old/"), []string{"Also ships with incentru."}, nil)

	// 0.3.0 runs only the older version of one of them.
	page = build("0.3.0")
	check(page("example_old/"), []string{soon}, []string{button, command, "Also ships"})
	check(page("example_both/"), []string{button, "You get 1.0.0 today."}, []string{"Also ships"})
}

// An integration that came with the public incentru can be set up, also when none of its releases
// can be installed.
func TestSiteOfABundledIntegration(t *testing.T) {
	m := testmarket.New(t)
	m.PublishIndex(1, nil, m.PublishWith(t, testmarket.Module(t, "../../internal/connector/testdata/modules/example_helpdesk", "2.0.0"),
		func(r *marketplace.Release) { r.Language = 14 }))
	table := filepath.Join(t.TempDir(), "releases.json")
	write(t, table, `[{"version": "0.9.0", "contract": 1, "language": 13, "host": 1, "connectors": ["example_helpdesk"]}]`)
	out := filepath.Join(t.TempDir(), "site")
	if _, err := tool(t, nil, "site", "-out", out, "-index", m.URL(), "-keys", keysFile(t, "keys.json", m.Keys), "-public", "0.9.0", "-table", table); err != nil {
		t.Fatal(err)
	}
	page := read(t, out+"/example_helpdesk/index.html")
	inOrder(t, page, `href="incentru://connect/example_helpdesk"`, "Ships with incentru 0.9.0. Version 2.0.0 comes with the next version of incentru.")
	if strings.Contains(page, "incentru integrations install") || strings.Contains(read(t, out+"/index.html"), "Next version") {
		t.Error("the site offers a release nobody can install, or hides the connector people have")
	}
}
