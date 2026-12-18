// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// hidden runs cmd with no console window.
func hidden(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
	return cmd
}

// detach is cmd: a program Windows starts outlives the one that started it.
func detach(cmd *exec.Cmd) *exec.Cmd { return cmd }
