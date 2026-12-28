// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"runtime"
)

// ownerRun is a command that root typed on the state folder of another user, and that runs as that
// user.
type ownerRun struct {
	dir string
	// getenv is the environment root typed the command in, for what the command itself looks up
	// there. The process's own environment, which the programs it starts get, holds less.
	getenv func(string) string
}

// asOwner is set in the process that runs such a command, and nil in every other one.
var asOwner *ownerRun

// forRoot reports whether root typed this command, whichever user it runs as.
func forRoot() bool { return asOwner != nil || os.Geteuid() == 0 }

// keepsRoot reports whether a command that root types runs as root on any state folder: it manages
// the service, writes in the administrator's home, or writes nothing at all. Every other command,
// one this build does not know included, runs as the user who owns the state folder.
func keepsRoot(args []string) bool {
	if len(args) == 0 {
		return false
	}
	sub := ""
	if len(args) > 1 {
		sub = args[1]
	}
	switch args[0] {
	case "version", "--version", "help", "-h", "--help", "preflight", "setup", "instructions", "service", "relay":
		return true
	case "connector":
		return sub == "check" || sub == "test" || sub == "schema"
	case "server":
		switch sub {
		case "run", "status", "pair", "apps", "rights", "unpair", "relay":
			return false
		case "logs":
			// The journal is for root to read. On a Mac the log is a file in a folder of the
			// service's user, who can put a link in its place.
			return runtime.GOOS != "darwin"
		}
		return true
	}
	return false
}

// folderOf is the state directory the command in args works in.
func folderOf(args []string, getenv func(string) string) string {
	given := flagValue(args, "state-dir")
	if len(args) > 0 {
		switch args[0] {
		case "apply", "update":
			return machineDir(given, getenv)
		case "server":
			if len(args) < 2 || args[1] != "run" {
				return machineDir(given, getenv)
			}
		}
	}
	return stateDir(given, getenv)
}
