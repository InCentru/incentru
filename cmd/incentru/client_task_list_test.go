// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

func TestTheListOfTasksShowsTheLastRuns(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog(), now: time.Now}
	ctx := context.Background()
	look, err := ops.OpenOwnTask(ctx, staffTask, nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := ops.SaveOwnTask(ctx, "", "", look.Task, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tasks.PrefixOwn + saved.ID
	row := func() client.TaskRow {
		t.Helper()
		rows, err := ops.TaskList(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.Task == id {
				return r
			}
		}
		t.Fatalf("the task is not in the list: %+v", rows)
		return client.TaskRow{}
	}
	if r := row(); r.Starts != "person" || !r.Own || r.Last != nil || len(r.Runs) != 0 || r.Steps == 0 {
		t.Errorf("one that never ran: %+v", r)
	}
	e, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	// Nothing opens a run for its bar: the ids lead nowhere, and the bars are there.
	p := &tasks.Plan{Task: id}
	for range 500 {
		e.Settled(p, tasks.By{}, "")
	}
	if r := row(); len(r.Runs) != rowRuns || r.Last == nil || r.Last.Words != "Nothing to do" {
		t.Errorf("after 500 runs: %+v", r)
	}
	most := 3
	e.Stopped(&tasks.Plan{Task: id, Brake: &tasks.Braked{Rule: contract.OwnStop{MoreThan: &most, Of: contract.KindRemoved}, N: 9}}, tasks.By{})
	if r := row(); r.Runs[rowRuns-1].State != rowStopped || r.Last.State != rowStopped || r.Last.Words != "Stopped itself" {
		t.Errorf("one that stopped: %+v", r)
	}
}

func TestWhatALineSaysOfItsLastRun(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		counts tasks.Counts
		en, ro string
	}{
		{"one kind", tasks.Counts{Kinds: tasks.Kinds{TurnedOff: 4}}, "4 turned off", "4 dezactivate"},
		{"two kinds", tasks.Counts{Kinds: tasks.Kinds{TurnedOff: 2, Made: 9}}, "2 turned off, 9 made", "2 dezactivate, 9 create"},
		{"three kinds", tasks.Counts{Kinds: tasks.Kinds{TurnedOff: 2, Made: 9, Changed: 1}}, "2 turned off, 9 made, 1 more", "2 dezactivate, 9 create, încă 1"},
		{"four kinds", tasks.Counts{Kinds: tasks.Kinds{Removed: 1, TurnedOff: 3, Made: 1, Changed: 1}}, "1 removed, 3 turned off, 2 more", "1 șters, 3 dezactivate, încă 2"},
		{"many more", tasks.Counts{Kinds: tasks.Kinds{Removed: 1, TurnedOff: 3, Made: 19, Changed: 1}}, "1 removed, 3 turned off, 20 more", "1 șters, 3 dezactivate, încă 20"},
		{"empty", tasks.Counts{}, "Nothing to do", "Nimic de făcut"},
		{"report", tasks.Counts{Report: true}, "Done", "Gata"},
	} {
		t.Run(c.name, func(t *testing.T) {
			for lang, want := range map[string]string{"en": c.en, "ro": c.ro} {
				if got := countWords(i18n.WithLang(ctx, lang), c.counts); got != want {
					t.Errorf("%s: %q, want %q", lang, got, want)
				}
			}
		})
	}
	l := routineLast(ctx, &routines.Run{ID: "r", State: routines.StateFailed}, true)
	if l.State != rowFailed || !strings.Contains(l.Words, "not work") {
		t.Errorf("%+v", l)
	}
}
