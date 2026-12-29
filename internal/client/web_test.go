// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The sign-in page and the page files outside the app build must work under the strict content policy the server sends:
// no inline styles or handlers, nothing loaded from elsewhere, and every script and stylesheet one
// of the page's own files.
func TestPageFilesFitTheContentSecurityPolicy(t *testing.T) {
	inlineHandler := regexp.MustCompile(`\son[a-z]+\s*=`)
	remote := regexp.MustCompile(`https?://`)
	files := 0
	for name, text := range webText(t) {
		if strings.HasPrefix(name, "web/app/") {
			continue
		}
		files++
		text = strings.ReplaceAll(text, "http://www.w3.org/2000/svg", "")
		for _, bad := range []string{"style=", "<style", "innerHTML", "Claude"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s holds %q", name, bad)
			}
		}
		if remote.MatchString(text) {
			t.Errorf("%s names a remote URL", name)
		}
		if strings.HasSuffix(name, ".html") {
			if inlineHandler.MatchString(text) {
				t.Errorf("%s has an inline event handler", name)
			}
			filesItNames(t, name, text)
		}
	}
	if files < 2 {
		t.Fatalf("read %d files", files)
	}
}

// maxScript is the most the app's script may weigh, so the first screen stays quick.
const maxScript = 890_000

// The built app is what the sources in ui/ become: one page, one script, one stylesheet and the
// small script that sets the theme before anything is drawn, all served from here.
func TestBuiltAppFitsTheContentSecurityPolicy(t *testing.T) {
	files := webText(t)
	page := files["web/app/index.html"]
	if page == "" {
		t.Fatal("web/app/index.html is missing: run npm run build in internal/client/ui")
	}
	if n := filesItNames(t, "web/app/index.html", page); n != 3 {
		t.Errorf("the page names %d files, want its script, its stylesheet and the one that sets the theme", n)
	}
	for _, m := range regexp.MustCompile(`(?s)<script[^>]*>(.*?)</script>`).FindAllStringSubmatch(page, -1) {
		if strings.TrimSpace(m[1]) != "" {
			t.Error("the page has an inline script")
		}
	}
	if strings.Contains(page, "style=") {
		t.Error("the page has an inline style")
	}
	// Svelte names its own help page in error texts, and the XML namespaces of SVG and MathML.
	known := regexp.MustCompile(`https://svelte\.dev/e/|http://www\.w3\.org/`)
	remote := regexp.MustCompile(`https?://[^"'\x60 ]*`)
	for name, text := range files {
		if !strings.HasPrefix(name, "web/app/") {
			continue
		}
		if strings.HasSuffix(name, ".map") || strings.Contains(text, "sourceMappingURL") {
			t.Errorf("%s: the build holds a source map", name)
		}
		if m := remote.FindString(known.ReplaceAllString(text, "")); m != "" {
			t.Errorf("%s names a remote address: %s", name, m)
		}
	}
	if n := len(files["web/app/app.js"]); n == 0 || n > maxScript {
		t.Errorf("app.js is %d bytes, want at most %d", n, maxScript)
	}
}

// Svelte makes elements from markup, so a style attribute in a component is dropped by the
// content policy without a word, and its transitions add a style element that is refused. Both
// look right on a page without the policy, so the sources must not use them.
func TestAppSourcesFitTheContentSecurityPolicy(t *testing.T) {
	bad := regexp.MustCompile(`\sstyle="|\{@html|<svelte:element|\s(?:transition|in|out|animate):[a-z]|https?://`)
	for name, text := range uiSources(t) {
		for i, line := range strings.Split(text, "\n") {
			if m := bad.FindString(line); m != "" {
				t.Errorf("%s:%d holds %q", name, i+1, strings.TrimSpace(m))
			}
		}
	}
}

// webText is every text file the page is served from, by its name in web.
func webText(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(web, "web", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(name, "web/fonts/") {
			return err
		}
		b, err := fs.ReadFile(web, name)
		out[name] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// uiSources are the app's sources in ui/src, by path.
func uiSources(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir("ui/src", func(name string, d fs.DirEntry, err error) error {
		if ext := filepath.Ext(name); err != nil || d.IsDir() || ext != ".svelte" && ext != ".ts" {
			return err
		}
		b, err := os.ReadFile(name)
		out[filepath.ToSlash(name)] = string(b)
		return err
	})
	if err != nil || len(out) == 0 {
		t.Fatalf("read %d sources: %v", len(out), err)
	}
	return out
}

// filesItNames checks that every script and stylesheet a page names is served, and counts them.
func filesItNames(t *testing.T, name, text string) int {
	t.Helper()
	ref := regexp.MustCompile(`<(?:script[^>]*\ssrc|link[^>]*\shref)="([^"]+)"`)
	found := ref.FindAllStringSubmatch(text, -1)
	for _, m := range found {
		if _, err := fs.Stat(web, path.Join("web", strings.TrimPrefix(m[1], "/"))); err != nil {
			t.Errorf("%s refers to %s, which is not served", name, m[1])
		}
	}
	return len(found)
}

// internalWords are words a person using the Client should never have to read.
var internalWords = regexp.MustCompile(`(?i)control plane|standalone|\bsealed\b|\bunseal|\bagents?\b|masking floor|root-owned|orchestrat`)

// The page speaks in the product's words: no internal vocabulary reaches the person using it.
func TestPageTextAvoidsInternalWords(t *testing.T) {
	internal := internalWords
	// Code that has to name a stored value or a style class, not text a person reads.
	code := regexp.MustCompile(`sealed_only|sealed\(\)|class: "sealed"|const sealed\b|sealedOnly|agent_id|agent_name`)
	pages := uiSources(t)
	for name, text := range webText(t) {
		if ext := path.Ext(name); !strings.HasPrefix(name, "web/app/") && (ext == ".js" || ext == ".html") {
			pages[name] = text
		}
	}
	for name, text := range pages {
		for i, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if m := internal.FindString(code.ReplaceAllString(line, "")); m != "" {
				t.Errorf("%s:%d shows %q", name, i+1, m)
			}
		}
	}
}
