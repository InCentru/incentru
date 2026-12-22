// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/client"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

// stageTimeout bounds downloading and checking a release.
const stageTimeout = 10 * time.Minute

// Replaced in tests.
var (
	// releaseClient downloads release builds; the caller's context bounds the download.
	releaseClient = &http.Client{}
	// updateRunVersion runs a downloaded build's `version` command; nil runs it.
	updateRunVersion func(ctx context.Context, path string) (string, error)
)

// latest is the latest release, its signature checked.
type latest struct {
	manifest, sig []byte
	m             *update.Manifest
	base          string // where the release's files are
}

// latestRelease reads and verifies the latest release's manifest.
func latestRelease(ctx context.Context, getenv func(string) string) (*latest, error) {
	base := strings.TrimRight(getenv("INCENTRU_DOWNLOAD_URL"), "/")
	if base == "" {
		base = releaseURL
	}
	manifest, err := fetchSmall(ctx, base+"/"+update.ManifestFile)
	if err != nil {
		return nil, client.Problemf(http.StatusBadGateway, "The latest release can't be read: %v", err)
	}
	sig, err := fetchSmall(ctx, base+"/"+update.SignatureFile)
	if err != nil {
		return nil, client.Problemf(http.StatusBadGateway, "The latest release can't be read: %v", err)
	}
	m, err := update.Verify(manifest, sig, updateKeys())
	if err != nil {
		return nil, client.Problemf(http.StatusBadGateway, "The latest release can't be trusted: %v", err)
	}
	return &latest{manifest: manifest, sig: sig, m: m, base: base}, nil
}

// applyRefusal says why this machine cannot install version v itself, or "". The approve_updates
// lock does not refuse: it stops automatic updates, and a person who asks for this update
// approves it.
func applyRefusal(directory, locksFile string, getenv func(string) string, v string) string {
	switch {
	case enrolled(directory):
		return "this node installs updates from its organisation, as the organisation's update settings say"
	}
	if why := platformRefusal(runtime.GOOS, getenv); why != "" {
		return why
	}
	l, err := mergedLocks(locksFile, directory, getenv)
	if err != nil {
		return err.Error()
	}
	if l.PinnedVersion != "" && l.PinnedVersion != v {
		return fmt.Sprintf("the pinned_version lock keeps this machine on version %s", l.PinnedVersion)
	}
	if st, err := update.Open(directory).Load(); err != nil {
		return err.Error()
	} else if slices.Contains(st.Bad, v) {
		return fmt.Sprintf("version %s failed on this machine and was rolled back", v)
	}
	return ""
}

// trayEnv is set by the Windows tray for the Client it runs, which it starts again when the
// Client exits with trayRestart.
const (
	trayEnv     = "INCENTRU_TRAY"
	trayRestart = 75
)

// platformRefusal says why incentru cannot install an update itself on goos, or "".
func platformRefusal(goos string, getenv func(string) string) string {
	if update.TurnedOff(getenv) {
		return "self-update is off on this computer (INCENTRU_SELF_UPDATE is false)"
	}
	switch goos {
	case "linux", "darwin":
		return ""
	case "windows":
		if getenv(trayEnv) != "1" {
			return "InCentru updates itself when it runs from its icon in the taskbar"
		}
		base, err := update.Base(getenv)
		if err != nil {
			return err.Error()
		}
		if !writableDir(filepath.Dir(base)) {
			return "InCentru's folder cannot be changed by your user"
		}
		return ""
	}
	return "incentru installs updates itself on Linux, macOS and Windows only"
}

// writableDir reports whether this user can create files in dir.
func writableDir(dir string) bool {
	f, err := os.CreateTemp(dir, ".write-check-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

// swapInstalled puts the staged build of version v in place of the installed program, where the
// installed program is replaced rather than a staged build run (Windows).
func swapInstalled(directory, v string, getenv func(string) string) error {
	base, err := update.Base(getenv)
	if err != nil {
		return err
	}
	if err := update.Swap(base, update.Open(directory).Binary(v)); err != nil {
		return fmt.Errorf("the new version cannot be put in place: %w", err)
	}
	return nil
}

// stageLatest downloads the latest release, checks it against its signed manifest and stages it
// in the state directory, where the installed build runs it from its next start. It returns the
// version staged, or "" when the running build is the latest.
func stageLatest(ctx context.Context, directory, locksFile string, getenv func(string) string, log *slog.Logger) (string, error) {
	v, _, err := stageRelease(ctx, directory, locksFile, getenv, log)
	return v, err
}

// stageRelease is stageLatest that also returns the release it staged, or nil.
func stageRelease(ctx context.Context, directory, locksFile string, getenv func(string) string, log *slog.Logger) (string, *latest, error) {
	rel, err := latestRelease(ctx, getenv)
	if err != nil {
		return "", nil, err
	}
	v, err := stageVersion(ctx, rel, directory, locksFile, getenv, log)
	if err != nil || v == "" {
		return "", nil, err
	}
	return v, rel, nil
}

func stageVersion(ctx context.Context, rel *latest, directory, locksFile string, getenv func(string) string, log *slog.Logger) (string, error) {
	v := rel.m.Version
	if !update.Newer(v, version.Version) {
		return "", nil
	}
	if why := applyRefusal(directory, locksFile, getenv, v); why != "" {
		return "", client.Problemf(http.StatusConflict, "%s", why)
	}
	entry, ok := rel.m.Entry(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return "", client.Problemf(http.StatusConflict, "Version %s has no build for %s/%s.", v, runtime.GOOS, runtime.GOARCH)
	}
	l, _ := mergedLocks(locksFile, directory, getenv) // applyRefusal read them
	l.ApproveUpdates = false
	u := &update.Updater{Store: update.Open(directory), Keys: updateKeys(), Version: version.Version,
		Locks: l, RunVersion: updateRunVersion, Log: log}
	fetch := func(ctx context.Context, _ *agentv2.FetchReleaseRequest) (io.ReadCloser, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.base+"/"+url.PathEscape(entry.Name), nil)
		if err != nil {
			return nil, err
		}
		res, err := releaseClient.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return nil, fmt.Errorf("%s answered %s", req.URL, res.Status)
		}
		return res.Body, nil
	}
	out := u.Offer(ctx, &agentv2.UpdateOffer{Version: v, Manifest: rel.manifest, Signature: rel.sig}, fetch)
	switch {
	case out.Restart:
		return v, nil
	case out.Refused != nil:
		return "", client.Problemf(http.StatusConflict, "The %s rule refuses the update to %s.", out.Refused.Lock, v)
	case out.Report != nil:
		return "", client.Problemf(http.StatusBadGateway, "%s", out.Report.GetMessage())
	}
	return "", client.Problemf(http.StatusConflict, "Version %s can't be installed now.", v)
}

// runStaged runs a staged release in place of this process. On a machine that is not enrolled
// that is the release the Client or `incentru update` staged, as `incentru up` does on a node.
// On a node it is only the release `incentru up` updated to, once that release started and was
// confirmed, so AI tools and these commands get the same masking and connectors as the node. It
// returns when there is none to run.
func runStaged(locksFile, directory string, getenv func(string) string, log *slog.Logger) {
	if enrolled(directory) {
		runConfirmed(locksFile, directory, getenv, log)
		return
	}
	launchStaged(locksFile, directory, update.StandaloneEnabled(getenv), getenv, log)
}

// runConfirmed runs the release `incentru up` confirmed on this node. It only reads the update
// state: a release that is still being tried stays with the `incentru up` that tries it.
func runConfirmed(locksFile, directory string, getenv func(string) string, log *slog.Logger) {
	l, err := mergedLocks(locksFile, directory, getenv)
	if err != nil {
		return // the command reports it
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	path := update.Chosen(update.Launch{StateDir: directory, Self: self, Version: version.Version,
		Pin: l.PinnedVersion, Enabled: update.Enabled(getenv)})
	if path == "" {
		return
	}
	err = update.Exec(path, os.Args, update.ExecEnv(os.Environ(), self))
	log.Warn("the release this node runs cannot start; running the installed build",
		"version", filepath.Base(filepath.Dir(path)), "problem", err)
}

// confirmStandalone marks the running build good on a machine that is not enrolled, once it has
// started properly, so it is not rolled back.
func confirmStandalone(directory string, log *slog.Logger) {
	if enrolled(directory) {
		return
	}
	if err := update.Open(directory).ConfirmRunning(version.Version, time.Now()); err != nil && log != nil {
		log.Warn("the update state cannot be saved", "problem", err)
	}
}

const updateUsage = `Usage: incentru update [--check] [--state-dir DIR] [--locks-file FILE]

Installs the latest signed release for your user, in the state directory: the Client, AI tools
and these commands run it from their next start. The installed program stays as it is; the
install script, brew upgrade or a new package still replace it. With --check, it only says
whether a newer release is out.
`

func runUpdate(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("update", stderr)
	l.flags.Usage = func() { fmt.Fprint(stderr, updateUsage); l.flags.PrintDefaults() }
	check := l.flags.Bool("check", false, "only say whether a newer release is out")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "update takes no arguments")
	}
	dir, locksFile := l.dir, l.locksFile
	directory := stateDir(*dir, getenv)
	ctx, cancel := context.WithTimeout(context.Background(), stageTimeout)
	defer cancel()
	if *check {
		ops := &nodeOps{directory: directory, locksFile: *locksFile, getenv: getenv}
		c, err := ops.CheckUpdate(ctx)
		if err != nil {
			fmt.Fprintln(stderr, "incentru update:", problemMessage(err))
			return 1
		}
		fmt.Fprintf(stdout, "Running %s; the latest release is %s.\n%s\n", c.Current, c.Latest, c.How)
		if c.Command != "" {
			fmt.Fprintln(stdout, c.Command)
		}
		return 0
	}
	v, err := stageLatest(ctx, directory, *locksFile, getenv, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		fmt.Fprintln(stderr, "incentru update:", problemMessage(err))
		var p *client.Problem
		if errors.As(err, &p) && p.Status == http.StatusConflict && !enrolled(directory) {
			fmt.Fprintln(stderr, "Install it the way you installed incentru, such as with:", installCommand)
		}
		return 1
	}
	if v == "" {
		fmt.Fprintf(stdout, "incentru %s is the latest release.\n", version.Version)
		return 0
	}
	fmt.Fprintf(stdout, "incentru %s is staged in %s. The Client and AI tools use it from their next start;\n"+
		"a Client that runs now, in the background too, keeps the version it started with until it restarts.\n",
		v, update.Open(directory).Dir)
	return 0
}

// problemMessage is err's message without the HTTP status a Problem carries.
func problemMessage(err error) string {
	var p *client.Problem
	if errors.As(err, &p) {
		return p.Message
	}
	return err.Error()
}
