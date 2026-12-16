// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !(desktop && cgo)

// Command incentru-tray is the incentru app. On macOS it needs cgo and the desktop build tag:
// CGO_ENABLED=1 go build -tags desktop ./cmd/incentru-tray
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "incentru-tray: this build has no window; build it with CGO_ENABLED=1 and -tags desktop, or run 'incentru' to open incentru in the browser")
	os.Exit(2)
}
