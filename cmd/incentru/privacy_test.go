// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// exampleSite is a module for a website that recommends showing what its pages say.
const exampleSite = `{"key":"example_site","kind":"declarative","language":2,"name":"Example Site","category":"website",
  "base_url":"'https://site.example.org'",
  "actions":{"list_posts":{"read_only":true,"requests":[{"path":"'/posts'"}]}},
  "privacy":{"preset":"hide-people",
    "defaults":{"text":{"rule":"real","why":"Posts and pages are public."}},
    "controls":[{"key":"drafts","title":"Drafts","fields":["draft"],"rules":["standin","real"],"default":"standin"}]}}`

func installExampleSite(t *testing.T, env map[string]string) {
	t.Helper()
	dir := filepath.Join(env["INCENTRU_STATE_DIR"], "integrations", "example_site")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "connector.json"), []byte(exampleSite), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNewConnectionGetsTheRecommendedPrivacy(t *testing.T) {
	env := standaloneEnv(t)
	installExampleSite(t, env)
	code, out, errOut := invoke(t, env, "connection", "add", "example_site", "--name", "site")
	if code != 0 || !strings.Contains(out, "privacy: Hide people, except: text people wrote: notes, tickets, comments, posts shown "+
		"(recommended for this kind of system)") {
		t.Fatalf("add: %d %q %q", code, out, errOut)
	}
	code, out, _ = invoke(t, env, "settings")
	if code != 0 || !strings.Contains(out, "privacy:        Hide people\n") || !strings.Contains(out, "privacy on site: Hide people, except") ||
		!strings.Contains(out, "class rule:     text=real on site") || !strings.Contains(out, "exception:      draft=standin on site") {
		t.Fatalf("settings: %q", out)
	}

	// Once the settings for every system are changed, a new connection follows them.
	if code, _, errOut := invoke(t, env, "settings", "masking", "--preset", "hide-everything"); code != 0 {
		t.Fatalf("preset: %q", errOut)
	}
	if code, out, _ := invoke(t, env, "connection", "add", "example_site", "--name", "site2"); code != 0 ||
		!strings.Contains(out, "privacy: Hide everything;") {
		t.Fatalf("add after a change: %q", out)
	}
	if code, out, _ := invoke(t, env, "settings", "masking", "--recommended", "site2"); code != 0 ||
		!strings.Contains(out, "privacy on site2: Hide people, except: text") {
		t.Fatalf("recommended: %q", out)
	}
}

func TestSettingsPresets(t *testing.T) {
	env := standaloneEnv(t)
	if code, _, errOut := invoke(t, env, "connection", "add", "echo", "--name", "demo", "--set", "greeting=hi"); code != 0 {
		t.Fatalf("add: %q", errOut)
	}
	code, out, _ := invoke(t, env, "settings", "masking", "--preset", "hide-personal")
	if code != 0 || !strings.Contains(out, "privacy:        Hide personal details only\n") || !strings.Contains(out, "masking:        masked\n") ||
		!strings.Contains(out, "class rule:     identifier=real on every connection") {
		t.Fatalf("hide-personal: %q", out)
	}
	code, out, _ = invoke(t, env, "settings", "masking", "--preset", "show-everything@demo")
	if code != 0 || !strings.Contains(out, "privacy on demo: Show everything (I trust this AI)\n") {
		t.Fatalf("on demo: %q", out)
	}
	code, out, _ = invoke(t, env, "settings", "masking", "--preset", "same@demo", "--level", "layout")
	if code != 0 || strings.Contains(out, "privacy on demo") || !strings.Contains(out, "masking:        layout\n") ||
		!strings.Contains(out, "privacy:        Hide everything\n") || strings.Contains(out, "class rule:") {
		t.Fatalf("same and level: %q", out)
	}
	if code, _, errOut := invoke(t, env, "settings", "masking", "--class-rule", "credential=real"); code != 2 ||
		!strings.Contains(errOut, "never sent") {
		t.Fatalf("credential: %d %q", code, errOut)
	}
}
