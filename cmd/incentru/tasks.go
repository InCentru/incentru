// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

const tasksUsage = `Usage: incentru tasks <command> [flags]

A task is a job done in your systems in a few steps, such as "Someone is leaving": incentru
shows every change first, makes them one step at a time, and can undo them for 30 days. The
same tasks are in the Client and, for AI tools, in incentru's MCP tools.

Commands:
  script FILE [--hide TEXT] [--show TEXT] [--hand] [--keep-original]
                             check a local copy, or keep it and print a request for your AI
  list [--json]              the tasks you can run here
      --actions              every single action your systems have, instead
      --system <name>        only those of one system
  show <task>                a task's inputs and steps
  run <task> [flags]         show the changes, ask, then run them
      --system <name>        run it only on this system; repeat for each
      --client <name>        run it only on the systems of this client
      --input key=value      an input; repeat for each (a person by email or login, a thing by name, tag or id)
      --step <id>=on|off     turn an optional step on or off; repeat for each
      --at <time>            run later, such as 2026-05-31T18:00:00+02:00
      --yes                  run without asking
      --over-brake           run it although it would change more than its rules (stop_if) allow
      --accept-answers       with --yes, let a task that asks a model go by its answers unseen
      --json                 print the run as JSON
  run <task> --rows <file>   run it for every row of a spreadsheet (.xlsx or .csv): all rows are
                             checked first, and a row that fails does not stop the others
      --column "<name>=key"  which input a column fills in, when its name does not say
      --save <file>          write the result: the same rows, what happened to each, and the
                             passwords incentru made
  run <task> --rows <table>=<file>
                             for a task with tables, the rows of one of them; without the name
                             when only one can be meant. --column and --save work as above
      --first <number>       only for so many things from the start of its list: try it with 1
      --only VALUE           only for this one of the list, such as a login (repeatable)
      --only-failed          only for those that did not work the last time
  runs [--json]              recent and scheduled runs
  undo <run> [--step <id>]   undo a run's steps: all that can be undone, or the ones named;
                             the id of a list undoes all its rows
      --outcome <word>       of a run that goes through a list, only what was made, changed,
                             failed or is left to check
      --thing <number>       only this thing of its list; repeat for each
  stop <run>                 stop a run that goes through a list, after the things in hand
  go-on <run>                go on with a run that stopped, within 24 hours of its start
  cancel <run>               cancel a scheduled run, or the steps a run still waits to run
  written [--json]           the jobs AI tools wrote for incentru, kept for 30 days
  save <written task>        keep one of them as your own task, to run without an AI tool
      --name <name>          what to call it
      --over <task>          put it in the place of this task of yours, such as one it corrects
  beside <task> [flags]      try a task beside the script it replaces: what the comparisons found
      --file <file>          compare the file the script wrote with the table the task gives now
      --by <column>          the task's column that says which row is which
      --column "<name>=key"  the task's column for one of the script's, when its name does not say
      --sheet <name>         the sheet of the script's file
      --save <file>          write every difference to this .xlsx or .csv file
  beside before <task>       read what the task would change, before the script runs. --input and
                             --rows are what you would give to run the task
  beside nightly <task> --at HH:MM --minutes N
                             compare each night around the script's usual time and duration
  beside off <task>          stop comparing each night
  beside after <task>        compare, once the script ran, what it changed with what the task would
                             have changed. The task changes nothing
  beside again <task>        compare the script's file once more, with the task as it is now
  beside delete <task>       delete what the comparisons read; it goes by itself after 7 days
  messages <own:id>          the messages a task sends: write once, look at one with a real record, test it
    show [<message>]         the words of its messages; --json prints them for edit
    look [<message>]         the message as the task would send it now, for the first thing of its list
      --number <n>           for this one of the list instead
      --language <code>      in this language instead of the one the task would choose
      --input, --rows        what you would give to run the task; --rows takes a .csv file
    test [<message>] --to <address or channel>
                             send what look shows there, and to nobody else
    edit <message> --file <file>
                             put the message in the file in its place, or add it
    versions [<message>]     its earlier versions
    restore <message> [<n>]  go back to one of them
  answers <own:id> <step>    ask the model of a step about the first things, and change nothing
      --first <number>       for so many things: 3 unless you say, 5 at the most
  messages waiting           the messages that wait for your OK
  messages send <id>|--all   send them; --again sends one that may have been sent already
  messages drop <id>         do not send it
  file <task>                print the file of a ready-made task, or of one of your own as it is kept
                             here: change it and put it in tasks.d, or save one from it in the app
  check <file>               say whether a task you wrote as a file is right, for the systems here
  offer <own:id>             show the file that offers your task to everybody, without your details,
                             and the page to send it from. incentru sends nothing itself
      --text <text>=<words>  your wording of a text of it (repeatable)
      --out <file>           write the file here

Your own tasks, made in the Client or written as files in tasks.d, are listed as own:<id>.

Flags:
  --state-dir <dir>          the state directory

Scheduled runs and steps that wait some days run while the Client or 'incentru up' runs.
`

// repeated is a flag that may be given several times.
type repeated []string

func (r *repeated) String() string     { return strings.Join(*r, ",") }
func (r *repeated) Set(v string) error { *r = append(*r, v); return nil }

// last is the last value given, or "".
func (r repeated) last() string {
	if len(r) == 0 {
		return ""
	}
	return r[len(r)-1]
}

// namedSystems are the ids of the connections called names, or of all those of the client called
// under; with both, of those names under the client. It also gives the client's name.
func namedSystems(directory string, names []string, under string) (ids []string, client string, err error) {
	ops := &nodeOps{directory: directory, explicitDir: true, log: quietLog()}
	_, d, err := ops.open()
	if err != nil {
		return nil, "", err
	}
	id := ""
	if under != "" {
		c, ok := d.ClientByName(under)
		if !ok {
			return nil, "", fmt.Errorf("there is no client called %q", under)
		}
		id, client = c.ID, c.Name
	}
	ids, err = ops.onlySystems(rules.OnMachine(context.Background()), names, id)
	return ids, client, err
}

// givenInputs are the inputs of --input, each a key=value.
func givenInputs(inputs []string) (map[string]any, error) {
	out := map[string]any{}
	for _, kv := range inputs {
		k, v, found := strings.Cut(kv, "=")
		if !found {
			return nil, errors.New("--input is key=value, such as --input person=mei.chen@example.org")
		}
		var j any
		if t := strings.TrimSpace(v); (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) && json.Unmarshal([]byte(t), &j) == nil {
			out[k] = j
		} else {
			out[k] = v
		}
	}
	return out, nil
}

func runTasksCmd(ctx context.Context, args []string, in io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, tasksUsage)
		return 2
	}
	cmd := args[0]
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Fprint(stdout, tasksUsage)
		return 0
	}
	l := newLocalFlags("tasks "+cmd, stderr)
	asJSON := l.flags.Bool("json", false, "print JSON")
	actions := l.flags.Bool("actions", false, "list every single action")
	var systems repeated
	l.flags.Var(&systems, "system", "only the tasks or actions of this system (run: only on it; repeatable)")
	under := l.flags.String("client", "", "run only on the systems of this client")
	yes := l.flags.Bool("yes", false, "run without asking")
	overBrake := l.flags.Bool("over-brake", false, "run it although it would change more than its rules allow")
	acceptAnswers := l.flags.Bool("accept-answers", false, "with --yes, let a task that asks a model go by its answers unseen")
	name := l.flags.String("name", "", "what to call the saved task")
	at := l.flags.String("at", "", "run at this time")
	minutes := l.flags.Int("minutes", 0, "how many minutes the script usually runs")
	first := l.flags.Int("first", 0, "run only for so many things from the start of the list")
	var chosen repeated
	l.flags.Var(&chosen, "only", "run only for the person or thing with this name in the list (repeatable)")
	onlyFailed := l.flags.Bool("only-failed", false, "run only for the things that did not work the last time")
	save := l.flags.String("save", "", "write what happened to each row to this file")
	over := l.flags.String("over", "", "save the task in the place of this one")
	file := l.flags.String("file", "", "the file the script wrote")
	by := l.flags.String("by", "", "the task's column that says which row is which")
	sheet := l.flags.String("sheet", "", "the sheet of the script's file")
	outcome := l.flags.String("outcome", "", "undo only the things that ended so: made, changed, failed or check")
	var inputs, steps, columns, things, rows repeated
	l.flags.Var(&rows, "rows", "run the task for every row of this spreadsheet, or with the rows of a table, as table=file")
	l.flags.Var(&things, "thing", "undo only the thing with this number")
	l.flags.Var(&columns, "column", "what a column of the spreadsheet fills in, as name=input")
	l.flags.Var(&inputs, "input", "an input, as key=value")
	l.flags.Var(&steps, "step", "a step, as id=on or id=off (undo: a step id)")
	var message messageFlags
	if cmd == "messages" {
		l.flags.IntVar(&message.number, "number", 0, "the message for this one of the list")
		l.flags.StringVar(&message.language, "language", "", "the message in this language")
		l.flags.StringVar(&message.to, "to", "", "the address or channel a test goes to")
		l.flags.BoolVar(&message.all, "all", false, "send all that wait")
		l.flags.BoolVar(&message.again, "again", false, "send a message that may have been sent already")
	}
	var hide, show repeated
	var hand, keep bool
	out := ""
	if cmd == "offer" {
		l.flags.Var(&hide, "text", "your wording of a text, as text=words (repeatable)")
		l.flags.StringVar(&out, "out", "", "write the file here")
	}
	if cmd == "script" {
		l.flags.Var(&hide, "hide", "hide every occurrence")
		l.flags.Var(&show, "show", "show a false match")
		l.flags.BoolVar(&hand, "hand", false, "keep the copy")
		l.flags.BoolVar(&keep, "keep-original", false, "also keep the original encrypted")
	}
	positional, code, ok := l.parse(args[1:])
	if !ok {
		return code
	}
	directory := stateDir(*l.dir, getenv)
	if cmd == "script" {
		if len(positional) != 1 {
			return complain(stderr, 2, "give one script file")
		}
		o := &nodeOps{directory: directory, locksFile: *l.locksFile, getenv: getenv, log: quietLog()}
		return o.tasksScript(ctx, positional[0], hide, show, hand, keep, stdout, stderr)
	}
	if cmd == "offer" {
		if len(positional) != 1 {
			return complain(stderr, 2, "name the task: incentru tasks offer <own:id>")
		}
		o := &nodeOps{directory: directory, locksFile: *l.locksFile, getenv: getenv, log: quietLog()}
		return o.printOffer(stdout, stderr, hide, out, func(texts map[string]string) (client.Offer, error) {
			return o.offerTask(ctx, strings.TrimPrefix(positional[0], tasks.PrefixOwn), texts)
		})
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	// The first passwords a task makes are shown on a terminal only, never into a pipe or a file:
	// without one, the app runs such a task and shows them.
	var made *tasks.MadePasswords
	if cmd == "run" && !*asJSON && stdinIsTerminal() && stdoutIsTerminal(stdout) {
		made = tasks.NewMadePasswords()
	}
	if cmd == "run" && len(rows) > 0 {
		if made = nil; *save != "" {
			made = tasks.NewMadePasswords() // for the file of --save
		}
	}
	if cmd == "messages" {
		if err := ensureLocalKey(directory); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	e, err := newTaskEngine(directory, *l.locksFile, getenv, log, nil, made, nil, nil)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	need := func(what string) (string, bool) {
		if len(positional) != 1 {
			complain(stderr, 2, "name the %s: incentru tasks %s <%s>", what, cmd, what)
			return "", false
		}
		return positional[0], true
	}
	switch cmd {
	case "messages":
		message.file, message.inputs, message.rows, message.json = *file, inputs, rows, *asJSON
		return tasksMessages(ctx, e, positional, message, stdout, stderr)
	case "answers":
		if len(positional) != 2 {
			return complain(stderr, 2, "name the task and its step: incentru tasks answers <own:id> <step>")
		}
		return tasksAnswers(ctx, e, positional[0], tasks.AnswersAsk{Step: strings.TrimPrefix(positional[1], "@"), N: *first}, inputs, rows, *asJSON, stdout, stderr)
	case "check":
		if len(positional) != 1 {
			return complain(stderr, 2, "name the file: incentru tasks check <file>")
		}
		return tasksCheck(ctx, e, positional[0], stdout, stderr)
	case "list":
		if *actions {
			return actionsList(ctx, e, systems.last(), *asJSON, stdout, stderr)
		}
		return tasksList(ctx, e, systems.last(), *asJSON, stdout, stderr)
	case "written":
		return tasksWritten(ctx, e, *asJSON, stdout, stderr)
	case "save":
		id, ok := need("written task")
		if !ok {
			return 2
		}
		return tasksSave(ctx, e, id, *name, *over, stdout, stderr)
	case "beside":
		re, err := newRoutineEngine(directory, *l.locksFile, getenv, log, e, nil, false)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return tasksBeside(ctx, e, re, positional, besideFlags{at: *at, minutes: *minutes, file: *file, by: *by, sheet: *sheet, save: *save, columns: columns, inputs: inputs, rows: rows, json: *asJSON}, stdout, stderr)
	case "show":
		id, ok := need("task")
		if !ok {
			return 2
		}
		return tasksShow(ctx, e, id, stdout, stderr)
	case "file":
		id, ok := need("task")
		if !ok {
			return 2
		}
		return tasksFile(ctx, e, id, stdout, stderr)
	case "run":
		id, ok := need("task")
		if !ok {
			return 2
		}
		req := tasks.Request{Inputs: map[string]any{}, Steps: map[string]bool{}}
		if len(systems) > 0 || *under != "" {
			if req.Only, req.Client, err = namedSystems(directory, systems, *under); err != nil {
				return complain(stderr, 1, "%v", err)
			}
		}
		if req.Inputs, err = givenInputs(inputs); err != nil {
			return complain(stderr, 2, "%v", err)
		}
		for _, kv := range steps {
			k, v, found := strings.Cut(kv, "=")
			if !found || (v != "on" && v != "off") {
				return complain(stderr, 2, "--step is id=on or id=off, such as --step directory/groups=off")
			}
			req.Steps[k] = v == "on"
		}
		var when time.Time
		if *at != "" {
			if when, err = parseWhen(*at); err != nil {
				return complain(stderr, 2, "--at is a time such as 2026-05-31T18:00:00+02:00")
			}
		}
		d, err := e.Def(ctx, id)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if *first < 0 || *first > 0 && *onlyFailed {
			return complain(stderr, 2, "--first is a number above 0, and not together with --only-failed")
		}
		if *first > 0 || *onlyFailed {
			if !d.HasBlock() {
				return complain(stderr, 2, "--first and --only-failed are for a task with steps for each one in a list")
			}
			req.Pick = &tasks.Choice{First: *first, FailedLast: *onlyFailed}
		}
		if len(chosen) > 0 {
			switch {
			case req.Pick != nil:
				return complain(stderr, 2, "--only is not together with --first or --only-failed")
			case slices.ContainsFunc(chosen, func(x string) bool { return strings.TrimSpace(x) == "" }):
				return complain(stderr, 2, "--only names one of the list, such as --only ana")
			case !d.Picks():
				return complain(stderr, 2, "--only is for a task with steps for each one in a list, or one that compares two lists")
			}
			req.Pick = &tasks.Choice{IDs: chosen}
		}
		if len(d.Tables) > 0 {
			if req.Tables, err = givenTables(d, rows, columns); err != nil {
				return complain(stderr, 2, "%v", err)
			}
			return tasksRun(ctx, e, id, req, when, *save, *yes, *overBrake, *acceptAnswers, *asJSON, in, stdout, stderr)
		}
		if len(rows) > 0 {
			if len(rows) > 1 {
				return complain(stderr, 2, "the task takes one spreadsheet: give --rows once")
			}
			if *at != "" {
				return complain(stderr, 2, "a list runs at once: leave out --at")
			}
			if req.Only != nil {
				return complain(stderr, 2, "a list runs on every system of its task: leave out --system and --client")
			}
			return tasksRunList(ctx, e, id, req, listFlags{rows.last(), *save, columns, *yes, *asJSON}, in, stdout, stderr)
		}
		return tasksRun(ctx, e, id, req, when, *save, *yes, *overBrake, *acceptAnswers, *asJSON, in, stdout, stderr)
	case "runs":
		return tasksRuns(e, *asJSON, stdout, stderr)
	case "undo":
		id, ok := need("run")
		if !ok {
			return 2
		}
		if code, isList := tasksUndoList(ctx, e, id, stdout, stderr); isList {
			return code
		}
		if r, err := e.Get(id); err == nil && len(r.Plan.Blocks()) > 0 && len(steps) == 0 {
			return tasksUndoThings(ctx, e, r, *outcome, things, stdout, stderr)
		}
		if *outcome != "" || len(things) > 0 {
			return complain(stderr, 2, "--outcome and --thing are for a run that goes through a list")
		}
		done, r, err := e.Undo(ctx, id, steps, false)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		for _, u := range done {
			if u.OK {
				fmt.Fprintf(stdout, "Undone: %s (%s)\n", u.Title, u.Conn)
			} else {
				fmt.Fprintf(stdout, "Not undone: %s (%s): %s\n", u.Title, u.Conn, undoWhy(u))
			}
		}
		for _, u := range r.Stays(steps) {
			fmt.Fprintf(stdout, "Can't be undone: %s (%s)\n", u.Title, u.Conn)
		}
		if len(done) == 0 {
			fmt.Fprintln(stdout, "Nothing to undo.")
		}
		fmt.Fprintf(stdout, "The run is %s.\n", r.State)
		return 0
	case "stop", "go-on":
		id, ok := need("run")
		if !ok {
			return 2
		}
		if cmd == "stop" {
			return tasksStop(e, id, stdout, stderr)
		}
		return tasksGoOn(ctx, e, id, *asJSON, stdout, stderr)
	case "cancel":
		id, ok := need("run")
		if !ok {
			return 2
		}
		r, err := e.Cancel(ctx, id)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintf(stdout, "The run is %s.\n", r.State)
		return 0
	}
	fmt.Fprintf(stderr, "incentru: unknown tasks command %q\n\n%s", cmd, tasksUsage)
	return 2
}

func undoWhy(u tasks.UndoStep) string {
	if u.Note != nil {
		return u.Note.English()
	}
	return u.Message
}

// parseWhen reads a time as RFC 3339, or as "2006-01-02 15:04" in local time.
func parseWhen(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.ParseInLocation("2006-01-02 15:04", s, time.Local)
}

func actionsList(ctx context.Context, e *tasks.Engine, system string, asJSON bool, stdout, stderr io.Writer) int {
	list, err := e.Actions(ctx, system)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	type row struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description,omitempty"`
		System      string `json:"system"`
		About       string `json:"about,omitempty"`
		Changes     bool   `json:"changes"`
		Expert      bool   `json:"expert,omitempty"`
	}
	out := []row{}
	for _, a := range list {
		about := cmp.Or(a.About.Label, preview.Humanize(a.About.Kind))
		out = append(out, row{a.ID, a.Title, a.Description, a.Conn.Name, about, a.Changes, a.Expert})
	}
	if asJSON {
		return printJSON(stdout, stderr, out)
	}
	if len(out) == 0 {
		fmt.Fprintln(stdout, "No actions yet: they come with the systems you connect.")
		return 0
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ACTION\tWHAT\tABOUT\tDOES")
	for _, r := range out {
		does := "looks"
		if r.Changes {
			does = "changes"
		}
		if r.Expert {
			does += ", for experts"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.ID, r.Title, r.About, does)
	}
	w.Flush()
	return 0
}

func tasksList(ctx context.Context, e *tasks.Engine, system string, asJSON bool, stdout, stderr io.Writer) int {
	defs, err := e.List(ctx)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if system != "" {
		defs = slices.DeleteFunc(defs, func(d tasks.Def) bool { return !slices.Contains(d.Systems(), system) })
	}
	if asJSON {
		type row struct {
			ID          string   `json:"id"`
			Title       string   `json:"title"`
			Description string   `json:"description,omitempty"`
			Systems     []string `json:"systems"`
			Changes     bool     `json:"changes"`
		}
		out := []row{}
		for _, d := range defs {
			out = append(out, row{d.ID, d.Title, d.Description, d.Systems(), d.Changes()})
		}
		return printJSON(stdout, stderr, out)
	}
	if len(defs) == 0 {
		fmt.Fprintln(stdout, "No tasks yet: they come with the systems you connect.")
		return 0
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "TASK\tWHAT\tSYSTEMS")
	if system == "" {
		defs = tasks.Once(defs)
	}
	for _, d := range defs {
		// A system's own list has its own tasks, not those for several systems at once.
		if system != "" && d.Every {
			continue
		}
		where := strings.Join(d.Systems(), ", ")
		if n := len(d.Systems()); n > 3 {
			where = fmt.Sprintf("%d systems", n)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", d.ID, d.Title, where)
	}
	w.Flush()
	return 0
}

// tasksCheck says what is wrong with a task written as a file. Without any system here, only
// the file itself is checked.
func tasksCheck(ctx context.Context, e *tasks.Engine, path string, stdout, stderr io.Writer) int {
	t, err := tasks.ReadOwnFile(path)
	if err != nil {
		return complain(stderr, 1, "%s: %v", path, err)
	}
	if id := strings.TrimSuffix(filepath.Base(path), ".json"); !tasks.ValidOwnID(id) || filepath.Ext(path) != ".json" {
		return complain(stderr, 1, "%s: name the file <id>.json, the id in lower-case letters, digits, - and _", path)
	}
	if err := checkWhens(t); err != nil {
		return complain(stderr, 1, "%s: %v", path, err)
	}
	conns, err := e.Conns(ctx)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if len(conns) == 0 {
		fmt.Fprintf(stdout, "%s: the file is right. No system is set up here, so what its steps run was not checked.\n", path)
		return 0
	}
	d, err := e.OwnDef(ctx, t)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if d.Problem != nil {
		return complain(stderr, 1, "%s: %s", path, d.Problem.English())
	}
	fmt.Fprintf(stdout, "%s: right: %d steps on %s\n", path, len(t.Steps), strings.Join(d.Systems(), ", "))
	for _, warning := range d.AllWarnings() {
		fmt.Fprintf(stdout, "Warning: %s\n", warning.InStep().English())
	}
	showTables(stdout, d)
	return 0
}

func tasksShow(ctx context.Context, e *tasks.Engine, id string, stdout, stderr io.Writer) int {
	d, err := e.Def(ctx, id)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintln(stdout, d.Title)
	if d.Description != "" {
		fmt.Fprintln(stdout, d.Description)
	}
	if len(d.Inputs) > 0 {
		fmt.Fprintln(stdout, "\nInputs (--input key=value):")
		for _, in := range d.Inputs {
			req := ""
			if in.Required {
				req = ", required"
			}
			if in.Type == contract.NewPassword {
				continue // incentru makes it
			}
			fmt.Fprintf(stdout, "  %s\t%s (%s%s)\n", in.Key, in.Label, cmp.Or(strings.Join(in.Kinds, " or "), in.Type), req)
		}
	}
	if d.Problem != nil {
		fmt.Fprintf(stdout, "\nIt cannot run here: %s\n", d.Problem.English())
	}
	if len(d.Tables) > 0 {
		fmt.Fprintln(stdout, "\nTables:")
		showTables(stdout, d)
	}
	fmt.Fprintln(stdout, "\nSteps:")
	if d.Own != nil {
		showStages(stdout, d)
		if len(d.Own.StopIf) > 0 {
			fmt.Fprintln(stdout, "\nIt stops before anything changes, and asks:")
			for _, r := range d.Own.StopIf {
				fmt.Fprintf(stdout, "  %s\n", tasks.StopWords(r).English())
			}
		}
		return 0
	}
	showParts(stdout, d.Parts, "")
	return 0
}

// tasksWritten lists the tasks AI tools wrote.
func tasksWritten(ctx context.Context, e *tasks.Engine, asJSON bool, stdout, stderr io.Writer) int {
	type row struct {
		ID      string    `json:"id"`
		Title   string    `json:"title"`
		AITool  string    `json:"ai_tool,omitempty"`
		Time    time.Time `json:"time"`
		SavedAs string    `json:"saved_as,omitempty"`
		Changes bool      `json:"changes"`
	}
	rows := []row{}
	for _, x := range e.Written().List() {
		if x.Dismissed {
			continue
		}
		r := row{ID: tasks.PrefixWritten + x.ID, Title: x.Task.Name, AITool: x.AITool, Time: x.Time}
		if x.SavedAs != "" {
			r.SavedAs = tasks.PrefixOwn + x.SavedAs
		}
		if d, err := e.Def(ctx, r.ID); err == nil {
			r.Changes = d.Changes()
		}
		rows = append(rows, r)
	}
	if asJSON {
		if err := json.NewEncoder(stdout).Encode(rows); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return 0
	}
	if len(rows) == 0 {
		fmt.Fprintln(stdout, "No AI tool wrote a job here in the last 30 days.")
		return 0
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "TASK\tNAME\tAI TOOL\tWRITTEN\tSAVED AS")
	for _, r := range rows {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", r.ID, r.Title, cmp.Or(r.AITool, "-"), r.Time.Local().Format("2006-01-02 15:04"), cmp.Or(r.SavedAs, "-"))
	}
	_ = w.Flush()
	return 0
}

// tasksSave keeps a task an AI tool wrote as the person's own.
// over, when set, is the saved task it takes the place of.
func tasksSave(ctx context.Context, e *tasks.Engine, id, name, over string, stdout, stderr io.Writer) int {
	key, written := strings.CutPrefix(id, tasks.PrefixWritten)
	if !written || e.Written() == nil {
		return complain(stderr, 2, "%s is not a job an AI tool wrote: see them with incentru tasks written", id)
	}
	x, err := e.Written().Get(key)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if x.SavedAs != "" {
		if _, err := e.Own().Get(x.SavedAs); err == nil {
			return complain(stderr, 1, "it is saved already, as %s", tasks.PrefixOwn+x.SavedAs)
		}
	}
	x.Task.ID = ""
	if over != "" {
		f, err := e.Own().Get(strings.TrimPrefix(over, tasks.PrefixOwn))
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		x.Task.ID, x.Task.Name = f.Task.ID, f.Task.Name
	}
	if name != "" {
		x.Task.Name = name
	}
	t, err := e.SaveWritten(key, x.Task, nil)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "Saved as %s%s. Run it with: incentru tasks run %s%s\n", tasks.PrefixOwn, t.ID, tasks.PrefixOwn, t.ID)
	return 0
}

// showStages prints the steps of a task a person made, each with where its details come from.
func showStages(w io.Writer, d tasks.Def) {
	titles := map[string]string{}
	for _, st := range d.Stages {
		showStage(w, d, st, titles, "  ")
	}
}

// showStage prints one step, with the steps inside it further to the right. titles are those of the steps
// before it.
func showStage(w io.Writer, d tasks.Def, st tasks.Stage, titles map[string]string, indent string) {
	titles[st.Key] = st.Def.Title
	note := ""
	if st.Optional {
		note = map[bool]string{true: " (optional, off)", false: " (optional)"}[st.Off]
	}
	plain := func(field string) i18n.Msg { return i18n.V(field) }
	if st.List != nil {
		titles[st.Key] = tasks.ListTitle(st.List.Do).English()
		fmt.Fprintf(w, indent+"@%s\t%s%s\n", st.Key, titles[st.Key], note)
		for _, m := range tasks.ListWords(*st.List, plain, func(step string) i18n.Msg { return i18n.V(fmt.Sprintf("%q (@%s)", titles[step], step)) }) {
			fmt.Fprintf(w, indent+"    %s\n", m.English())
		}
	} else if st.Block != nil {
		fmt.Fprintf(w, indent+"@%s\t%s%s\n", st.Key, st.Def.Title, note)
	} else {
		fmt.Fprintf(w, indent+"@%s\t%s, on %s%s\n", st.Key, st.Def.Title, strings.Join(st.Def.Systems(), ", "), note)
	}
	if st.Model != nil {
		showModel(w, st, titles, indent+"    ")
	}
	for _, m := range tasks.WatchWords(contract.BundledWords(), st.Watch) {
		fmt.Fprintf(w, indent+"    %s\n", m.English())
	}
	for _, c := range st.If {
		fmt.Fprintf(w, indent+"    %s\n", tasks.ConditionWords(c, tasks.ConditionLabel(c, func(key string) string { return key })).English())
	}
	if st.Each != nil {
		title, conn, label := d.EachFrom(st)
		for _, m := range tasks.EachWords(*st.Each, i18n.V(fmt.Sprintf("%q", title)), conn, label) {
			fmt.Fprintf(w, indent+"    %s\n", m.In(i18n.English, nil))
		}
	}
	for _, in := range st.Def.Inputs {
		if v, ok := st.Input[in.Key]; ok {
			fmt.Fprintf(w, indent+"    %s: %s\n", in.Label, comesFrom(v, titles))
		}
	}
	showInside(w, d, st, titles, indent+"    ")
	if !st.Def.Action && st.Block == nil && st.List == nil {
		showParts(w, st.Def.Parts, "@"+st.Key)
	}
}

// comesFrom says where a value of a step comes from. titles are those of the steps before it.
func comesFrom(v contract.OwnValue, titles map[string]string) string {
	switch {
	case v.Ask != "":
		return "asks for " + v.Ask
	case v.Item != "":
		return v.Item + " of each one"
	case v.DaysAgo != nil:
		return strings.ToLower(daysAgoWords(i18n.English, *v.DaysAgo))
	case v.Worded != nil:
		return fmt.Sprintf("from the message %q", v.Worded.Name)
	case v.Text != "":
		return fmt.Sprintf("the text %q", v.Text)
	case v.Formula != "":
		return "worked out as " + v.Formula
	case v.From != nil:
		return fmt.Sprintf("%s from %q (@%s)", v.From.Value, titles[v.From.Step], v.From.Step)
	}
	raw, _ := json.Marshal(v.Always)
	return "always " + string(raw)
}

// showParts prints the steps of each system. A step's id is what --step takes.
func showParts(w io.Writer, parts []tasks.Part, stage string) {
	for _, p := range parts {
		m := p.Conn.Module()
		for _, s := range p.Task.Steps {
			note := ""
			if a := m.Actions[s.Action]; a == nil || !a.ReadOnly {
				note = " (changes something)"
			}
			if s.Optional || s.Off {
				note += map[bool]string{true: " (optional, off)", false: " (optional)"}[s.Off]
			}
			fmt.Fprintf(w, "  %s%s/%s\t%s%s\n", p.Conn.Name, stage, s.Key, s.Title, note)
		}
	}
}

func tasksRun(ctx context.Context, e *tasks.Engine, id string, req tasks.Request, at time.Time, save string, yes, overBrake, acceptAnswers, asJSON bool, in io.Reader, stdout, stderr io.Writer) int {
	var out *os.File
	saved := false
	if save != "" {
		if ext := strings.ToLower(filepath.Ext(save)); ext != ".csv" && ext != ".xlsx" {
			return complain(stderr, 2, "--save is a file that ends in .xlsx or .csv")
		}
		var err error
		if out, err = named.OpenFile(save, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); errors.Is(err, os.ErrExist) {
			return complain(stderr, 1, "%s is there already: choose another name for --save", save)
		} else if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		defer func() {
			if !saved {
				_ = out.Close()
				_ = named.Remove(save)
			}
		}()
	}
	p, err := checkTask(ctx, e, id, req, stderr)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if page := e.Report(ctx, p); page != nil {
		// A report with a period is a page of figures compared with the period before.
		if asJSON {
			return printJSON(stdout, stderr, map[string]any{"plan": p, "page": page})
		}
		fmt.Fprint(stdout, page.Gathered().Text(i18n.English, nil))
		return 0
	}
	printPlan(stdout, p)
	for _, s := range p.Blocks() {
		fmt.Fprintf(stdout, "\n%s, by number\n", s.StageTitle)
		printThings(stdout, e, s)
	}
	if b := p.Blocked(); len(b) > 0 {
		return complain(stderr, 1, "%s", b[0].English())
	}
	changes, _ := p.Changes()
	if p.Nothing() {
		fmt.Fprintf(stdout, "\n%s\n", tasks.NothingMsg().English())
	}
	if p.Report || changes == 0 {
		e.Settled(p, tasks.By{Tool: activity.ClientTool}, "")
		if out != nil && p.HasResult() {
			// What the task went through is its result, also when it changes nothing.
			if err := saveThings(ctx, e, &tasks.Run{Plan: p}, out); err != nil {
				return complain(stderr, 1, "the result could not be saved: %v", err)
			}
			saved = true
		}
		return 0
	}
	if p.Brake != nil && !overBrake {
		fmt.Fprintf(stdout, "\nStopped before anything changed. %s\n", p.Brake.Msg.English())
		if yes {
			return complain(stderr, 1, "nothing was changed: look at the list, and add --over-brake to run it all the same")
		}
	}
	if p.Questions != nil && yes && !acceptAnswers {
		return complain(stderr, 1, "nothing was changed: what a model answered decides what this task changes. Look at it, and add --accept-answers to run it all the same")
	}
	if !yes {
		if p.Brake != nil {
			fmt.Fprint(stdout, "Do it anyway? [y/N] ")
		} else {
			fmt.Fprintf(stdout, "\nMake %s? [y/N] ", p.Summary())
		}
		answer, _ := bufio.NewReader(in).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(stdout, "Nothing was changed.")
			return 1
		}
	}
	r, err := e.Start(ctx, p.ID, tasks.By{Tool: activity.ClientTool, Released: p.Brake != nil}, at)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if r.State == tasks.RunRunning {
		if r, err = followRun(ctx, e, r.ID, stderr); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	if out != nil {
		if err := saveThings(ctx, e, r, out); err != nil {
			return complain(stderr, 1, "the result could not be saved: %v", err)
		}
		saved = true
	}
	if asJSON {
		return printJSON(stdout, stderr, r)
	}
	printEnded(stdout, e, r)
	if err := printPasswords(stdout, e, r); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	return runCode(r)
}

// stdoutIsTerminal says whether w is a person's screen.
var stdoutIsTerminal = func(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// printPasswords shows the first passwords the run made, once, or says where they are.
func printPasswords(w io.Writer, e *tasks.Engine, r *tasks.Run) error {
	switch {
	case r.State == tasks.RunScheduled && r.Plan.MakesPasswords():
		fmt.Fprintln(w, "The first passwords are shown once in the app, after it ran.")
		return nil
	case r.State == tasks.RunScheduled || e.PasswordsState(r) == "":
		return nil
	}
	made, err := e.ShowPasswords(r.ID)
	if err != nil {
		return err
	}
	if len(made) == 0 {
		fmt.Fprintln(w, "\nThe first passwords could not be kept: set a new one for them.")
		return nil
	}
	fmt.Fprintln(w, "\nFirst passwords, shown only now. Give them in person or by phone, never by email:")
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for _, p := range made {
		note := "ask them to choose their own"
		if p.Change {
			note = "the system asks them for a new one"
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t(%s)\n", p.Conn, p.Login, p.Password, note)
	}
	return tw.Flush()
}

func printPlan(w io.Writer, p *tasks.Plan) {
	fmt.Fprintf(w, "%s: %s\n", p.Title, p.Summary())
	if !p.At.IsZero() {
		fmt.Fprintf(w, "It runs at %s.\n", p.At.Local().Format("2006-01-02 15:04"))
	}
	for _, t := range p.Tables {
		fmt.Fprintln(w, t.Words().English())
	}
	printCuts(w, p)
	if p.Questions != nil {
		fmt.Fprintln(w, p.Questions.Msg().English())
	}
	if p.Report && p.OnEach() {
		for _, s := range p.Together() {
			fmt.Fprintln(w)
			printShown(w, s)
		}
		for _, s := range p.Systems {
			if s.LeftOut != nil {
				fmt.Fprintf(w, "\n%s\n  Left out: %s\n", s.Conn, s.LeftOut.English())
				continue
			}
			head := "\n" + s.Conn + "\n"
			for _, st := range s.Steps {
				if st.State == tasks.StateFailed {
					fmt.Fprint(w, head)
					head = ""
					printFailed(w, st)
				}
			}
		}
		return
	}
	for _, s := range p.Systems {
		where := s.Conn
		if where == "" {
			where = s.StageTitle // a step on a list, which runs on no system
		}
		fmt.Fprintf(w, "\n%s\n", where)
		if s.LeftOut != nil {
			fmt.Fprintf(w, "  Left out: %s\n", s.LeftOut.English())
			continue
		}
		if s.Off {
			fmt.Fprintln(w, "  Left out")
			continue
		}
		for _, m := range p.Details(s) {
			fmt.Fprintf(w, "  %s\n", m.English())
		}
		for _, st := range s.Steps {
			switch {
			case len(st.Left) > 0:
				fmt.Fprintf(w, "  - Left out: administrator rights (%s)\n", strings.Join(st.Left, ", "))
			case !st.On:
				fmt.Fprintf(w, "  - %s (off)\n", st.Words())
			case st.Skipped:
				fmt.Fprintf(w, "  - %s (not needed)\n", st.Words())
			case st.Blocked != nil:
				fmt.Fprintf(w, "  ! %s: %s\n", st.Words(), st.Blocked.English())
			case st.Later && len(st.Does) > 0:
				fmt.Fprintf(w, "  * %s (worked out when it runs)\n", st.Words())
				for _, m := range st.Does {
					fmt.Fprintf(w, "      %s\n", m.English())
				}
			case st.Later:
				fmt.Fprintf(w, "  * %s (worked out when it runs)\n", st.Words())
			case st.State == tasks.StateFailed:
				printFailed(w, st)
			case !st.Changes:
				fmt.Fprintf(w, "  = %s\n", st.Words())
			default:
				fmt.Fprintf(w, "  * %s\n", st.Words())
			}
			for _, it := range st.Items {
				if pr := it.Preview; pr != nil && st.Changes {
					same := ""
					if it.Idle() {
						same = " (already so)"
					}
					fmt.Fprintf(w, "      %s%s\n", cmp.Or(pr.Does, pr.Summary), same)
					for _, r := range pr.Rows {
						if r.HasBefore {
							fmt.Fprintf(w, "        %s: %s -> %s\n", r.Field, r.Before, r.After)
						} else {
							fmt.Fprintf(w, "        %s: %s\n", r.Field, r.After)
						}
					}
				}
				for _, pb := range it.Problems {
					fmt.Fprintf(w, "      Problem: %s\n", pb)
				}
				for _, m := range it.Warnings {
					fmt.Fprintf(w, "      Note: %s\n", m.English())
				}
				if it.Shown != nil {
					printShown(w, it.Shown)
				}
			}
		}
	}
}

// printFailed says that a step failed while the task was planned, and each reason once.
func printFailed(w io.Writer, st *tasks.Step) {
	var why []string
	for _, it := range st.Items {
		if it.State != tasks.StateFailed {
			continue
		}
		if msg := itemMessage(it); !slices.Contains(why, msg) {
			why = append(why, msg)
		}
	}
	if len(why) == 1 {
		fmt.Fprintf(w, "  ! %s (failed): %s\n", st.Title, why[0])
		return
	}
	fmt.Fprintf(w, "  ! %s (failed)\n", st.Title)
	for _, msg := range why {
		fmt.Fprintf(w, "      %s\n", msg)
	}
}

// itemMessage is what a step's item says about how it went. A failed item without words of its
// own was answered, but not with what the step expects.
func itemMessage(it *tasks.Item) string {
	switch {
	case it.Note != nil:
		return it.Note.English()
	case it.Message == "" && it.State == tasks.StateFailed:
		return "The check did not pass."
	}
	return it.Message
}

// printCuts says which steps leave out a part of their list, and what was left out because a fact is
// not known.
func printCuts(w io.Writer, p *tasks.Plan) {
	for _, m := range append(p.Cuts(), p.NotKnown()...) {
		fmt.Fprintf(w, "Note: %s\n", m.English())
	}
}

func printShown(w io.Writer, s *tasks.Shown) {
	for _, line := range s.Says {
		fmt.Fprintf(w, "      %s\n", line)
	}
	if s.Value != "" {
		fmt.Fprintf(w, "      %s: %s\n", s.Label, s.Value)
		return
	}
	fmt.Fprintf(w, "      %s\n", s.Label)
	defer func() {
		for _, p := range s.Parts {
			printShown(w, p)
		}
	}()
	if len(s.Columns) == 0 {
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if strings.Join(s.Columns, "") != "" {
		fmt.Fprintf(tw, "      %s\n", strings.Join(s.Columns, "\t"))
	}
	for _, r := range s.Rows {
		fmt.Fprintf(tw, "      %s\n", strings.Join(r, "\t"))
	}
	tw.Flush()
	if s.Cut {
		fmt.Fprintf(w, "      Showing the first %d.\n", len(s.Rows))
	} else if s.More > 0 {
		fmt.Fprintf(w, "      and %d more\n", s.More)
	}
}

func printRun(w io.Writer, r *tasks.Run) {
	fmt.Fprintf(w, "\nRun %s: %s\n", r.ID, r.State)
	printCuts(w, r.Plan)
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				line := fmt.Sprintf("  %s: %s", it.ID, it.State)
				if msg := itemMessage(it); msg != "" {
					line += ": " + msg
				}
				if !it.Due.IsZero() {
					line += " (" + it.Due.Local().Format("2006-01-02 15:04") + ")"
				}
				fmt.Fprintln(w, line)
				if it.Shown != nil {
					printShown(w, it.Shown)
				}
			}
		}
	}
	if r.State == tasks.RunScheduled {
		fmt.Fprintf(w, "It runs at %s, while the Client or 'incentru up' runs.\n", r.At.Local().Format("2006-01-02 15:04"))
	}
}

func tasksRuns(e *tasks.Engine, asJSON bool, stdout, stderr io.Writer) int {
	runs, err := e.Runs()
	if err != nil && !errors.Is(err, tasks.ErrNotFound) {
		return complain(stderr, 1, "%v", err)
	}
	if asJSON {
		return printJSON(stdout, stderr, runs)
	}
	lists, err := e.Lists()
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if len(runs)+len(lists) == 0 {
		fmt.Fprintln(stdout, "No runs yet.")
		return 0
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "RUN\tTASK\tSTATE\tWHEN")
	listLines(w, lists)
	for _, r := range runs {
		when := r.Started
		if when.IsZero() {
			when = r.At
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.ID, r.Plan.Title, r.State, when.Local().Format("2006-01-02 15:04"))
	}
	w.Flush()
	return 0
}

func printJSON(stdout, stderr io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	return 0
}

// tasksFile prints the file of a ready-made task or of a person's own.
func tasksFile(ctx context.Context, e *tasks.Engine, id string, stdout, stderr io.Writer) int {
	if own, ok := strings.CutPrefix(id, tasks.PrefixOwn); ok {
		if _, err := e.Def(ctx, id); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		f, err := e.Own().Get(own)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if f.Problem != "" {
			return complain(stderr, 1, "%s: %s", id, f.Problem)
		}
		f.Task.ID = ""
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(f.Task); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return 0
	}
	key := strings.TrimPrefix(id, tasks.PrefixRecipe)
	if t := e.Ready().Task(key); t != nil {
		fmt.Fprint(stdout, string(t.Raw))
		return 0
	}
	if title := e.Ready().Title(key); title != "" {
		return complain(stderr, 1, "%s has no file: it does what a task's file cannot say", title)
	}
	return complain(stderr, 1, "%s has no file: only the ready-made tasks and your own do, such as recipe:announcement", id)
}
