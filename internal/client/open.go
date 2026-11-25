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
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
			return errors.New("there is no display")
		}
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
