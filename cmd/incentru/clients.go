// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/routines"
)

const clientsUsage = `Usage: incentru clients <command> [options]

Who you look after systems for. Each system can be under one client, and Tasks, Waiting for you, Systems and
Activity in the app can show one client's. AI tools are not told who your clients are.

Commands:
  list [--json]            List the clients and how many systems each has
  add <name>               Add a client
  set <name>               Change a client
  report <name>            Show last month's report of the client's systems, people's details replaced
  remove <name>            Remove a client; its systems stay, under no client

Options for add and set:
  --email ADDRESS          where the client's reports go (repeatable; set replaces the list)
  --no-email               (set only) send the client no reports
  --system NAME            put a system under the client (repeatable)
  --remove-system NAME     (set only) take a system out (repeatable)
  --name NAME              (set only) the client's new name

Option for report:
  --pdf FILE               write it to a PDF file as well

To add many websites with their clients at once, see "incentru connection add-many -h".
Every command takes --state-dir.
`

func runClients(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	command := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	} else if len(args) > 0 && slices.Contains([]string{"-h", "--help"}, args[0]) {
		command = "help"
	}
	switch command {
	case "help":
		fmt.Fprint(stdout, clientsUsage)
		return 0
	case "list", "add", "set", "remove", "report":
	default:
		fmt.Fprintf(stderr, "incentru: unknown clients command %q\n\n%s", command, clientsUsage)
		return 2
	}
	l := newLocalFlags("clients "+command, stderr)
	var emails, systems, without multi
	var asJSON, noEmail bool
	var rename, pdf string
	switch command {
	case "report":
		l.flags.StringVar(&pdf, "pdf", "", "write it to this PDF file as well")
	case "list":
		l.flags.BoolVar(&asJSON, "json", false, "print JSON")
	case "set":
		l.flags.BoolVar(&noEmail, "no-email", false, "send the client no reports")
		l.flags.Var(&without, "remove-system", "take a system out (repeatable)")
		l.flags.StringVar(&rename, "name", "", "the client's new name")
		fallthrough
	case "add":
		l.flags.Var(&emails, "email", "where the client's reports go (repeatable)")
		l.flags.Var(&systems, "system", "put a system under the client (repeatable)")
	}
	names, code, ok := l.parse(args)
	if !ok {
		return code
	}
	store, d, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if command == "list" {
		return clientsList(d, asJSON, stdout, stderr)
	}
	if len(names) != 1 {
		return complain(stderr, 2, "give the client's name: incentru clients %s \"Example Org\"", command)
	}
	if command == "set" && !noEmail && rename == "" && len(emails)+len(systems)+len(without) == 0 {
		return complain(stderr, 2, "say what to change: --name, --email, --no-email, --system or --remove-system")
	}
	name := names[0]
	if command == "report" {
		return clientsReport(ctx, directory, *l.locksFile, name, pdf, stdout, stderr, getenv)
	}
	err = store.Change(func(d *local.Data) error {
		c, found := d.ClientByName(name)
		if !found && command != "add" {
			return fmt.Errorf("there is no client called %q", name)
		}
		var err error
		switch command {
		case "remove":
			return d.RemoveClient(c.ID)
		case "add":
			c, err = d.AddClient(name, emails)
		case "set":
			list := []string(emails)
			if len(list) == 0 && !noEmail {
				list = c.Emails
			}
			c, err = d.SetClient(c.ID, cmp.Or(rename, c.Name), list)
		}
		if err != nil {
			return err
		}
		name = c.Name
		for _, s := range slices.Concat(systems, without) {
			i := d.Find(s)
			if i < 0 {
				return fmt.Errorf("there is no system called %q", s)
			}
			if slices.Contains(systems, s) {
				d.Connections[i].Client = c.ID
			} else if d.Connections[i].Client == c.ID {
				d.Connections[i].Client = ""
			}
		}
		return nil
	})
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "%s %s\n", map[string]string{"add": "added", "set": "updated", "remove": "removed"}[command], name)
	return 0
}

// clientsReport shows a client's report as it is now. It is sent to nobody.
func clientsReport(ctx context.Context, directory, locksFile, name, pdf string, stdout, stderr io.Writer, getenv func(string) string) int {
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	te, err := newTaskEngine(directory, locksFile, getenv, log, nil, nil, nil, nil)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	e, err := newRoutineEngine(directory, locksFile, getenv, log, te, nil, false)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	page, file, err := e.ReportNow(ctx, name)
	if err != nil {
		if errors.Is(err, routines.ErrNotFound) {
			return complain(stderr, 1, "there is no client called %q", name)
		}
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprint(stdout, page.Text(i18n.English, nil))
	if pdf == "" {
		return 0
	}
	if len(file) == 0 {
		return complain(stderr, 1, "there is no PDF without the local key of this computer")
	}
	if err := named.WriteFile(pdf, file, 0o600); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "\nSaved %s\n", pdf)
	return 0
}

func clientsList(d local.Data, asJSON bool, stdout, stderr io.Writer) int {
	list := []client.CustomerView{}
	for _, c := range d.SortedClients() {
		list = append(list, customerView(d, c))
	}
	if asJSON {
		if err := json.NewEncoder(stdout).Encode(list); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return 0
	}
	if len(list) == 0 {
		fmt.Fprintln(stdout, "no clients")
		return 0
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "CLIENT\tSYSTEMS\tREPORTS GO TO")
	for _, c := range list {
		fmt.Fprintf(w, "%s\t%d\t%s\n", c.Name, len(c.Systems), cmp.Or(strings.Join(c.Emails, ", "), "-"))
	}
	w.Flush()
	return 0
}

// clientFlag gives a system the client called name, adding the client when there is none; an
// empty name takes the system out of the one it is under.
func clientFlag(d *local.Data, c *local.Connection, name string) error {
	if strings.TrimSpace(name) == "" {
		c.Client = ""
		return nil
	}
	k, ok := d.ClientByName(name)
	if !ok {
		var err error
		if k, err = d.AddClient(name, nil); err != nil {
			return err
		}
	}
	c.Client = k.ID
	return nil
}

// connectionAddMany adds every website of a list at once.
func connectionAddMany(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("connection add-many", stderr)
	under := l.flags.String("client", "", "the client the websites go under, where the list names none")
	sheet := l.flags.String("sheet", "", "the sheet of an Excel workbook to read (the first with rows when not given)")
	yes := l.flags.Bool("yes", false, "add them without asking")
	l.flags.Usage = func() {
		fmt.Fprint(stderr, `Usage: incentru connection add-many <file|-> [--client NAME] [--yes]

Adds a website for each row of a list: a text file with addresses, or a spreadsheet (.csv, .tsv,
.xlsx) with the columns Address, Name, Client and Email, of which only Address is needed. Clients that are not
there yet are added, and Email is where a client's reports go.

`)
		l.flags.PrintDefaults()
	}
	files, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(files) != 1 {
		return complain(stderr, 2, "give the list: incentru connection add-many <file|->")
	}
	var b []byte
	var err error
	name := filepath.Base(files[0])
	if files[0] == "-" {
		if !*yes {
			return complain(stderr, 2, "a list from standard input needs --yes")
		}
		name = "sites.csv"
		b, err = io.ReadAll(io.LimitReader(stdin, 11<<20))
	} else {
		b, err = named.ReadFile(files[0])
	}
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	draft, err := readSites(name, b, *sheet)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	_, d, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	rows := checkSites("en", d, draft.Rows)
	ready := 0
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ROW\tADDRESS\tNAME\tCLIENT\tSTATE")
	for _, r := range rows {
		state := cmp.Or(r.Why, r.State)
		if r.State == client.SiteReady {
			ready++
		} else {
			r.Name = "-"
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n", r.N, cmp.Or(r.Address, "-"), r.Name, cmp.Or(r.Client, *under, "-"), state)
	}
	w.Flush()
	if ready == 0 {
		return complain(stderr, 1, "none of these websites can be added")
	}
	if !*yes {
		if !stdinIsTerminal() {
			return complain(stderr, 2, "nothing was added: repeat the command with --yes to add %d", ready)
		}
		answer, err := ask(stderr, fmt.Sprintf("Add %d? (yes/no)", ready), "no")
		if err != nil || !slices.Contains([]string{"y", "yes"}, strings.ToLower(strings.TrimSpace(answer))) {
			return complain(stderr, 1, "nothing was added")
		}
	}
	ops := &nodeOps{directory: directory, locksFile: *l.locksFile, explicitDir: true, getenv: getenv, log: quietLog()}
	res, err := ops.AddSites(ctx, client.SitesRequest{Rows: rows, Client: *under})
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "added %d", len(res.Added))
	if n := len(res.Clients); n > 0 {
		fmt.Fprintf(stdout, "; new clients: %s", strings.Join(res.Clients, ", "))
	}
	fmt.Fprintln(stdout)
	return 0
}
