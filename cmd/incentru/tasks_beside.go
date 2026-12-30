// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

type besideFlags struct {
	at                    string
	minutes               int
	file, by, sheet, save string
	columns, inputs, rows []string
	json                  bool
}

// tasksBeside tries a task beside the script it replaces.
func tasksBeside(ctx context.Context, e *tasks.Engine, re *routines.Engine, args []string, f besideFlags, stdout, stderr io.Writer) int {
	sub := ""
	if len(args) > 1 && slices.Contains([]string{"before", "after", "again", "delete", "nightly", "off"}, args[0]) {
		sub, args = args[0], args[1:]
	}
	if len(args) != 1 {
		return complain(stderr, 2, "name the task: incentru tasks beside [before|after|again|delete|nightly|off] <task>")
	}
	if sub != "nightly" && (f.at != "" || f.minutes != 0) {
		return complain(stderr, 2, "--at and --minutes go with incentru tasks beside nightly <task>")
	}
	if sub == "nightly" && (len(f.inputs)+len(f.columns)+len(f.rows) > 0 || f.save != "") {
		return complain(stderr, 2, "a nightly comparison uses the task's own inputs and lists")
	}
	if f.file != "" && sub != "" {
		return complain(stderr, 2, "--file goes with incentru tasks beside <task>")
	}
	if f.save != "" {
		if x := strings.ToLower(filepath.Ext(f.save)); x != ".csv" && x != ".xlsx" {
			return complain(stderr, 2, "--save is a file that ends in .xlsx or .csv")
		}
	}
	fail := func(err error) int { return complain(stderr, 1, "%v", err) }
	d, err := e.Def(ctx, args[0])
	if err != nil {
		return fail(err)
	}
	list, err := e.Besides(ctx, d.ID)
	if err != nil {
		return fail(err)
	}
	id := ""
	switch {
	case sub == "nightly" || sub == "off":
		var night *routines.Night
		if sub == "nightly" {
			night = &routines.Night{At: f.at, Minutes: f.minutes}
		}
		if err := re.SetBesideNight(ctx, d.ID, night); err != nil {
			return fail(err)
		}
		if f.json {
			return printJSON(stdout, stderr, night)
		}
		if night == nil {
			fmt.Fprintln(stdout, "Nightly comparisons are off.")
		} else {
			printNight(stdout, night)
		}
		return 0
	case f.file != "":
		if id, err = besideScriptFile(ctx, e, d, f); err != nil {
			return fail(err)
		}
	case sub == "before":
		given, err := besideGiven(d, f, f.columns)
		if err != nil {
			return complain(stderr, 2, "%v", err)
		}
		if id, err = e.StartBefore(ctx, d.ID, given); err != nil {
			return fail(err)
		}
	case sub == "after":
		if id = besideKept(list, func(b *tasks.Beside) bool {
			return b.Kind == tasks.BesideChange && b.ScriptAt.IsZero() && b.State == tasks.BesideWaiting
		}); id == "" {
			return complain(stderr, 1, "nothing was read before the script ran: start with incentru tasks beside before %s", d.ID)
		}
		if err := e.StartAfter(ctx, id); err != nil {
			return fail(err)
		}
	case sub == "again":
		if id = besideKept(list, func(b *tasks.Beside) bool { return b.Kind == tasks.BesideFile && b.By != "" }); id == "" {
			return complain(stderr, 1, "there is no file of the script to compare again: give it with --file")
		}
		if err := e.CompareAgain(ctx, id); err != nil {
			return fail(err)
		}
	case sub == "delete":
		for _, b := range list.Kept {
			if err := e.DropBeside(ctx, b.ID); err != nil {
				return fail(err)
			}
		}
		fmt.Fprintln(stdout, "Deleted what the comparisons read. How they ended is still listed.")
		return 0
	default:
		if f.save != "" {
			if id = besideKept(list, func(b *tasks.Beside) bool { return b.State == tasks.BesideDone }); id == "" {
				return complain(stderr, 1, "there are no differences kept to save")
			}
			if err := saveBeside(ctx, e, id, f.save); err != nil {
				return fail(err)
			}
			fmt.Fprintf(stdout, "Saved the differences to %s\n", f.save)
			return 0
		}
		night, err := re.BesideNight(ctx, d.ID)
		if err != nil {
			return fail(err)
		}
		if f.json {
			return printJSON(stdout, stderr, struct {
				*tasks.BesideList
				Night *routines.Night `json:"night,omitempty"`
			}{list, night})
		}
		if night != nil {
			printNight(stdout, night)
		}
		printBesides(stdout, list)
		return 0
	}
	b, _, err := e.WaitBeside(ctx, id)
	if ctx.Err() != nil {
		_ = e.StopBeside(context.WithoutCancel(ctx), id)
		return complain(stderr, 1, "stopped")
	}
	if err != nil {
		return fail(err)
	}
	if list, err = e.Besides(ctx, d.ID); err != nil {
		return fail(err)
	}
	if f.json {
		if code := printJSON(stdout, stderr, b); code != 0 {
			return code
		}
	}
	switch {
	case b.Error != nil:
		return complain(stderr, 1, "%s", b.Error.English())
	case b.State == tasks.BesideFailed:
		return complain(stderr, 1, "the comparison didn't work")
	case !f.json:
		printBeside(stdout, b, list)
	}
	if f.save != "" && b.State == tasks.BesideDone {
		if err := saveBeside(ctx, e, id, f.save); err != nil {
			return fail(err)
		}
		if !f.json {
			fmt.Fprintf(stdout, "Saved the differences to %s\n", f.save)
		}
	}
	return 0
}

// besideKept is the id of the newest kept comparison that is as wanted, or "".
func besideKept(l *tasks.BesideList, is func(*tasks.Beside) bool) string {
	for _, b := range l.Kept {
		if is(b) {
			return b.ID
		}
	}
	return ""
}

// besideScriptFile starts a comparison with the file of --file.
func besideScriptFile(ctx context.Context, e *tasks.Engine, d tasks.Def, f besideFlags) (string, error) {
	b, err := readNamed(f.file)
	if err != nil {
		return "", err
	}
	columns := map[string]string{}
	for _, kv := range f.columns {
		i := strings.LastIndex(kv, "=")
		if i < 1 {
			return "", errors.New(`--column is "<name in the script's file>=<column of the task>"`)
		}
		columns[kv[:i]] = kv[i+1:]
	}
	given, err := besideGiven(d, f, nil)
	if err != nil {
		return "", err
	}
	x, err := e.ReadScriptFile(ctx, d.ID, filepath.Base(f.file), b, f.sheet)
	if err != nil {
		return "", err
	}
	if err := e.CompareFile(ctx, x.ID, cmp.Or(f.by, x.By), columns, given); err != nil {
		_ = e.DropBeside(context.WithoutCancel(ctx), x.ID)
		return "", err
	}
	return x.ID, nil
}

func readNamed(path string) ([]byte, error) {
	h, err := named.Open(path)
	if err != nil {
		return nil, err
	}
	defer h.Close()
	b, err := io.ReadAll(io.LimitReader(h, contract.MaxOwnTableBytes+1))
	if err == nil && len(b) > contract.MaxOwnTableBytes {
		return nil, fmt.Errorf("%s is larger than %d MB", path, contract.MaxOwnTableBytes>>20)
	}
	return b, err
}

// besideGiven is what --input and --rows give the task.
func besideGiven(d tasks.Def, f besideFlags, columns []string) (g tasks.BesideGiven, err error) {
	if g.Inputs, err = givenInputs(f.inputs); err != nil {
		return g, err
	}
	switch {
	case len(d.Tables) > 0:
		g.Tables, err = givenTables(d, f.rows, columns)
	case len(f.rows) > 1:
		err = errors.New("the task takes one spreadsheet: give --rows once")
	case len(f.rows) == 1:
		var b []byte
		if b, err = readNamed(f.rows[0]); err != nil {
			return g, err
		}
		var sheets []connector.Table
		if sheets, err = connector.ReadTables(filepath.Base(f.rows[0]), b); err != nil {
			return g, err
		}
		for _, t := range sheets {
			if len(t.Rows) > 0 {
				g.Columns, g.Rows = slices.Clone(t.Columns), t.Rows
				break
			}
		}
		if len(g.Rows) == 0 {
			return g, errors.New("the spreadsheet has no rows")
		}
		for _, kv := range columns {
			i := strings.LastIndex(kv, "=")
			at := -1
			if i > 0 {
				at = slices.Index(g.Columns, kv[:i])
			}
			if at < 0 {
				return g, fmt.Errorf(`--column is "<column>=<input>"; the columns are: %s`, strings.Join(g.Columns, ", "))
			}
			g.Columns[at] = kv[i+1:]
		}
	}
	return g, err
}

// saveBeside writes every difference to a new file.
func saveBeside(ctx context.Context, e *tasks.Engine, id, path string) error {
	b, err := e.SaveBeside(ctx, id, strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."), i18n.Msg.English)
	if err != nil {
		return err
	}
	out, err := named.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s is there already: choose another name for --save", path)
	}
	if err != nil {
		return err
	}
	_, err = out.Write(b)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = named.Remove(path)
	}
	return err
}

// besideVerdict says how a comparison ended.
func besideVerdict(verdict string) string {
	switch verdict {
	case tasks.BesideSame:
		return "the same"
	case tasks.BesideDifferent:
		return "different"
	case tasks.BesideNothing:
		return "nothing to compare"
	case tasks.BesideUnsure:
		return "not sure"
	}
	return "-"
}

func besideCounts(c tasks.BesideCounts) string {
	var out []string
	for _, x := range []struct {
		n    int
		what string
	}{
		{c.Same, "the same"}, {c.Different, "different"}, {c.OnlyScript, "only the script, or somebody else meanwhile"},
		{c.OnlyTask, "only the task"}, {c.Unseen, "that incentru can't see"}, {c.Apart, "left out, without a name of their own"},
		{c.Idle, "that neither changes"},
	} {
		if x.n > 0 {
			out = append(out, fmt.Sprintf("%d %s", x.n, x.what))
		}
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}

func printNight(w io.Writer, n *routines.Night) {
	fmt.Fprintf(w, "Comparing each night around %s local time. Allowing %d minutes for the script. Keep this computer and incentru on.\n", n.At, n.Minutes)
}

func printBesides(w io.Writer, l *tasks.BesideList) {
	if len(l.Past) == 0 {
		fmt.Fprintf(w, "%s hasn't been compared with a script yet.\n", l.Title)
	} else {
		t := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(t, "WHEN\tCOMPARED\tRESULT\tCOUNTS")
		for _, p := range l.Past {
			what := "the script's file"
			if p.Kind == tasks.BesideChange {
				what = "before and after"
			}
			counts := besideCounts(p.BesideCounts)
			if !p.ScriptAt.IsZero() {
				what = "nightly"
			}
			if p.Missed != nil {
				counts = p.Missed.English()
			}
			fmt.Fprintf(t, "%s\t%s\t%s\t%s\n", p.At.Local().Format("2006-01-02 15:04"), what, besideVerdict(p.Verdict), counts)
		}
		_ = t.Flush()
	}
	for _, b := range l.Kept {
		if !b.ScriptAt.IsZero() && b.State == tasks.BesideWaiting {
			fmt.Fprintln(w, "Waiting to compare after the script runs.")
		}
		if !b.ScriptAt.IsZero() && b.Error != nil {
			fmt.Fprintln(w, b.Error.English())
		}
		if b.Kind == tasks.BesideChange && b.ScriptAt.IsZero() && b.State == tasks.BesideWaiting {
			fmt.Fprintf(w, "Waiting for the script to run. After that: incentru tasks beside after %s\n", l.Task)
		}
	}
	printInARow(w, l)
}

func printInARow(w io.Writer, l *tasks.BesideList) {
	if l.InARow == 0 {
		return
	}
	if l.InARow > 1 {
		fmt.Fprintf(w, "The same %d times in a row.\n", l.InARow)
	}
	script := cmp.Or(l.Script, "the script")
	fmt.Fprintf(w, "When the task takes over, turn off %s where it runs, such as in Task Scheduler or cron, so that the two don't both make the changes.\n", script)
}

// besideShown is a value as it is printed.
func besideShown(s string) string {
	if s == "" {
		return "nothing"
	}
	return fmt.Sprintf("%q", s)
}

func printBeside(w io.Writer, b *tasks.Beside, l *tasks.BesideList) {
	if b.State == tasks.BesideWaiting {
		fmt.Fprintf(w, "Read what the task would change. Run the script now, then: incentru tasks beside after %s\n", l.Task)
		for _, m := range append(slices.Clone(b.Why), b.Notes...) {
			fmt.Fprintln(w, "  "+m.English())
		}
		return
	}
	if b.State != tasks.BesideDone {
		return
	}
	switch b.Verdict {
	case tasks.BesideSame:
		fmt.Fprint(w, "The script and the task agree: ")
	case tasks.BesideDifferent:
		fmt.Fprint(w, "The script and the task differ: ")
	case tasks.BesideNothing:
		fmt.Fprint(w, "There was nothing to compare: ")
	default:
		fmt.Fprint(w, "incentru can't say whether the script and the task agree: ")
	}
	fmt.Fprintf(w, "of %d, %s.\n", b.Of, besideCounts(b.BesideCounts))
	for _, m := range b.Why {
		fmt.Fprintln(w, "  "+m.English())
	}
	if b.UnseenValues > 0 {
		fmt.Fprintf(w, "  incentru can't see %d of the changes, such as a password or a message. Check those yourself.\n", b.UnseenValues)
	}
	for _, g := range b.Groups {
		name := g.Field
		if name == "" {
			name = g.What
		}
		if g.Conn != "" {
			name = g.Conn + ": " + name
		}
		state := tasks.BesideStateMsg(g.State)
		if g.State == tasks.BesideOnlyScript {
			state = i18n.F("Only the script, or somebody else meanwhile")
		}
		if g.Choice == tasks.BesideFine {
			state = i18n.F("Different, and that's fine")
		}
		fmt.Fprintf(w, "\n%s (%d): %s\n", name, g.Count, state.English())
		if g.Say != nil {
			fmt.Fprintln(w, "  "+g.Say.English())
		}
		if g.State == tasks.BesideUnseen {
			continue
		}
		for _, r := range g.First {
			line := "  " + r.Key + ": script " + besideShown(r.Script) + ", task " + besideShown(r.Task)
			if b.Kind == tasks.BesideChange {
				line = "  " + r.Key + ": before " + besideShown(r.Start) + ", script " + besideShown(r.Script)
				if g.State != tasks.BesideOnlyScript {
					line += ", task " + besideShown(r.Task)
				}
			}
			fmt.Fprintln(w, line)
		}
		if g.Count > len(g.First) {
			fmt.Fprintf(w, "  and %d more\n", g.Count-len(g.First))
		}
	}
	if len(b.Notes) > 0 {
		fmt.Fprintln(w)
		for _, m := range b.Notes {
			fmt.Fprintln(w, m.English())
		}
	}
	if len(b.ScriptOnly) > 0 {
		fmt.Fprintf(w, "Only the script's file has: %s\n", strings.Join(b.ScriptOnly, ", "))
	}
	if len(b.TaskOnly) > 0 {
		fmt.Fprintf(w, "Only the task has: %s\n", strings.Join(b.TaskOnly, ", "))
	}
	if b.Verdict == tasks.BesideSame {
		printInARow(w, l)
	}
}
