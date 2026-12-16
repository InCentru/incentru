// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/update"
)

// Replaced in tests.
var (
	// findDesktopApp returns the incentru app `incentru app` hands over to, if there is one.
	findDesktopApp = desktopApp
	// startDesktopApp starts the incentru app with args, detached from this process.
	startDesktopApp = func(tray string, args ...string) error {
		cmd := exec.Command(tray, args...)
		detach(cmd)
		if err := cmd.Start(); err != nil {
			return err
		}
		return cmd.Process.Release()
	}
)

func init() {
	// Only an app with a window of its own records itself in desktop.json.
	background.TrayHides = func(tray string) bool {
		if runtime.GOOS != "windows" {
			return true
		}
		d, ok := client.ReadDesktop(stateDir("", os.Getenv))
		return ok && strings.EqualFold(filepath.Clean(d.Tray), filepath.Clean(tray))
	}
}

// desktopApp returns the incentru app installed beside this program, when it can open its
// window here: on a desktop, not run by the app itself, and on Linux with the libraries the
// window needs. On Windows the app must have recorded itself in desktop.json, which only a tray
// with a window of its own does; a tray without one runs `incentru app` itself.
func desktopApp(dir string, getenv func(string) string) (string, bool) {
	if getenv(trayEnv) == "1" || !client.HasBrowser(runtime.GOOS, getenv) {
		return "", false
	}
	exe, err := update.Base(getenv)
	if err != nil {
		return "", false
	}
	tray, ok := background.TrayBeside(exe)
	if !ok {
		return "", false
	}
	switch runtime.GOOS {
	case "windows":
		d, ok := client.ReadDesktop(dir)
		if !ok || !strings.EqualFold(filepath.Clean(d.Tray), filepath.Clean(tray)) {
			return "", false
		}
	case "linux":
		if exec.Command(tray, "--check").Run() != nil {
			return "", false
		}
	}
	return tray, true
}
