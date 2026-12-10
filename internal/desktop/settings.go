// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package desktop

import (
	"os/exec"
	"runtime"
)

// OpenClockSettings opens the system's date and time settings. It returns an error when the
// system has no known way to open them.
func OpenClockSettings() error {
	name, args := clockCommand(runtime.GOOS, exec.LookPath)
	if name == "" {
		return exec.ErrNotFound
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func clockCommand(goos string, lookPath func(string) (string, error)) (string, []string) {
	switch goos {
	case "windows":
		return "explorer.exe", []string{"ms-settings:dateandtime"}
	case "darwin":
		return "open", []string{"x-apple.systempreferences:com.apple.Date-Time-Settings.extension"}
	}
	for _, c := range [][]string{{"gnome-control-center", "datetime"}, {"systemsettings", "kcm_clock"}} {
		if _, err := lookPath(c[0]); err == nil {
			return c[0], c[1:]
		}
	}
	return "", nil
}
