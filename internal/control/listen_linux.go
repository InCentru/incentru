// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package control

import "syscall"

// ownerOnly sets the mode of a socket that is not bound yet. Linux gives the file it creates at
// bind the socket's own mode, so the file is never open to other users. Where the kernel refuses,
// the mode listen sets after the bind still applies.
func ownerOnly(_, _ string, c syscall.RawConn) error {
	return c.Control(func(fd uintptr) { _ = syscall.Fchmod(int(fd), 0o600) })
}
