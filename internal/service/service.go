// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package service installs the agent as a systemd service on Linux.
//
// The unit file is the one the deb and rpm packages ship, so a package install and
// "incentru service install" leave the same service behind.
package service

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed incentru.service
var unit string

// Paths a system install uses.
const (
	UnitPath  = "/etc/systemd/system/incentru.service"
	EnvPath   = "/etc/incentru/incentru.env"
	LocksPath = "/etc/incentru/locks.json"
	StateDir  = "/var/lib/incentru"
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
type System struct {
	Root  string
	Run   func(name string, args ...string) error
	Check func(name string, args ...string) error
}

func (s System) path(p string) string { return filepath.Join(s.Root, p) }

func (s System) check(name string, args ...string) error {
	if s.Check != nil {
		return s.Check(name, args...)
	}
	return s.Run(name, args...)
}

// Options are what "service install" was given.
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
	// cannot change it. Unset keeps the file a previous install wrote.
	Locks []byte
}

// Unit is the unit file for a binary at the given path.
func Unit(binary string) string {
	if binary == "" || binary == packaged {
		return unit
	}
	return strings.Replace(unit, "ExecStart="+packaged+" up", "ExecStart="+binary+" up", 1)
}

// Install creates the service user and directories, writes the unit and the environment file,
// and starts the service when it can enrol (a setup key) or has enrolled already. It returns
// whether the service was started.
func Install(s System, o Options) (bool, error) {
	if !filepath.IsAbs(o.Binary) {
		return false, fmt.Errorf("the binary path %q is not absolute", o.Binary)
	}
	if err := s.check("id", "-u", User); err != nil {
		if err := s.Run("useradd", "--system", "--home-dir", StateDir, "--shell",
			"/usr/sbin/nologin", User); err != nil {
			return false, fmt.Errorf("create the %s user: %w", User, err)
		}
	}
	if err := os.MkdirAll(s.path(StateDir), 0o700); err != nil {
		return false, err
	}
	if err := s.Run("chown", User+":"+User, s.path(StateDir)); err != nil {
		return false, fmt.Errorf("give %s to %s: %w", StateDir, User, err)
	}
	if err := os.MkdirAll(s.path(configDir), 0o755); err != nil {
		return false, err
	}

	if o.Locks != nil {
		if err := os.WriteFile(s.path(LocksPath), o.Locks, 0o644); err != nil {
			return false, err
		}
	}

	env, err := readEnv(s.path(EnvPath))
	if err != nil {
		return false, err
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
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(s.path(UnitPath)), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(s.path(UnitPath), []byte(Unit(o.Binary)), 0o644); err != nil {
		return false, err
	}
	if err := s.Run("systemctl", "daemon-reload"); err != nil {
		return false, fmt.Errorf("systemctl daemon-reload: %w", err)
	}

	_, statErr := os.Stat(filepath.Join(s.path(StateDir), identity))
	if env["INCENTRU_SETUP_KEY"] == "" && statErr != nil {
		return false, nil
	}
	if err := s.Run("systemctl", "enable", unitName); err != nil {
		return false, fmt.Errorf("systemctl enable %s: %w", unitName, err)
	}
	// Restart rather than start: a reinstall over a running agent picks up the new unit and settings.
	if err := s.Run("systemctl", "restart", unitName); err != nil {
		return false, fmt.Errorf("systemctl restart %s: %w", unitName, err)
	}
	return true, nil
}

// Uninstall stops and removes the service. The agent's identity and settings stay unless purge
// is set: without them a reinstall would need a new setup key.
func Uninstall(s System, purge bool) error {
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
	env := map[string]string{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return env, nil
	}
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			env[strings.TrimSpace(k)] = v
		}
	}
	return env, nil
}

func formatEnv(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# Settings for the InCentru agent service. INCENTRU_SETUP_KEY is needed only until\n")
	b.WriteString("# the agent has enrolled. Restart the service after a change.\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s\n", k, env[k])
	}
	return b.String()
}
