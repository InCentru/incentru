// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"

	"github.com/InCentru/incentru/internal/statedir"
)

// runPause is `incentru pause` (paused true) and `incentru resume` (paused false): while AI access
// is paused, AI tools can call no action on this machine.
func runPause(args []string, paused bool, stdout, stderr io.Writer, getenv func(string) string) int {
	name := map[bool]string{true: "pause", false: "resume"}[paused]
	l := newLocalFlags(name, stderr)
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "%s takes options only, not %q", name, positional[0])
	}
	if err := statedir.SetPaused(stateDir(*l.dir, getenv), paused); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if paused {
		fmt.Fprintln(stdout, "AI access is paused: your AI tools can't use your systems until you run 'incentru resume'.")
	} else {
		fmt.Fprintln(stdout, "AI access is on again.")
	}
	return 0
}
