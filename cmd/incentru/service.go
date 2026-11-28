// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/service"
	"github.com/InCentru/incentru/internal/update"
)

// notStarted is what "service install" prints when there is nothing to enrol with: incentru
// works on its own first, and joining InCentru Cloud is the second option.
var notStarted = `incentru is installed. It works on its own, with no account. As your own user, run
'incentru' to open the InCentru Client, where you try the demo, add your systems and connect your
AI tool. Or in a terminal:
  incentru demo                  try it with Example Org's sample systems
  incentru connection add        add one of your own systems
  incentru setup <tool> --write  connect your AI tool ("incentru setup" lists them;
                                 any MCP client can run "incentru mcp")

The service is not started: it runs this machine as a node of InCentru Cloud, which needs a
setup key. To join, run 'incentru service install --setup-key <key>', or put
INCENTRU_SETUP_KEY=<key> in ` + service.EnvPath + ` and run 'systemctl enable --now incentru'.
`

const serviceUsage = `Usage: incentru service <install|uninstall> [options]

  install     Run this binary as the incentru systemd service, enrolled with a setup key
  uninstall   Stop and remove the service (keeps the agent's identity unless --purge)
`

// runService installs or removes the systemd service. It needs root and systemd.
func runService(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, serviceUsage)
		return 2
	}
	if runtime.GOOS != "linux" {
		fmt.Fprintln(stderr, "incentru: the service command installs a systemd service on Linux; "+
			"elsewhere run 'incentru up' under the system's own service manager, or use the container image")
		return 2
	}
	system := service.System{
		Run: func(name string, args ...string) error {
			cmd := exec.Command(name, args...)
			cmd.Stdout, cmd.Stderr = io.Discard, stderr
			return cmd.Run()
		},
		Check: func(name string, args ...string) error {
			cmd := exec.Command(name, args...)
			cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
			return cmd.Run()
		},
	}

	switch args[0] {
	case "install":
		flags := flag.NewFlagSet("service install", flag.ContinueOnError)
		flags.SetOutput(stderr)
		keyText := flags.String("setup-key", "", "the setup key (or set INCENTRU_SETUP_KEY)")
		keyFile := flags.String("setup-key-file", "", "a file holding the setup key")
		name := flags.String("name", "", "the name the node enrols under (default: the host name)")
		locksFile := flags.String("locks-file", "", "a lock file to install as "+service.LocksPath+
			" (or set INCENTRU_LOCKS to its JSON); without one an existing lock file is kept")
		if err := flags.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if os.Geteuid() != 0 {
			fmt.Fprintln(stderr, "incentru: run 'service install' as root (with sudo)")
			return 2
		}
		key, err := setupKeyText(*keyText, *keyFile, getenv)
		if err != nil {
			fmt.Fprintf(stderr, "incentru: %v\n", err)
			return 2
		}
		lockText, err := installLocks(*locksFile, getenv)
		if err != nil {
			fmt.Fprintf(stderr, "incentru: %v\n", err)
			return 2
		}
		binary, err := update.Base(getenv) // the installed program, also when a staged release runs
		if err == nil {
			binary, err = filepath.EvalSymlinks(binary)
		}
		if err != nil {
			fmt.Fprintf(stderr, "incentru: cannot find this binary's path: %v\n", err)
			return 1
		}
		nodeName := *name
		if nodeName == "" {
			nodeName = getenv("INCENTRU_NAME")
		}
		started, err := service.Install(system, service.Options{Binary: binary, SetupKey: key, Name: nodeName, Locks: lockText})
		if err != nil {
			fmt.Fprintf(stderr, "incentru: %v\n", err)
			return 1
		}
		if started {
			fmt.Fprintln(stdout, "incentru is running as a service.")
			fmt.Fprintln(stdout, "  systemctl status incentru")
			fmt.Fprintln(stdout, "  incentru status --state-dir "+service.StateDir)
		} else {
			fmt.Fprint(stdout, notStarted)
		}
		return 0
	case "uninstall":
		flags := flag.NewFlagSet("service uninstall", flag.ContinueOnError)
		flags.SetOutput(stderr)
		purge := flags.Bool("purge", false, "also delete the node's identity and settings")
		if err := flags.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if os.Geteuid() != 0 {
			fmt.Fprintln(stderr, "incentru: run 'service uninstall' as root (with sudo)")
			return 2
		}
		if err := service.Uninstall(system, *purge); err != nil {
			fmt.Fprintf(stderr, "incentru: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "The incentru service is removed.")
		return 0
	default:
		fmt.Fprintf(stderr, "incentru: unknown service command %q\n\n%s", args[0], serviceUsage)
		return 2
	}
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
