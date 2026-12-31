// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

// trayRelease serves the app builds of a release of version v for this platform, signed with a
// key it makes trusted. The build served is body; the manifest names want.
func trayRelease(t *testing.T, v string, want, body []byte) *latest {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	sum := sha256.Sum256(want)
	name := "incentru-tray_" + runtime.GOOS + "_" + runtime.GOARCH
	manifest, _ := json.Marshal(update.Manifest{Schema: update.DesktopSchema, Version: v, Files: []update.File{
		{OS: runtime.GOOS, Arch: runtime.GOARCH, Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(want))}}})
	sig, err := update.SignDesktop(priv, manifest)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + update.DesktopManifestFile:
			w.Write(manifest)
		case "/" + update.DesktopSignatureFile:
			w.Write(sig)
		case "/" + name:
			w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := updateKeys
	t.Cleanup(func() { updateKeys = old })
	updateKeys = func() map[string]ed25519.PublicKey { return map[string]ed25519.PublicKey{update.KeyID(pub): pub} }
	return &latest{base: srv.URL}
}

// installedApp makes incentru and the app beside it in a new folder under parent (a temporary
// folder when ""), and returns the getenv of a Client the app runs, and the app's path.
func installedApp(t *testing.T, parent string) (func(string) string, string) {
	t.Helper()
	dir := parent
	if dir == "" {
		dir = t.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	base := filepath.Join(dir, "incentru"+ext)
	tray := filepath.Join(dir, "incentru-tray"+ext)
	for _, f := range []string{base, tray} {
		if err := os.WriteFile(f, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{trayEnv: "1", update.BaseEnv: base}
	return func(k string) string { return env[k] }, tray
}

func TestUpdateTray(t *testing.T) {
	ctx := context.Background()
	build := []byte("the new app")

	t.Run("replaced", func(t *testing.T) {
		rel := trayRelease(t, "999.0.0", build, build)
		getenv, tray := installedApp(t, "")
		done, err := updateTray(ctx, rel, "999.0.0", t.TempDir(), getenv, quietLog())
		if err != nil || !done {
			t.Fatalf("updated %v, %v", done, err)
		}
		if b, _ := os.ReadFile(tray); string(b) != string(build) {
			t.Fatalf("the app is %q", b)
		}
		if runtime.GOOS != "windows" {
			if _, err := os.Stat(tray + update.OldSuffix); !os.IsNotExist(err) {
				t.Fatalf("the old build is still there: %v", err)
			}
		}
	})

	t.Run("another version", func(t *testing.T) {
		rel := trayRelease(t, "999.0.1", build, build)
		getenv, tray := installedApp(t, "")
		done, err := updateTray(ctx, rel, "999.0.0", t.TempDir(), getenv, quietLog())
		if err != nil || done {
			t.Fatalf("updated %v, %v", done, err)
		}
		if b, _ := os.ReadFile(tray); string(b) != "old" {
			t.Fatalf("the app is %q", b)
		}
	})

	t.Run("damaged download", func(t *testing.T) {
		rel := trayRelease(t, "999.0.0", build, []byte("something else"))
		getenv, tray := installedApp(t, "")
		if done, err := updateTray(ctx, rel, "999.0.0", t.TempDir(), getenv, quietLog()); err == nil || done {
			t.Fatalf("updated %v, %v", done, err)
		}
		if b, _ := os.ReadFile(tray); string(b) != "old" {
			t.Fatalf("the app is %q", b)
		}
	})

	t.Run("no app builds", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(srv.Close)
		getenv, _ := installedApp(t, "")
		if done, err := updateTray(ctx, &latest{base: srv.URL}, "999.0.0", t.TempDir(), getenv, quietLog()); err != nil || done {
			t.Fatalf("updated %v, %v", done, err)
		}
	})

	t.Run("not run by the app", func(t *testing.T) {
		rel := trayRelease(t, "999.0.0", build, build)
		getenv, _ := installedApp(t, "")
		plain := func(k string) string {
			if k == trayEnv {
				return ""
			}
			return getenv(k)
		}
		if done, err := updateTray(ctx, rel, "999.0.0", t.TempDir(), plain, quietLog()); err != nil || done {
			t.Fatalf("updated %v, %v", done, err)
		}
	})
}

func TestUpdateTrayInABundle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS bundles")
	}
	ctx := context.Background()
	build := []byte("the new app")
	oldSigned, oldAdHoc := resignBundle, bundleAdHoc
	t.Cleanup(func() { resignBundle, bundleAdHoc = oldSigned, oldAdHoc })
	bundleAdHoc = func(string) bool { return true }

	t.Run("signed again", func(t *testing.T) {
		rel := trayRelease(t, "999.0.0", build, build)
		bundle := filepath.Join(t.TempDir(), "InCentru.app")
		getenv, tray := installedApp(t, filepath.Join(bundle, "Contents", "MacOS"))
		var signed []string
		resignBundle = func(b string) error {
			if _, err := os.Stat(tray + update.OldSuffix); err == nil {
				t.Error("the old build is in the bundle when it is signed")
			}
			signed = append(signed, b)
			return nil
		}
		done, err := updateTray(ctx, rel, "999.0.0", t.TempDir(), getenv, quietLog())
		if err != nil || !done || len(signed) != 1 || signed[0] != bundle {
			t.Fatalf("updated %v, %v; signed %v", done, err, signed)
		}
		if b, _ := os.ReadFile(tray); string(b) != string(build) {
			t.Fatalf("the app is %q", b)
		}
	})

	t.Run("signing fails", func(t *testing.T) {
		rel := trayRelease(t, "999.0.0", build, build)
		bundle := filepath.Join(t.TempDir(), "InCentru.app")
		getenv, tray := installedApp(t, filepath.Join(bundle, "Contents", "MacOS"))
		calls := 0
		resignBundle = func(string) error {
			calls++
			if calls == 1 {
				return errors.New("refused")
			}
			return nil
		}
		if _, err := updateTray(ctx, rel, "999.0.0", t.TempDir(), getenv, quietLog()); err == nil {
			t.Fatal("no error")
		}
		if b, _ := os.ReadFile(tray); string(b) != "old" || calls != 2 {
			t.Fatalf("the app is %q after %d signings", b, calls)
		}
	})

	t.Run("signed by a developer", func(t *testing.T) {
		bundleAdHoc = func(string) bool { return false }
		t.Cleanup(func() { bundleAdHoc = func(string) bool { return true } })
		rel := trayRelease(t, "999.0.0", build, build)
		getenv, _ := installedApp(t, filepath.Join(t.TempDir(), "InCentru.app", "Contents", "MacOS"))
		if done, err := updateTray(ctx, rel, "999.0.0", t.TempDir(), getenv, quietLog()); err != nil || done {
			t.Fatalf("updated %v, %v", done, err)
		}
	})
}

// fakeTray makes the app beside incentru answer v as its version, and counts how often the app
// that runs is asked to make way.
func fakeTray(t *testing.T, v string) *int {
	t.Helper()
	oldVersion, oldRenew := trayVersion, renewTray
	t.Cleanup(func() { trayVersion, renewTray = oldVersion, oldRenew })
	renewed := 0
	trayVersion = func(context.Context, string) string { return v }
	renewTray = func(string) error { renewed++; return nil }
	return &renewed
}

func TestUpdateCommandBringsTheApp(t *testing.T) {
	if runtime.GOOS != "linux" || forRoot() {
		t.Skip("a person's own incentru on Linux")
	}
	ctx := context.Background()
	build := []byte("the new app")
	for name, c := range map[string]struct {
		have     string // the version the installed app says
		release  string // the version of the release's app builds
		body     []byte
		packaged bool
		replaced bool
		says     string
		fails    bool
	}{
		"older":             {have: "1.0.0", release: "999.0.0", body: build, replaced: true, says: "now version 999.0.0 too"},
		"says no version":   {release: "999.0.0", body: build, replaced: true, says: "now version 999.0.0 too"},
		"the same":          {have: "999.0.0", release: "999.0.0", body: build},
		"from a package":    {have: "1.0.0", release: "999.0.0", body: build, packaged: true, says: "update the package"},
		"damaged download":  {have: "1.0.0", release: "999.0.0", body: []byte("something else"), fails: true},
		"no build for this": {have: "1.0.0", release: "999.0.1", body: build},
	} {
		t.Run(name, func(t *testing.T) {
			rel := trayRelease(t, c.release, build, c.body)
			rel.m = &update.Manifest{Version: "999.0.0"}
			getenv, tray := installedApp(t, "")
			plain := func(k string) string {
				if k == trayEnv {
					return "" // typed in a terminal
				}
				return getenv(k)
			}
			if c.packaged {
				old := packageBin
				t.Cleanup(func() { packageBin = old })
				packageBin = filepath.Dir(tray)
			}
			renewed := fakeTray(t, c.have)
			var out strings.Builder
			err := bringTray(ctx, rel, "999.0.0", t.TempDir(), plain, &out)
			if (err != nil) != c.fails {
				t.Fatalf("error %v", err)
			}
			b, _ := os.ReadFile(tray)
			if replaced := string(b) == string(build); replaced != c.replaced || (*renewed == 1) != c.replaced {
				t.Fatalf("the app is %q, asked to make way %d times", b, *renewed)
			}
			if !strings.Contains(out.String(), c.says) || (c.says == "") != (out.String() == "") {
				t.Fatalf("it said %q", out.String())
			}
		})
	}
}

func TestAskTrayVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for the app")
	}
	tray := filepath.Join(t.TempDir(), "incentru-tray")
	for text, want := range map[string]string{
		"echo 'incentru 1.2.3 linux/amd64'":                "1.2.3",
		"echo 'flag provided but not defined' >&2; exit 2": "",
		"echo 'something else'":                            "",
	} {
		if err := os.WriteFile(tray, []byte("#!/bin/sh\n"+text+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := askTrayVersion(context.Background(), tray); got != want {
			t.Errorf("%s: %q", text, got)
		}
	}
}

func TestAnOlderAppIsOfferedTheUpdate(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("incentru runs its staged release on Linux")
	}
	ctx := context.Background()
	oldVersion := version.Version
	t.Cleanup(func() { version.Version = oldVersion })
	version.Version = "999.0.0" // the Client is the latest release
	build := []byte("the new app")
	setUp := func(t *testing.T, app string) (*nodeOps, string) {
		main := releaseServer(t, []byte("x"), []byte("x"))
		mainKeys := updateKeys()
		rel := trayRelease(t, "999.0.0", build, build)
		trayKeys := updateKeys()
		updateKeys = func() map[string]ed25519.PublicKey {
			both := map[string]ed25519.PublicKey{}
			for _, keys := range []map[string]ed25519.PublicKey{mainKeys, trayKeys} {
				for id, k := range keys {
					both[id] = k
				}
			}
			return both
		}
		// One address serves both manifests, as a release does.
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, base := range []string{main, rel.base} {
				if b, err := fetchSmall(ctx, base+r.URL.Path); err == nil {
					w.Write(b)
					return
				}
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(srv.Close)
		getenv, tray := installedApp(t, "")
		ops := testOps(t, map[string]string{"INCENTRU_DOWNLOAD_URL": srv.URL, trayEnv: "1", update.BaseEnv: getenv(update.BaseEnv)})
		if err := os.MkdirAll(ops.directory, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := client.WriteDesktop(ops.directory, client.Desktop{Tray: tray, Version: app}); err != nil {
			t.Fatal(err)
		}
		return ops, tray
	}

	t.Run("older", func(t *testing.T) {
		ops, tray := setUp(t, "1.0.0")
		c, err := ops.CheckUpdate(ctx)
		if err != nil || !c.Newer || !c.CanApply || c.Current != "1.0.0" || !strings.Contains(c.How, "still version 1.0.0") {
			t.Fatalf("check: %+v %v", c, err)
		}
		if v := ops.knownUpdate(); v != "999.0.0" {
			t.Fatalf("the owner is told of %q", v)
		}
		var updated atomic.Bool
		restarted := make(chan struct{})
		ops.trayUpdated, ops.restart = &updated, func() { close(restarted) }
		r, err := ops.ApplyUpdate(ctx)
		if err != nil || !r.Restarting || r.Version != "999.0.0" || !updated.Load() {
			t.Fatalf("apply: %+v %v", r, err)
		}
		<-restarted
		if b, _ := os.ReadFile(tray); string(b) != string(build) {
			t.Fatalf("the app is %q", b)
		}
	})
	t.Run("the same", func(t *testing.T) {
		ops, tray := setUp(t, "999.0.0")
		if c, err := ops.CheckUpdate(ctx); err != nil || c.Newer {
			t.Fatalf("check: %+v %v", c, err)
		}
		if r, err := ops.ApplyUpdate(ctx); err != nil || r.Restarting {
			t.Fatalf("apply: %+v %v", r, err)
		}
		if b, _ := os.ReadFile(tray); string(b) != "old" {
			t.Fatalf("the app is %q", b)
		}
	})
	t.Run("from a package", func(t *testing.T) {
		ops, tray := setUp(t, "1.0.0")
		old := packageBin
		t.Cleanup(func() { packageBin = old })
		packageBin = filepath.Dir(tray)
		if c, err := ops.CheckUpdate(ctx); err != nil || !c.Newer || c.CanApply || !strings.Contains(c.How, "package") {
			t.Fatalf("check: %+v %v", c, err)
		}
		if v := ops.knownUpdate(); v != "" {
			t.Fatalf("the owner is told of %q unasked", v)
		}
	})
}
