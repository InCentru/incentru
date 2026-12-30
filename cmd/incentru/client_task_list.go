// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

// rowRuns is how many of its last runs a line of the list of tasks shows.
const rowRuns = 14

// The states of a run in the list of tasks.
const (
	rowStopped = "stopped"
	rowFailed  = "failed"
	rowWaiting = "waiting"
	rowRunning = "running"
)

// TaskList never reads all kept runs, of which a routine that runs every few minutes has thousands:
// it goes by the notes on the last runs, and opens only the last run itself.
func (o *nodeOps) TaskList(ctx context.Context) ([]client.TaskRow, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	re, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	defs, err := e.List(ctx)
	if err != nil {
		return nil, err
	}
	items, err := re.List()
	if err != nil {
		return nil, err
	}
	byID := map[string]tasks.Def{}
	for _, d := range defs {
		byID[d.ID] = d
	}
	out, used := []client.TaskRow{}, map[string]bool{}
	for _, it := range items {
		if !o.mine(ctx, it.Owner) {
			continue
		}
		s := routineSummary(ctx, i18n.From(ctx), re, it)
		row := client.TaskRow{ID: "routine:" + it.ID, Routine: it.ID, Name: s.Name, Steps: len(it.Do), Starts: s.Starts,
			When: s.When, On: it.On, Problem: it.Problem, Runs: []client.TaskRowRun{}}
		if it.On {
			row.Next = it.Next
		}
		if i := slices.IndexFunc(it.Do, func(d contract.Do) bool { return d.Task != nil }); i >= 0 {
			row.Task = it.Do[i].Task.ID
			used[row.Task] = true
			if d, ok := byID[row.Task]; ok {
				rowOfDef(ctx, d, &row)
			}
		}
		o.routineRuns(ctx, e, re, it, &row)
		out = append(out, row)
	}
	for _, d := range defs {
		if used[d.ID] || strings.HasPrefix(d.ID, tasks.PrefixWritten) {
			continue
		}
		notes := e.History(d.ID)
		if d.Own == nil && len(notes) == 0 {
			continue
		}
		row := client.TaskRow{ID: "task:" + d.ID, Task: d.ID, Starts: "person", When: i18n.Tc(ctx, "When you run it"), On: true,
			Name: taskSummary(ctx, d).Title}
		rowOfDef(ctx, d, &row)
		row.Runs = barsOf(notes, "")
		if len(notes) > 0 {
			row.Last = o.lastOf(ctx, e, notes[0], "")
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(a, b client.TaskRow) int {
		first := func(r client.TaskRow) int {
			switch {
			case r.Approval != "":
				return 0
			case !r.Next.IsZero():
				return 1
			}
			return 2
		}
		return cmp.Or(cmp.Compare(first(a), first(b)), a.Next.Compare(b.Next), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out, nil
}

// rowOfDef fills in what the task itself says.
func rowOfDef(ctx context.Context, d tasks.Def, row *client.TaskRow) {
	s := taskSummary(ctx, d)
	row.Own, row.Steps, row.Problem = d.Own != nil, max(1, s.Steps), cmp.Or(row.Problem, s.Problem)
	if d.Own != nil && d.Own.Script != nil {
		row.Script = path.Base(strings.ReplaceAll(d.Own.Script.Name, `\`, "/"))
	}
}

// routineRuns fills in the last runs of the routine: those of its task, which people can also run
// themselves, or its own when it has none.
func (o *nodeOps) routineRuns(ctx context.Context, e *tasks.Engine, re *routines.Engine, it routines.Item, row *client.TaskRow) {
	var notes []tasks.Counts
	if row.Task != "" {
		notes = slices.DeleteFunc(e.History(row.Task), func(c tasks.Counts) bool {
			if c.RoutineID == "" {
				return c.Routine != "" && c.Routine != it.Name
			}
			return c.RoutineID != it.ID
		})
	}
	row.Runs = barsOf(notes, it.ID)
	for _, l := range it.Lately {
		failed := l.State == routines.StateFailed || l.State == routines.StateBlocked
		i := slices.IndexFunc(row.Runs, func(r client.TaskRowRun) bool { return l.Run != "" && r.RoutineRun == l.Run })
		switch {
		case i >= 0:
			if failed {
				row.Runs[i].State = rowFailed
			}
		case row.Task == "" || failed:
			b := client.TaskRowRun{At: l.At, N: l.N, RoutineRun: l.Run}
			if failed {
				b.State = rowFailed
			}
			row.Runs = append(row.Runs, b)
		}
	}
	slices.SortStableFunc(row.Runs, func(a, b client.TaskRowRun) int { return a.At.Compare(b.At) })
	row.Runs = row.Runs[max(0, len(row.Runs)-rowRuns):]

	run := it.Last
	if run != nil && run.State == routines.StateWaiting {
		row.Approval = run.ApprovalID
		row.Last = &client.TaskRowLast{At: run.Started, State: rowWaiting, Words: i18n.Tc(ctx, "Waits for your OK"), RoutineRun: run.ID}
		if i := slices.IndexFunc(notes, func(c tasks.Counts) bool { return c.Stopped != nil && c.RoutineRun == run.ID }); i >= 0 {
			row.Last.State, row.Last.Words = rowStopped, i18n.Tc(ctx, "Stopped itself")
			row.Stopped = stoppedOf(notes, i)
		}
		return
	}
	if len(notes) > 0 {
		row.Last = o.lastOf(ctx, e, notes[0], it.ID)
	}
	if run != nil && (row.Last == nil || run.Started.After(row.Last.At) || run.ID == row.Last.RoutineRun && run.State != routines.StateDone && run.State != routines.StateNothing) {
		row.Last = routineLast(ctx, run, row.Task != "")
		row.Last.Run = o.openable(ctx, e, row.Last.Run)
	}
	if it.When.Found != nil && len(it.Lately) > 0 && row.Task == "" {
		if l := it.Lately[len(it.Lately)-1]; l.Run == "" && (row.Last == nil || l.At.After(row.Last.At)) {
			row.Last = &client.TaskRowLast{At: l.At, Words: i18n.Tc(ctx, "All fine")}
		}
	}
}

// routineLast says how the routine's run went, when no note on its task does.
func routineLast(ctx context.Context, run *routines.Run, task bool) *client.TaskRowLast {
	l := &client.TaskRowLast{At: run.Started, RoutineRun: run.ID, Run: run.TaskRun}
	n, over := 0, false
	for _, f := range run.Found {
		if over = over || f.Over; !f.Over {
			n += f.Count
		}
	}
	switch {
	case run.State == routines.StateFailed || run.State == routines.StateBlocked:
		l.State, l.Words = rowFailed, i18n.Tc(ctx, "Did not work")
	case run.State == routines.StateRunning:
		l.State, l.Words = rowRunning, i18n.Tc(ctx, "Running")
	case run.State == routines.StateDone && n > 0:
		l.Words = i18n.Nc(ctx, n, "%d found", "%d found", n)
	case run.State == routines.StateDone && over:
		l.Words = i18n.Tc(ctx, "All fine")
	case run.State == routines.StateNothing && task:
		l.Words = i18n.Tc(ctx, "Nothing to do")
	default:
		l.Words = routines.StateWords(run.State).In(i18n.From(ctx), nil)
	}
	return l
}

// comparedRuns is how many earlier runs a stopped one is compared with.
const comparedRuns = 30

// stoppedOf says what the stopped run at i would have changed, beside the runs before it.
func stoppedOf(notes []tasks.Counts, i int) *client.TaskRowStopped {
	s := &client.TaskRowStopped{OwnStop: notes[i].Stopped.OwnStop, N: notes[i].Stopped.N}
	for _, c := range notes[i+1:] {
		if c.Stopped == nil && !c.Released && !c.Picked {
			s.Most, s.Runs = max(s.Most, c.Kinds.Of(s.Of)), s.Runs+1
			if s.Runs == comparedRuns {
				break
			}
		}
	}
	return s
}

// openable is the run's id, or "" when the run is no longer kept or the person in ctx may not see it.
func (o *nodeOps) openable(ctx context.Context, e *tasks.Engine, id string) string {
	if id == "" {
		return ""
	}
	if r, err := e.Get(id); err != nil || !o.sharesRun(ctx, r) {
		return ""
	}
	return id
}

// barsOf are the runs of the notes, which are the newest first, the oldest first. routine is the
// routine of the line.
func barsOf(notes []tasks.Counts, routine string) []client.TaskRowRun {
	out := []client.TaskRowRun{}
	for _, c := range notes[:min(len(notes), rowRuns)] {
		b := client.TaskRowRun{At: c.At, N: c.Kinds.Total()}
		if c.Stopped != nil {
			b.State = rowStopped
		}
		if routine != "" && c.RoutineID == routine {
			b.RoutineRun = c.RoutineRun
		}
		out = append(out, b)
	}
	slices.Reverse(out)
	return out
}

// lastOf says what the run of the note did.
func (o *nodeOps) lastOf(ctx context.Context, e *tasks.Engine, c tasks.Counts, routine string) *client.TaskRowLast {
	l := &client.TaskRowLast{At: c.At, Words: countWords(ctx, c), Run: o.openable(ctx, e, c.Run)}
	if routine != "" && c.RoutineID == routine {
		l.RoutineRun = c.RoutineRun
	}
	if c.Stopped != nil {
		l.State, l.Words = rowStopped, i18n.Tc(ctx, "Stopped itself")
		return l
	}
	if c.Run == "" {
		return l
	}
	r, err := e.Get(c.Run)
	switch {
	case err != nil:
	case r.State == tasks.RunUndone:
		l.Words = i18n.Tc(ctx, "Taken back")
	case r.State == tasks.RunCancelled:
		l.Words = i18n.Tc(ctx, "Cancelled")
	case r.State == tasks.RunRunning || r.State == tasks.RunUndoing:
		l.State, l.Words = rowRunning, i18n.Tc(ctx, "Running")
	case r.State == tasks.RunAsked:
		l.State, l.Words = rowWaiting, i18n.Tc(ctx, "Waits for your OK")
	case r.State == tasks.RunScheduled:
		l.State, l.Words = rowWaiting, i18n.Tc(ctx, "Runs later")
	case r.State == tasks.RunPaused:
		l.State, l.Words = rowFailed, i18n.Tc(ctx, "Stopped before the end")
	case r.Failed():
		l.State, l.Words = rowFailed, i18n.Tc(ctx, "Did not work")
	case r.Plan != nil && r.Plan.Report:
		l.Words = i18n.Tc(ctx, "Done")
	}
	return l
}

// countWords say how much changed: the two kinds that matter most by name, and how many more there were.
func countWords(ctx context.Context, c tasks.Counts) string {
	k := c.Kinds
	var out []string
	more := 0
	for _, x := range []struct {
		n     int
		words string
	}{
		{k.Removed, i18n.Nc(ctx, k.Removed, "%d removed", "%d removed", k.Removed)},
		{k.TurnedOff, i18n.Nc(ctx, k.TurnedOff, "%d turned off", "%d turned off", k.TurnedOff)},
		{k.Made, i18n.Nc(ctx, k.Made, "%d made", "%d made", k.Made)},
		{k.Changed, i18n.Nc(ctx, k.Changed, "%d changed", "%d changed", k.Changed)},
	} {
		if x.n <= 0 {
			continue
		}
		if len(out) < 2 {
			out = append(out, x.words)
		} else {
			more += x.n
		}
	}
	switch {
	case len(out) > 0:
		if more > 0 {
			out = append(out, i18n.Nc(ctx, more, "%d more", "%d more", more))
		}
		return strings.Join(out, ", ")
	case c.Report || len(c.Kinds.Open) > 0:
		return i18n.Tc(ctx, "Done")
	}
	return i18n.Tc(ctx, "Nothing to do")
}

func (o *nodeOps) CheckRoutine(ctx context.Context, id string) (client.TaskPlan, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskPlan{}, err
	}
	re, err := o.routineEngine()
	if err != nil {
		return client.TaskPlan{}, err
	}
	if _, err := o.myRoutine(ctx, re, id); err != nil {
		return client.TaskPlan{}, routineProblem(err)
	}
	task, req, err := re.CheckRequest(ctx, id)
	if errors.Is(err, routines.ErrNothingToCheck) {
		return client.TaskPlan{}, client.Problemf(http.StatusConflict, "What this would do is known only when it runs.")
	}
	if err != nil {
		return client.TaskPlan{}, routineProblem(err)
	}
	return o.checkTask(ctx, e, task, req)
}
