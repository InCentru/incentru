// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

// Command incentru-tray shows InCentru in the Windows taskbar and runs the Client. On other
// systems the Client runs in the background through the user's service manager instead.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "incentru-tray: the tray runs on Windows; run 'incentru' to open InCentru")
	os.Exit(2)
}
