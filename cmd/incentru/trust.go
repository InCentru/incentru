// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/roster"
)

// runTrust pins the running node to the administrators' keys, for a node whose setup key pinned
// none, or moves its pin forward. The fingerprint comes from the console (Settings →
// Administrators), never from the control plane's messages.
func runTrust(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	flags := flag.NewFlagSet("trust", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("state-dir", "", stateDirHelp)
	flags.Usage = func() {
		fmt.Fprint(stderr, "Usage: incentru trust [--state-dir DIR] <fingerprint>\n\n"+
			"Pin a running node to the administrators' keys: the 32-character fingerprint an\n"+
			"administrator sees in the console under Organisation → Security → Member approvals. Until it is pinned,\n"+
			"the node encrypts for no member device. A pin only moves forward.\n\n")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "incentru trust: %v\n", err)
		return 1
	}
	fp, err := normaliseFingerprint(flags.Arg(0))
	if err != nil {
		return fail(err)
	}
	directory := stateDir(*dir, getenv)
	store, err := identity.Open(directory)
	if err != nil {
		return fail(err)
	}
	if state, err := store.Load(); err != nil || !state.Enrolled() {
		return fail(errors.New("this node is not enrolled with a control plane"))
	}
	code, err := control.Trust(filepath.Join(directory, control.SocketFile), fp)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "Pinned to the administrators' keys, code %s. Compare this code with the one an administrator sees in the console.\n", code)
	return 0
}

// normaliseFingerprint drops spaces and dashes and lowercases; it refuses the 16-character code,
// which is too short to pin.
func normaliseFingerprint(s string) (string, error) {
	fp := strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(s)))
	if len(fp) == 16 && roster.ValidFingerprint(fp+strings.Repeat("0", 16)) {
		return "", errors.New("that is the administrators' code; give the full 32-character fingerprint shown in the console (Organisation → Security → Member approvals)")
	}
	if !roster.ValidFingerprint(fp) {
		return "", errors.New("that is not an administrators' fingerprint: 32 hex characters, from the console (Organisation → Security → Member approvals)")
	}
	return fp, nil
}
