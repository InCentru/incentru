// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package statedir finds incentru's state directory and the pause marker kept in it.
package statedir

import (
	"os"
	"path/filepath"
	"runtime"
)

// The state directory of the system service on Linux and on macOS. System is the one of this
// system, which is root's as well.
const (
	Linux = "/var/lib/incentru"
	Mac   = "/Library/Application Support/incentru"
)

// Replaced in tests.
var (
	system = System
	linux  = Linux
	// ownUser says that the service runs as a user of its own, so whoever can use System is that
	// user. On a Mac it runs as a person, who keeps systems of their own beside the service's.
	ownUser = runtime.GOOS != "darwin"
)

// Find is the state directory: the one given, else INCENTRU_STATE_DIR, else System for root and
// for a service's user of its own, else incentru in the user's config directory.
func Find(given string, getenv func(string) string) string {
	if given != "" {
		return given
	}
	if d := getenv("INCENTRU_STATE_DIR"); d != "" {
		return d
	}
	if os.Geteuid() == 0 {
		// Root's state on a Mac with no service can be where Linux has it.
		if !exists(system) && exists(linux) {
			return linux
		}
		return system
	}
	if ownUser && usable(system) {
		return system
	}
	// Everybody else keeps their own state, in their config directory (created owner-only when
	// first used). System can be there and closed to them: the deb and rpm packages make it for
	// the service's user, also on a computer where the service never runs.
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "incentru")
	}
	return linux // a user with no home folder: never the service's on a Mac
}

// Beside reports whether this machine has a System directory that is not this user's to work in by
// default, such as the one of a service.
func Beside() bool {
	return os.Geteuid() != 0 && exists(system) && !(ownUser && usable(system))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// PausedFile is the marker in the state directory that pauses AI access: while it exists, AI
// tools can call no action on this machine.
const PausedFile = "paused"

// Paused reports whether AI access is paused for dir.
func Paused(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, PausedFile))
	return err == nil
}

// SetPaused pauses or resumes AI access for dir.
func SetPaused(dir string, paused bool) error {
	path := filepath.Join(dir, PausedFile)
	if !paused {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("AI tools can use no action on this computer while this file exists.\n"), 0o600)
}
