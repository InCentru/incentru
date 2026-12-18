// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/InCentru/incentru/internal/locks"
)

// runService is `incentru service install|uninstall`, the same as `server install|uninstall`;
// install scripts call it.
func runService(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 || (args[0] != "install" && args[0] != "uninstall") {
		fmt.Fprint(stderr, serverUsage)
		return 2
	}
	return runServer(ctx, args, stdout, stderr, getenv)
}

// installLocks is the lock file to install, checked, or nil to keep the one there.
func installLocks(file string, getenv func(string) string) ([]byte, error) {
	var raw []byte
	switch {
	case file != "":
		var err error
		if raw, err = os.ReadFile(file); err != nil {
			return nil, fmt.Errorf("the lock file cannot be read: %w", err)
		}
	case strings.TrimSpace(getenv("INCENTRU_LOCKS")) != "":
		raw = []byte(getenv("INCENTRU_LOCKS"))
	default:
		return nil, nil
	}
	if _, err := locks.Parse(raw); err != nil {
		return nil, err
	}
	return raw, nil
}
