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

// WindowsLocksFile is where the owner's lock file goes on Windows: in Program Files, which only
// administrators change, so the service cannot change it.
func WindowsLocksFile() string {
	base := os.Getenv("ProgramFiles")
	if base == "" {
		base = `C:\Program Files`
	}
	return filepath.Join(base, "incentru", "locks.json")
}

// WindowsArgs are the arguments the Windows service starts the binary with; withLocks adds the
// lock file.
func WindowsArgs(withLocks bool) []string {
	args := []string{"server", "run", "--state-dir", WindowsStateDir()}
	if withLocks {
		args = append(args, "--locks-file", WindowsLocksFile())
	}
	return args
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
		file := s.path(WindowsLocksFile())
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return Result{}, err
		}
		if err := os.WriteFile(file, o.Locks, 0o644); err != nil {
			return Result{}, err
		}
	}
	env, err := writeSettings(dir, o)
	if err != nil {
		return Result{}, err
	}
	if err := windowsCreate(o.Binary, WindowsArgs(o.Locks != nil || exists(s.path(WindowsLocksFile())))); err != nil {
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

// exists reports whether there is a file at path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
