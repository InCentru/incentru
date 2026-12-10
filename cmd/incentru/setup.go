// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"text/tabwriter"

	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/fileutil"
)

const setupUsage = `Usage: incentru setup [<tool>] [options]

Prints how to add incentru to an AI tool as an MCP server, or with --write adds it to the tool's
configuration file. With no tool, lists the tools. A file that is changed is first copied to
<file>.bak; other servers and settings in it are kept, though JSON keys come out sorted, and a
file with comments is left alone. For a tool whose permission rules incentru knows, --write also
lets incentru's reads run without asking; changes still ask.

Options:
`

// aitoolsEnv is where this machine's AI tools keep their files.
func aitoolsEnv(getenv func(string) string) aitools.Env {
	home, _ := os.UserHomeDir()
	config, _ := os.UserConfigDir()
	return aitools.Env{GOOS: runtime.GOOS, Home: home, ConfigDir: config, AppData: getenv("APPDATA"),
		CodexHome: getenv("CODEX_HOME"), LocalAppData: getenv("LOCALAPPDATA")}
}

func toolIDs() string {
	var ids []string
	for _, t := range aitools.Tools() {
		ids = append(ids, t.ID)
	}
	return strings.Join(ids, ", ")
}

func runSetup(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("setup", stderr)
	write := l.flags.Bool("write", false, "add incentru to the tool's configuration file instead of printing it")
	project := l.flags.Bool("project", false, "with --write, use the file in this directory's project rather than the one for every project")
	file := l.flags.String("file", "", "with --write, the configuration file to change")
	command := l.flags.String("command", "", "the command the tool runs (default: this program's absolute path)")
	l.flags.Usage = func() {
		fmt.Fprint(stderr, setupUsage)
		l.flags.PrintDefaults()
		fmt.Fprintf(stderr, "\nTools: %s\n", toolIDs())
	}
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	env := aitoolsEnv(getenv)
	if len(positional) == 0 {
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		for _, t := range aitools.Tools() {
			where := "paste or run what it prints"
			if t.UserFile != nil {
				where = t.UserFile(env)
			} else if t.ProjectFile != "" {
				where = t.ProjectFile + " in a project"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\n", t.ID, t.Name, where)
		}
		w.Flush()
		fmt.Fprintln(stdout, "\nRun \"incentru setup <tool>\" to see how, or add --write to do it.")
		return 0
	}
	if len(positional) > 1 {
		return complain(stderr, 2, "setup takes one tool")
	}
	t, found := aitools.Find(positional[0])
	if !found {
		return complain(stderr, 2, "unknown tool %q; choose one of: %s", positional[0], toolIDs())
	}
	srv, err := mcpServer(stateDir(*l.dir, getenv), *l.dir != "" || getenv("INCENTRU_STATE_DIR") != "", *l.locksFile, *command)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if !*write {
		printSetup(stdout, t, srv, env)
		return 0
	}

	target := *file
	switch {
	case target != "":
	case *project:
		if t.ProjectFile == "" {
			return complain(stderr, 1, "%s has no project file; run without --project", t.Name)
		}
		target = filepath.FromSlash(t.ProjectFile)
	case t.UserFile != nil:
		target = t.UserFile(env)
	default:
		msg := t.Unwritable
		if add := t.AddCommand(srv, runtime.GOOS); add != "" {
			msg += "; run:\n\n  " + add + "\n"
			if t.ProjectFile != "" {
				msg += "\nor use --project to write " + t.ProjectFile
			}
		} else if t.ProjectFile != "" {
			msg += "; use --project to write " + t.ProjectFile
		} else {
			msg += ":\n\n" + t.Snippet(srv)
		}
		if t.AllowUserFile != nil {
			msg += "\n\n" + allowText(t, t.AllowUserFile(env))
		}
		return complain(stderr, 1, "%s", msg)
	}
	changed, err := writeToolConfig(t, srv, target)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if !changed {
		fmt.Fprintf(stdout, "Already set up in %s\n", target)
	} else {
		fmt.Fprintf(stdout, "Added incentru to %s\nRestart %s, or reload its MCP servers, to use it.\n", target, t.Name)
	}
	clientSetup(stateDir(*l.dir, getenv), *l.dir != "" || getenv("INCENTRU_STATE_DIR") != "", stdout, stderr)
	if *file != "" {
		return 0
	}
	return writeAllow(t, *project, env, stdout, stderr)
}

// writeAllow adds the rules that let incentru's reads run without asking to the tool's settings
// file for the project or for every project, when incentru knows where they go.
func writeAllow(t aitools.Tool, project bool, env aitools.Env, stdout, stderr io.Writer) int {
	target := ""
	switch {
	case project && t.AllowProjectFile != "":
		target = filepath.FromSlash(t.AllowProjectFile)
	case !project && t.AllowUserFile != nil:
		target = t.AllowUserFile(env)
	default:
		fmt.Fprintf(stdout, "\n%s\n", aitools.AllowAdvice)
		return 0
	}
	changed, err := writeAllowFile(t, target)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if changed {
		fmt.Fprintf(stdout, "Let incentru's reads run without asking in %s\n", target)
	}
	return 0
}

// writeToolConfig adds incentru to the tool's configuration file target, and says whether the
// file changed.
func writeToolConfig(t aitools.Tool, srv aitools.Server, target string) (bool, error) {
	existing, mode, err := readConfig(target)
	if err != nil {
		return false, err
	}
	out, changed, err := t.Merge(existing, srv)
	if err != nil {
		return false, fmt.Errorf("%s %v; add this by hand:\n\n%s", target, err, t.Snippet(srv))
	}
	if !changed {
		return false, nil
	}
	return true, writeConfig(target, existing, out, mode)
}

// writeAllowFile adds the rules that let incentru's reads run without asking to the tool's
// settings file target, and says whether the file changed.
func writeAllowFile(t aitools.Tool, target string) (bool, error) {
	existing, mode, err := readConfig(target)
	if err != nil {
		return false, err
	}
	out, changed, err := t.MergeAllow(existing)
	if err != nil {
		return false, fmt.Errorf("%s %v; %s", target, err, allowText(t, target))
	}
	if !changed {
		return false, nil
	}
	return true, writeConfig(target, existing, out, mode)
}

// writeGuide adds the guide for AI tools to the rules file path, between markers so a later
// call replaces it, and says whether the file changed.
func writeGuide(path string) (bool, error) {
	existing, mode, err := readConfig(path)
	if err != nil {
		return false, err
	}
	out, changed := aitools.MergeGuide(existing)
	if !changed {
		return false, nil
	}
	if mode == 0 {
		mode = 0o644
	}
	dir, name := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	return true, fileutil.WriteAtomic(dir, name, out, mode)
}

// allowText says how to let reads run without asking: the rules and the file they go in.
func allowText(t aitools.Tool, file string) string {
	raw, _ := json.Marshal(t.AllowRules())
	return fmt.Sprintf("To let reads run without asking, add these rules to \"permissions\": {\"allow\": [...]} in %s:\n\n  %s",
		file, raw)
}

func printSetup(stdout io.Writer, t aitools.Tool, srv aitools.Server, env aitools.Env) {
	fmt.Fprintf(stdout, "%s: %s\n", t.Name, t.How)
	if add := t.AddCommand(srv, runtime.GOOS); add != "" {
		fmt.Fprintf(stdout, "\n  %s\n", add)
	}
	var files []string
	if t.ProjectFile != "" {
		files = append(files, filepath.FromSlash(t.ProjectFile)+" (this project)")
	}
	if t.UserFile != nil {
		files = append(files, t.UserFile(env)+" (every project)")
	}
	if len(files) > 0 {
		fmt.Fprintf(stdout, "\nFile: %s\n", strings.Join(files, ", or "))
	}
	fmt.Fprintf(stdout, "\n%s\n", strings.TrimRight(t.Snippet(srv), "\n"))
	switch {
	case t.UserFile != nil:
		fmt.Fprintf(stdout, "\nOr run \"incentru setup %s --write\" to add it for you.\n", t.ID)
	case t.ProjectFile != "":
		fmt.Fprintf(stdout, "\nOr run \"incentru setup %s --write --project\" in your project to add it for you.\n", t.ID)
	}
	if t.AllowProjectFile != "" {
		fmt.Fprintf(stdout, "\n%s\n", allowText(t, filepath.FromSlash(t.AllowProjectFile)+" (this project)"))
	} else {
		fmt.Fprintf(stdout, "\n%s\n", aitools.AllowAdvice)
	}
}

// readConfig reads a configuration file and its mode; a missing file is empty.
func readConfig(path string) ([]byte, fs.FileMode, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	return data, info.Mode().Perm(), nil
}

// writeConfig replaces a file atomically, first copying an existing one to <file>.bak. A new
// file and its directories are owner-only.
func writeConfig(path string, old, data []byte, mode fs.FileMode) error {
	dir, name := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if mode == 0 {
		mode = 0o600
	}
	if old != nil {
		if err := fileutil.WriteAtomic(dir, name+".bak", old, mode); err != nil {
			return fmt.Errorf("%s cannot be backed up: %w", path, err)
		}
	}
	return fileutil.WriteAtomic(dir, name, data, mode)
}

const instructionsUsage = `Usage: incentru instructions [--write] [--file FILE]

Prints a short guide for an AI tool's rules file: reach your systems through incentru, pass
placeholders back as they are, and try changes with dry_run first. With --write it is added to
FILE (default AGENTS.md here), between markers so a later run replaces it. Any rules file works,
for example AGENTS.md, CLAUDE.md, GEMINI.md, .cursor/rules/incentru.mdc or
.github/copilot-instructions.md.

Options:
`

func runInstructions(args []string, stdout, stderr io.Writer) int {
	l := localFlags{flags: flag.NewFlagSet("instructions", flag.ContinueOnError)}
	l.flags.SetOutput(stderr)
	write := l.flags.Bool("write", false, "add the guide to a rules file instead of printing it")
	file := l.flags.String("file", "AGENTS.md", "with --write, the rules file")
	l.flags.Usage = func() {
		fmt.Fprint(stderr, instructionsUsage)
		l.flags.PrintDefaults()
	}
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "instructions takes no arguments")
	}
	if !*write {
		fmt.Fprint(stdout, aitools.Guide)
		return 0
	}
	changed, err := writeGuide(*file)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if !changed {
		fmt.Fprintf(stdout, "Already in %s\n", *file)
		return 0
	}
	fmt.Fprintf(stdout, "Added the incentru guide to %s\n", *file)
	return 0
}

// clientSetup is replaced in tests, which use no service manager.
var clientSetup = setUpBackgroundClient

// setUpBackgroundClient runs the Client in the background for this user, when it is not set up
// already and there is a service manager for it, so the links an AI session gives open.
func setUpBackgroundClient(dir string, explicitDir bool, stdout, stderr io.Writer) {
	if explicitDir || os.Geteuid() == 0 || background.Installed(userService(stderr)) {
		return
	}
	started, err := installClient(context.Background(), dir, stderr)
	if errors.Is(err, background.ErrUnsupported) {
		return
	}
	if err == nil && !started {
		err = spawnClient(dir)
	}
	if err != nil {
		fmt.Fprintf(stderr, "incentru: the Client cannot run in the background (%v); 'incentru' starts it when it is needed\n", err)
		return
	}
	fmt.Fprintln(stdout, "The InCentru Client runs in the background; run 'incentru' to open it.")
}
