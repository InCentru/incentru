// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows && (!darwin || (desktop && cgo))

package main

import "os/exec"

// hidden is cmd: only Windows opens a console window for it.
func hidden(cmd *exec.Cmd) *exec.Cmd { return cmd }
