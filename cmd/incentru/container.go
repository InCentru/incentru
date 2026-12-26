// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
)

// containerName is what a server in a container is called when INCENTRU_NAME gives it no name: the
// container's host name is a random id.
const containerName = "incentru"

// inContainer reports whether this is incentru's container image, which sets INCENTRU_CONTAINER.
func inContainer(getenv func(string) string) bool { return getenv("INCENTRU_CONTAINER") == "1" }

// runsInContainer is inContainer for the commands that ask the server that runs here.
func runsInContainer() bool { return inContainer(os.Getenv) }

// serverCommand is a command line as it is typed on a server: as an administrator, or in the
// container incentru runs in.
func serverCommand(command string) string {
	if runsInContainer() {
		return "docker exec <container> " + command
	}
	return asAdmin(command)
}

// preparesItself reports whether args are a command that runs a container for good, rather than one
// typed next to it: `server run` gives up root by itself, and `up` and `relay` run as they are
// started.
func preparesItself(args []string) bool {
	switch {
	case len(args) == 0:
		return false
	case args[0] == "server":
		return len(args) > 1 && args[1] == "run"
	}
	return args[0] == "up" || args[0] == "relay"
}
