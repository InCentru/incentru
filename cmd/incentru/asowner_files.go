// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/applyfile"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/service"
)

// namedFiles are the files root's process opens for the command in args: those root names there,
// each for the one use the command has for it. A setting of a system, such as the folder a
// connection reads, is not one of them. steered says whether the user the command runs as can
// choose what is in a file.
func namedFiles(args []string, getenv func(string) string, steered func(string) bool) []named.Rule {
	if len(args) == 0 {
		return nil
	}
	var rules []named.Rule
	allow := func(may named.May, paths ...string) {
		for _, p := range paths {
			if p != "" && p != "-" {
				rules = append(rules, named.Rule{Path: p, May: may})
			}
		}
	}
	command, rest, sub := args[0], args[1:], ""
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		sub, rest = rest[0], rest[1:]
	}
	flag := func(name string) []string { return flagValues(rest, name) }

	locksFile, _ := lockFile(flagValue(args, "locks-file"), getenv)
	allow(named.Read, locksFile)
	switch command {
	case "up":
		allow(named.Read, flagValues(args[1:], "setup-key-file")...)
	case "apply":
		for _, p := range flagValues(args[1:], "f") {
			files := appliedFiles(p)
			allow(named.Read, p)
			allow(named.Read, files...)
			allow(named.Read, secretFiles(files, steered)...)
		}
	case "connection":
		for _, v := range flag("secret-file") {
			if _, path, err := splitField("secret-file", v); err == nil {
				allow(named.Read, path)
			}
		}
		allow(named.Read, flag("description-file")...)
		allow(named.Read, flag("openapi")...)
		if sub == "add-many" {
			allow(named.Read, plainArgs(rest)...)
		}
	case "data":
		allow(named.Read, flag("passphrase-file")...)
		switch sub {
		case "export":
			allow(named.Write, plainArgs(rest)...)
		case "import":
			allow(named.Read, plainArgs(rest)...)
		}
	case "tasks":
		allow(named.Read, flag("rows")...)
		allow(named.Read, flag("file")...)
		allow(named.New, flag("save")...)
		allow(named.Write, flag("out")...)
		if sub == "check" {
			allow(named.Read, plainArgs(rest)...)
		}
	case "files":
		switch sub {
		case "add":
			allow(named.Read, plainArgs(rest)...)
		case "save":
			allow(named.New, flag("to")...)
		}
	case "routines":
		if sub == "check" {
			allow(named.Read, plainArgs(rest)...)
		}
	case "checkup":
		allow(named.Write, flagValues(args[1:], "pdf")...)
	case "clients":
		allow(named.Write, flag("pdf")...)
	case "activity":
		allow(named.Append, flag("output")...)
		allow(named.Read, flag("cursor")...)
		allow(named.Replace, flag("cursor")...)
		for _, name := range []string{"syslog-ca", "syslog-cert", "syslog-key"} {
			allow(named.Read, flag(name)...)
		}
	case "integrations":
		allow(named.Write, flag("out")...)
		if sub != "install" {
			break
		}
		for _, p := range plainArgs(rest) {
			if hasFlag(rest, "dev") {
				allow(named.Tree, p)
			} else if base, ok := strings.CutSuffix(p, ".tar.gz"); ok {
				allow(named.Read, p, base+".release.json", base+".release.json.sig")
			}
		}
	case "server":
		allow(named.Read, service.EnvPath)
	}
	return rules
}

// plainArgs are the arguments that are no flags. The value of a flag that stands on its own is
// among them: it is on root's command line as well.
func plainArgs(args []string) []string {
	return slices.DeleteFunc(slices.Clone(args), func(a string) bool { return strings.HasPrefix(a, "-") })
}

// hasFlag reports whether the flag name, which needs no value, is given in args.
func hasFlag(args []string, name string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		a, _, _ = strings.Cut(a, "=")
		return a == "-"+name || a == "--"+name
	})
}

// appliedFiles are the files `apply -f path` reads: path, or those in it when it is a folder.
func appliedFiles(path string) []string {
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return []string{path}
	}
	entries, _ := os.ReadDir(path)
	var files []string
	for _, e := range entries {
		if applyfile.Reads(e.Name()) {
			files = append(files, filepath.Join(path, e.Name()))
		}
	}
	return files
}

// secretFiles are the files the applied files take secrets from. They are not on the command line,
// so only a file that the user the command runs as could not write counts: they could name any file
// of root's there and find what is in it among their systems' secrets. A pipe can be read once, by
// the command.
func secretFiles(files []string, steered func(string) bool) []string {
	var out []string
	for _, path := range files {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || steered(path) {
			continue
		}
		f, err := applyfile.ReadPath(path, nil)
		if err != nil {
			continue // the command says what is wrong with it
		}
		for _, s := range f.Systems {
			for _, src := range s.Secrets {
				out = append(out, src.File)
			}
		}
	}
	return out
}
