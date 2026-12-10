// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/desktop"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

// releaseURL is where the latest release's files are, as the install script has it.
const releaseURL = "https://github.com/InCentru/incentru/releases/latest/download"

// downloadPage is where the installers are.
const downloadPage = "incentru.com/download"

// installCommand installs or updates incentru on Linux and macOS.
const installCommand = "curl -fsSL https://get.incentru.com | sh"

// systemUnit is the system service's unit file, which `incentru service install` writes.
const systemUnit = "/etc/systemd/system/incentru.service"

// Replaced in tests.
var (
	updateKeys   = func() map[string]ed25519.PublicKey { return update.TrustedKeys }
	updateClient = &http.Client{Timeout: 20 * time.Second}
	// spawnHelper starts this program with args in a process of its own, which outlives the
	// Client that started it.
	spawnHelper = spawnIncentru
	// systemService says whether the system service is installed and running.
	systemService = func() (installed, active bool) {
		if runtime.GOOS != "linux" {
			return false, false
		}
		if _, err := os.Stat(systemUnit); err != nil {
			return false, false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return true, exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "incentru").Run() == nil
	}
)

// nodeContact says in plain words whether `incentru up` runs on dir, from its heartbeat.
func nodeContact(dir string, enrolled bool) (string, bool) {
	path := filepath.Join(dir, agent.HealthFile)
	info, err := os.Stat(path)
	if err != nil {
		if enrolled {
			return "Not running: the node has not reached InCentru Cloud yet", false
		}
		return "Not running (AI tools start incentru when they need it)", false
	}
	age := time.Since(info.ModTime())
	fresh := age <= healthWindow
	switch {
	case fresh && isStandaloneBeat(path):
		return "Running on its own", true
	case fresh:
		return "Connected to InCentru Cloud", true
	case enrolled:
		return fmt.Sprintf("Not connected: last heard from InCentru Cloud %s ago", age.Round(time.Second)), false
	}
	return fmt.Sprintf("Not running: last ran %s ago", age.Round(time.Second)), false
}

func (o *nodeOps) Machine(ctx context.Context) (client.MachineView, error) {
	ov, err := o.Overview(ctx)
	if err != nil {
		return client.MachineView{}, err
	}
	_, data, err := o.open()
	if err != nil {
		return client.MachineView{}, err
	}
	v := client.MachineView{
		Version: version.Version, Platform: runtime.GOOS + "/" + runtime.GOARCH, StateDir: o.directory,
		Enrolled: ov.Enrolled, AgentName: ov.AgentName, AgentID: ov.AgentID, OrgID: ov.OrgID,
		Update: updateSummary(o.directory, o.getenv), RevealKeepHours: local.RevealKeepHours(data.Settings),
		ClientHost: data.Settings.ClientHost,
		Notify:     !data.Settings.NotifyOff, NotifyAvailable: desktop.Available(),
	}
	if v.Enrolled {
		state, err := o.identity()
		if err != nil {
			return client.MachineView{}, err
		}
		v.ControlPlane = state.URL
		if _, until, err := state.Validity(); err == nil {
			v.CertificateUntil = &until
		}
		v.Admins = adminsSummary(o.directory)
	}
	v.Node, v.NodeRunning = nodeContact(o.directory, v.Enrolled)
	v.HistoryKeepDays, v.HistoryMaxMB = historyLimits(data.Settings.History)
	v.Background = background.Installed(userService(io.Discard))
	v.BackgroundProblem = o.backgroundProblem()
	v.SystemService, v.SystemServiceActive = systemService()
	v.ServiceCommand = "sudo incentru service install --setup-key '<setup key>'"
	if v.SystemService {
		v.ServiceCommand = "sudo incentru service uninstall"
	}
	return v, nil
}

// backgroundProblem says why the background Client cannot be switched from this Client, or "".
func (o *nodeOps) backgroundProblem() string {
	switch {
	case o.explicitDir:
		return "The background Client serves the default state directory; this Client serves " + o.directory + "."
	case os.Geteuid() == 0:
		return "This Client runs as root; the background Client runs as your own user."
	}
	return ""
}

func (o *nodeOps) CheckUpdate(ctx context.Context) (client.UpdateCheck, error) {
	rel, err := latestRelease(ctx, o.getenv)
	if err != nil {
		return client.UpdateCheck{}, err
	}
	m := rel.m
	c := client.UpdateCheck{Current: version.Version, Latest: m.Version, Newer: update.Newer(m.Version, version.Version)}
	switch {
	case !c.Newer:
		c.How = "This is the latest version."
	case enrolled(o.directory):
		c.How = "This node installs updates from its organisation by itself, as the organisation's update settings say."
	default:
		why := applyRefusal(o.directory, o.locksFile, o.getenv, m.Version)
		if _, ok := m.Entry(runtime.GOOS, runtime.GOARCH); why == "" && ok {
			c.CanApply = true
			c.How = "Update downloads the new version, checks that it's genuine and restarts InCentru. " +
				"Your systems and settings stay as they are."
			break
		}
		if runtime.GOOS == "windows" {
			c.How = "Install the new version with the setup from " + downloadPage + ". Your systems and settings stay as they are."
			break
		}
		c.How = "Install the new version the way you installed InCentru: from " + downloadPage +
			", with `brew upgrade incentru`, or with the command below."
		if why != "" && !strings.HasPrefix(why, "version ") {
			c.How = "InCentru can't update itself here: " + why + ". " + c.How
		}
		c.Command = installCommand
	}
	o.noteUpdate(c)
	return c, nil
}

func (o *nodeOps) ApplyUpdate(context.Context) (client.UpdateResult, error) {
	if !o.updating.TryLock() {
		return client.UpdateResult{}, client.Problemf(http.StatusConflict, "an update is already being installed")
	}
	defer o.updating.Unlock()
	// The download carries on when the page that asked for it closes.
	parent := o.base
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, stageTimeout)
	defer cancel()
	v, err := stageLatest(ctx, o.directory, o.locksFile, o.getenv, o.log)
	if err != nil {
		return client.UpdateResult{}, err
	}
	if v == "" {
		return client.UpdateResult{Version: version.Version}, nil
	}
	if runtime.GOOS == "windows" {
		if err := swapInstalled(o.directory, v, o.getenv); err != nil {
			return client.UpdateResult{}, err
		}
	}
	r := client.UpdateResult{Version: v, Note: "Restart your AI tool to use the new version."}
	if o.restart != nil {
		// Restart once this answer has reached the page.
		time.AfterFunc(500*time.Millisecond, o.restart)
		r.Restarting = true
	} else {
		r.Note = "InCentru uses the new version the next time it starts. " + r.Note
	}
	return r, nil
}

// fetchSmall gets a file of at most 1 MiB.
func fetchSmall(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := updateClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", url, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 1<<20))
}

func (o *nodeOps) SetHistory(ctx context.Context, keepDays *int, maxMB *int64) (client.MachineView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.MachineView{}, err
	}
	h, err := changeHistory(data.Settings.History, keepDays, maxMB)
	if err != nil {
		return client.MachineView{}, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	data.Settings.History = &h
	if err := store.Save(data); err != nil {
		return client.MachineView{}, err
	}
	return o.Machine(ctx)
}

// changeHistory is the run history settings with the limits given changed, checked.
func changeHistory(old *local.History, keepDays *int, maxMB *int64) (local.History, error) {
	switch {
	case keepDays == nil && maxMB == nil:
		return local.History{}, errors.New("give the days to keep or the most megabytes")
	case keepDays != nil && *keepDays < 0:
		return local.History{}, errors.New("the days to keep must be 0 or more")
	case maxMB != nil && *maxMB < 1:
		return local.History{}, errors.New("the most megabytes must be 1 or more")
	}
	h := local.History{}
	if old != nil {
		h = *old
	}
	if keepDays != nil {
		h.KeepDays = keepDays
	}
	if maxMB != nil {
		h.MaxMB = maxMB
	}
	return h, nil
}

// SetClientHost saves the other address the Client listens on, for its next start.
func (o *nodeOps) SetClientHost(ctx context.Context, host string) error {
	store, data, err := o.open()
	if err != nil {
		return err
	}
	data.Settings.ClientHost = host
	return store.Save(data)
}

// SetNotify saves whether a desktop notification tells the owner that a change waits.
func (o *nodeOps) SetNotify(ctx context.Context, on bool) error {
	store, data, err := o.open()
	if err != nil {
		return err
	}
	data.Settings.NotifyOff = !on
	return store.Save(data)
}

func (o *nodeOps) SetBackground(ctx context.Context, on bool) (client.BackgroundResult, error) {
	if p := o.backgroundProblem(); p != "" {
		return client.BackgroundResult{}, client.Problemf(http.StatusConflict, "%s", p)
	}
	if err := saveBackgroundOff(o.directory, !on); err != nil {
		return client.BackgroundResult{}, err
	}
	sys := userService(io.Discard)
	installed := background.Installed(sys)
	switch {
	case on && installed:
		return client.BackgroundResult{Background: true, Message: "The Client runs in the background already."}, nil
	case on:
		// The helper stops this Client and starts the service manager's in its place, on the same
		// port, so the page carries on.
		if err := spawnHelper(o.directory, "client", "--install", "--no-browser"); err != nil {
			return client.BackgroundResult{}, err
		}
		return client.BackgroundResult{Background: true, Closing: true,
			Message: "The Client now runs in the background, at every sign-in. This page reconnects in a few seconds."}, nil
	case !installed:
		return client.BackgroundResult{Message: "The Client does not run in the background."}, nil
	case o.inBackground:
		// Removing the service stops this Client, so a helper does it once this answer is sent.
		if err := spawnHelper(o.directory, "client", "--uninstall"); err != nil {
			return client.BackgroundResult{}, err
		}
		return client.BackgroundResult{Closing: true,
			Message: "The Client no longer runs in the background, and this page closes. Run incentru to open it again."}, nil
	}
	if err := background.Uninstall(sys); err != nil && !errors.Is(err, background.ErrUnsupported) {
		return client.BackgroundResult{}, err
	}
	return client.BackgroundResult{Message: "The Client no longer runs in the background; it stops when you close it."}, nil
}
