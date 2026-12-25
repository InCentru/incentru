// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package aiusage

import (
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

var now = time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)

func TestOnlyJobsThatWorkedWithoutAICount(t *testing.T) {
	run := func(id, state string, by tasks.By, ago time.Duration) *tasks.Run {
		return &tasks.Run{ID: id, State: state, By: by, Finished: now.Add(-ago)}
	}
	you := tasks.By{Tool: "app"}
	runs := []*tasks.Run{
		run("a", tasks.RunDone, you, time.Hour),
		run("edge", tasks.RunDone, you, Days*24*time.Hour),
		run("old", tasks.RunDone, you, Days*24*time.Hour+time.Second),
		run("failed", tasks.RunFailed, you, time.Hour),
		run("undone", tasks.RunUndone, you, time.Hour),
		run("ai", tasks.RunDone, tasks.By{Tool: "x", AITool: "x"}, time.Hour),
		run("routine", tasks.RunDone, tasks.By{Routine: "Leavers", RoutineRun: "r1"}, time.Hour),
		run("routine-failed", tasks.RunFailed, tasks.By{Routine: "Late", RoutineRun: "r2"}, time.Hour),
	}
	routine := func(id, state, taskRun string, worked bool) *routines.Run {
		return &routines.Run{Routine: id, State: state, TaskRun: taskRun, Worked: worked, Finished: now.Add(-time.Hour)}
	}
	u := Count(runs, []*routines.Run{
		routine("leavers", routines.StateDone, "routine", false),
		routine("late", routines.StateDone, "routine-failed", true),
		routine("gone", routines.StateDone, "not kept", false),
		routine("check", routines.StateNothing, "", true),
		routine("skipped", routines.StateNothing, "", false),
		routine("broken", routines.StateFailed, "", true),
	}, now)
	if u != (Usage{Tasks: 2, Routines: 2, Tokens: 2000}) {
		t.Fatalf("got %+v", u)
	}
}

func TestARoutineCountsOnceADay(t *testing.T) {
	var runs []*routines.Run
	at := time.Date(2026, 6, 28, 0, 0, 0, 0, time.UTC)
	for i := range 2 * 96 {
		runs = append(runs, &routines.Run{Routine: "check", State: routines.StateNothing, Worked: true,
			Finished: at.Add(time.Duration(i) * 15 * time.Minute)})
	}
	if u := Count(nil, runs, now); u != (Usage{Routines: 2, Tokens: 1000}) {
		t.Fatalf("got %+v", u)
	}
}

func TestNoJobsCountNothing(t *testing.T) {
	if u := Count(nil, nil, now); u != (Usage{}) {
		t.Fatalf("got %+v", u)
	}
}

func TestRounding(t *testing.T) {
	for _, c := range []struct{ n, down, up int }{
		{0, 0, 0}, {99, 99, 99}, {100, 100, 100}, {890, 890, 890}, {999, 990, 1000}, {1000, 1000, 1000}, {1780, 1700, 1800}, {26700, 26000, 27000},
	} {
		if d, u := RoundDown(c.n), RoundUp(c.n); d != c.down || u != c.up {
			t.Errorf("%d: %d and %d, want %d and %d", c.n, d, u, c.down, c.up)
		}
	}
}
