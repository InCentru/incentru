// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"fmt"
	"io"
	"os"
)

// With INCENTRU_TEST_RESTARTS the installed program writes there when it would start the service
// again, and as which user.
func init() {
	path := os.Getenv("INCENTRU_TEST_RESTARTS")
	if path == "" {
		return
	}
	restartForOwner = func(string, io.Writer) (bool, error) {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return false, err
		}
		fmt.Fprintf(f, "restarted by %d\n", os.Geteuid())
		return true, f.Close()
	}
}
