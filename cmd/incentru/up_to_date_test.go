// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/tasks"
)

// Felix has another department in the office suite and is not in its Sales group. One yes puts both
// right, and undoing it puts both back.
func TestOneApprovalBringsAPersonUpToDate(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog()}
	ctx := context.Background()
	s, _, err := ops.searcher(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(s.People.List, func(p *index.Person) bool { return p.Name == "Felix Novak" })
	if i < 0 {
		t.Fatal("no Felix")
	}
	about := client.ComparedOf{Person: s.People.List[i].ID}
	differ := func() (out []string, v client.CompareView) {
		t.Helper()
		// The list is read again after the change: until then the page says so.
		for range 300 {
			if v, err = ops.Compare(ctx, about); err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(v.Systems, func(s client.ComparedSystem) bool { return s.Reading }) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		for _, l := range v.Lines {
			on := []string{}
			for _, x := range l.Values {
				if x.System == demoDirectoryName || x.System == demoSuiteName {
					on = append(on, x.System+" "+x.State+" "+x.Text)
				}
			}
			if l.State == index.LineDifferent || l.State == index.LineOnlyIn {
				out = append(out, l.Label+": "+strings.Join(on, ", "))
			}
		}
		return out, v
	}
	before, v := differ()
	if len(before) != 2 || v.Task != tasks.UpToDate {
		t.Fatalf("what differs: %q, task %q", before, v.Task)
	}

	plan, err := ops.PreviewTask(ctx, tasks.UpToDate, client.TaskRequest{Inputs: map[string]any{"person": "felix.novak@example.org", "right": demoDirectoryName}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Changes != 2 || len(plan.Blocked) > 0 {
		b, _ := json.Marshal(plan)
		t.Fatalf("plan: %s", b)
	}
	run, err := ops.RunTask(ctx, plan.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if run = waitRun(t, ops, run.ID); run.State != tasks.RunDone {
		b, _ := json.Marshal(run)
		t.Fatalf("run: %s", b)
	}
	if after, _ := differ(); len(after) != 0 {
		t.Fatalf("still differs: %q", after)
	}
	if _, err = ops.UndoTaskRun(ctx, run.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	waitRun(t, ops, run.ID)
	if again, _ := differ(); !slices.Equal(again, before) {
		t.Fatalf("after undoing it: %q, before %q", again, before)
	}
}
