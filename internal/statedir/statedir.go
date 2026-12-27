// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package statedir finds incentru's state directory and the pause marker kept in it.
package statedir

import (
	"os"
	"path/filepath"
)

// System is the state directory of the system service, and of root.
const System = "/var/lib/incentru"

// system is System, replaced in tests.
var system = System

// Find is the state directory: the one given, else INCENTRU_STATE_DIR, else System for root and
// for the service's user, else incentru in the user's config directory.
func Find(given string, getenv func(string) string) string {
	if given != "" {
		return given
	}
	if d := getenv("INCENTRU_STATE_DIR"); d != "" {
		return d
	}
	if os.Geteuid() == 0 || usable(system) {
		return system
	}
	// Everybody else keeps their own state, in their config directory (created owner-only when
	// first used). System can be there and closed to them: the deb and rpm packages make it for
	// the service's user, also on a computer where the service never runs.
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "incentru")
	}
	return system
}

// Closed reports whether this machine has a System directory that this user cannot use, such as
// the one of a service.
func Closed() bool {
	_, err := os.Stat(system)
	return err == nil && os.Geteuid() != 0 && !usable(system)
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
