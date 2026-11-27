// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"errors"
	"os/exec"
	"runtime"
)

// OpenBrowser opens url in the desktop's browser, when there is a desktop. It does not wait for
// the browser.
func OpenBrowser(url string, getenv func(string) string) error {
	if !HasBrowser(runtime.GOOS, getenv) {
		return errors.New("there is no display")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// HasBrowser reports whether a browser can be opened for this user on goos: on Linux and the
// BSDs that needs a display, and on macOS a session that is not over SSH.
func HasBrowser(goos string, getenv func(string) string) bool {
	display := getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != ""
	switch goos {
	case "windows":
		return true
	case "darwin":
		return display || (getenv("SSH_CONNECTION") == "" && getenv("SSH_TTY") == "")
	default:
		return display
	}
}
