// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"errors"
	"os"
	"path/filepath"
)

// WindowsName is the Windows service's name.
const WindowsName = "incentru"

// The accounts the state directory on Windows is shared with, by their well-known ids:
// LocalService runs the service; SYSTEM and Administrators look after the machine.
const (
	sidLocalService   = "*S-1-5-19"
	sidSystem         = "*S-1-5-18"
	sidAdministrators = "*S-1-5-32-544"
)

// WindowsStateDir is the service's state directory on Windows: incentru in ProgramData.
func WindowsStateDir() string {
	base := os.Getenv("ProgramData")
	if base == "" {
		base = `C:\ProgramData`
	}
	return filepath.Join(base, "incentru")
}

// WindowsLogFile is where the Windows service writes its messages.
func WindowsLogFile() string {
	return filepath.Join(WindowsStateDir(), "logs", "server.log")
}

// WindowsArgs are the arguments the Windows service starts the binary with.
func WindowsArgs() []string {
	return []string{"server", "run", "--state-dir", WindowsStateDir()}
}

// The Windows service manager, replaced in tests; on other systems these fail with
// ErrUnsupported.
var (
	windowsCreate = createWindowsService
	windowsRemove = removeWindowsService
	windowsQuery  = queryWindowsService
)

func installWindows(s System, o Options) (Result, error) {
	dir := s.path(WindowsStateDir())
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o700); err != nil {
		return Result{}, err
	}
	// Only the service, SYSTEM and administrators may open the state directory: ProgramData
	// lets every user read what is in it unless told otherwise.
	if err := s.Run("icacls", dir, "/inheritance:r", "/grant:r",
		sidLocalService+":(OI)(CI)F", sidSystem+":(OI)(CI)F", sidAdministrators+":(OI)(CI)F"); err != nil {
		return Result{}, err
	}
	if o.Locks != nil {
		if err := os.WriteFile(filepath.Join(dir, "locks.json"), o.Locks, 0o644); err != nil {
			return Result{}, err
		}
	}
	env, err := writeSettings(dir, o)
	if err != nil {
		return Result{}, err
	}
	if err := windowsCreate(o.Binary, WindowsArgs()); err != nil {
		return Result{}, err
	}
	return Result{Mode: modeOf(env, dir), Started: true}, nil
}

func uninstallWindows(s System, purge bool) error {
	if err := windowsRemove(); err != nil && !errors.Is(err, errNotInstalled) {
		return err
	}
	if purge {
		return os.RemoveAll(s.path(WindowsStateDir()))
	}
	return nil
}

func statusWindows(System) (State, error) {
	st := State{StateDir: WindowsStateDir(), LogFile: WindowsLogFile()}
	installed, running, err := windowsQuery()
	st.Installed, st.Running = installed, running
	return st, err
}

var errNotInstalled = errors.New("the service is not installed")
