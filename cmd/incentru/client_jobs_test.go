// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/repeats"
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
