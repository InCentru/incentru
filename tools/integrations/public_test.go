// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/InCentru/incentru/internal/releases"
	"github.com/InCentru/incentru/internal/update"
)

func TestPublicIncentru(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	newest := releases.Built()
	if newest[0].Version == releases.Next {
		newest = newest[1:]
	}
	known := newest[0].Version
	files := map[string]string{}
	broken := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		switch {
		case r.URL.Path == broken:
			http.Error(w, "down", http.StatusInternalServerError)
		case !ok:
			http.NotFound(w, r)
		default:
			_, _ = w.Write([]byte(body))
		}
	}))
	defer srv.Close()
	p := publicSource{client: srv.Client(), latest: srv.URL + "/latest", source: srv.URL + "/source",
		keys: map[string]ed25519.PublicKey{update.KeyID(pub): pub}}
	publish := func(version string) {
		t.Helper()
		manifest := `{"schema": "` + update.Schema + `", "version": "` + version + `", "files": []}`
		sig, err := update.Sign(priv, []byte(manifest))
		if err != nil {
			t.Fatal(err)
		}
		files["/latest/manifest.json"], files["/latest/manifest.sig"] = manifest, string(sig)
	}
	ctx := context.Background()

	// The table at the public release's tag can be newer than the one this program has.
	publish("99.0.0")
	const table = "/source/v99.0.0/internal/releases/releases.json"
	files[table] = `[{"version": "99.0.0", "contract": 1, "language": 99, "host": 1, "connectors": []}]`
	if v, runs, err := p.read(ctx, "", ""); err != nil || v != "99.0.0" || runs[0].Language != 99 {
		t.Fatalf("got %s %v %v", v, runs, err)
	}
	broken = table
	if _, _, err := p.read(ctx, "", ""); err == nil {
		t.Error("a table that can't be read was passed over")
	}
	broken = ""

	// A release without a table is looked up in the one this program has.
	publish(known)
	if v, runs, err := p.read(ctx, "", ""); err != nil || v != known || len(runs) != len(newest) {
		t.Fatalf("got %s %v %v", v, runs, err)
	}

	files["/latest/manifest.json"] += " "
	if _, _, err := p.read(ctx, "", ""); err == nil {
		t.Error("a manifest with a bad signature was accepted")
	}
}
