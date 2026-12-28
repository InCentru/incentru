// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package service installs incentru as the machine's own service: a systemd unit on Linux, a
// LaunchDaemon on macOS and a Windows service.
//
// The service runs in one of two modes. On its own (Server), it runs `incentru server run`:
// routines day and night, the index and the tasks, with no account. As a node of InCentru Cloud
// (Cloud), it runs `incentru up` with the setup key it was given or the identity it enrolled with.
//
// On Linux the unit file is the one the deb and rpm packages ship, so a package install and
// "incentru server install" leave the same service behind.
package service

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/InCentru/incentru/internal/statedir"
)

// Mode is how the service runs.
type Mode string

const (
	// Server runs incentru on its own, with no account: `incentru server run`.
	Server Mode = "server"
	// Cloud runs incentru as a node of InCentru Cloud: `incentru up`.
	Cloud Mode = "cloud"
)

// ErrUnsupported is returned on a system with no service manager incentru knows.
var ErrUnsupported = errors.New("incentru installs a service on Linux (systemd), macOS and Windows only")

// Result is what Install did.
type Result struct {
	Mode Mode
	// Started says the service runs now. A node of InCentru Cloud with no setup key and no
	// identity yet is installed but not started.
	Started bool
	// Left holds the files in the service's folders that stay another user's, because they have a
	// second name, which can be outside the folder (macOS).
	Left []string
}

// State is what Status finds.
type State struct {
	Installed bool
	Running   bool
	// RunningUnknown means systemd could not report the unit state.
	RunningUnknown bool
	// StateDir is the service's state directory.
	StateDir string
	// LogFile is where the service writes its messages; empty where the system keeps them
	// (the journal on Linux).
	LogFile string
}

//go:embed incentru.service
var unit string

// Paths a system install uses.
const (
	UnitPath  = "/etc/systemd/system/incentru.service"
	EnvPath   = "/etc/incentru/incentru.env"
	LocksPath = "/etc/incentru/locks.json"
	StateDir  = statedir.Linux
	User      = "incentru"
	unitName  = "incentru"
	identity  = "identity.json"
	packaged  = "/usr/bin/incentru"
	configDir = "/etc/incentru"
)

// System is what an install changes on the machine. Root prefixes every path (empty on a real
// install; a temporary directory in tests), and Run runs a command such as systemctl. Check runs
// a command whose failure is an answer rather than an error, such as asking whether a user
// exists, so its output is not shown; unset, Run is used.
//
// GOOS is the system to install for (runtime.GOOS when empty), so tests can write a macOS
// install on any machine. Output runs a command and returns what it printed, for status.
type System struct {
	Root   string
	GOOS   string
	Run    func(name string, args ...string) error
	Check  func(name string, args ...string) error
	Output func(name string, args ...string) (string, error)
}

func (s System) goos() string {
	if s.GOOS != "" {
		return s.GOOS
	}
	return runtime.GOOS
}

func (s System) path(p string) string { return filepath.Join(s.Root, p) }

func (s System) check(name string, args ...string) error {
	if s.Check != nil {
		return s.Check(name, args...)
	}
	return s.Run(name, args...)
}

// Options are what "server install" was given.
type Options struct {
	// Binary is the absolute path the service runs.
	Binary string
	// SetupKey is written to the environment file when set; it is needed only until the agent
	// has enrolled.
	SetupKey string
	// Name is the name the agent enrols under (the host name when empty).
	Name string
	// Env holds further settings for the environment file, such as INCENTRU_SLOTS.
	Env map[string]string
	// Locks, when set, is written as the owner's lock file, root-owned so the agent's user
	// cannot change it. Unset keeps the existing file.
	Locks []byte
	// User is the account the service runs as on macOS, which must not be root.
	User string
}

// StateDirFor is the service's state directory on goos.
func StateDirFor(goos string) string {
	switch goos {
	case "darwin":
		return MacStateDir
	case "windows":
		return WindowsStateDir()
	default:
		return StateDir
	}
}

// Install sets up and starts the service for s's system. It runs as a node of InCentru Cloud
// when given a setup key or when the state directory holds an identity already, and on its own
// otherwise.
func Install(s System, o Options) (Result, error) {
	if !filepath.IsAbs(o.Binary) && !(s.goos() == "windows" && strings.Contains(o.Binary, `:\`)) {
		return Result{}, fmt.Errorf("the binary path %q is not absolute", o.Binary)
	}
	switch s.goos() {
	case "linux":
		return installSystemd(s, o)
	case "darwin":
		return installLaunchd(s, o)
	case "windows":
		return installWindows(s, o)
	}
	return Result{}, ErrUnsupported
}

// Uninstall stops and removes the service. Its identity and settings stay unless purge is set:
// without them a reinstall of a node of InCentru Cloud would need a new setup key.
func Uninstall(s System, purge bool) error {
	switch s.goos() {
	case "linux":
		return uninstallSystemd(s, purge)
	case "darwin":
		return uninstallLaunchd(s, purge)
	case "windows":
		return uninstallWindows(s, purge)
	}
	return ErrUnsupported
}

// Status says whether the service is installed and running.
func Status(s System) (State, error) {
	switch s.goos() {
	case "linux":
		st := State{StateDir: StateDir}
		_, err := os.Stat(s.path(UnitPath))
		st.Installed = err == nil
		if st.Installed {
			err := s.check("systemctl", "is-active", "--quiet", unitName)
			st.Running = err == nil
			// systemctl is-active exits with 3 for a unit that is not active and with 4 for one
			// systemd does not know. Any other failure, such as no connection to systemd, says
			// nothing about the service.
			var exit interface{ ExitCode() int }
			st.RunningUnknown = err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 3 && exit.ExitCode() != 4)
		}
		return st, nil
	case "darwin":
		return statusLaunchd(s)
	case "windows":
		return statusWindows(s)
	}
	return State{}, ErrUnsupported
}

// Runs says whether the service runs, on Linux with whichever unit: a package brings its own.
func Runs(s System) bool {
	if s.goos() == "linux" {
		return s.check("systemctl", "is-active", "--quiet", unitName) == nil
	}
	st, err := Status(s)
	return err == nil && st.Running
}

// Restart starts the service again, so that it runs the newest release it has.
func Restart(s System) error {
	switch s.goos() {
	case "linux":
		return s.Run("systemctl", "restart", unitName)
	case "darwin":
		return s.Run("launchctl", "kickstart", "-k", "system/"+MacLabel)
	}
	return ErrUnsupported
}

// InstalledMode is the mode of the service installed on Linux, read from its unit.
func InstalledMode(s System) Mode {
	if s.goos() != "linux" {
		return Server
	}
	b, err := os.ReadFile(s.path(UnitPath))
	if err == nil && strings.Contains(string(b), " server run") {
		return Server
	}
	return Cloud
}

// Unit is the systemd unit file for a binary at the given path, running in mode.
func Unit(binary string, mode Mode) string {
	if binary == "" {
		binary = packaged
	}
	command := " up"
	if mode == Server {
		command = " server run"
	}
	return strings.Replace(unit, "ExecStart="+packaged+" up", "ExecStart="+binary+command, 1)
}

// enrolledIn reports whether dir holds the identity of a node of InCentru Cloud.
func enrolledIn(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, identity))
	return err == nil
}

// installSystemd creates the service user and directories, writes the unit and the environment
// file, and starts the service unless it is a node of InCentru Cloud with nothing to enrol with.
func installSystemd(s System, o Options) (Result, error) {
	fail := func(err error) (Result, error) { return Result{}, err }
	if err := s.check("id", "-u", User); err != nil {
		if err := s.Run("useradd", "--system", "--home-dir", StateDir, "--shell",
			"/usr/sbin/nologin", User); err != nil {
			return fail(fmt.Errorf("create the %s user: %w", User, err))
		}
	}
	if err := os.MkdirAll(s.path(StateDir), 0o700); err != nil {
		return fail(err)
	}
	if err := s.Run("chown", User+":"+User, s.path(StateDir)); err != nil {
		return fail(fmt.Errorf("give %s to %s: %w", StateDir, User, err))
	}
	if err := os.MkdirAll(s.path(configDir), 0o755); err != nil {
		return fail(err)
	}

	if o.Locks != nil {
		if err := os.WriteFile(s.path(LocksPath), o.Locks, 0o644); err != nil {
			return fail(err)
		}
	}

	env, err := readEnv(s.path(EnvPath))
	if err != nil {
		return fail(err)
	}
	env["INCENTRU_STATE_DIR"] = StateDir
	if o.SetupKey != "" {
		env["INCENTRU_SETUP_KEY"] = o.SetupKey
	}
	if o.Name != "" {
		env["INCENTRU_NAME"] = o.Name
	}
	for k, v := range o.Env {
		env[k] = v
	}
	// The setup key is a credential until it is used: root-only.
	if err := os.WriteFile(s.path(EnvPath), []byte(formatEnv(env)), 0o600); err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path(UnitPath)), 0o755); err != nil {
		return fail(err)
	}
	mode := Server
	if env["INCENTRU_SETUP_KEY"] != "" || enrolledIn(s.path(StateDir)) {
		mode = Cloud
	}
	if err := os.WriteFile(s.path(UnitPath), []byte(Unit(o.Binary, mode)), 0o644); err != nil {
		return fail(err)
	}
	if err := s.Run("systemctl", "daemon-reload"); err != nil {
		return fail(fmt.Errorf("systemctl daemon-reload: %w", err))
	}

	if mode == Cloud && env["INCENTRU_SETUP_KEY"] == "" && !enrolledIn(s.path(StateDir)) {
		return Result{Mode: mode}, nil
	}
	if err := s.Run("systemctl", "enable", unitName); err != nil {
		return fail(fmt.Errorf("systemctl enable %s: %w", unitName, err))
	}
	// Restart rather than start: a reinstall over a running agent picks up the new unit and settings.
	if err := s.Run("systemctl", "restart", unitName); err != nil {
		return fail(fmt.Errorf("systemctl restart %s: %w", unitName, err))
	}
	return Result{Mode: mode, Started: true}, nil
}

func uninstallSystemd(s System, purge bool) error {
	// Not installed, or already stopped: nothing to stop.
	_ = s.Run("systemctl", "disable", "--now", unitName)
	if err := os.Remove(s.path(UnitPath)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := s.Run("systemctl", "daemon-reload"); err != nil {
		return fmt.Errorf("systemctl daemon-reload: %w", err)
	}
	if purge {
		for _, p := range []string{configDir, StateDir} {
			if err := os.RemoveAll(s.path(p)); err != nil {
				return err
			}
		}
	}
	return nil
}

// readEnv reads KEY=value lines; a missing file is empty.
func readEnv(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return parseEnv(data), nil
}

// parseEnv takes the settings out of KEY=value lines.
func parseEnv(data []byte) map[string]string {
	env := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			env[strings.TrimSpace(k)] = v
		}
	}
	return env
}

func formatEnv(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# Settings for the incentru service. INCENTRU_SETUP_KEY is needed only until\n")
	b.WriteString("# the node has enrolled. Restart the service after a change.\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s\n", k, env[k])
	}
	return b.String()
}
