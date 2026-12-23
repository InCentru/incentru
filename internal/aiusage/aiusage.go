// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package aiusage counts the jobs incentru did without AI and estimates the text an AI tool would
// have handled had it been asked each time. docs/ai-usage.md explains the figures.
package aiusage

import (
	"math"
	"time"

	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

const (
	// Days is the period counted. Runs are not kept for longer.
	Days = 30
	// TokensPerJob is the estimate for one job: the smallest of the benchmark's jobs that also
	// run without AI, done by an AI tool that calls the systems' APIs itself. Only new text is in
	// it, not what the model reads again, nor the AI tool's own instructions.
	TokensPerJob = 890
)

// Usage is the jobs done without AI in the period, and the tokens they would have taken.
type Usage struct {
	// Tasks are the task runs a person started, Routines the routines' runs, each routine at
	// most once a day.
	Tasks, Routines int
	// Tokens is an estimate, rounded down.
	Tokens int
}

// Count counts the jobs among the kept runs that finished in the Days before now. Only a job that
// worked counts: a task run that is done and that no AI tool or routine started, and a routine's
// run that checked something, made a report or started a task that is done.
func Count(runs []*tasks.Run, routineRuns []*routines.Run, now time.Time) Usage {
	since := now.AddDate(0, 0, -Days)
	in := func(t time.Time) bool { return !t.Before(since) && !t.After(now) }
	var u Usage
	done := map[string]bool{}
	for _, r := range runs {
		if r.State != tasks.RunDone {
			continue
		}
		done[r.ID] = true
		if r.By.AITool == "" && r.By.Routine == "" && r.By.RoutineRun == "" && in(r.Finished) {
			u.Tasks++
		}
	}
	type day struct{ routine, date string }
	seen := map[day]bool{}
	for _, r := range routineRuns {
		if r.State != routines.StateDone && r.State != routines.StateNothing || !in(r.Finished) {
			continue
		}
		if r.TaskRun != "" && !done[r.TaskRun] || r.TaskRun == "" && !r.Worked {
			continue
		}
		seen[day{r.Routine, r.Finished.In(now.Location()).Format(time.DateOnly)}] = true
	}
	u.Routines = len(seen)
	u.Tokens = RoundDown((u.Tasks + u.Routines) * TokensPerJob)
	return u
}

// RoundDown rounds n down to two significant digits.
func RoundDown(n int) int {
	unit := unitOf(n)
	return n / unit * unit
}

// RoundUp rounds n up to two significant digits.
func RoundUp(n int) int {
	unit := unitOf(n)
	return (n + unit - 1) / unit * unit
}

func unitOf(n int) int {
	if n < 100 {
		return 1
	}
	return int(math.Pow10(int(math.Log10(float64(n))) - 1))
}
