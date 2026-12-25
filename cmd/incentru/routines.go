// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"text/tabwriter"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/routines"
)

const routinesUsage = `Usage: incentru routines <command> [flags]

A routine is something incentru does by itself: checks on a schedule, such as the morning
check, or "when this happens, do that", such as posting big orders to a channel. A routine
that would change something waits for your OK first, unless you turn that off for it.

Commands:
  list [--json]              your routines, whether they are on, and their last run
  show <routine>             a routine as it is written, and its last runs
  ready [--json]             the ready-made routines
  on <routine>               turn a routine on; for a ready-made one, its key, with
      --input key=value      an input it asks for; repeat for each
  off <routine>              turn a routine off
  run <routine>              run a routine now
  runs [<routine>] [--json]  recent runs
  approve <run>              say OK to the change a run waits for
  decline <run>              say no to it
  check <file>               check a routine written as a file

Flags:
  --state-dir <dir>          the state directory

Routines run while the Client or 'incentru up' runs. Routines can also be written as files,
one routine in each .json file of routines.d in the state directory or next to the locks
file; the file's name is the routine's id.
`

func runRoutinesCmd(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, routinesUsage)
		return 2
	}
	cmd := args[0]
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Fprint(stdout, routinesUsage)
		return 0
	}
	l := newLocalFlags("routines "+cmd, stderr)
	asJSON := l.flags.Bool("json", false, "print JSON")
	var inputs repeated
	l.flags.Var(&inputs, "input", "an input, as key=value")
	positional, code, ok := l.parse(args[1:])
	if !ok {
		return code
	}
	if cmd == "check" {
		if len(positional) != 1 {
			return complain(stderr, 2, "name the file: incentru routines check <file>")
		}
		r, err := routines.CheckFile(positional[0])
		if err != nil {
			return complain(stderr, 1, "%s: %v", positional[0], err)
		}
		fmt.Fprintf(stdout, "%s is a good routine: %s.\n", positional[0], routines.WhenWords(r).English())
		return 0
	}
	directory := stateDir(*l.dir, getenv)
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if cmd == "on" || cmd == "run" {
		if err := ensureLocalKey(directory); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	te, err := newTaskEngine(directory, *l.locksFile, getenv, log, nil, nil)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	e, err := newRoutineEngine(directory, *l.locksFile, getenv, log, te, nil, false)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	lang := i18n.English
	one := func(what string) (string, bool) {
		if len(positional) != 1 {
			complain(stderr, 2, "name the %s: incentru routines %s <%s>", what, cmd, what)
			return "", false
		}
		return positional[0], true
	}
	switch cmd {
	case "list":
		items, err := e.List()
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if *asJSON {
			var out []any
			for _, it := range items {
				out = append(out, routineSummary(lang, e, it))
			}
			return printJSON(stdout, stderr, out)
		}
		if len(items) == 0 {
			fmt.Fprintln(stdout, "No routines yet. See the ready-made ones with: incentru routines ready")
			return 0
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ROUTINE\tON\tWHEN\tLAST RUN")
		for _, it := range items {
			on := "on"
			switch {
			case it.Problem != "":
				on = "cannot run: " + it.Problem
			case !it.On:
				on = "off"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.ID, on, routines.WhenWords(it.Routine).English(), e.LastWords(lang, it.Last))
		}
		return flushed(tw, stderr)
	case "show":
		id, ok := one("routine")
		if !ok {
			return 2
		}
		it, err := e.Get(id)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		raw, _ := json.MarshalIndent(it.Routine, "", "  ")
		fmt.Fprintf(stdout, "%s: %s. %s.\n", it.Name, routines.WhenWords(it.Routine).English(), e.LastWords(lang, it.Last))
		if it.File != "" {
			fmt.Fprintf(stdout, "Written in %s.\n", it.File)
		}
		if it.Ask {
			fmt.Fprintln(stdout, "A change it makes waits for your OK.")
		}
		fmt.Fprintf(stdout, "%s\n", raw)
		for i, r := range e.Runs(id) {
			if i == 10 {
				break
			}
			fmt.Fprintf(stdout, "%s  %s  %s\n", r.ID, r.Started.Local().Format("2006-01-02 15:04"), e.Headline(lang, r))
		}
		return 0
	case "ready":
		out, err := readyRoutines(ctx, lang, e, te)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if *asJSON {
			return printJSON(stdout, stderr, out)
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "KEY\tNAME\tON\tWHAT IT DOES")
		for _, r := range out {
			on := "off"
			switch {
			case r.On:
				on = "on"
			case !r.Available:
				on = "needs a system"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Key, r.Name, on, r.Description)
		}
		return flushed(tw, stderr)
	case "on", "off":
		id, ok := one("routine")
		if !ok {
			return 2
		}
		if _, err := e.Get(id); err != nil && cmd == "on" && contract.ReadyRoutineByKey(id) != nil {
			in := map[string]any{}
			for _, kv := range inputs {
				k, v, found := strings.Cut(kv, "=")
				if !found {
					return complain(stderr, 2, "--input is key=value, such as --input amount=500")
				}
				in[k] = v
			}
			r, err := e.FromReady(id, in)
			if err != nil {
				return complain(stderr, 1, "%v", err)
			}
			fmt.Fprintf(stdout, "%s is on, as %s: %s.\n", r.Name, r.ID, routines.WhenWords(r).English())
			return 0
		}
		if err := e.SetOn(id, cmd == "on"); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintf(stdout, "%s is %s.\n", id, cmd)
		return 0
	case "run":
		id, ok := one("routine")
		if !ok {
			return 2
		}
		r, err := e.RunNow(ctx, id)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return printRoutineRun(stdout, stderr, lang, e, r, *asJSON)
	case "runs":
		id := ""
		if len(positional) == 1 {
			id = positional[0]
		}
		runs := e.Runs(id)
		if *asJSON {
			var out []any
			for _, r := range runs {
				out = append(out, routineRun(lang, e, r))
			}
			return printJSON(stdout, stderr, out)
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "RUN\tROUTINE\tSTARTED\tWHAT CAME OF IT")
		for _, r := range runs {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.ID, r.Name, r.Started.Local().Format("2006-01-02 15:04"), e.Headline(lang, r))
		}
		return flushed(tw, stderr)
	case "approve", "decline":
		id, ok := one("run")
		if !ok {
			return 2
		}
		r, err := e.Decide(ctx, id, cmd == "approve")
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return printRoutineRun(stdout, stderr, lang, e, r, *asJSON)
	}
	fmt.Fprint(stderr, routinesUsage)
	return 2
}

func printRoutineRun(stdout, stderr io.Writer, lang string, e *routines.Engine, r *routines.Run, asJSON bool) int {
	v := routineRun(lang, e, r)
	if asJSON {
		return printJSON(stdout, stderr, v)
	}
	fmt.Fprintf(stdout, "%s: %s\n", v.Name, v.Headline)
	if v.Note != "" {
		fmt.Fprintln(stdout, v.Note)
	}
	for _, f := range v.Found {
		fmt.Fprintf(stdout, "- %s\n", f.Says)
	}
	for _, d := range v.Did {
		fmt.Fprintf(stdout, "- %s\n", d)
	}
	if v.State == routines.StateWaiting {
		fmt.Fprintf(stdout, "Say OK with: incentru routines approve %s\n", v.ID)
	}
	if v.List != "" {
		if p, err := e.ListPath(v.List); err == nil {
			fmt.Fprintf(stdout, "The list is in %s\n", p)
		}
	}
	return 0
}

func flushed(tw *tabwriter.Writer, stderr io.Writer) int {
	if err := tw.Flush(); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	return 0
}
