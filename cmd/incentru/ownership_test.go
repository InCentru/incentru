// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

// The key the releases of these tests are signed with.
var testKey, testSigner, _ = ed25519.GenerateKey(nil)

// stagedScript makes a state directory with release 999.0.0 in it, started and confirmed, whose
// build is a script that prints "staged" and its arguments.
func stagedScript(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	build := []byte("#!/bin/sh\necho staged \"$@\"\n")
	sum := sha256.Sum256(build)
	manifest, _ := json.Marshal(update.Manifest{Schema: update.Schema, Version: "999.0.0", Files: []update.File{
		{OS: runtime.GOOS, Arch: runtime.GOARCH, Name: "incentru_" + runtime.GOOS + "_" + runtime.GOARCH, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(build))}}})
	sig, err := update.Sign(testSigner, manifest)
	if err != nil {
		t.Fatal(err)
	}
	s := update.Open(dir)
	tmp, err := s.TempFile()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = tmp.Write(build)
	tmp.Close()
	if err := s.Stage(tmp.Name(), "999.0.0", "0.0.0", manifest, sig, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmRunning("999.0.0", time.Now()); err != nil {
		t.Fatal(err)
	}
	return dir
}

// asInstalled runs this build as the installed program with args, in the state directory dir.
func asInstalled(t *testing.T, dir string, args ...string) (stdout, stderr string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	locksFile := filepath.Join(t.TempDir(), "locks.json")
	if err := os.WriteFile(locksFile, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	cmd := exec.Command(self, args...)
	cmd.Env = append(os.Environ(), "INCENTRU_TEST_RUN_MAIN=main", "INCENTRU_STATE_DIR="+dir, "INCENTRU_LOCKS_FILE="+locksFile,
		"INCENTRU_TEST_RELEASE_KEY="+hex.EncodeToString(testKey), "INCENTRU_TEST_ROOT_RELEASES="+filepath.Join(filepath.Dir(dir), "roots"))
	cmd.Stdout, cmd.Stderr = &out, &errOut
	cmd.WaitDelay = time.Second
	stop := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
	defer stop.Stop()
	_ = cmd.Run() // some of the commands fail, after they said which build they are
	return strings.TrimSpace(out.String()), errOut.String()
}

// After an update the installed program hands every command over, one it does not know itself
// included. It keeps `version`, which names it and says what the others run.
func TestCommandsRunTheStagedRelease(t *testing.T) {
	dir := stagedScript(t)
	for _, command := range []string{"status", "tasks list", "checkup example.org", "integrations list", "help", "a-command-of-999", "server run"} {
		if out, errOut := asInstalled(t, dir, strings.Fields(command)...); out != "staged "+command {
			t.Errorf("incentru %s ran the installed build: %q %q", command, out, errOut)
		}
	}
	out, errOut := asInstalled(t, dir, "version")
	if !strings.HasPrefix(out, "incentru "+version.Version+" ") || strings.Contains(out, "\n") {
		t.Errorf("version does not name the installed build alone: %q", out)
	}
	if !strings.Contains(errOut, "999.0.0") {
		t.Errorf("version does not say which release runs: %q", errOut)
	}
	if out, _ := asInstalled(t, dir, "server", "status"); strings.HasPrefix(out, "staged") {
		t.Errorf("server status ran the staged release: %q", out)
	}
}

// ownerOf returns the user that owns path.
func ownerOf(t *testing.T, path string) int {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return int(info.Sys().(*syscall.Stat_t).Uid)
}

// What root writes in the service's folder becomes the service's. Links the service's user put
// there give away nothing outside it.
func TestRootHandsOverOnlyTheFolder(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	const user = 4321
	dir, outside := stagedScript(t), t.TempDir()
	write := func(path string) string {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	secret := write(filepath.Join(outside, "secret"))
	given := []string{write(filepath.Join(dir, "local.json")), write(filepath.Join(dir, "routines.d", "a.json")),
		write(filepath.Join(dir, "check-ups", "site", "lock")), filepath.Join(dir, "check-ups"),
		filepath.Join(dir, "routines.d"), filepath.Join(dir, "releases"), filepath.Join(dir, "releases", "state.json"),
		filepath.Join(dir, "releases", "999.0.0"), filepath.Join(dir, "releases", "999.0.0", "incentru")}
	for link, target := range map[string]string{"tasks.d": outside, "link.json": secret} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(secret, filepath.Join(dir, "second-name.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(dir, user, user); err != nil {
		t.Fatal(err)
	}

	giveChanged(dir, time.Now().Add(time.Hour))
	for _, p := range given {
		if ownerOf(t, p) != 0 {
			t.Errorf("%s was there before the command and is given away", p)
		}
	}
	handOver(dir)
	for _, p := range given {
		if ownerOf(t, p) != user {
			t.Errorf("%s stays root's", p)
		}
	}
	if ownerOf(t, secret) != 0 || ownerOf(t, outside) != 0 {
		t.Error("a file outside the folder was given away")
	}
}

// The service can use its folder after any command typed as root, whether it worked or not.
func TestRootsCommandsLeaveTheFolderToItsOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	const user = 4321
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(dir, user, user); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"connection add website --name site --set addresses=127.0.0.1:1", "settings history --keep-days 7",
		"tasks list", "checkup site", "index refresh", "pause", "connection test site", "connection remove site"} {
		out, errOut := asInstalled(t, dir, strings.Fields(command)...)
		if err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
			if err == nil && ownerOf(t, path) != user {
				t.Errorf("%q leaves %s to root", command, path)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out+errOut, "unknown") || strings.Contains(out+errOut, "Usage") {
			t.Errorf("%q did not run: %q %q", command, out, errOut)
		}
	}
	for _, name := range []string{"local.json", "index", "paused"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("the commands wrote no %s: %v", name, err)
		}
	}
}

// The service's user can write a release and the manifest beside it. Root runs a release from
// their folder only when it is signed, from a copy of its own.
func TestRootRunsOnlySignedReleases(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	const user = 4321
	dir := stagedScript(t)
	copied := filepath.Join(filepath.Dir(dir), "roots", "999.0.0", "incentru")
	if err := os.Chown(dir, user, user); err != nil {
		t.Fatal(err)
	}
	handOver(dir)
	for _, command := range []string{"status", "help", "a-command-of-999"} {
		if out, errOut := asInstalled(t, dir, command); out != "staged "+command {
			t.Errorf("root did not run the signed release for %q: %q %q", command, out, errOut)
		}
	}
	if ownerOf(t, copied) != 0 {
		t.Error("root's copy is not root's")
	}

	// The same version with another build and a manifest that names it, signed by nobody.
	if err := os.RemoveAll(filepath.Dir(filepath.Dir(copied))); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "releases", "999.0.0")
	build := []byte("#!/bin/sh\necho staged by another user\n")
	sum := sha256.Sum256(build)
	manifest, _ := json.Marshal(update.Manifest{Schema: update.Schema, Version: "999.0.0", Files: []update.File{
		{OS: runtime.GOOS, Arch: runtime.GOARCH, Name: "incentru_" + runtime.GOOS + "_" + runtime.GOARCH,
			SHA256: hex.EncodeToString(sum[:]), Size: int64(len(build))}}})
	for name, b := range map[string][]byte{"incentru": build, update.ManifestFile: manifest} {
		if err := os.WriteFile(filepath.Join(folder, name), b, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, command := range []string{"status", "help", "server run --nothing"} {
		out, errOut := asInstalled(t, dir, strings.Fields(command)...)
		if strings.HasPrefix(out, "staged") {
			t.Errorf("root ran a release nobody signed for %q", command)
		}
		if command == "status" && !strings.Contains(errOut, "signature") {
			t.Errorf("root was not told why the installed build runs: %q", errOut)
		}
	}
	if _, err := os.Stat(copied); err == nil {
		t.Error("root copied a release nobody signed")
	}
}

// A downloaded build is tried with the rights of the folder's owner.
func TestRootTriesADownloadAsTheOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	const user = 4321
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if ownerRunsVersion(dir) != nil {
		t.Error("a build in root's own folder has another user")
	}
	for _, d := range []string{filepath.Dir(filepath.Dir(dir)), filepath.Dir(dir)} { // for the user to reach dir
		if err := os.Chmod(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chown(dir, user, user); err != nil {
		t.Fatal(err)
	}
	f, err := update.Open(dir).TempFile()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("#!/bin/sh\n/usr/bin/id -u\n")
	f.Close()
	out, err := ownerRunsVersion(dir)(context.Background(), f.Name())
	if err != nil || strings.TrimSpace(out) != "4321" {
		t.Errorf("ran as %q, %v", out, err)
	}
}
