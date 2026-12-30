// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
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

run and approve wait until the change is made, and end with an error when it failed. A task
that runs later, or a step that waits some days, is left to the Client or 'incentru up'.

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
		note := ""
		if r.When.Schedule != nil && slices.ContainsFunc(r.Do, func(d contract.Do) bool { return d.Task != nil }) {
			checked, err := checkBrake(ctx, stateDir(*l.dir, getenv), *l.locksFile, getenv, r)
			if err != nil {
				return complain(stderr, 1, "%s: %v", positional[0], err)
			}
			if !checked {
				note = "Its task is not on this machine, so it was not checked whether it needs stop_if.\n"
			}
		}
		fmt.Fprintf(stdout, "%s is a good routine: %s.\n%s", positional[0], routines.WhenWords(r).English(), note)
		return 0
	}
	directory := stateDir(*l.dir, getenv)
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if cmd == "on" || cmd == "run" {
		if err := ensureLocalKey(directory); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	te, err := newTaskEngine(directory, *l.locksFile, getenv, log, nil, nil, nil, nil)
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
				out = append(out, routineSummary(ctx, lang, e, it))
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
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.ID, on, routines.WhenWords(it.Routine).English(), e.LastWords(ctx, lang, it.Last))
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
		fmt.Fprintf(stdout, "%s: %s. %s.\n", it.Name, routines.WhenWords(it.Routine).English(), e.LastWords(ctx, lang, it.Last))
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
			fmt.Fprintf(stdout, "%s  %s  %s\n", r.ID, r.Started.Local().Format("2006-01-02 15:04"), e.Headline(ctx, lang, r))
		}
		return 0
	case "ready":
		out, err := readyRoutines(ctx, lang, e, te, nil, func(routines.Item) bool { return true })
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
			r, err := e.FromReady(ctx, id, in)
			if err != nil {
				return complain(stderr, 1, "%v", err)
			}
			fmt.Fprintf(stdout, "%s is on, as %s: %s.\n", r.Name, r.ID, routines.WhenWords(r).English())
			return 0
		}
		if err := e.SetOn(ctx, id, cmd == "on"); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintf(stdout, "%s is %s.\n", id, cmd)
		return 0
	case "run":
		id, ok := one("routine")
		if !ok {
			return 2
		}
		began := time.Now()
		r, err := e.RunNow(ctx, id)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return endRoutineRun(ctx, stdout, stderr, lang, e, te, r, began, *asJSON)
	case "runs":
		id := ""
		if len(positional) == 1 {
			id = positional[0]
		}
		runs := e.Runs(id)
		if *asJSON {
			var out []any
			for _, r := range runs {
				out = append(out, routineRun(ctx, lang, e, r))
			}
			return printJSON(stdout, stderr, out)
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "RUN\tROUTINE\tSTARTED\tWHAT CAME OF IT")
		for _, r := range runs {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.ID, r.Name, r.Started.Local().Format("2006-01-02 15:04"), e.Headline(ctx, lang, r))
		}
		return flushed(tw, stderr)
	case "approve", "decline":
		id, ok := one("run")
		if !ok {
			return 2
		}
		began := time.Now()
		r, err := e.Decide(ctx, id, cmd == "approve")
		if err == nil {
			r, err = afterAnswer(ctx, e, r)
		}
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return endRoutineRun(ctx, stdout, stderr, lang, e, te, r, began, *asJSON)
	}
	fmt.Fprint(stderr, routinesUsage)
	return 2
}

// checkBrake says what a routine lacks that runs a task on a schedule which can take many things away.
// It is not checked when the task is not on this machine.
func checkBrake(ctx context.Context, directory, locksFile string, getenv func(string) string, r contract.Routine) (checked bool, _ error) {
	log := slog.New(slog.DiscardHandler)
	te, err := newTaskEngine(directory, locksFile, getenv, log, nil, nil, nil, nil)
	if err != nil {
		return false, err
	}
	e, err := newRoutineEngine(directory, locksFile, getenv, log, te, nil, false)
	if err != nil {
		return false, err
	}
	return e.HasTasks(ctx, r), e.CheckBrake(ctx, r)
}

// answerWait is how long approve and decline wait for another incentru that is running the
// routines.
const answerWait = time.Minute

// afterAnswer goes on with a run the person just answered while another incentru was running the
// routines: here once that one is done, unless it went on with the run itself.
func afterAnswer(ctx context.Context, e *routines.Engine, r *routines.Run) (*routines.Run, error) {
	ctx, cancel := context.WithTimeout(ctx, answerWait)
	defer cancel()
	for answered := r.ApprovalID; r.State == routines.StateWaiting && r.ApprovalID == answered; {
		select {
		case <-ctx.Done():
			return nil, errors.New("your answer is kept, but another incentru is still running the routines: it goes on with this run when it is done")
		case <-time.After(200 * time.Millisecond):
		}
		busy := e.Tick(ctx)
		if busy != nil && !errors.Is(busy, routines.ErrBusy) {
			return nil, busy
		}
		var err error
		if r, err = e.Run(r.ID); err != nil || busy == nil {
			return r, err
		}
	}
	return r, nil
}

// endRoutineRun waits for the tasks a run started since began, whose steps would stop with this
// process, and prints the run and what came of them. The exit code is 1 when the run or one of
// its tasks failed. A task that runs later, or has steps that wait for their day, is not waited
// for.
func endRoutineRun(ctx context.Context, stdout, stderr io.Writer, lang string, e *routines.Engine, te *tasks.Engine, r *routines.Run, began time.Time, asJSON bool) int {
	defer endOthers(ctx, stderr, e, te)
	r, err := e.Finish(ctx, r)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	var made []*tasks.Run
	if r.TaskRun != "" {
		all, err := te.Runs()
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		for _, tr := range slices.Backward(all) {
			if tr.By.RoutineRun != r.ID || tr.Plan.Created.Before(began) {
				continue
			}
			if tr, err = te.Wait(ctx, tr.ID); err != nil {
				return complain(stderr, 1, "%v", err)
			}
			made = append(made, tr)
		}
	}
	code := printRoutineRun(ctx, stdout, stderr, lang, e, r, made, asJSON)
	if slices.Contains([]string{routines.StateFailed, routines.StateBlocked, routines.StateExpired}, r.State) {
		code = 1
	}
	for _, tr := range made {
		// A run that is still running was cut off: by the person, or because its process stopped.
		if tr.Failed() || tr.State == tasks.RunStopped || tr.State == tasks.RunRunning {
			code = 1
		}
	}
	return code
}

// endOthers waits for what other routines that were due started in this process.
func endOthers(ctx context.Context, stderr io.Writer, e *routines.Engine, te *tasks.Engine) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.WaitApart()
		te.WaitAll(ctx)
	}()
	select {
	case <-done:
		return
	case <-time.After(time.Second):
	}
	fmt.Fprintln(stderr, "Finishing other routines that were due.")
	<-done
}

func printRoutineRun(ctx context.Context, stdout, stderr io.Writer, lang string, e *routines.Engine, r *routines.Run, made []*tasks.Run, asJSON bool) int {
	v := routineRun(ctx, lang, e, r)
	if asJSON {
		return printJSON(stdout, stderr, struct {
			client.RoutineRun
			Tasks []*tasks.Run `json:"tasks,omitempty"`
		}{v, made})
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
	for _, tr := range made {
		printRun(stdout, tr)
	}
	return 0
}

func flushed(tw *tabwriter.Writer, stderr io.Writer) int {
	if err := tw.Flush(); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	return 0
}
