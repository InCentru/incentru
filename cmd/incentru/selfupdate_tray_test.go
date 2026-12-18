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
	"testing"

	"github.com/InCentru/incentru/internal/update"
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
