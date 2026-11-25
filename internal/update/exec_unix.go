// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package update

import "syscall"

// Exec replaces the process with path.
func Exec(path string, argv, env []string) error { return syscall.Exec(path, argv, env) }
