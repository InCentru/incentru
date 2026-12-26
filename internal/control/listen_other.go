// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package control

import "syscall"

// ownerOnly does nothing where a socket's mode cannot be set before it is bound. The state
// directory, which only its owner can enter, protects the file until listen sets its mode.
func ownerOnly(_, _ string, _ syscall.RawConn) error { return nil }
