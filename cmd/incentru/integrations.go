// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
)

const integrationsUsage = `Usage: incentru integrations <command> [options]

Integrations are connectors installed on this machine, beside those that ship with incentru: a
WebAssembly module or a declarative module. An installed integration is not verified: incentru
shows it as such wherever it lists connectors. A running node picks up a change when it restarts.

Commands:
  list                 List the installed integrations
  install --dev <dir>  Check the module in <dir>, one you are writing, and install it
  remove <key>         Remove an installed integration; remove its connections first

Options:
`

// installedFile records where an installed integration came from, in its directory.
const installedFile = "installed.json"

// installation is installedFile's content.
type installation struct {
	Source    string    `json:"source"`
	From      string    `json:"from"`
	Installed time.Time `json:"installed"`
	// Digest is the hex SHA-256 the node declares for the connector.
	Digest string `json:"digest"`
}

// integrationsDir is where integrations are installed, in the state directory.
func integrationsDir(directory string) string { return filepath.Join(directory, "integrations") }

// knownConnectors are the connectors this machine has: those that ship with incentru, and those
// installed in the state directory. An installed one that does not load, or that has the key of
// one that ships, is left out and logged.
func knownConnectors(directory string, log *slog.Logger) *connector.Registry {
	cs, errs := connector.Installed(integrationsDir(directory))
	reg, refused := connector.Builtin().With(cs...)
	if log != nil {
		for _, err := range append(errs, refused...) {
			log.Warn("an installed integration is left out", "problem", err)
		}
	}
	return reg
}

func runIntegrations(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, integrationsUsage)
		return 2
	}
	l := newLocalFlags("integrations "+args[0], stderr)
	dev := l.flags.Bool("dev", false, "install a module you are writing, from its directory")
	l.flags.Usage = func() {
		fmt.Fprint(l.flags.Output(), integrationsUsage)
		l.flags.PrintDefaults()
	}
	switch args[0] {
	case "help", "-h", "--help":
		l.flags.SetOutput(stdout)
		l.flags.Usage()
		return 0
	case "list", "install", "remove":
	default:
		fmt.Fprintf(stderr, "incentru integrations: unknown command %q\n\n%s", args[0], integrationsUsage)
		return 2
	}
	positional, code, ok := l.parse(args[1:])
	if !ok {
		return code
	}
	directory := stateDir(*l.dir, getenv)
	switch args[0] {
	case "list":
		if len(positional) > 0 {
			return complain(stderr, 2, "integrations list takes no arguments")
		}
		return integrationsList(directory, stdout, stderr)
	case "install":
		if !*dev || len(positional) != 1 {
			return complain(stderr, 2, "usage: incentru integrations install --dev <dir>")
		}
		return integrationsInstall(directory, positional[0], stdout, stderr)
	default:
		if len(positional) != 1 {
			return complain(stderr, 2, "usage: incentru integrations remove <key>")
		}
		return integrationsRemove(l, getenv, directory, positional[0], stdout, stderr)
	}
}

func integrationsList(directory string, stdout, stderr io.Writer) int {
	cs, errs := connector.Installed(integrationsDir(directory))
	for _, err := range errs {
		fmt.Fprintf(stderr, "%v\n", err)
	}
	if len(cs) == 0 {
		fmt.Fprintln(stdout, "No integrations are installed.")
		return 0
	}
	fmt.Fprintf(stdout, "%-24s %-24s %-11s %-8s %s\n", "KEY", "NAME", "KIND", "VERSION", "SOURCE")
	for _, c := range cs {
		m := connector.ModuleOf(c)
		source := "unknown"
		if in, err := readInstallation(filepath.Join(integrationsDir(directory), m.Key)); err == nil {
			source = in.Source + " " + in.From
		}
		fmt.Fprintf(stdout, "%-24s %-24s %-11s %-8s %s (not verified)\n", m.Key, m.Name, m.TheKind(), m.Version, source)
	}
	return 0
}

func readInstallation(dir string) (installation, error) {
	var in installation
	raw, err := os.ReadFile(filepath.Join(dir, installedFile))
	if err == nil {
		err = json.Unmarshal(raw, &in)
	}
	return in, err
}

func integrationsInstall(directory, from string, stdout, stderr io.Writer) int {
	from, err := filepath.Abs(from)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fsys := os.DirFS(from)
	problems := connector.CheckModule(fsys)
	for _, p := range problems {
		fmt.Fprintf(stdout, "%s: %s\n", from, p)
	}
	if connector.Failed(problems) {
		return complain(stderr, 1, "the module in %s does not pass the check; nothing was installed", from)
	}
	m, err := contract.Load(fsys, ".")
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if m.TheKind() == contract.KindBuiltin {
		return complain(stderr, 1, "a builtin module describes a connector compiled into incentru, and cannot be installed")
	}
	if _, ships := connector.Builtin().Get(m.Key); ships {
		return complain(stderr, 1, "a connector that ships with incentru has the key %q: give the module another key", m.Key)
	}
	c, err := connector.FromModule(m)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	files := []string{contract.File}
	if p, ok := contract.LocalPath(m.Logo); ok {
		files = append(files, p)
	}
	if m.TheKind() == contract.KindWasm {
		files = append(files, contract.WasmFile)
	}
	tests, _ := fs.Glob(fsys, "tests/*.json")
	files = append(files, tests...)

	root := integrationsDir(directory)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	tmp, err := os.MkdirTemp(root, "."+m.Key+"-")
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	defer os.RemoveAll(tmp)
	for _, f := range files {
		raw, err := fs.ReadFile(fsys, f)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		dest := filepath.Join(tmp, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if err := os.WriteFile(dest, raw, 0o600); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	in := installation{Source: "dev", From: from, Installed: time.Now().UTC().Truncate(time.Second),
		Digest: hex.EncodeToString(connector.NewRegistry(c).Declared()[0].GetDigest())}
	raw, _ := json.MarshalIndent(in, "", "  ")
	if err := os.WriteFile(filepath.Join(tmp, installedFile), append(raw, '\n'), 0o600); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	dest := filepath.Join(root, m.Key)
	if err := os.RemoveAll(dest); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "Installed %s %s from %s. It is not verified. Restart a running node to use it.\n",
		m.Key, m.Version, from)
	return 0
}

func integrationsRemove(l localFlags, getenv func(string) string, directory, key string, stdout, stderr io.Writer) int {
	if strings.ContainsAny(key, `/\`) || key == "." || key == ".." || strings.HasPrefix(key, ".") {
		return complain(stderr, 2, "%q is not a connector key", key)
	}
	dir := filepath.Join(integrationsDir(directory), key)
	if _, err := os.Stat(path.Join(dir, contract.File)); errors.Is(err, fs.ErrNotExist) {
		return complain(stderr, 1, "no integration %s is installed", key)
	}
	_, data, _, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	var using []string
	for _, c := range data.Connections {
		if c.Connector == key {
			using = append(using, c.Name)
		}
	}
	if len(using) > 0 {
		slices.Sort(using)
		return complain(stderr, 1, "the connections %s use %s: remove them first (incentru connection remove <name>)",
			strings.Join(using, ", "), key)
	}
	if err := os.RemoveAll(dir); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "Removed %s.\n", key)
	return 0
}
