// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows && (!darwin || (desktop && cgo))

package main

import (
	"os/exec"
	"syscall"
)

// hidden is cmd: only Windows opens a console window for it.
func hidden(cmd *exec.Cmd) *exec.Cmd { return cmd }

// detach makes cmd outlive the app: it runs in a session of its own.
func detach(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
}
