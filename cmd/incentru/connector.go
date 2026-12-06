// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
)

const connectorUsage = `Usage: incentru connector <command>

Commands:
  check [<dir>...]  Check connector modules against the connector contract: each <dir> holds a
                    connector.json. With no <dir>, check every connector bundled with incentru.
                    Exits 1 when a module has an error.
  list              List the connectors: those bundled with incentru, and the integrations installed
                    on this machine (incentru integrations), which are not verified
  schema            Print the JSON Schema of connector.json, for editors

docs/write-a-connector.md shows how to write one.
`

func runConnector(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, connectorUsage)
		return 2
	}
	switch args[0] {
	case "check":
		return connectorCheck(args[1:], stdout, stderr)
	case "list":
		l := newLocalFlags("connector list", stderr)
		if _, code, ok := l.parse(args[1:]); !ok {
			return code
		}
		return connectorList(stateDir(*l.dir, getenv), stdout)
	case "schema":
		_, _ = stdout.Write(contract.Schema)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, connectorUsage)
		return 0
	}
	fmt.Fprintf(stderr, "incentru connector: unknown command %q\n\n%s", args[0], connectorUsage)
	return 2
}

func connectorCheck(dirs []string, stdout, stderr io.Writer) int {
	type target struct {
		name string
		fsys fs.FS
	}
	var targets []target
	if len(dirs) == 0 {
		bundled := connector.BundledModules()
		entries, err := fs.ReadDir(bundled, "modules")
		if err != nil {
			fmt.Fprintf(stderr, "incentru connector check: %v\n", err)
			return 1
		}
		for _, e := range entries {
			sub, _ := fs.Sub(bundled, path.Join("modules", e.Name()))
			targets = append(targets, target{e.Name(), sub})
		}
	}
	for _, d := range dirs {
		if strings.HasPrefix(d, "-") {
			fmt.Fprintf(stderr, "incentru connector check: unknown option %s\n\n%s", d, connectorUsage)
			return 2
		}
		targets = append(targets, target{d, os.DirFS(d)})
	}
	failed := false
	for _, t := range targets {
		problems := connector.CheckModule(t.fsys)
		for _, p := range problems {
			fmt.Fprintf(stdout, "%s: %s\n", t.name, p)
		}
		if connector.Failed(problems) {
			failed = true
			continue
		}
		key := t.name
		if m, err := contract.Load(t.fsys, "."); err == nil {
			key = m.Key
		}
		fmt.Fprintf(stdout, "ok %s\n", key)
	}
	if failed {
		return 1
	}
	return 0
}

func connectorList(directory string, stdout io.Writer) int {
	reg := knownConnectors(directory, nil)
	fmt.Fprintf(stdout, "%-18s %-24s %-11s %-12s %-8s %s\n", "KEY", "NAME", "KIND", "CATEGORY", "VERSION", "CAPABILITIES")
	for _, k := range reg.Keys() {
		m := reg.Module(k)
		if m == nil {
			continue
		}
		caps := slices.Clone(m.Capabilities)
		unverified := ""
		if !reg.Verified(k) {
			unverified = " (not verified)"
		}
		fmt.Fprintf(stdout, "%-18s %-24s %-11s %-12s %-8s %s%s\n", m.Key, m.Name, m.Kind, m.Category, m.Version, strings.Join(caps, " "), unverified)
	}
	return 0
}
