// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

// releaseServer serves a signed release 999.0.0 for this platform. The build it serves is body,
// and the manifest names want; they differ to test a damaged download. It makes the release key
// trusted and the downloaded build answer `version` as 999.0.0.
func releaseServer(t *testing.T, want, body []byte) string {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	sum := sha256.Sum256(want)
	name := "incentru_" + runtime.GOOS + "_" + runtime.GOARCH
	manifest, _ := json.Marshal(update.Manifest{Schema: update.Schema, Version: "999.0.0", Files: []update.File{
		{OS: runtime.GOOS, Arch: runtime.GOARCH, Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(want))}}})
	sig, err := update.Sign(priv, manifest)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + update.ManifestFile:
			w.Write(manifest)
		case "/" + update.SignatureFile:
			w.Write(sig)
		case "/" + name:
			w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	oldKeys, oldRun := updateKeys, updateRunVersion
	t.Cleanup(func() { updateKeys, updateRunVersion = oldKeys, oldRun })
	updateKeys = func() map[string]ed25519.PublicKey { return map[string]ed25519.PublicKey{update.KeyID(pub): pub} }
	updateRunVersion = func(context.Context, string) (string, error) {
		return "incentru 999.0.0 " + runtime.GOOS + "/" + runtime.GOARCH + "\n", nil
	}
	return srv.URL
}

// stageLatest is stageRelease without the release.
func stageLatest(ctx context.Context, directory, locksFile string, getenv func(string) string, log *slog.Logger) (string, error) {
	v, _, err := stageRelease(ctx, directory, locksFile, getenv, log)
	return v, err
}

func TestStageLatest(t *testing.T) {
	build := []byte("#!/bin/sh\necho a build\n")
	url := releaseServer(t, build, build)
	ctx := context.Background()
	if runtime.GOOS != "linux" {
		ops := testOps(t, map[string]string{"INCENTRU_DOWNLOAD_URL": url})
		_, err := stageLatest(ctx, ops.directory, "", ops.getenv, quietLog())
		wantProblem(t, err, http.StatusConflict)
		return
	}

	// A person who asks for the update approves it, so approve_updates does not refuse it.
	ops := testOps(t, map[string]string{"INCENTRU_DOWNLOAD_URL": url})
	if err := os.WriteFile(ops.getenv("INCENTRU_LOCKS_FILE"), []byte(`{"approve_updates":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := ops.CheckUpdate(ctx); err != nil || !c.CanApply || c.Command != "" {
		t.Fatalf("check: %+v %v", c, err)
	}
	v, err := stageLatest(ctx, ops.directory, "", ops.getenv, quietLog())
	if err != nil || v != "999.0.0" {
		t.Fatalf("staged %q, %v", v, err)
	}
	s := update.Open(ops.directory)
	if b, err := os.ReadFile(s.Binary("999.0.0")); err != nil || !bytes.Equal(b, build) {
		t.Fatalf("the staged build is %q, %v", b, err)
	}
	if st, _ := s.Load(); st.Current != "999.0.0" || st.Confirmed {
		t.Fatalf("state %+v", st)
	}

	refused := map[string]func(t *testing.T, env map[string]string) string{
		"pinned to another version": func(t *testing.T, env map[string]string) string {
			_ = os.WriteFile(env["INCENTRU_LOCKS_FILE"], []byte(`{"pinned_version":"1.0.0"}`), 0o600)
			return ""
		},
		"self-update off": func(t *testing.T, env map[string]string) string {
			env["INCENTRU_SELF_UPDATE"] = "false"
			return ""
		},
		"enrolled": func(t *testing.T, env map[string]string) string { return enrolledDir(t) },
		"rolled back before": func(t *testing.T, env map[string]string) string {
			s := update.Open(env["INCENTRU_STATE_DIR"])
			_, _ = s.Update(func(st *update.State) bool { st.Bad = []string{"999.0.0"}; return true })
			return ""
		},
	}
	for name, set := range refused {
		t.Run(name, func(t *testing.T) {
			env := standaloneEnv(t)
			env["INCENTRU_DOWNLOAD_URL"] = url
			dir := set(t, env)
			if dir == "" {
				dir = env["INCENTRU_STATE_DIR"]
			}
			getenv := func(k string) string { return env[k] }
			_, err := stageLatest(ctx, dir, "", getenv, quietLog())
			wantProblem(t, err, http.StatusConflict)
			ops := &nodeOps{directory: dir, getenv: getenv, log: quietLog()}
			if c, err := ops.CheckUpdate(ctx); err != nil || c.CanApply {
				t.Fatalf("check: %+v %v", c, err)
			}
		})
	}
}

func TestStageLatestRefusesABadDownload(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("incentru installs updates itself on Linux only")
	}
	url := releaseServer(t, []byte("the signed build"), []byte("another build"))
	ops := testOps(t, map[string]string{"INCENTRU_DOWNLOAD_URL": url})
	_, err := stageLatest(context.Background(), ops.directory, "", ops.getenv, quietLog())
	wantProblem(t, err, http.StatusBadGateway)
	if st, _ := update.Open(ops.directory).Load(); st.Current != "" {
		t.Fatalf("a bad download was staged: %+v", st)
	}

	// A release signed by a key this build does not trust is not downloaded.
	updateKeys = func() map[string]ed25519.PublicKey { return nil }
	_, err = stageLatest(context.Background(), ops.directory, "", ops.getenv, quietLog())
	wantProblem(t, err, http.StatusBadGateway)
}

func TestClientAppliesAnUpdate(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("incentru installs updates itself on Linux only")
	}
	build := []byte("a build")
	ops := testOps(t, map[string]string{"INCENTRU_DOWNLOAD_URL": releaseServer(t, build, build)})
	restarted := make(chan struct{})
	ops.restart = func() { close(restarted) }
	r, err := ops.ApplyUpdate(context.Background())
	if err != nil || r.Version != "999.0.0" || !r.Restarting || r.Note == "" {
		t.Fatalf("apply: %+v %v", r, err)
	}
	<-restarted
}

func TestUpdateCommand(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("incentru installs updates itself on Linux only")
	}
	build := []byte("a build")
	env := standaloneEnv(t)
	env["INCENTRU_DOWNLOAD_URL"] = releaseServer(t, build, build)
	getenv := func(k string) string { return env[k] }
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"update", "--check"}, &out, &errOut, getenv); code != 0 ||
		!strings.Contains(out.String(), "999.0.0") {
		t.Fatalf("check: %d %q %q", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := run(context.Background(), []string{"update"}, &out, &errOut, getenv); code != 0 ||
		!strings.Contains(out.String(), "999.0.0 is staged") {
		t.Fatalf("update: %d %q %q", code, out.String(), errOut.String())
	}
	if _, err := os.Stat(update.Open(env["INCENTRU_STATE_DIR"]).Binary("999.0.0")); err != nil {
		t.Fatal(err)
	}
}

func TestStandaloneConfirmsAndRecordsTheInstalledProgram(t *testing.T) {
	stageRunning := func(dir string) *update.Store {
		s := update.Open(dir)
		tmp, _ := s.TempFile()
		tmp.Close()
		if err := s.Stage(tmp.Name(), version.Version, "0.0.0", []byte("{}"), nil, time.Now()); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := stageRunning(t.TempDir())
	confirmStandalone(filepath.Dir(s.Dir), nil)
	if st, _ := s.Load(); !st.Confirmed {
		t.Fatalf("a standalone run did not confirm: %+v", st)
	}
	// A node confirms a release once it reaches the control plane, not when a command ran.
	s = stageRunning(enrolledDir(t))
	confirmStandalone(filepath.Dir(s.Dir), nil)
	if st, _ := s.Load(); st.Confirmed {
		t.Fatalf("a command confirmed a node's release: %+v", st)
	}

	base := filepath.Join(t.TempDir(), "incentru")
	if err := os.WriteFile(base, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(update.BaseEnv, base)
	if p, err := binaryPath(); err != nil || p != base {
		t.Fatalf("binaryPath = %q, %v; want the installed program %q", p, err, base)
	}
}

func TestFlagValue(t *testing.T) {
	args := []string{"connection", "state-dir", "x", "--state-dir=/a", "-locks-file", "/b"}
	if flagValue(args, "state-dir") != "/a" || flagValue(args, "locks-file") != "/b" || flagValue(args, "port") != "" {
		t.Fatal(flagValue(args, "state-dir"), flagValue(args, "locks-file"))
	}
}

func TestOldBaseIsAReleaseThatRunsItselfForAITools(t *testing.T) {
	for out, want := range map[string]bool{
		"incentru 0.3.0 linux/amd64\n":         true,
		"incentru 0.2.1 darwin/arm64\n":        true,
		"incentru 0.3.1 linux/amd64\n":         false,
		"incentru 1.0.0 linux/amd64\n":         false,
		"incentru 0.0.0-main.90 linux/amd64\n": false,
		"something else":                       false,
	} {
		if _, old := oldBase(out); old != want {
			t.Errorf("%q: old %v, want %v", out, old, want)
		}
	}
}

func TestUpdateSummaryFollowsAPinnedVersion(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("self-update runs on Linux")
	}
	env := standaloneEnv(t)
	getenv := func(k string) string { return env[k] }
	dir := env["INCENTRU_STATE_DIR"]
	releases := filepath.Join(dir, update.Dir)
	if err := os.MkdirAll(releases, 0o700); err != nil {
		t.Fatal(err)
	}
	state := `{"current":"999.0.0","confirmed":true}`
	if err := os.WriteFile(filepath.Join(releases, "state.json"), []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := updateSummary(i18n.English, dir, getenv); !strings.Contains(got, "release 999.0.0 runs") {
		t.Fatalf("staged: %q", got)
	}
	if err := os.WriteFile(env["INCENTRU_LOCKS_FILE"], []byte(`{"pinned_version":"0.3.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := updateSummary(i18n.English, dir, getenv); !strings.HasPrefix(got, "the installed build") {
		t.Fatalf("pinned: %q", got)
	}
}
