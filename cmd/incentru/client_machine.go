// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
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

	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"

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

// systemUnit is the system service's unit file, which `incentru server install` writes.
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
func nodeContact(lang, dir string, enrolled bool) (string, bool) {
	path := filepath.Join(dir, agent.HealthFile)
	info, err := os.Stat(path)
	if err != nil {
		if enrolled {
			return i18n.T(lang, "Not running: incentru has not reached InCentru Cloud yet."), false
		}
		return i18n.T(lang, "Not running. Your AI tools start incentru when they need it."), false
	}
	age := time.Since(info.ModTime())
	fresh := age <= healthWindow
	switch {
	case fresh && isStandaloneBeat(path):
		return i18n.T(lang, "Running on its own."), true
	case fresh:
		return i18n.T(lang, "Connected to InCentru Cloud."), true
	case enrolled:
		return i18n.T(lang, "Not connected: last heard from InCentru Cloud %s ago.", age.Round(time.Second)), false
	}
	return i18n.T(lang, "Not running: last ran %s ago.", age.Round(time.Second)), false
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
		Update: updateSummary(i18n.From(ctx), o.directory, o.getenv), RevealKeepHours: local.RevealKeepHours(data.Settings),
		ClientHost: data.Settings.ClientHost, UpdateCheck: !data.Settings.UpdateCheckOff,
		Notify: data.Settings.Reaching().Here.Urgent, NotifyAvailable: desktop.Available() || o.desktop(),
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
		v.Admins = adminsSummary(i18n.From(ctx), o.directory)
	}
	v.Node, v.NodeRunning = nodeContact(i18n.From(ctx), o.directory, v.Enrolled)
	v.HistoryKeepDays, v.HistoryMaxMB = historyLimits(data.Settings.History)
	v.Background = background.Installed(userService(io.Discard))
	v.BackgroundProblem = o.backgroundProblem(i18n.From(ctx))
	v.Desktop = o.desktop()
	v.SystemService, v.SystemServiceActive = systemService()
	v.ServiceCommand = asAdmin("incentru server install --setup-key '<setup key>'")
	if v.SystemService {
		v.ServiceCommand = asAdmin("incentru server uninstall")
	}
	return v, nil
}

// desktop says the incentru app runs this Client.
func (o *nodeOps) desktop() bool {
	return o.getenv("INCENTRU_TRAY") == "1" && client.HasDesktop(o.directory)
}

// backgroundProblem says why the background Client cannot be switched from this Client, or "".
func (o *nodeOps) backgroundProblem(lang string) string {
	switch {
	case o.explicitDir:
		return i18n.T(lang, "The background Client serves the default folder; this Client serves %s.", o.directory)
	case forRoot():
		return i18n.T(lang, "This Client runs as the administrator; the background Client runs as your own user.")
	}
	return ""
}

func (o *nodeOps) SetUpdateCheck(ctx context.Context, on bool) (client.MachineView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.MachineView{}, err
	}
	if data.Settings.UpdateCheckOff == on {
		data.Settings.UpdateCheckOff = !on
		if err := store.Save(data); err != nil {
			return client.MachineView{}, err
		}
		if on { // Health has nothing to show until the checks run again
			o.mu.Lock()
			o.health.checked = time.Time{}
			o.mu.Unlock()
		}
	}
	return o.Machine(ctx)
}

func (o *nodeOps) CheckUpdate(ctx context.Context) (client.UpdateCheck, error) {
	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.Check})
	defer job.End()

	rel, err := latestRelease(ctx, o.getenv)
	if err != nil {
		return client.UpdateCheck{}, err
	}
	m := rel.m
	current := cmp.Or(stagedVersion(o.locksFile, o.directory, o.getenv), version.Version)
	c := client.UpdateCheck{Current: current, Latest: m.Version, Newer: update.Newer(m.Version, current)}
	window, keeper, behind := o.trayBehind(current)
	switch {
	case !c.Newer && behind && m.Version == current && applyRefusal(o.directory, o.locksFile, o.getenv, current) == "":
		// The Client is the latest and the app that shows it is not.
		c.Current, c.Newer, c.WindowOnly, c.CanApply = window, true, true, keeper == keeperSelf
		switch keeper {
		case keeperSelf:
			c.How = i18n.Tc(ctx, "InCentru's window is still version %s. Update brings it to the version of the rest and restarts InCentru.", window)
		case keeperPackage:
			c.How = i18n.Tc(ctx, "InCentru's window is still version %s. It came with a package: get the new package from %s.", window, downloadPage)
		default:
			c.How = i18n.Tc(ctx, "InCentru's window is still version %s. Get the new version from %s.", window, downloadPage)
		}
	case !c.Newer:
		c.How = i18n.Tc(ctx, "This is the latest version.")
	case enrolled(o.directory):
		c.How = i18n.Tc(ctx, "Your organisation installs updates here by itself, as its update settings say.")
	case inContainer(o.getenv):
		c.How = i18n.Tc(ctx, "This incentru runs in a container: get the newest image where you set the container up, and start it again. Your systems and settings stay as they are.")
	default:
		why := applyRefusal(o.directory, o.locksFile, o.getenv, m.Version)
		if _, ok := m.Entry(runtime.GOOS, runtime.GOARCH); why == "" && ok {
			c.CanApply = true
			c.How = i18n.Tc(ctx, "Update downloads the new version, checks that it's genuine and restarts InCentru. Your systems and settings stay as they are.")
			break
		}
		if runtime.GOOS == "windows" {
			c.How = i18n.Tc(ctx, "Install the new version with the setup from %s. Your systems and settings stay as they are.", downloadPage)
			break
		}
		c.How = i18n.Tc(ctx, "Install the new version the way you installed InCentru: from %s, with `brew upgrade incentru`, or with the command below.", downloadPage)
		if why != "" && !strings.HasPrefix(why, "version ") {
			c.How = i18n.Tc(ctx, "InCentru can't update itself here: %s.", why) + " " + c.How
		}
		c.Command = installCommand
	}
	o.noteUpdate(c)
	return c, nil
}

func (o *nodeOps) ApplyUpdate(reqCtx context.Context) (client.UpdateResult, error) {
	if !o.updating.TryLock() {
		return client.UpdateResult{}, client.Problemf(http.StatusConflict, "An update is already being installed.")
	}
	defer o.updating.Unlock()
	// The download carries on when the page that asked for it closes.
	parent := o.base
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, stageTimeout)
	defer cancel()
	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.Update})
	defer job.End()
	v, rel, err := stageRelease(ctx, o.directory, o.locksFile, o.getenv, o.log)
	if err != nil {
		return client.UpdateResult{}, err
	}
	if v == "" {
		return o.applyToTray(ctx, rel)
	}
	if runtime.GOOS == "windows" {
		if err := swapInstalled(o.directory, v, o.getenv); err != nil {
			return client.UpdateResult{}, err
		}
	}
	// The app that runs this Client moves to the same version; incentru's update stands when it
	// cannot.
	if done, err := updateTray(ctx, rel, v, o.directory, o.getenv, o.log); err != nil {
		o.log.Warn("the app keeps its version", "problem", err)
	} else if done && o.trayUpdated != nil {
		o.trayUpdated.Store(true)
	}
	r := client.UpdateResult{Version: v, Note: i18n.Tc(reqCtx, "Restart your AI tool to use the new version.")}
	if o.restart != nil {
		// Restart once this answer has reached the page.
		time.AfterFunc(500*time.Millisecond, o.restart)
		r.Restarting = true
	} else {
		r.Note = i18n.Tc(reqCtx, "InCentru uses the new version the next time it starts.") + " " + r.Note
	}
	return r, nil
}

// applyToTray brings the app that runs this Client to the Client's version, when that is the latest
// release and the app is older.
func (o *nodeOps) applyToTray(ctx context.Context, rel *latest) (client.UpdateResult, error) {
	current := cmp.Or(stagedVersion(o.locksFile, o.directory, o.getenv), version.Version)
	r := client.UpdateResult{Version: current}
	if _, _, behind := o.trayBehind(current); !behind || rel.m.Version != current ||
		applyRefusal(o.directory, o.locksFile, o.getenv, current) != "" {
		return r, nil
	}
	done, err := updateTray(ctx, rel, current, o.directory, o.getenv, o.log)
	if err != nil {
		return client.UpdateResult{}, client.Problemf(http.StatusBadGateway, "InCentru's window keeps its version: %v", err)
	}
	if !done {
		return client.UpdateResult{}, client.Problemf(http.StatusConflict, "This release has no window for this computer.")
	}
	if o.trayUpdated != nil && o.restart != nil {
		o.trayUpdated.Store(true)
		time.AfterFunc(500*time.Millisecond, o.restart)
		r.Restarting = true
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

// Language is the language chosen in the Client's Settings, or "".
func (o *nodeOps) Language(ctx context.Context) string {
	_, data, err := o.open()
	if err != nil {
		return ""
	}
	return data.Settings.Language
}

// SetLanguage saves the language the Client speaks; "" follows the computer.
func (o *nodeOps) SetLanguage(ctx context.Context, lang string) error {
	store, data, err := o.open()
	if err != nil {
		return err
	}
	data.Settings.Language = lang
	return store.Save(data)
}

// lang is the language for text the Client shows outside a page, such as a desktop
// notification: the one chosen in Settings, else the computer's.
func (o *nodeOps) lang() string {
	if l := o.Language(context.Background()); l != "" {
		return l
	}
	return i18n.System()
}

func (o *nodeOps) SetBackground(ctx context.Context, on bool) (client.BackgroundResult, error) {
	if p := o.backgroundProblem(i18n.From(ctx)); p != "" {
		return client.BackgroundResult{}, &client.Problem{Status: http.StatusConflict, Message: p}
	}
	if err := saveBackgroundOff(o.directory, !on); err != nil {
		return client.BackgroundResult{}, err
	}
	sys := userService(io.Discard)
	installed := background.Installed(sys)
	// Run by the incentru app, the switch only adds or removes the app's start at sign-in: the
	// app keeps running this Client either way.
	if o.desktop() {
		if on {
			binary, err := update.Base(o.getenv)
			if err == nil {
				_, err = background.Install(sys, binary)
			}
			if err != nil {
				return client.BackgroundResult{}, err
			}
			return client.BackgroundResult{Background: true, Message: i18n.Tc(ctx, "incentru now opens in the background when you sign in.")}, nil
		}
		if err := background.Uninstall(sys); err != nil && !errors.Is(err, background.ErrUnsupported) {
			return client.BackgroundResult{}, err
		}
		return client.BackgroundResult{Message: i18n.Tc(ctx, "incentru no longer opens when you sign in. Open it yourself when you need it.")}, nil
	}
	switch {
	case on && installed:
		return client.BackgroundResult{Background: true, Message: i18n.Tc(ctx, "The Client runs in the background already.")}, nil
	case on:
		// The helper stops this Client and starts the service manager's in its place, on the same
		// port, so the page carries on.
		if err := spawnHelper(o.directory, "client", "--install", "--no-browser"); err != nil {
			return client.BackgroundResult{}, err
		}
		return client.BackgroundResult{Background: true, Closing: true,
			Message: i18n.Tc(ctx, "The Client now runs in the background, at every sign-in. This page reconnects in a few seconds.")}, nil
	case !installed:
		return client.BackgroundResult{Message: i18n.Tc(ctx, "The Client does not run in the background.")}, nil
	case o.inBackground:
		// Removing the service stops this Client, so a helper does it once this answer is sent.
		if err := spawnHelper(o.directory, "client", "--uninstall"); err != nil {
			return client.BackgroundResult{}, err
		}
		return client.BackgroundResult{Closing: true,
			Message: i18n.Tc(ctx, "The Client no longer runs in the background, and this page closes. Run incentru to open it again.")}, nil
	}
	if err := background.Uninstall(sys); err != nil && !errors.Is(err, background.ErrUnsupported) {
		return client.BackgroundResult{}, err
	}
	return client.BackgroundResult{Message: i18n.Tc(ctx, "The Client no longer runs in the background; it stops when you close it.")}, nil
}
