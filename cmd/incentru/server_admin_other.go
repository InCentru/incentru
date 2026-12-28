// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"context"
	"io"

	"github.com/InCentru/incentru/internal/i18n"
)

// isAdmin reports whether this process may install and change the machine's service.
func isAdmin() bool { return forRoot() }

// adminHow says how to run a command as an administrator.
const adminHow = "as root (with sudo)"

// seeAsAdmin says what `server status` shows only to an administrator.
var seeAsAdmin = i18n.T(i18n.English, "Run it with sudo to see which version the service runs, what waits and when routines run.")

// asAdmin is a command line as an administrator types it.
func asAdmin(command string) string { return "sudo " + command }

// runWindowsService runs serve under the Windows service manager when this process was started
// by it; elsewhere it reports false.
func runWindowsService(func(ctx context.Context, stdout, stderr io.Writer) int, string) (int, bool) {
	return 0, false
}
