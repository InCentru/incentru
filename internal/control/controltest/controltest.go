// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package controltest helps tests that start a node's control socket.
package controltest

import (
	"net"
	"testing"
	"time"
)

// Wait returns once a node answers on the control socket at path. The file is there a moment before
// the node listens on it, so finding the file is not enough.
func Wait(t testing.TB, path string) {
	t.Helper()
	for range 500 {
		if c, err := net.Dial("unix", path); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no node answers on the control socket")
}
