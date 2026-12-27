// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package statedir

import "syscall"

// usable reports whether this process can keep files in dir: read, write and search it.
func usable(dir string) bool { return syscall.Access(dir, 0o7) == nil }
