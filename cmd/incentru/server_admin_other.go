// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/InCentru/incentru/internal/i18n"
)

// isAdmin reports whether this process may install and change the machine's service.
func isAdmin() bool { return forRoot() }

// adminHow says how to run a command as an administrator.
const adminHow = "as root (with sudo)"

// seeAsAdmin says what `server status` shows only to an administrator.
var seeAsAdmin = i18n.T(i18n.English, "Run it with sudo to see which version the service runs, what waits and when routines run.")

// asAdmin is a command line as an administrator types it.
func asAdmin(command string) string {
	binary, _ := installedBinary(os.Getenv)
	if strings.HasPrefix(command, "incentru server install") && !serviceBinary(binary) {
		return machineInstall + "\n" + machineCommand(command)
	}
	return adminCommand(binary, command)
}

// A person who can replace the program or one of its parent folders could
// change what the service runs at the next boot.
func serviceBinary(binary string) bool {
	if !filepath.IsAbs(binary) {
		return false
	}
	for _, home := range []string{"/home/", "/Users/", "/root/", "/var/home/"} {
		if strings.HasPrefix(binary, home) {
			return false
		}
	}
	for path := binary; path != "/"; path = filepath.Dir(path) {
		info, err := os.Stat(path)
		if err != nil {
			return false
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != 0 {
			return false
		}
		// A sticky directory protects its root-owned entries from replacement.
		stickyDir := info.IsDir() && info.Mode()&os.ModeSticky != 0
		if info.Mode().Perm()&0022 != 0 && !stickyDir {
			return false
		}
	}
	return true
}

const machineInstall = "curl -fsSL https://get.incentru.com | sudo sh"

// The relay prints a command for another server. Its copy may come from
// the install script or a package, regardless of where the relay runs.
func remoteAdmin(command string) string {
	return "sudo env PATH=/usr/local/bin:/usr/bin:/bin " + command
}

func machineCommand(command string) string {
	// Fedora's sudo can omit /usr/local/bin from its search path.
	if _, err := os.Stat("/etc/redhat-release"); err == nil {
		return "sudo /usr/local/bin/" + command
	}
	return "sudo " + command
}

func adminCommand(binary, command string) string {
	if !filepath.IsAbs(binary) || !strings.HasPrefix(command, "incentru ") {
		return "sudo " + command
	}
	if filepath.Base(binary) == "incentru" {
		switch filepath.Dir(binary) {
		case "/usr/bin", "/usr/sbin", "/bin", "/sbin":
			return "sudo " + command
		case "/usr/local/bin":
			return machineCommand(command)
		}
	}
	if strings.Trim(binary, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./-") != "" {
		binary = "'" + strings.ReplaceAll(binary, "'", "'\\''") + "'"
	}
	return "sudo " + binary + strings.TrimPrefix(command, "incentru")
}

// runWindowsService runs serve under the Windows service manager when this process was started
// by it; elsewhere it reports false.
func runWindowsService(func(ctx context.Context, stdout, stderr io.Writer) int, string) (int, bool) {
	return 0, false
}
