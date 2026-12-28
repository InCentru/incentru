// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import "golang.org/x/sys/unix"

// closeToItsUser keeps the other processes of this process's user from tracing it and from opening
// its files, its memory and its environment through /proc.
func closeToItsUser() error { return unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0) }

// thisProgram is the program this process runs, whatever its path names by now.
const thisProgram = "/proc/self/exe"
