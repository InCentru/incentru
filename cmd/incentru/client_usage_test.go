// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/tasks"
)

func TestAIUsageNeedsAnAIToolAndAJob(t *testing.T) {
	ops, ctx, _ := reviewSession(t)
	want := func(when string, tasks int) {
		t.Helper()
		u, err := ops.AIUsage(ctx)
		if err != nil || (u != nil) != (tasks > 0) || u != nil && *u != (client.AIUsage{Days: 30, Tasks: tasks, Tokens: 890, PerJob: 890}) {
			t.Fatalf("%s: %+v %v", when, u, err)
		}
	}
	save := func(id string) {
		t.Helper()
		store, err := local.Open(ops.directory)
		if err != nil {
			t.Fatal(err)
		}
		env, err := store.Key()
		if err != nil {
			t.Fatal(err)
		}
		if err := tasks.NewStore(ops.directory, env).Save(&tasks.Run{ID: id, State: tasks.RunDone, Plan: &tasks.Plan{Created: time.Now()},
			By: tasks.By{Tool: activity.ClientTool}, Started: time.Now(), Finished: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	record := func(tool string) {
		t.Helper()
		if err := (&activity.Recorder{Dir: ops.directory}).Record(activity.Entry{Tool: tool, Action: "find", OK: true}); err != nil {
			t.Fatal(err)
		}
	}
	want("nothing yet", 0)
	save("0123456789abcdef")
	record(activity.ClientTool)
	want("a job and no AI tool", 0)
	record("tool-a")
	want("a job and an AI tool", 1)
}

func TestSessionTextOnlyWhenLessReachedTheAI(t *testing.T) {
	line := func(n, read, sent, start int) reveal.Line {
		return reveal.Line{N: n, ReadChars: read, SentChars: sent, StartChars: start}
	}
	got := sessionText([]reveal.Line{line(1, 90000, 2000, 8010), line(2, 9990, 1500, 0)})
	if got == nil || *got != (client.SessionText{Read: 99000, Sent: 12000, Start: 8100}) {
		t.Fatalf("got %+v", got)
	}
	for name, lines := range map[string][]reveal.Line{
		"no lines":            nil,
		"more reached the AI": {line(1, 9000, 2000, 8000)},
		"the same rounded":    {line(1, 10100, 2000, 8000)},
		"the first is gone":   {line(2, 90000, 100, 100)},
		"one is missing":      {line(1, 90000, 100, 100), line(3, 100, 100, 0)},
		"no sizes":            {line(1, 0, 0, 0), line(2, 90000, 100, 0)},
	} {
		if got := sessionText(lines); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
