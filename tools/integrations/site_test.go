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

	res, err := tool(t, nil, "site", "-out", out, "-index", m.URL(), "-keys", keys, "-base", "https://marketplace.example.org")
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
	if _, err := tool(t, nil, "site", "-out", again, "-index", m.URL(), "-keys", keys, "-base", "https://marketplace.example.org"); err != nil {
		t.Fatal(err)
	}
	if diff := sh(t, "diff", "-r", out, again); diff != "" {
		t.Fatalf("two runs differ:\n%s", diff)
	}

	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	other := keysFile(t, "other.json", map[string]ed25519.PublicKey{update.KeyID(pub): pub})
	if _, err := tool(t, nil, "site", "-out", out, "-index", m.URL(), "-keys", other); err == nil {
		t.Fatal("a site was built from an index signed with a key not trusted")
	}
	if read(t, out+"/index.html") != home {
		t.Fatal("a failed build changed the site")
	}
}
