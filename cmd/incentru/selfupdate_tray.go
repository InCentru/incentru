// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/update"
)

// trayUpdatedCode is the exit code of a Client the app runs once it has also put a new build of
// the app in place: the app starts that build, which runs the Client again.
const trayUpdatedCode = 76

// Replaced in tests.
var (
	// trayGOOS is the system whose app build is fetched.
	trayGOOS = runtime.GOOS
	// resignBundle signs a macOS app bundle again after its app build was replaced.
	resignBundle = codesignAdHoc
	// bundleAdHoc says a macOS app bundle carries an ad hoc signature, which can be made again
	// here; a bundle signed by a developer is updated as a whole instead.
	bundleAdHoc = codesignIsAdHoc
	// trayVersion asks the app at tray for its version.
	trayVersion = askTrayVersion
	// renewTray asks the app that runs to make way for the build at tray.
	renewTray = startRenew
	// packageBin is the folder whose programs belong to the system's packages.
	packageBin = "/usr/bin"
)

// trayKeeper is who updates the app installed beside incentru.
type trayKeeper int

const (
	keeperNone    trayKeeper = iota // there is no app beside incentru
	keeperSelf                      // incentru replaces it
	keeperPackage                   // the package it came with
	keeperWhole                     // it is a macOS app signed by its developer, replaced as a whole
)

// installedTray is the app installed beside incentru and who updates it.
func installedTray(getenv func(string) string) (string, trayKeeper) {
	base, err := update.Base(getenv)
	if err != nil {
		return "", keeperNone
	}
	tray, ok := background.TrayBeside(base)
	if !ok {
		return "", keeperNone
	}
	if real, err := filepath.EvalSymlinks(tray); err == nil {
		tray = real
	}
	if dir := filepath.Dir(tray); dir == packageBin || !writableDir(dir) {
		return tray, keeperPackage
	}
	if bundle := appBundle(tray); bundle != "" && !bundleAdHoc(bundle) {
		return tray, keeperWhole
	}
	return tray, keeperSelf
}

// updateTray is replaceTray for a Client that the app runs. For any other Client it does nothing.
func updateTray(ctx context.Context, rel *latest, v, directory string, getenv func(string) string, log *slog.Logger) (bool, error) {
	if getenv(trayEnv) != "1" {
		return false, nil
	}
	return replaceTray(ctx, rel, v, directory, getenv, log)
}

// replaceTray puts the app's build of version v from rel in place of the app installed beside
// incentru, when that is incentru's to update. It reports whether it did. A release without app
// builds, or for another version, leaves the app as it is.
func replaceTray(ctx context.Context, rel *latest, v, directory string, getenv func(string) string, log *slog.Logger) (bool, error) {
	tray, keeper := installedTray(getenv)
	if keeper != keeperSelf {
		return false, nil
	}
	bundle := appBundle(tray)
	manifest, err := fetchSmall(ctx, rel.base+"/"+update.DesktopManifestFile)
	if err != nil {
		return false, nil // a release without app builds
	}
	sig, err := fetchSmall(ctx, rel.base+"/"+update.DesktopSignatureFile)
	if err != nil {
		return false, nil
	}
	m, err := update.VerifyDesktop(manifest, sig, updateKeys())
	if err != nil {
		return false, fmt.Errorf("the app's builds can't be trusted: %w", err)
	}
	if m.Version != v {
		// The latest release moved on while incentru was being staged: the next update takes both.
		return false, nil
	}
	entry, ok := m.Entry(trayGOOS, runtime.GOARCH)
	if !ok {
		return false, nil
	}
	store := update.Open(directory)
	tmp, err := downloadTray(ctx, store, rel.base, entry)
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp)
	if bundle == "" {
		if err := update.Swap(tray, tmp); err != nil {
			return false, fmt.Errorf("the app's new version cannot be put in place: %w", err)
		}
		if trayGOOS != "windows" {
			update.RemoveOld(tray) // a running program's file can go; Windows keeps it until the app stops
		}
		return true, nil
	}
	return true, swapInBundle(store, bundle, tray, tmp, log)
}

// askTrayVersion asks the app at tray for its version. It is "" for an app that does not say it, as
// those before the option '--version' do not.
func askTrayVersion(ctx context.Context, tray string) string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tray, "--version")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(out), "\n")
	if words := strings.Fields(line); len(words) > 1 && words[0] == "incentru" && update.Valid(words[1]) {
		return words[1]
	}
	return ""
}

// startRenew runs the build at tray to ask the app that runs, if one does, to make way for it.
func startRenew(tray string) error {
	cmd := exec.Command(tray, "--renew")
	// The app starts from the installed programs, not from the staged release that may run here.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, update.BaseEnv+"=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// bringTray brings the app installed beside incentru to version v, which incentru has, and says
// what came of it. Root leaves the app alone: it is the person's own, or a package's.
func bringTray(ctx context.Context, rel *latest, v, directory string, getenv func(string) string, stdout io.Writer) error {
	tray, keeper := installedTray(getenv)
	if keeper == keeperNone || forRoot() || rel.m == nil || rel.m.Version != v {
		return nil
	}
	if have := trayVersion(ctx, tray); have != "" && !update.Newer(v, have) {
		return nil
	}
	switch keeper {
	case keeperPackage:
		fmt.Fprintf(stdout, "The app in %s stays as it is: update the package it came with to bring it to %s too.\n", filepath.Dir(tray), v)
		return nil
	case keeperWhole:
		fmt.Fprintf(stdout, "%s stays as it is: get version %s from %s.\n", appBundle(tray), v, downloadPage)
		return nil
	}
	done, err := replaceTray(ctx, rel, v, directory, getenv, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil || !done {
		return err
	}
	if err := renewTray(tray); err != nil {
		fmt.Fprintf(stdout, "The app is now version %s too. If it is open, quit it and open it again (%v).\n", v, err)
		return nil
	}
	fmt.Fprintf(stdout, "The app is now version %s too. If it is open, it starts again.\n", v)
	return nil
}

// trayBehind says that the app that runs this Client is older than current, the version the Client
// runs. It returns the app's version and who updates it.
func (o *nodeOps) trayBehind(current string) (string, trayKeeper, bool) {
	if o.getenv(trayEnv) != "1" || enrolled(o.directory) {
		return "", keeperNone, false
	}
	d, ok := client.ReadDesktop(o.directory)
	if !ok || !update.Newer(current, d.Version) {
		return "", keeperNone, false
	}
	_, keeper := installedTray(o.getenv)
	return d.Version, keeper, keeper != keeperNone
}

// downloadTray downloads entry from base into the releases folder and checks it against the
// signed manifest. It returns the file's path.
func downloadTray(ctx context.Context, store *update.Store, base string, entry update.File) (string, error) {
	f, err := store.TempFile()
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	fail := func(err error) (string, error) {
		f.Close()
		os.Remove(tmp)
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+url.PathEscape(entry.Name), nil)
	if err != nil {
		return fail(err)
	}
	res, err := releaseClient.Do(req)
	if err != nil {
		return fail(fmt.Errorf("the app's new version cannot be downloaded: %w", err))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("%s answered %s", req.URL, res.Status))
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(res.Body, entry.Size+1))
	if err != nil {
		return fail(fmt.Errorf("the app's new version cannot be downloaded: %w", err))
	}
	if n != entry.Size || hex.EncodeToString(h.Sum(nil)) != entry.SHA256 {
		return fail(errors.New("the app's downloaded build does not match the signed manifest"))
	}
	if err := f.Chmod(0o755); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// appBundle is the macOS .app bundle whose program tray is, or "".
func appBundle(tray string) string {
	macos := filepath.Dir(tray)
	contents := filepath.Dir(macos)
	bundle := filepath.Dir(contents)
	if filepath.Base(macos) == "MacOS" && filepath.Base(contents) == "Contents" && strings.HasSuffix(bundle, ".app") {
		return bundle
	}
	return ""
}

// swapInBundle puts the build at staged in place of tray inside a macOS app bundle and signs the
// bundle again, so macOS still opens it. When that fails, the old build is put back.
func swapInBundle(store *update.Store, bundle, tray, staged string, log *slog.Logger) error {
	backup, err := copyAside(store, tray)
	if err != nil {
		return err
	}
	defer os.Remove(backup)
	put := func(from string) error {
		if err := update.Swap(tray, from); err != nil {
			return err
		}
		update.RemoveOld(tray) // nothing but signed code may stay in the bundle
		return nil
	}
	if err := put(staged); err != nil {
		return fmt.Errorf("the app's new version cannot be put in place: %w", err)
	}
	err = resignBundle(bundle)
	if err == nil {
		return nil
	}
	if back := put(backup); back != nil {
		log.Error("the app's old version cannot be put back", "problem", back)
	} else if again := resignBundle(bundle); again != nil {
		log.Error("the app cannot be signed again", "problem", again)
	}
	return fmt.Errorf("the app cannot be signed after its update: %w", err)
}

// copyAside copies path into the releases folder and returns the copy's path.
func copyAside(store *update.Store, path string) (string, error) {
	in, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := store.TempFile()
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(out.Name())
		return "", err
	}
	if err := out.Close(); err != nil {
		os.Remove(out.Name())
		return "", err
	}
	return out.Name(), nil
}

func codesignAdHoc(bundle string) error {
	if out, err := exec.Command("codesign", "--force", "--sign", "-", bundle).CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("codesign", "--verify", bundle).CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func codesignIsAdHoc(bundle string) bool {
	out, _ := exec.Command("codesign", "-dv", bundle).CombinedOutput() // it writes to stderr
	return strings.Contains(string(out), "Signature=adhoc")
}
