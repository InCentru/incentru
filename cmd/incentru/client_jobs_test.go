// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/repeats"
	"github.com/InCentru/incentru/internal/tasks"
)

func TestARepeatedReportIsOfferedAsARoutineUntilNoThanks(t *testing.T) {
	ops, ctx := testOps(t, nil), i18n.WithLang(context.Background(), "ro")
	if o, err := ops.JobOffer(ctx); err != nil || o != nil {
		t.Fatalf("with no record: %+v %v", o, err)
	}
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "shop", Connector: "wordpress",
		Set: map[string]any{"base_url": "https://www.example.org"}}); err != nil {
		t.Fatal(err)
	}
	const task = "task:shop:site_activity"
	for i, days := range []int{22, 15, 8, 1} {
		if err := repeats.Record(ops.directory, repeats.Call{Time: time.Now().AddDate(0, 0, -days), Session: string(rune('a' + i)),
			Action: repeats.RunTask, OK: true, Fits: []string{task}}); err != nil {
			t.Fatal(err)
		}
	}
	o, err := ops.JobOffer(ctx)
	if err != nil || o == nil || o.Task != task || o.Times != 4 || o.Routine == nil || o.Routine.When.Schedule.Every != "week" {
		t.Fatalf("offer: %+v %v", o, err)
	}
	if o.Routine.Name != o.Title || len(o.Systems) != 1 || o.Systems[0] != "shop" {
		t.Errorf("offer: %+v", o)
	}
	if list, err := ops.Routines(ctx); err != nil || len(list) != 0 {
		t.Fatalf("offering a routine saved one: %+v %v", list, err)
	}
	wantProblem(t, ops.AnswerJobOffer(ctx, task, "later"), http.StatusBadRequest)
	if err := ops.AnswerJobOffer(ctx, task, repeats.No); err != nil {
		t.Fatal(err)
	}
	if o, err := ops.JobOffer(ctx); err != nil || o != nil {
		t.Fatalf("after no: %+v %v", o, err)
	}
	te, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	if jobs, err := usualJobs(ctx, ops.directory, te); err != nil || len(jobs) != 0 {
		t.Fatalf("an AI tool is still told: %+v %v", jobs, err)
	}
}

func TestAJobNoTaskDoesIsOfferedByItsSteps(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	addEcho(t, ops, "demo") // its secret makes the key written tasks are sealed with
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "shop", Connector: "wordpress",
		Set: map[string]any{"base_url": "https://www.example.org"}}); err != nil {
		t.Fatal(err)
	}
	for i, days := range []int{9, 4, 1} {
		at := time.Now().AddDate(0, 0, -days)
		for n, action := range []string{"site_health", "list_posts", "list_comments"} {
			if err := repeats.Record(ops.directory, repeats.Call{Time: at.Add(time.Duration(n) * time.Second), Session: string(rune('a' + i)),
				Connection: "shop", Action: action, OK: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	o, err := ops.JobOffer(ctx)
	if err != nil || o == nil || o.Times != 3 || !slices.Equal(o.Steps, []string{"action:shop:site_health", "action:shop:list_posts", "action:shop:list_comments"}) ||
		!strings.Contains(o.Request, "(shop: list_posts)") || !slices.Equal(o.Systems, []string{"shop"}) {
		t.Fatalf("offer: %+v %v", o, err)
	}
	te, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	if jobs, err := usualJobs(ctx, ops.directory, te); err != nil || len(jobs) != 1 || len(jobs[0].Steps) != 3 {
		t.Fatalf("an AI tool is told: %+v %v", jobs, err)
	}

	// One an AI tool wrote each time comes first, with its details, until it is saved.
	task, err := contract.ParseOwnTask([]byte(strings.Replace(echoTask, `"integration":"echo"`, `"integration":"echo","name":"demo"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	var w tasks.Written
	for i, days := range []int{4, 1} {
		at := time.Now().AddDate(0, 0, -days)
		task.Name = "Say it " + string(rune('a'+i))
		if w, err = te.Written().Save(tasks.Written{Task: task, Time: at, Session: string(rune('a' + i)), Runs: 2, Days: []string{at.Format(time.DateOnly)}}); err != nil {
			t.Fatal(err)
		}
	}
	if o, err = ops.JobOffer(ctx); err != nil || o == nil || o.Written != tasks.PrefixWritten+w.ID || o.Times != 4 || o.Title != "Say it b" || !slices.Equal(o.Systems, []string{"demo"}) {
		t.Fatalf("offer of a written one: %+v %v", o, err)
	}
	if _, err := te.SaveWritten(w.ID, w.Task, nil); err != nil {
		t.Fatal(err)
	}
	if o, err = ops.JobOffer(ctx); err != nil || o == nil || o.Written != "" {
		t.Fatalf("after it is saved: %+v %v", o, err)
	}
}
