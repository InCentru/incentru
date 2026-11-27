// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/term"

	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/secrets"
)

// maxKitLine bounds the line read for a kit; a kit is 69 characters with its dashes.
const maxKitLine = 256

// runRecover restores the org key from the recovery kit: it reads the kit without echo from a
// terminal (or one line of standard input, for scripts), hands it to the running node through
// its control socket, and wipes it. The kit is never taken from an argument or the environment.
func runRecover(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	flags := flag.NewFlagSet("recover", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("state-dir", "", stateDirHelp)
	flags.Usage = func() {
		fmt.Fprint(stderr, "Usage: incentru recover [--state-dir DIR]\n\n"+
			"Restore the org key from the organisation's recovery kit, on a running node the control\n"+
			"plane sent the kit's copy to. The kit is read without echo and never stored.\n\n")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprintln(stderr, "incentru recover: the kit is typed when asked, never given as an argument")
		return 2
	}
	directory := stateDir(*dir, getenv)
	fail := func(err error) int {
		fmt.Fprintf(stderr, "incentru recover: %v\n", err)
		return 1
	}
	store, err := identity.Open(directory)
	if err != nil {
		return fail(err)
	}
	if state, err := store.Load(); err != nil || !state.Enrolled() {
		return fail(errors.New("this node is not enrolled with a control plane, so it holds no org key"))
	}
	kit, err := readKit(stderr)
	defer secrets.Wipe(kit)
	if err != nil {
		return fail(err)
	}
	keyID, err := control.Recover(filepath.Join(directory, control.SocketFile), kit)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "Restored the org key (key id %s): this node holds it and the control plane has its copy.\n", keyID)
	return 0
}

// readKit reads the kit without echo from a terminal, otherwise one line of standard input, as
// bytes the caller wipes.
func readKit(stderr io.Writer) ([]byte, error) {
	return readSecretLine(stderr, "Recovery kit (input is hidden): ", "recovery kit", maxKitLine)
}

// readSecretLine reads a secret (what, such as "recovery kit") without echo from a terminal after
// prompt, otherwise one line of standard input of at most limit bytes, as bytes the caller wipes.
func readSecretLine(stderr io.Writer, prompt, what string, limit int) ([]byte, error) {
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(stderr, prompt)
		line, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return line, fmt.Errorf("the %s cannot be read: %w", what, err)
		}
		return line, nil
	}
	line := make([]byte, 0, limit)
	one := make([]byte, 1)
	for len(line) < limit {
		n, err := stdin.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				break
			}
			line = append(line, one[0])
		}
		if err != nil {
			break
		}
	}
	one[0] = 0
	if len(line) == 0 {
		return line, fmt.Errorf("no %s on standard input", what)
	}
	return line, nil
}
