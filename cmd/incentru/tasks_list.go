// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/tasks"
)

// listFlags are the flags of a task run for the rows of a spreadsheet.
type listFlags struct {
	file, save string
	columns    []string
	yes, json  bool
}

// tasksRunList runs the task for every row of a spreadsheet: it checks them all, asks once, and
// runs those that are ready.
func tasksRunList(ctx context.Context, e *tasks.Engine, id string, req tasks.Request, f listFlags, in io.Reader, stdout, stderr io.Writer) int {
	fail := func(err error) int {
		switch {
		case errors.Is(err, tasks.ErrPassword):
			return complain(stderr, 1, "this task makes passwords: say where to save them with --save result.xlsx")
		case errors.Is(err, tasks.ErrNoRows):
			return complain(stderr, 1, "no row can run")
		}
		return complain(stderr, 1, "%v", err)
	}
	b, err := named.ReadFile(f.file)
	if err != nil {
		return fail(err)
	}
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(f.save)), ".")
	var out *os.File
	if f.save != "" {
		if format != "csv" && format != "xlsx" {
			return complain(stderr, 2, "--save is a file that ends in .xlsx or .csv")
		}
		// The passwords are given once: the file must be there to take them.
		out, err = named.OpenFile(f.save, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			return complain(stderr, 1, "%s is there already: choose another name for --save", f.save)
		}
		if err != nil {
			return fail(err)
		}
		defer out.Close()
	}
	saved := false
	defer func() {
		if f.save != "" && !saved {
			_ = named.Remove(f.save)
		}
	}()
	d, err := e.ReadList(ctx, id, f.file, b, "")
	if err != nil {
		return fail(err)
	}
	match := d.Match
	for _, kv := range f.columns {
		i := strings.LastIndex(kv, "=")
		if i < 0 || !slices.Contains(d.Columns, kv[:i]) {
			return complain(stderr, 2, "--column is \"<column>=<input>\"; the columns are: %s", strings.Join(d.Columns, ", "))
		}
		for c, to := range match {
			if to == kv[i+1:] {
				match[c] = ""
			}
		}
		match[kv[:i]] = kv[i+1:]
	}
	if !f.json {
		for _, c := range d.Columns {
			to := match[c]
			if to == "" {
				to = "(not used)"
			}
			fmt.Fprintf(stdout, "%s -> %s\n", c, to)
		}
	}
	by := tasks.By{Tool: activity.ClientTool}
	l, err := e.CheckList(ctx, tasks.ListRequest{Draft: d.ID, Match: match, Inputs: req.Inputs, Steps: req.Steps, Systems: req.Systems, By: by})
	if err != nil {
		return fail(err)
	}
	if l, err = waitForList(ctx, e, l.ID); err != nil {
		return fail(err)
	}
	if !f.json {
		printListCheck(stdout, l)
	}
	if l.Problem != nil {
		return complain(stderr, 1, "%s", l.Problem.English())
	}
	ready := l.Count(tasks.RowReady)
	if ready == 0 {
		return fail(tasks.ErrNoRows)
	}
	if !f.yes {
		out := stdout
		if f.json {
			out = stderr
		}
		fmt.Fprintf(out, "\nDo it for %s? [y/N] ", i18n.P(ready, "%d row", "%d rows").English())
		answer, _ := bufio.NewReader(in).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(out, "Nothing was changed.")
			return 1
		}
	}
	if l, err = e.StartList(ctx, l.ID, nil, by); err != nil {
		return fail(err)
	}
	if l, err = waitForList(ctx, e, l.ID); err != nil {
		return fail(err)
	}
	if f.save != "" {
		res, err := e.ListResult(l.ID, format, i18n.Msg.English)
		if err == nil {
			_, err = out.Write(res)
		}
		if err == nil {
			err = out.Close()
		}
		if err != nil {
			return fail(err)
		}
		saved = true
	}
	if f.json {
		if code := printJSON(stdout, stderr, l); code != 0 {
			return code
		}
	} else {
		printListRun(stdout, l)
		if saved {
			fmt.Fprintf(stdout, "The result is in %s.\n", f.save)
		}
		fmt.Fprintf(stdout, "The list is %s: undo it with incentru tasks undo %s\n", l.ID, l.ID)
	}
	if l.State != tasks.ListDone || l.Count(tasks.StateFailed) > 0 {
		return 1
	}
	return 0
}

// waitForList waits until nothing works on the list. When ctx ends, such as with Ctrl-C, the row in
// hand is finished and the rest is not run.
func waitForList(ctx context.Context, e *tasks.Engine, id string) (*tasks.RowList, error) {
	l, err := e.WaitList(ctx, id)
	if err != nil || ctx.Err() == nil {
		return l, err
	}
	_, _ = e.StopList(id)
	return e.WaitList(context.WithoutCancel(ctx), id)
}

func rowWhy(r tasks.ListRow) string {
	if r.Why != nil {
		return r.Why.English()
	}
	return r.Text
}

func printListCheck(w io.Writer, l *tasks.RowList) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw)
	for _, r := range l.Rows {
		if r.State == tasks.RowWrong || r.State == tasks.RowNothing {
			fmt.Fprintf(tw, "row %d\t%s\tleft out: %s\n", r.N, r.Name, rowWhy(r))
		}
	}
	for _, r := range l.Rows {
		if r.State != tasks.RowReady {
			continue
		}
		var what []string
		for _, c := range r.Changes {
			text := c.Title
			if c.Preview != nil {
				for _, v := range c.Preview.Rows {
					if v.HasBefore {
						text += fmt.Sprintf("; %s: %s -> %s", v.Field, v.Before, v.After)
					} else {
						text += fmt.Sprintf("; %s: %s", v.Field, v.After)
					}
				}
			}
			what = append(what, c.Conn+": "+text)
		}
		if r.Why != nil {
			what = append(what, "Note: "+r.Why.English())
		}
		fmt.Fprintf(tw, "row %d\t%s\t%s\n", r.N, r.Name, strings.Join(what, " | "))
	}
	_ = tw.Flush()
	fmt.Fprintf(w, "\n%d of %d rows are ready.\n", l.Count(tasks.RowReady), len(l.Rows))
}

func printListRun(w io.Writer, l *tasks.RowList) {
	for _, r := range l.Rows {
		if r.State == tasks.StateFailed || r.State == tasks.StateStopped || r.State == tasks.StateDone && r.Why != nil {
			fmt.Fprintf(w, "row %d, %s: %s: %s\n", r.N, r.Name, r.State, rowWhy(r))
		}
	}
	if l.Problem != nil {
		fmt.Fprintln(w, l.Problem.English())
	}
	fmt.Fprintf(w, "%d of %d rows done.\n", l.Count(tasks.StateDone), l.Total())
}

// tasksUndoList undoes a list, and says whether id is one.
func tasksUndoList(ctx context.Context, e *tasks.Engine, id string, stdout, stderr io.Writer) (code int, isList bool) {
	if _, err := e.GetList(id); err != nil {
		return 0, false
	}
	l, err := e.UndoList(ctx, id, nil)
	if errors.Is(err, tasks.ErrNoRows) {
		fmt.Fprintln(stdout, "Nothing to undo.")
		return 0, true
	}
	if err == nil {
		l, err = waitForList(ctx, e, id)
	}
	if err != nil {
		return complain(stderr, 1, "%v", err), true
	}
	for _, r := range l.Rows {
		if r.State != tasks.StateUndone && r.Undo != "" {
			fmt.Fprintf(stdout, "row %d, %s: not undone: %s\n", r.N, r.Name, rowWhy(r))
			code = 1
		} else if r.State == tasks.StateUndone && r.Why != nil {
			fmt.Fprintf(stdout, "row %d, %s: %s\n", r.N, r.Name, rowWhy(r))
			code = 1
		}
	}
	fmt.Fprintf(stdout, "%d rows undone.\n", l.Count(tasks.StateUndone))
	return code, true
}

// listLines are the lists among the runs, as `tasks runs` shows them.
func listLines(w io.Writer, lists []*tasks.RowList) {
	for _, l := range lists {
		fmt.Fprintf(w, "%s\t%s\t%s, %d of %d rows\t%s\n", l.ID, l.Title, l.State, l.Count(tasks.StateDone, tasks.StateUndone), l.Total(),
			l.Started.Local().Format(time.DateTime)[:16])
	}
}
