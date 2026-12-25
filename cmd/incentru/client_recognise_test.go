// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/integrations/testmarket"
)

// recognisable is the example helpdesk under another key, as a system that recognises itself.
func recognisable(t *testing.T, key string, change func(m map[string]any)) fstest.MapFS {
	t.Helper()
	fsys := testmarket.Module(t, helpdeskModule, "1.0.0")
	var m map[string]any
	if err := json.Unmarshal(fsys["connector.json"].Data, &m); err != nil {
		t.Fatal(err)
	}
	m["key"], m["name"], m["language"] = key, key, 13
	change(m)
	fsys["connector.json"].Data, _ = json.Marshal(m)
	return fsys
}

func TestRecogniseSaysWhatIsAtAnAddress(t *testing.T) {
	open := true
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<link href="/wp-content/x.css"><script src="/plugins/shop/a.js">`)
		case "/wp-json/":
			auth := `[]`
			if open {
				auth = `{"application-passwords":{"endpoints":{"authorization":"http://` + r.Host + `/approve"}}}`
			}
			fmt.Fprint(w, `{"namespaces":["wp/v2"],"authentication":`+auth+`}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()

	signIn := map[string]any{"type": "wordpress", "address": "{base_url}", "note": "It only reads.", "store": map[string]any{"username": "base_url", "password": "api_token"}}
	m := testmarket.New(t)
	shop := m.Publish(t, recognisable(t, "example_shop", func(m map[string]any) {
		m["connection"].(map[string]any)["sign_in"] = signIn
		m["recognise"] = map[string]any{"is": "a shop site", "with": "a shop", "on": "example_site", "home": "text.contains('/plugins/shop/')"}
		m["translations"] = map[string]any{"ro": map[string]any{"a shop": "un magazin", "It only reads.": "Doar citește."}}
	}))
	m.PublishIndex(1, nil, shop)
	getenv := useMarket(t, m)
	env := map[string]string{"INCENTRU_STATE_DIR": getenv("INCENTRU_STATE_DIR")}
	installChanged(t, env, "example_site", func(m map[string]any) {
		m["language"] = 13
		m["connection"].(map[string]any)["sign_in"] = signIn
		m["recognise"] = map[string]any{"is": "a WordPress site", "home": "text.contains('/wp-content/')"}
		m["translations"] = map[string]any{"ro": map[string]any{"a WordPress site": "un site WordPress", "It only reads.": "Doar citește."}}
	})

	ops := &nodeOps{directory: stateDir("", getenv), explicitDir: true, getenv: getenv, log: quietLog()}
	look := func(ctx context.Context) (client.Recognised, map[string]client.RecognisedSystem) {
		t.Helper()
		got, err := ops.Recognise(ctx, site.URL+"/")
		if err != nil {
			t.Fatal(err)
		}
		by := map[string]client.RecognisedSystem{}
		for _, s := range got.Systems {
			by[s.Key] = s
		}
		return got, by
	}
	got, by := look(t.Context())
	if got.Says != "This is a WordPress site with a shop." || got.Address != site.URL || got.Moved || len(got.Systems) != 3 || got.Systems[0].Key != "website" {
		t.Fatalf("%+v", got)
	}
	wp, sh := by["example_site"], by["example_shop"]
	if !wp.Here || sh.Here || wp.SignIn != "wordpress" || wp.Group == "" || wp.Group != sh.Group || wp.Problem != "" || wp.Have != "" ||
		wp.Set["base_url"] != site.URL || sh.Set["base_url"] != site.URL || by["website"].Set["addresses"] != site.URL {
		t.Fatalf("%+v", got.Systems)
	}
	if wp.SignInNote != "It only reads." || sh.SignInNote != "It only reads." {
		t.Errorf("notes: %q, %q", wp.SignInNote, sh.SignInNote)
	}
	if _, by := look(i18n.WithLang(t.Context(), "ro")); by["example_site"].SignInNote != "Doar citește." || by["example_shop"].SignInNote != "Doar citește." {
		t.Errorf("notes in Romanian: %+v", by)
	}
	if got, _ := look(i18n.WithLang(t.Context(), "ro")); !strings.Contains(got.Says, "un site WordPress") || !strings.Contains(got.Says, "un magazin") {
		t.Errorf("in Romanian: %s", got.Says)
	}

	// What is added already says so, and a site whose button can't work says why.
	open = false
	for name, set := range map[string]map[string]any{"example_site": {"base_url": site.URL + "/"}, "website": {"addresses": "example.org\n" + site.URL}} {
		secrets := map[string]string{}
		if name != "website" {
			secrets["api_token"] = "example"
		}
		if _, err := ops.SaveConnection(t.Context(), client.ConnectionEdit{Name: "my-" + name, Connector: name, New: true, Set: set, Secrets: secrets}); err != nil {
			t.Fatal(err)
		}
	}
	_, by = look(t.Context())
	if by["example_site"].Have != "my-example_site" || by["website"].Have != "my-website" || by["example_shop"].Have != "" ||
		!strings.Contains(by["example_shop"].Problem, "application passwords turned off") {
		t.Fatalf("%+v", by)
	}

	// The owner's list of connectors holds here too, for the marketplace's as well.
	lockFile := filepath.Join(t.TempDir(), "locks.json")
	if err := os.WriteFile(lockFile, []byte(`{"connectors":["example_site"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ops.locksFile = lockFile
	if got, _ := look(t.Context()); len(got.Systems) != 1 || got.Says != "This is a WordPress site." {
		t.Fatalf("under a lock: %+v", got)
	}
	if _, err := ops.Recognise(t.Context(), "no address"); err == nil {
		t.Fatal("no address was looked at")
	}
}
