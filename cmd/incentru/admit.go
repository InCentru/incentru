// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/secrets"
)

// maxSetupKeyLine bounds the line read for a setup key: up to 4096 characters, and a CR LF.
const maxSetupKeyLine = 4096 + 2

// runAdmit admits this enrolled node to the org key with a setup key an administrator made for it
// in the console. The key comes from the argument, otherwise without echo from a terminal or as
// one line of standard input; the running node checks it and proves it holds the key to the
// control plane through its control socket. INCENTRU_SETUP_KEY is not read, so a key left there
// from enrolment is never used by mistake.
func runAdmit(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	flags := flag.NewFlagSet("admit", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("state-dir", "", stateDirHelp)
	flags.Usage = func() {
		fmt.Fprint(stderr, "Usage: incentru admit [--state-dir DIR] [<setup key>]\n\n"+
			"Admit this running, enrolled node to the org key with a setup key an administrator made\n"+
			"for it in the console. Without an argument the key is read without echo, or as one line\n"+
			"of standard input. Its secret never leaves the node.\n\n")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 1 {
		flags.Usage()
		return 2
	}
	directory := stateDir(*dir, getenv)
	fail := func(err error) int {
		fmt.Fprintf(stderr, "incentru admit: %v\n", err)
		return 1
	}
	store, err := identity.Open(directory)
	if err != nil {
		return fail(err)
	}
	if state, err := store.Load(); err != nil || !state.Enrolled() {
		return fail(errors.New("this node is not enrolled with a control plane"))
	}
	var key []byte
	if flags.NArg() == 1 {
		key = []byte(flags.Arg(0))
	} else {
		key, err = readSecretLine(stderr, "Setup key (input is hidden): ", "setup key", maxSetupKeyLine)
	}
	defer secrets.Wipe(key)
	if err != nil {
		return fail(err)
	}
	if n := len(key); n > 0 && key[n-1] == '\r' {
		key = key[:n-1]
	}
	if err := control.Admit(filepath.Join(directory, control.SocketFile), key); err != nil {
		return fail(err)
	}
	fmt.Fprintln(stdout, "Admitted: nodes that pin your administrators' keys now take the copies of the org key this node makes.")
	return 0
}
