// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/tasks"
)

// thingsShown is how many things that need a look the command line names for each block.
const thingsShown = 10

// tellEvery is how often the command line says how far a long check or run is.
const tellEvery = 5 * time.Second

// checkTask is e.Plan, and says on a screen how far it is when that takes long.
func checkTask(ctx context.Context, e *tasks.Engine, id string, req tasks.Request, stderr io.Writer) (*tasks.Plan, error) {
	key := e.StartCheck(ctx, id, req, nil)
	defer e.StopCheck(key)
	for {
		c, cancel := context.WithTimeout(ctx, tellEvery)
		p, at, err := e.WaitCheck(c, key)
		cancel()
		switch {
		case p != nil || err != nil:
			return p, err
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case at.Of > 0 && stdoutIsTerminal(stderr):
			fmt.Fprintf(stderr, "Checked %d of %d.\n", at.Checked, at.Of)
		}
	}
}

// followRun waits for the run. When the person ends the command, a run that goes through a list
// stops after the things in hand, and can go on later.
func followRun(ctx context.Context, e *tasks.Engine, id string, stderr io.Writer) (*tasks.Run, error) {
	for {
		c, cancel := context.WithTimeout(ctx, tellEvery)
		r, err := e.Wait(c, id)
		cancel()
		if err != nil || r.State != tasks.RunRunning && r.State != tasks.RunUndoing {
			return r, err
		}
		if ctx.Err() != nil {
			if !r.Plan.HasBlock() {
				return r, nil
			}
			fmt.Fprintln(stderr, "Stopping after what is in hand.")
			if err := e.Stop(id); err != nil {
				return r, nil
			}
			return e.Wait(context.WithoutCancel(ctx), id)
		}
		if stdoutIsTerminal(stderr) {
			for _, s := range r.Plan.Blocks() {
				fmt.Fprintf(stderr, "%s: %s\n", s.StageTitle, thingCounts(s.Things))
			}
		}
	}
}

func thingCounts(b *tasks.Things) string {
	var out []string
	for _, m := range b.Words() {
		out = append(out, m.English())
	}
	return strings.Join(out, ", ")
}

// printThings says how many of a block's things are in each state, and names the first that need a
// look.
func printThings(w io.Writer, e *tasks.Engine, s *tasks.System) {
	fmt.Fprintf(w, "  %s\n", thingCounts(s.Things))
	for _, state := range []string{tasks.ThingWrong, tasks.ThingFailed, tasks.ThingCheck, tasks.ThingUnsure} {
		some, n, err := e.Things(s.Things.ID, tasks.ThingQuery{State: state, Max: thingsShown})
		if err != nil {
			continue
		}
		for _, t := range some {
			name := t.Name
			if t.Row > 0 {
				name = strings.TrimSpace(fmt.Sprintf("%s (row %d)", name, t.Row))
			}
			fmt.Fprintf(w, "  ! %d %s: %s: %s\n", t.N, name, tasks.ThingStateMsg(state).English(), thingWhy(t))
		}
		if n > len(some) {
			fmt.Fprintf(w, "    and %d more\n", n-len(some))
		}
	}
}

func thingWhy(t tasks.Thing) string {
	var out []string
	if t.Why != nil {
		out = append(out, t.Why.English())
	}
	if t.Text != "" {
		out = append(out, t.Text)
	}
	return strings.Join(out, " ")
}

// printEnded says how a run ended, and what to do with one that stopped with things left.
func printEnded(w io.Writer, e *tasks.Engine, r *tasks.Run) {
	printRun(w, r)
	for _, s := range r.Plan.Blocks() {
		fmt.Fprintf(w, "  %s\n", s.StageTitle)
		printThings(w, e, s)
	}
	if n := r.HeldOf(); n > 0 {
		fmt.Fprintf(w, "%s Read and send them with: incentru tasks messages waiting\n", tasks.HeldMsg(n).English())
	}
	if r.State == tasks.RunPaused {
		if r.Why != nil {
			fmt.Fprintln(w, r.Why.English())
		}
		fmt.Fprintf(w, "Go on with the rest within 24 hours: incentru tasks go-on %s\n", r.ID)
	}
}

func runCode(r *tasks.Run) int {
	if r.Failed() || r.State == tasks.RunStopped || r.State == tasks.RunPaused {
		return 1
	}
	return 0
}

func tasksStop(e *tasks.Engine, id string, stdout, stderr io.Writer) int {
	if err := e.Stop(id); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintln(stdout, "The run stops after what is in hand.")
	return 0
}

func tasksGoOn(ctx context.Context, e *tasks.Engine, id string, asJSON bool, stdout, stderr io.Writer) int {
	r, err := e.GoOn(ctx, id)
	if err == nil {
		r, err = followRun(ctx, e, id, stderr)
	}
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if asJSON {
		return printJSON(stdout, stderr, r)
	}
	printEnded(stdout, e, r)
	return runCode(r)
}

// undoWhat reads --outcome and --thing: a number, or <step>/<number> when the run has several lists.
func undoWhat(r *tasks.Run, outcome string, things []string) (tasks.UndoWhat, error) {
	w := tasks.UndoWhat{State: outcome}
	if outcome != "" && !slices.Contains([]string{tasks.ThingMade, tasks.ThingChanged, tasks.ThingFailed, tasks.ThingCheck}, outcome) {
		return w, fmt.Errorf("--outcome is made, changed, failed or check")
	}
	for _, x := range things {
		block, number, named := strings.Cut(x, "/")
		if !named {
			block, number = "", x
		}
		n, err := strconv.Atoi(number)
		if err != nil || n < 1 {
			return w, fmt.Errorf("--thing is a number, such as 12")
		}
		if len(w.Numbers) > 0 && block != w.Block {
			return w, fmt.Errorf("undo the things of one list at a time")
		}
		w.Block, w.Numbers = block, append(w.Numbers, n)
	}
	blocks := r.Plan.Blocks()
	if w.Block != "" && !slices.ContainsFunc(blocks, func(s *tasks.System) bool { return s.Stage == w.Block }) {
		return w, fmt.Errorf("the run has no list called %q", w.Block)
	}
	if len(w.Numbers) > 0 && w.Block == "" && len(blocks) > 1 {
		return w, fmt.Errorf("the run has several lists: say which one, such as --thing %s/%d", blocks[0].Stage, w.Numbers[0])
	}
	return w, nil
}

// tasksUndoThings undoes a run that goes through a list: all of it, or some things.
func tasksUndoThings(ctx context.Context, e *tasks.Engine, r *tasks.Run, outcome string, things []string, stdout, stderr io.Writer) int {
	what, err := undoWhat(r, outcome, things)
	if err != nil {
		return complain(stderr, 2, "%v", err)
	}
	if _, err = e.StartUndo(ctx, r.ID, what); err == nil {
		r, err = followRun(ctx, e, r.ID, stderr)
	}
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	for _, s := range r.Plan.Blocks() {
		fmt.Fprintf(stdout, "%s\n", s.StageTitle)
		printThings(stdout, e, s)
		// A refused undo keeps the original outcome so it can be tried again.
		n := 0
		_ = e.VisitThings(s.Things, func(t tasks.Thing) {
			if (t.State == tasks.ThingMade || t.State == tasks.ThingChanged) && what.PicksThing(s, t) && (t.Why != nil || t.Text != "") {
				if n < thingsShown {
					fmt.Fprintf(stdout, "  ! %d %s: Not undone: %s\n", t.N, t.Name, thingWhy(t))
				}
				n++
			}
		})
		if n > thingsShown {
			fmt.Fprintf(stdout, "    and %d more\n", n-thingsShown)
		}
	}
	fmt.Fprintf(stdout, "The run is %s.\n", r.State)
	for _, u := range r.Stays(nil) {
		fmt.Fprintf(stdout, "Can't be undone: %s (%s)\n", u.Title, u.Conn)
	}
	return 0
}

// showInside prints the steps a block runs for each thing.
func showInside(w io.Writer, d tasks.Def, st tasks.Stage, titles map[string]string, indent string) {
	for _, x := range st.Block {
		showStage(w, d, x, titles, indent)
	}
}
