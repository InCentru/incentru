// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
	"testing"
)

// The page's files must work under the strict CSP the server sends: no inline styles or
// handlers, nothing loaded from elsewhere, and every script and stylesheet one of its own.
func TestPageFilesFitTheContentSecurityPolicy(t *testing.T) {
	inlineHandler := regexp.MustCompile(`\son[a-z]+\s*=`)
	remote := regexp.MustCompile(`https?://`)
	ref := regexp.MustCompile(`<(?:script[^>]*\ssrc|link[^>]*\shref)="([^"]+)"`)
	files := 0
	err := fs.WalkDir(web, "web", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(name, ".woff2") || path.Base(name) == "OFL.txt" {
			return err
		}
		files++
		raw, err := fs.ReadFile(web, name)
		if err != nil {
			return err
		}
		text := strings.ReplaceAll(string(raw), "http://www.w3.org/2000/svg", "")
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
			for _, m := range ref.FindAllStringSubmatch(text, -1) {
				target := path.Join("web", strings.TrimPrefix(m[1], "/"))
				if _, err := fs.Stat(web, target); err != nil {
					t.Errorf("%s refers to %s, which is not served", name, m[1])
				}
			}
		}
		return nil
	})
	if err != nil || files < 3 {
		t.Fatalf("walked %d files: %v", files, err)
	}
}

// internalWords are words a person using the Client should never have to read.
var internalWords = regexp.MustCompile(`(?i)control plane|standalone|\bsealed\b|\bunseal|\bagents?\b|masking floor|root-owned|orchestrat`)

// The page speaks in the product's words: no internal vocabulary reaches the person using it.
func TestPageTextAvoidsInternalWords(t *testing.T) {
	internal := internalWords
	// Code that has to name a stored value or a style class, not text a person reads.
	code := regexp.MustCompile(`sealed_only|sealed\(\)|class: "sealed"|const sealed\b|sealedOnly|agent_id|agent_name`)
	err := fs.WalkDir(web, "web", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".html")) {
			return err
		}
		raw, err := fs.ReadFile(web, name)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if m := internal.FindString(code.ReplaceAllString(line, "")); m != "" {
				t.Errorf("%s:%d shows %q", name, i+1, m)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
