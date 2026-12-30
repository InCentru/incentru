// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/files"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

const filesUsage = `Usage: incentru files <command> [options]

Lists you give your AI tools to work with. incentru keeps a copy, encrypted on this machine, for 24 hours. AI tools
can look things up in it, count, compare it with your systems and pick rows, and see placeholders for people's details.

Commands:
  list                     List the files and until when they are kept
  add <path>               Give a file: .csv, .tsv, .xlsx, .xlsm, .json, .jsonl or .txt, at most 20 MB
  show <name>              Show the columns of a file and which of them AI tools read as they are
  column <name> <column>   Let AI tools read a column as it is (--show) or see placeholders (--hide)
  allow <name>             Let values of a file be filled in on a connection
  save <name>              Write a file, with its real values, to a new .csv or .xlsx file
  remove <name>            Remove a file from incentru; your own copy stays

Options:
  --no-header              (add) the first row holds data, not the names of the columns
  --show, --hide           (column) which of the two
  --to CONNECTION          (allow) the connection the values may go to
  --kinds KIND,...         (allow) only these kinds of values, such as email
  --stop                   (allow) don't let them go there any more
  --to PATH                (save) the file to write; it must not exist yet
  --all                    (remove) remove every file

Every command takes --state-dir.
`

func runFiles(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	command := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	} else if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		command = "help"
	}
	l := newLocalFlags("files "+command, stderr)
	var noHeader, show, hide, stop, all bool
	var to, kinds string
	want := 1
	switch command {
	case "help":
		fmt.Fprint(stdout, filesUsage)
		return 0
	case "list":
		want = 0
	case "add":
		l.flags.BoolVar(&noHeader, "no-header", false, "the first row holds data, not the names of the columns")
	case "show":
	case "column":
		want = 2
		l.flags.BoolVar(&show, "show", false, "let AI tools read the column as it is")
		l.flags.BoolVar(&hide, "hide", false, "give AI tools placeholders for the column's values")
	case "allow":
		l.flags.StringVar(&to, "to", "", "the connection the values may be filled in on")
		l.flags.StringVar(&kinds, "kinds", "", "only these kinds of values, such as email,phone")
		l.flags.BoolVar(&stop, "stop", false, "don't let the values go there any more")
	case "save":
		l.flags.StringVar(&to, "to", "", "the new .csv or .xlsx file")
	case "remove":
		l.flags.BoolVar(&all, "all", false, "remove every file")
	default:
		fmt.Fprintf(stderr, "incentru: unknown files command %q\n\n%s", command, filesUsage)
		return 2
	}
	names, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if all {
		want = 0
	}
	switch {
	case len(names) != want:
		return complain(stderr, 2, "incentru files %s takes %s; see incentru files --help", command,
			[]string{"no name", "one name", "the name of a file and of a column"}[want])
	case command == "column" && show == hide:
		return complain(stderr, 2, "say --show or --hide")
	case (command == "allow" || command == "save") && to == "":
		return complain(stderr, 2, "say where with --to")
	}
	st, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if !st.HasKey() && command != "add" {
		if command == "list" || all {
			fmt.Fprintln(stdout, "No files.")
			return 0
		}
		return complain(stderr, 1, "%v", files.ErrNotFound)
	}
	key, err := st.Key()
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	store := files.New(directory, key)
	switch command {
	case "list":
		err = filesList(store, stdout)
	case "add":
		err = filesAdd(ctx, store, directory, names[0], noHeader, stdout)
	case "show":
		err = filesShow(store, directory, *l.locksFile, getenv, data, names[0], stdout)
	case "column":
		if err = store.Show(names[0], names[1], show); err == nil && show {
			fmt.Fprintf(stdout, "AI tools read the column %s as it is now. Passwords, keys and what a lock covers stay hidden.\n", names[1])
		} else if err == nil {
			fmt.Fprintf(stdout, "AI tools see placeholders for the column %s.\n", names[1])
		}
	case "allow":
		err = filesAllow(store, data, names[0], to, kinds, !stop, stdout)
	case "save":
		err = filesSave(store, names[0], to, stdout)
	case "remove":
		err = filesRemove(store, names, stdout)
	}
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	return 0
}

func filesList(store *files.Store, stdout io.Writer) error {
	all, err := store.List()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Fprintln(stdout, "No files.")
		return nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tROWS\tKEPT UNTIL\tFROM")
	for _, f := range all {
		rows, from := 0, "you"
		for _, s := range f.Sheets {
			rows += s.Rows
		}
		if f.ByAI {
			from = "an AI tool"
		} else if f.Origin != nil {
			from = "a connection's folder"
		}
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\n", f.Name, rows, f.Expires.Local().Format("2006-01-02 15:04"), from)
	}
	return w.Flush()
}

func filesAdd(ctx context.Context, store *files.Store, directory, path string, noHeader bool, stdout io.Writer) error {
	in, err := named.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	if info, err := in.Stat(); err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", path)
	}
	who := rules.NewSource(directory).Current().Asker(rules.Caller{})
	f, err := store.Add(ctx, filepath.Base(path), in, files.Options{NoHeader: noHeader, By: who.Person})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Your AI tools can work with %s until %s.\n", f.Name, f.Expires.Local().Format("2006-01-02 15:04"))
	fmt.Fprintf(stdout, "To see which columns they read as they are: incentru files show %q\n", f.Name)
	for _, s := range f.Sheets {
		fmt.Fprintf(stdout, "  %s: %d rows, %d columns\n", s.Name, s.Rows, len(s.Columns))
		if s.NoHeader && !noHeader {
			fmt.Fprintln(stdout, "  The first row looks like data, so the columns are called by their letters.")
		}
	}
	return nil
}

func filesShow(store *files.Store, directory, locksFile string, getenv func(string) string, data local.Data, name string, stdout io.Writer) error {
	f, err := store.Get(name)
	if err != nil {
		return err
	}
	all, err := store.List()
	if err != nil {
		return err
	}
	ms, err := maskingHere(directory, locksFile, getenv, data)
	if err != nil {
		return err
	}
	ms = files.Masking(ms, all)
	fmt.Fprintf(stdout, "%s, kept until %s\n", f.Name, f.Expires.Local().Format("2006-01-02 15:04"))
	for _, s := range f.Sheets {
		fmt.Fprintf(stdout, "\n%s: %d rows\n", s.Name, s.Rows)
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "COLUMN\tDIFFERENT\tEMPTY\tAI TOOLS SEE")
		for _, c := range s.Columns {
			see := "placeholders"
			if ms.Rule(c.Name, f.ConnID()) == masking.Real {
				see = "the values"
			}
			fmt.Fprintf(w, "%s\t%d\t%d\t%s\n", c.Name, c.Different, c.Empty, see)
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	for _, flow := range f.Flows {
		if i := data.FindID(flow.To); i >= 0 {
			what := "Every value"
			if len(flow.Kinds) > 0 {
				what = "Values of the kinds " + strings.Join(flow.Kinds, ", ")
			}
			fmt.Fprintf(stdout, "\n%s may be filled in on %s.\n", what, data.Connections[i].Name)
		}
	}
	return nil
}

func filesAllow(store *files.Store, data local.Data, name, to, kinds string, allow bool, stdout io.Writer) error {
	i := data.Find(to)
	if i < 0 {
		return fmt.Errorf("there is no connection called %q", to)
	}
	var list []string
	for _, k := range strings.Split(kinds, ",") {
		if k = strings.TrimSpace(k); k != "" {
			list = append(list, k)
		}
	}
	if err := store.Allow(name, data.Connections[i].ID, list, allow); err != nil {
		return err
	}
	if !allow {
		fmt.Fprintf(stdout, "Values of %s are no longer filled in on %s.\n", name, data.Connections[i].Name)
		return nil
	}
	fmt.Fprintf(stdout, "An AI tool can have values of %s filled in on %s now.\n", name, data.Connections[i].Name)
	return nil
}

var errManySheets = errors.New("the file has several sheets, which only an .xlsx file can hold")

// fileBytes is a file written as csv or xlsx with its real values, and how many rows it has.
func fileBytes(store *files.Store, f files.File, format string) ([]byte, int, error) {
	if format == "csv" && len(f.Sheets) > 1 {
		return nil, 0, errManySheets
	}
	var sheets []connector.Table
	rows := 0
	for i, s := range f.Sheets {
		t := connector.Table{Name: s.Name}
		for _, c := range s.Columns {
			t.Columns = append(t.Columns, tasks.CellText(format, c.Name))
		}
		err := store.Rows(f, i, func(part []files.Row) error {
			for _, r := range part {
				cells := make([]string, len(s.Columns))
				for c := range cells {
					cells[c] = tasks.CellText(format, r.Cell(c))
				}
				t.Rows = append(t.Rows, cells)
			}
			return nil
		})
		if err != nil {
			return nil, 0, err
		}
		rows += len(t.Rows)
		sheets = append(sheets, t)
	}
	b, err := connector.WriteTable(format, sheets)
	return b, rows, err
}

// filesSave writes a file with its real values. It never replaces one that is there.
func filesSave(store *files.Store, name, to string, stdout io.Writer) error {
	format := strings.ToLower(strings.TrimPrefix(filepath.Ext(to), "."))
	if format != "csv" && format != "xlsx" {
		return errors.New("the new file's name ends in .csv or .xlsx")
	}
	f, err := store.Get(name)
	if err != nil {
		return err
	}
	b, rows, err := fileBytes(store, f, format)
	if err != nil {
		return err
	}
	out, err := named.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s is there already; give another name", to)
	}
	if err != nil {
		return err
	}
	if _, err := out.Write(b); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Saved %d rows to %s.\n", rows, to)
	return nil
}

func filesRemove(store *files.Store, names []string, stdout io.Writer) error {
	if len(names) == 0 {
		all, err := store.List()
		if err != nil {
			return err
		}
		for _, f := range all {
			if err := store.Remove(f.ID); err != nil && !errors.Is(err, files.ErrNotFound) {
				return err
			}
		}
		fmt.Fprintf(stdout, "Removed %d files from incentru.\n", len(all))
		return nil
	}
	if err := store.Remove(names[0]); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Removed %s from incentru.\n", names[0])
	return nil
}
