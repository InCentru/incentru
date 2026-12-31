// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/named"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/service"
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
		return nil, causedBy(ctx, http.StatusBadGateway, i18n.Tc(ctx, "The latest release can't be read."), err)
	}
	sig, err := fetchSmall(ctx, base+"/"+update.SignatureFile)
	if err != nil {
		return nil, causedBy(ctx, http.StatusBadGateway, i18n.Tc(ctx, "The latest release can't be read."), err)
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

// stageRelease downloads the latest release, checks it against its signed manifest and stages it
// in the state directory, where the installed build runs it from its next start. It returns the
// version staged, or "" when this build, or the staged release that runs in its place, is the
// latest. It also returns the latest release.
func stageRelease(ctx context.Context, directory, locksFile string, getenv func(string) string, log *slog.Logger) (string, *latest, error) {
	ctx, job := doing.Start(ctx, directory, doing.Work{Kind: doing.Update})
	defer job.End()

	rel, err := latestRelease(ctx, getenv)
	if err != nil {
		return "", nil, err
	}
	v, err := stageVersion(ctx, rel, directory, locksFile, getenv, log)
	if err != nil {
		return "", nil, err
	}
	return v, rel, nil
}

func stageVersion(ctx context.Context, rel *latest, directory, locksFile string, getenv func(string) string, log *slog.Logger) (string, error) {
	v := rel.m.Version
	if !update.Newer(v, cmp.Or(stagedVersion(locksFile, directory, getenv), version.Version)) {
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
	run := updateRunVersion
	if run == nil && asOwner != nil {
		run = runApart
	}
	u := &update.Updater{Store: update.Open(directory), Keys: updateKeys(), Version: version.Version,
		Locks: l, RunVersion: run, Log: log}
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

// runApart runs a downloaded build's `version` command with nothing of root's: no environment and no
// folder. This process gave up root for the user who owns the state directory, so the build runs as
// that user, who could put another one in its place.
func runApart(ctx context.Context, path string) (string, error) {
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.Dir, cmd.Env = "/", []string{}
	out, err := cmd.Output()
	return string(out), err
}

// runStaged runs a staged release in place of this process. On a machine that is not enrolled
// that is the release the Client or `incentru update` staged, as `incentru up` does on a node.
// On a node, or for root beside a service, it is only the release the service updated to, once that
// release started and was confirmed, so AI tools and these commands get the same masking and
// connectors as the service. It returns when there is none to run.
func runStaged(locksFile, directory string, getenv func(string) string, log *slog.Logger) {
	if enrolled(directory) || othersFolder(directory) {
		runConfirmed(locksFile, directory, getenv, log)
		return
	}
	launchStaged(locksFile, directory, update.StandaloneEnabled(getenv), getenv, log)
}

// sayStaged says which release the commands run when it is not this build. It goes beside the
// answer of `incentru version`, whose one line on stdout programs read.
func sayStaged(stderr io.Writer, getenv func(string) string) {
	if v := stagedVersion("", stateDir("", getenv), getenv); v != "" {
		fmt.Fprintf(stderr, "incentru updated itself: the app, AI tools and commands run %s.\n", v)
	}
}

// stagedVersion is the version of the staged release that runs in place of this build on
// directory, or "" when this build runs itself.
func stagedVersion(locksFile, directory string, getenv func(string) string) string {
	l, err := mergedLocks(locksFile, directory, getenv)
	if err != nil {
		return ""
	}
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	path := update.Chosen(update.Launch{StateDir: directory, Self: self, Version: version.Version,
		Pin: l.PinnedVersion, Enabled: update.StandaloneEnabled(getenv)})
	if path == "" {
		return ""
	}
	return filepath.Base(filepath.Dir(path))
}

// rootReleases is where root keeps its own copy of the release a service runs. The service's
// state directory belongs to the service's user, who can write the release there and the manifest
// beside it. Replaced in tests.
var rootReleases = map[string]string{"linux": "/var/cache/incentru", "darwin": "/var/root/Library/Caches/incentru"}[runtime.GOOS]

// rootsCopy returns root's copy of the release v staged in another user's directory, made once the
// release's signature checks out.
func rootsCopy(directory, v string) (string, error) {
	if err := os.MkdirAll(rootReleases, 0o700); err != nil {
		return "", err
	}
	if othersFolder(rootReleases) {
		return "", fmt.Errorf("%s belongs to another user", rootReleases)
	}
	return update.Open(directory).CopyVerified(v, rootReleases, updateKeys())
}

// runConfirmed runs the release the service on directory started and confirmed. It only reads the
// update state: a release that is still being tried stays with the service that tries it.
func runConfirmed(locksFile, directory string, getenv func(string) string, log *slog.Logger) {
	l, err := mergedLocks(locksFile, directory, getenv)
	if err != nil {
		return // the command reports it
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	enabled := update.StandaloneEnabled(getenv)
	if enrolled(directory) {
		enabled = update.Enabled(getenv)
	}
	path := update.Chosen(update.Launch{StateDir: directory, Self: self, Version: version.Version,
		Pin: l.PinnedVersion, Enabled: enabled})
	if path == "" {
		return
	}
	v := filepath.Base(filepath.Dir(path))
	if othersFolder(directory) {
		path, err = rootsCopy(directory, v)
	}
	if err == nil {
		err = update.Exec(path, os.Args, update.ExecEnv(os.Environ(), self))
	}
	log.Warn("the release the service runs cannot start here; running the installed build", "version", v, "problem", err)
}

// confirmStandalone marks the running build good on a machine that is not enrolled, once it has
// started properly, so it is not rolled back.
//
// A command that root types beside a service says nothing about a release: only the service, which
// goes back to the release before when a new one does not start, may confirm it.
func confirmStandalone(directory string, log *slog.Logger) {
	if asOwner != nil || othersFolder(directory) || enrolled(directory) {
		return
	}
	if err := update.Open(directory).ConfirmRunning(version.Version, time.Now()); err != nil && log != nil {
		log.Warn("the update state cannot be saved", "problem", err)
	}
}

func updateUsage() string {
	return `Usage: incentru update [--check] [--state-dir DIR] [--locks-file FILE]

Installs the latest signed release for your user, in the state directory: the Client, AI tools
and these commands run it from their next start. The installed program stays as it is; the
install script, brew upgrade or a new package still replace it. The app beside it is updated too,
and starts again when it is open, unless a package installed it. With --check, it only says whether
a newer release is out.

On a Linux or macOS server, '` + asAdmin("incentru update") + `' updates the service and starts it again.
`
}

func runUpdate(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("update", stderr)
	l.flags.Usage = func() { fmt.Fprint(stderr, updateUsage()); l.flags.PrintDefaults() }
	check := l.flags.Bool("check", false, "only say whether a newer release is out")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "update takes no arguments")
	}
	locksFile := l.locksFile
	directory := machineDir(*l.dir, getenv)
	if _, err := update.Open(directory).Load(); errors.Is(err, fs.ErrPermission) {
		return complain(stderr, 1, "%s belongs to another user, such as the incentru service's: run '%s'", directory, asAdmin("incentru update"))
	}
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
	if _, serves := installedServerDir(); !serves && isAdmin() && getenv("SUDO_USER") != "" && *l.dir == "" &&
		!hasState(directory) && !service.Runs(serviceSystem(io.Discard)) {
		return complain(stderr, 2, "no incentru service runs on this machine. To update your own incentru, run 'incentru update' without sudo")
	}
	if inContainer(getenv) {
		return complain(stderr, 2, "incentru runs in a container: get the newest image and start the container again. Your systems and settings stay as they are")
	}
	v, rel, err := stageRelease(ctx, directory, *locksFile, getenv, slog.New(slog.NewTextHandler(io.Discard, nil)))
	handOver(directory)
	if err != nil {
		fmt.Fprintln(stderr, "incentru update:", problemMessage(err))
		var p *client.Problem
		if errors.As(err, &p) && p.Status == http.StatusConflict && !enrolled(directory) {
			fmt.Fprintln(stderr, "Install it the way you installed incentru, such as with:", installCommand)
		}
		return 1
	}
	app := func(v string) int {
		if err := bringTray(ctx, rel, v, directory, getenv, stdout); err != nil {
			return complain(stderr, 1, "the app keeps its version: %v", err)
		}
		return 0
	}
	if v == "" {
		v = cmp.Or(stagedVersion(*locksFile, directory, getenv), version.Version)
		fmt.Fprintf(stdout, "incentru %s is the latest release.\n", v)
		if applyRefusal(directory, *locksFile, getenv, v) != "" {
			return 0
		}
		return app(v)
	}
	if restarted, err := restartService(directory, stderr); err != nil {
		return complain(stderr, 1, "incentru %s is in place, but the service did not start again: %v", v, err)
	} else if restarted {
		fmt.Fprintf(stdout, "incentru %s is in place, and the service started again to run it.\n  %s\n", v, asAdmin("incentru server status"))
		return 0
	}
	fmt.Fprintf(stdout, "incentru %s is staged in %s. The Client and AI tools use it from their next start;\n"+
		"a Client that runs now, in the background too, keeps the version it started with until it restarts.\n",
		v, update.Open(directory).Dir)
	return app(v)
}

// hasState reports whether incentru keeps systems or an identity in directory.
func hasState(directory string) bool {
	_, err := os.Stat(filepath.Join(directory, local.DataFile))
	return err == nil || enrolled(directory)
}

// restartAction is what `update` may ask root's process to do.
const restartAction = "restart"

// restartService starts the service that works in directory again, so that it runs the release
// just staged. It reports false when no such service runs on this machine. It takes root, so a
// command that gave up root asks the process that kept it.
func restartService(directory string, stderr io.Writer) (bool, error) {
	if asOwner != nil {
		return named.Ask(restartAction)
	}
	if !isAdmin() {
		return false, nil
	}
	sys := serviceSystem(stderr)
	st, err := service.Status(sys)
	if err != nil || filepath.Clean(st.StateDir) != filepath.Clean(directory) || !service.Runs(sys) {
		return false, nil
	}
	return true, service.Restart(sys)
}

// problemMessage is err's message without the HTTP status a Problem carries.
func problemMessage(err error) string {
	var p *client.Problem
	if errors.As(err, &p) {
		return p.Message
	}
	return err.Error()
}
