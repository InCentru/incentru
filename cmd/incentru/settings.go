// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/reveal"
)

const settingsUsage = `Usage: incentru settings [masking|history|reveal [options]]

With no command, prints this node's own settings. Once the node is enrolled, the control plane's
settings take their place while it runs; these stay as they are.

  settings masking [--level L] [--plain a,b] [--exception field=rule[@connection]]... [--clear-exceptions]
      What the node may hand to a model. The level is layout, masked or real; a rule is never,
      standin, record or real. record sends a free text with the names its own record holds
      replaced by their placeholders. Neither may be looser than the masking floor the owner locked.

  settings history [--keep-days N] [--max-mb M]
      How long (default 30 days, 0 turns it off) and how much (default 1024 MB) of sealed run data
      the node keeps in its state directory. Takes effect at the next start.

  settings reveal [--keep-hours N] [--clear]
      How long (default 24 hours, 0 keeps nothing, at most 720) the Client can show what AI sessions
      worked on with the real values filled in. --keep-hours 0 and --clear delete what is kept.
      With no option, prints the current setting.
`

func runSettings(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) > 0 {
		switch args[0] {
		case "masking":
			return settingsMasking(args[1:], stdout, stderr, getenv)
		case "history":
			return settingsHistory(args[1:], stdout, stderr, getenv)
		case "reveal":
			return settingsReveal(args[1:], stdout, stderr, getenv)
		case "help", "-h", "--help":
			fmt.Fprint(stdout, settingsUsage)
			return 0
		}
		if !strings.HasPrefix(args[0], "-") {
			fmt.Fprintf(stderr, "incentru: unknown settings command %q\n\n%s", args[0], settingsUsage)
			return 2
		}
	}
	l := newLocalFlags("settings", stderr)
	if _, code, ok := l.parse(args); !ok {
		return code
	}
	_, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	inForce, err := ownerLocks(*l.locksFile, directory, getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	printSettings(stdout, data, inForce.MaskingFloor)
	return 0
}

func printSettings(w io.Writer, data local.Data, floor string) {
	m := data.Settings.Masking
	fmt.Fprintf(w, "masking:        %s\n", maskingSummary(m))
	fmt.Fprintf(w, "run history:    %s\n", historyLine(data.Settings.History))
	fmt.Fprintf(w, "reveals:        %s\n", revealLine(data.Settings))
	if m != nil && len(m.PlainFields) > 0 {
		fmt.Fprintf(w, "plain fields:   %s\n", strings.Join(m.PlainFields, ", "))
	}
	if m != nil {
		for _, e := range m.Exceptions {
			where := "on every connection"
			if e.ConnectionID != "" {
				where = "on " + e.ConnectionID
				if i := data.FindID(e.ConnectionID); i >= 0 {
					where = "on " + data.Connections[i].Name
				}
			}
			fmt.Fprintf(w, "exception:      %s=%s %s\n", e.Field, e.Rule, where)
		}
	}
	if floor == "" {
		fmt.Fprintln(w, "masking floor:  none")
		return
	}
	fmt.Fprintf(w, "masking floor:  %s (locked by the owner)\n", floor)
}

func settingsMasking(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings masking", stderr)
	level := l.flags.String("level", "", "layout, masked or real")
	plain := l.flags.String("plain", "", "field names that identify nobody, comma-separated; replaces the list (\"\" clears it)")
	var exceptions multi
	l.flags.Var(&exceptions, "exception", "field=rule[@connection]: a rule (never, standin, record, real) for one field, "+
		"on one connection or every one (repeatable)")
	clearExceptions := l.flags.Bool("clear-exceptions", false, "remove the exceptions kept so far")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "settings masking takes options only, not %q", positional[0])
	}
	given := map[string]bool{}
	l.flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if !given["level"] && !given["plain"] && !given["exception"] && !given["clear-exceptions"] {
		return complain(stderr, 2, "give --level, --plain, --exception or --clear-exceptions")
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}

	m := local.Masking{Level: masking.Masked}
	if data.Settings.Masking != nil {
		m = *data.Settings.Masking
		m.Exceptions = slices.Clone(m.Exceptions)
	}
	if given["level"] {
		if !masking.ValidLevel(*level) {
			return complain(stderr, 2, "the level must be %s, %s or %s", masking.Layout, masking.Masked, masking.Real)
		}
		m.Level = *level
	}
	if given["plain"] {
		m.PlainFields = nil
		for _, f := range strings.Split(*plain, ",") {
			if f = strings.ToLower(strings.TrimSpace(f)); f != "" {
				m.PlainFields = append(m.PlainFields, f)
			}
		}
	}
	if *clearExceptions {
		m.Exceptions = nil
	}
	for _, e := range exceptions {
		field, rest, ok := strings.Cut(e, "=")
		field = strings.ToLower(strings.TrimSpace(field))
		rule, conn, _ := strings.Cut(rest, "@")
		if !ok || field == "" {
			return complain(stderr, 2, "--exception takes field=rule[@connection], not %q", e)
		}
		if !masking.ValidRule(rule) {
			return complain(stderr, 2, "the rule in %q must be %s, %s, %s or %s", e, masking.Never, masking.Standin,
				masking.Record, masking.Real)
		}
		x := local.Exception{Field: field, Rule: rule}
		if conn != "" {
			i := data.Find(conn)
			if i < 0 {
				return complain(stderr, 1, "there is no local connection called %q", conn)
			}
			x.ConnectionID = data.Connections[i].ID
		}
		m.Exceptions = append(m.Exceptions, x)
	}

	floor, err := checkMaskingFloor(m, directory, *l.locksFile, getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	data.Settings.Masking = &m
	if err := store.Save(data); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	printSettings(stdout, data, floor)
	return 0
}

// checkMaskingFloor refuses masking settings looser than the owner's masking floor, recording the
// refusal as a lockRefusal. It returns the floor, which is empty when the owner set none.
func checkMaskingFloor(m local.Masking, directory, locksFile string, getenv func(string) string) (string, error) {
	inForce, err := ownerLocks(locksFile, directory, getenv)
	if err != nil {
		return "", err
	}
	if over := masking.From(m.Proto(), inForce.MaskingFloor).Loosened(); len(over) > 0 {
		what := "masking looser than " + inForce.MaskingFloor + ": " + strings.Join(over, ", ")
		locks.NewRecorder(directory, quietLog()).Record(locks.Refusal{Lock: locks.MaskingFloor, What: what})
		return "", lockRefusal{fmt.Errorf("this node's owner locked %s: %s", locks.MaskingFloor, what)}
	}
	return inForce.MaskingFloor, nil
}

// historyLine is the settings line for run history.
func historyLine(h *local.History) string {
	keepDays, maxMB := historyLimits(h)
	if keepDays == 0 {
		return "off"
	}
	return fmt.Sprintf("kept %d days, at most %d MB", keepDays, maxMB)
}

func settingsHistory(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings history", stderr)
	keepDays := l.flags.Int("keep-days", 0, "days of run history to keep; 0 turns it off")
	maxMB := l.flags.Int64("max-mb", 0, "most megabytes of run history to keep")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "settings history takes options only, not %q", positional[0])
	}
	given := map[string]bool{}
	l.flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if !given["keep-days"] && !given["max-mb"] {
		return complain(stderr, 2, "give --keep-days or --max-mb")
	}
	if given["keep-days"] && *keepDays < 0 {
		return complain(stderr, 2, "--keep-days must be 0 or more")
	}
	if given["max-mb"] && *maxMB < 1 {
		return complain(stderr, 2, "--max-mb must be 1 or more")
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	h := local.History{}
	if data.Settings.History != nil {
		h = *data.Settings.History
	}
	if given["keep-days"] {
		h.KeepDays = keepDays
	}
	if given["max-mb"] {
		h.MaxMB = maxMB
	}
	inForce, err := ownerLocks(*l.locksFile, directory, getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	data.Settings.History = &h
	if err := store.Save(data); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	printSettings(stdout, data, inForce.MaskingFloor)
	return 0
}

// revealLine is the settings line for reveals.
func revealLine(s local.Settings) string {
	if h := local.RevealKeepHours(s); h > 0 {
		return fmt.Sprintf("kept %d hours", h)
	}
	return "off"
}

func settingsReveal(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings reveal", stderr)
	keepHours := l.flags.Int("keep-hours", 0, "hours the Client can show real values; 0 switches reveals off")
	clear := l.flags.Bool("clear", false, "delete what is kept")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "settings reveal takes options only, not %q", positional[0])
	}
	given := map[string]bool{}
	l.flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if given["keep-hours"] && (*keepHours < 0 || *keepHours > local.MaxRevealKeepHours) {
		return complain(stderr, 2, "--keep-hours must be between 0 and %d", local.MaxRevealKeepHours)
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if given["keep-hours"] {
		data.Settings.Reveal = &local.Reveal{KeepHours: keepHours}
		if err := store.Save(data); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	if *clear || (given["keep-hours"] && *keepHours == 0) {
		if err := reveal.Clear(directory, ""); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	fmt.Fprintf(stdout, "reveals:        %s\n", revealLine(data.Settings))
	return 0
}
