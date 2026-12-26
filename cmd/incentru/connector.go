// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/version"
)

const connectorUsage = `Usage: incentru connector <command>

Commands:
  check [--strict] [<dir>...]
                    Check connector modules against the connector contract: each <dir> holds a
                    connector.json. With no <dir>, check every connector bundled with incentru.
                    Exits 1 when a module has an error; with --strict, also when it has a
                    warning.
  test [--live] [--env-file <file>] [--require-coverage] [--json] <dir>
                    Check a module and run its tests: the fixtures in tests/*.json, against a
                    local server; with --live, also the scenarios in tests/live/*.json, against
                    the system the environment file names. Live scenarios create and delete
                    objects: use a test system. --require-coverage fails when an action is
                    called by no fixture or scenario. Exits 1 when a test fails.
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
	case "test":
		return connectorTest(args[1:], stdout, stderr, getenv)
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
	strict := slices.Contains(dirs, "--strict")
	dirs = slices.DeleteFunc(slices.Clone(dirs), func(d string) bool { return d == "--strict" })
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
		if len(dirs) == 0 {
			problems = connector.Released(problems)
		}
		for _, p := range problems {
			fmt.Fprintf(stdout, "%s: %s\n", t.name, p)
		}
		if connector.Failed(problems) || strict && len(problems) > 0 {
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

// testReport is what `connector test --json` prints.
type testReport struct {
	Key      string                    `json:"key"`
	Version  string                    `json:"version"`
	Kind     string                    `json:"kind"`
	Language int                       `json:"language,omitempty"`
	Host     int                       `json:"host,omitempty"`
	Incentru string                    `json:"incentru"`
	Started  string                    `json:"started"`
	Passed   bool                      `json:"passed"`
	Problems []moduleProblem           `json:"problems"`
	Fixtures []connector.FixtureResult `json:"fixtures"`
	Live     []connector.LiveResult    `json:"live"`
	Coverage struct {
		Covered []string `json:"covered"`
		Missing []string `json:"missing"`
	} `json:"coverage"`
}

type moduleProblem struct {
	Severity string `json:"severity"`
	Where    string `json:"where,omitempty"`
	Message  string `json:"message"`
}

func connectorTest(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	f := flag.NewFlagSet("connector test", flag.ContinueOnError)
	f.SetOutput(stderr)
	live := f.Bool("live", false, "also run the live scenarios in tests/live")
	envFile := f.String("env-file", "", "a file of NAME=value lines for the live scenarios")
	asJSON := f.Bool("json", false, "print the result as JSON")
	requireCoverage := f.Bool("require-coverage", false, "fail when an action is called by no test")
	if err := f.Parse(args); err != nil {
		return 2
	}
	if f.NArg() != 1 {
		fmt.Fprintf(stderr, "incentru connector test: name one module directory\n\n%s", connectorUsage)
		return 2
	}
	var env map[string]string
	if *envFile != "" {
		b, err := os.ReadFile(*envFile)
		if err == nil {
			env, err = connector.ParseEnv(b)
		}
		if err != nil {
			fmt.Fprintf(stderr, "incentru connector test: %s: %v\n", *envFile, err)
			return 2
		}
	}
	dir := f.Arg(0)
	fsys := os.DirFS(dir)
	r := testReport{Incentru: version.Version, Started: time.Now().UTC().Format(time.RFC3339),
		Problems: []moduleProblem{}, Fixtures: []connector.FixtureResult{}, Live: []connector.LiveResult{}}
	problems, fixtures := connector.CheckModuleFixtures(fsys)
	r.Fixtures = append(r.Fixtures, fixtures...)
	for _, p := range problems {
		r.Problems = append(r.Problems, moduleProblem{p.Severity, p.Where, p.Message})
	}
	r.Passed = !connector.Failed(problems)
	if m, err := contract.Load(fsys, "."); err == nil {
		r.Key, r.Version, r.Kind, r.Language, r.Host = m.Key, m.Version, m.Kind, m.Language, m.Host
		r.Coverage.Covered, r.Coverage.Missing = connector.Coverage(fsys, m)
		if r.Coverage.Covered == nil {
			r.Coverage.Covered = []string{}
		}
		if r.Coverage.Missing == nil {
			r.Coverage.Missing = []string{}
		}
		if *requireCoverage && len(r.Coverage.Missing) > 0 {
			r.Passed = false
		}
	}
	if *live && r.Passed {
		results, err := connector.RunLive(context.Background(), fsys, env, getenv)
		if err != nil {
			r.Problems = append(r.Problems, moduleProblem{Severity: "error", Message: err.Error()})
			r.Passed = false
		}
		for _, l := range results {
			r.Live = append(r.Live, l)
			if !l.OK {
				r.Passed = false
			}
		}
	}
	if *asJSON {
		b, _ := json.MarshalIndent(r, "", "  ")
		fmt.Fprintf(stdout, "%s\n", b)
	} else {
		printTest(stdout, dir, &r, *live)
	}
	if !r.Passed {
		return 1
	}
	return 0
}

func printTest(w io.Writer, dir string, r *testReport, live bool) {
	name := cmp.Or(r.Key, dir)
	for _, p := range r.Problems {
		fmt.Fprintf(w, "%s: %s\n", name, connector.Problem{Severity: p.Severity, Where: p.Where, Message: p.Message})
	}
	ok := func(b bool) string {
		if b {
			return "ok  "
		}
		return "FAIL"
	}
	for _, f := range r.Fixtures {
		fmt.Fprintf(w, "%s %s\n", ok(f.OK), f.File)
	}
	for _, l := range r.Live {
		fmt.Fprintf(w, "%s %s\n", ok(l.OK), l.File)
		if l.Error != "" {
			fmt.Fprintf(w, "       %s\n", l.Error)
		}
		for i, steps := range [][]connector.StepResult{l.Steps, l.Cleanup} {
			for _, s := range steps {
				what := cmp.Or(s.Action, s.Op)
				if s.DryRun {
					what += " (dry run)"
				}
				label := strings.TrimSpace(ok(s.OK)) + " step"
				if i == 1 {
					// A cleanup step that fails does not fail the scenario.
					label = map[bool]string{true: "ok cleanup", false: "warning: cleanup"}[s.OK]
				}
				line := fmt.Sprintf("       %s %d %s %dms", label, s.N, what, s.MS)
				if s.Error != "" {
					line += ": " + s.Error
				}
				fmt.Fprintln(w, line)
			}
		}
	}
	if live && len(r.Live) == 0 && r.Passed {
		fmt.Fprintf(w, "%s has no live scenarios in %s\n", name, connector.LiveGlob)
	}
	if len(r.Coverage.Missing) > 0 {
		fmt.Fprintf(w, "no test calls %s\n", strings.Join(r.Coverage.Missing, ", "))
	}
	if r.Passed {
		fmt.Fprintf(w, "ok %s\n", name)
	} else {
		fmt.Fprintf(w, "FAIL %s\n", name)
	}
}
