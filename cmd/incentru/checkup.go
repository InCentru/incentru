// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/checkup"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

const checkUpUsage = `Usage: incentru checkup <address or system> [flags]

Check a website or one of your systems, and say what to fix now, what is worth doing and what is
fine. A website needs only its address, such as example.org: no setup and no account. It is read
the way a visitor reads it, at most 25 pages, one at a time, and nothing on it is changed. This
takes about a minute.

People's names, which the check-up of a system may hold, are shown on a terminal only; anywhere
else they are replaced.

Flags:
  --pdf <file>             also save it as a PDF
  --json                   print JSON
  --state-dir <dir>        the state directory
`

func runCheckUp(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(stdout, checkUpUsage)
		return 0
	}
	l := newLocalFlags("checkup", stderr)
	pdf := l.flags.String("pdf", "", "also save it as a PDF")
	asJSON := l.flags.Bool("json", false, "print JSON")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) != 1 {
		return complain(stderr, 2, "give one website address or system, such as: incentru checkup example.org")
	}
	ctx, cancel := context.WithTimeout(ctx, checkUpTime)
	defer cancel()
	directory := stateDir(*l.dir, getenv)
	fresh := false
	if _, err := os.Stat(directory); err != nil {
		// Nothing is set up here, and a check-up sets nothing up.
		if directory, err = os.MkdirTemp("", "incentru-checkup-"); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		defer os.RemoveAll(directory)
		fresh = true
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	o := &nodeOps{directory: directory, locksFile: *l.locksFile, getenv: getenv, log: log}
	p, err := o.checkUpNow(ctx, positional[0], fresh, stderr)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	shown := *p
	if !p.Website && (!stdoutIsTerminal(stdout) || *pdf != "") {
		hidden := *p
		if err := o.hideCheckUpNames(&hidden); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if !stdoutIsTerminal(stdout) {
			shown = hidden
		}
		p = &hidden
	}
	module := o.moduleWords(ctx)(p.Subject.Conn)
	view := checkUpView(ctx, &shown, module)
	if *pdf != "" {
		b, err := checkUpFile(ctx, p, module, copies.PDF)
		if err == nil {
			err = os.WriteFile(*pdf, b, 0o600)
		}
		if err != nil {
			return complain(stderr, 1, "the PDF could not be saved: %v", err)
		}
	}
	if *asJSON {
		e := json.NewEncoder(stdout)
		e.SetIndent("", "  ")
		e.SetEscapeHTML(false)
		if err := e.Encode(view); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return 0
	}
	printCheckUp(stdout, positional[0], view)
	if *pdf != "" {
		fmt.Fprintf(stdout, "\nSaved as %s\n", *pdf)
	}
	return 0
}

// checkUpNow checks what names: a system by its name, or a website by its address. The check-up
// of a system is kept when this machine has a key.
func (o *nodeOps) checkUpNow(ctx context.Context, what string, fresh bool, stderr io.Writer) (*checkup.Page, error) {
	conn := ""
	if !fresh {
		_, data, err := o.open()
		if err != nil {
			return nil, err
		}
		if i := data.Find(what); i >= 0 {
			conn = data.Connections[i].ID
		}
	}
	say := func(string) {}
	if f, ok := stderr.(*os.File); ok && stdoutIsTerminal(f) {
		say = func(s string) { fmt.Fprintf(f, "\r\033[K%s", s) }
		defer say("")
	}
	if conn != "" {
		say("Checking " + what + "…")
		e, err := o.routineEngine()
		if err != nil {
			return nil, err
		}
		p, err := e.CheckUp(ctx, conn, tasks.By{Tool: activity.ClientTool})
		if err != nil {
			return nil, err
		}
		if st := e.CheckUps(); st != nil {
			err = st.Add(p)
		}
		return p, err
	}
	if _, err := connector.WebsiteAddress(what); err != nil {
		return nil, fmt.Errorf("%q is neither one of your systems nor a website address, such as example.org", what)
	}
	say("Checking " + what + ", which takes about a minute…")
	return checkAddress(ctx, o.directory, o.locksFile, o.getenv, what, func(r checkup.Result) {
		say(fmt.Sprintf("Checking %s: %d things looked at, reading its pages…", what, len(r.Findings)))
	})
}

// hideCheckUpNames replaces people's details in what a check-up lists.
func (o *nodeOps) hideCheckUpNames(p *checkup.Page) error {
	c, err := o.index()
	if err != nil {
		return err
	}
	var values []any
	each := func(f func(s *string)) {
		for i := range p.Findings {
			for j := range p.Findings[i].Items {
				f(&p.Findings[i].Items[j].Title)
			}
		}
		if p.Change != nil {
			for i := range p.Change.Fixed {
				f(&p.Change.Fixed[i].Item)
			}
		}
	}
	findings := make([]checkup.Finding, len(p.Findings))
	for i, f := range p.Findings {
		f.Items = append([]checkup.Item(nil), f.Items...)
		findings[i] = f
	}
	p.Findings = findings
	if p.Change != nil {
		change := *p.Change
		change.Fixed = append([]checkup.Point(nil), change.Fixed...)
		p.Change = &change
	}
	if c == nil {
		each(func(s *string) { *s = "[hidden]" })
		return nil
	}
	each(func(s *string) { values = append(values, *s) })
	masked, _ := routines.StandIns(c.Store, nil)(values).([]any)
	if len(masked) != len(values) {
		return fmt.Errorf("the names could not be replaced")
	}
	i := 0
	each(func(s *string) { *s = fmt.Sprint(masked[i]); i++ })
	return nil
}

const checkUpWidth = 92

func printCheckUp(w io.Writer, what string, v client.CheckUpView) {
	fmt.Fprintf(w, "%s: %s\n", what, v.Words)
	if v.Change != "" {
		fmt.Fprintf(w, "Since the last check-up: %s\n", v.Change)
	}
	for _, f := range v.Fixed {
		fmt.Fprintf(w, "  Fixed: %s\n", f)
	}
	for _, g := range v.Groups {
		if len(g.Findings) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s\n", strings.ToUpper(g.Title))
		for i, f := range g.Findings {
			if i > 0 && g.Key != checkup.Fine {
				fmt.Fprintln(w)
			}
			title := f.Title
			if f.Site != "" {
				title = f.Site + ": " + title
			}
			wrap(w, "- ", "  ", title)
			if f.Means != "" {
				wrap(w, "    ", "    ", f.Means)
			}
			if f.Do != "" {
				wrap(w, "    To do: ", "    ", f.Do)
			}
			if f.Who != "" {
				fmt.Fprintf(w, "    Who can usually do it: %s\n", f.Who)
			}
			for i, it := range f.Items {
				if i == 5 {
					fmt.Fprintf(w, "      and %d more\n", f.Count-i)
					break
				}
				line := it.Title
				if it.FoundOn != "" {
					line += " (on " + it.FoundOn + ")"
				}
				fmt.Fprintf(w, "      %s\n", line)
			}
		}
	}
	if len(v.Skipped) > 0 {
		fmt.Fprintln(w, "\nCould not be checked")
		for _, s := range v.Skipped {
			wrap(w, "- ", "  ", s)
		}
	}
}

// wrap prints text in lines of about checkUpWidth, the first after first and the others after next.
func wrap(w io.Writer, first, next, text string) {
	line := first
	n := 0
	for _, word := range strings.Fields(text) {
		if n > 0 && len([]rune(line))+1+len([]rune(word)) > checkUpWidth {
			fmt.Fprintln(w, line)
			line, n = next, 0
		}
		if n > 0 {
			line += " "
		}
		line += word
		n++
	}
	fmt.Fprintln(w, line)
}
