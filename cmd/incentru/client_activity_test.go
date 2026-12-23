// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/locks"
)

func TestClientActivityListsRequestsAndRefusals(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	if err := os.MkdirAll(ops.directory, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	var log strings.Builder
	write := func(e activity.Entry) {
		raw, _ := json.Marshal(e)
		log.Write(append(raw, '\n'))
	}
	write(activity.Entry{Time: now.AddDate(0, 0, -10), Tool: "search", OK: true})
	write(activity.Entry{Time: now.AddDate(0, 0, -1), Tool: "discover", OK: true})
	for i := 0; i < client.MaxActivity+5; i++ {
		write(activity.Entry{Time: now.Add(-time.Duration(client.MaxActivity+5-i) * time.Millisecond), Tool: "search", OK: true})
	}
	// A routine's quiet checks are in the record, and take no place in the list.
	for range 20 {
		write(activity.Entry{Time: now, Tool: activity.RoutineTool, Action: "watch_down", OK: true})
	}
	if err := os.WriteFile(filepath.Join(ops.directory, activity.File), []byte(log.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	refusal := func(name, what string, at time.Time) {
		raw, _ := json.Marshal(locks.RecordedRefusal{At: at, Refusal: locks.Refusal{Lock: "read_only", What: what}})
		if err := os.WriteFile(filepath.Join(ops.directory, name), append(raw, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	refusal(locks.RefusalsFile+".1", "older", now.Add(-time.Hour))
	refusal(locks.RefusalsFile, "newer", now)

	v, err := ops.Activity(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Entries) != client.MaxActivity || !v.More || v.Today.Requests < client.MaxActivity {
		t.Fatalf("entries %d, more %v, today %+v", len(v.Entries), v.More, v.Today)
	}
	if v.Entries[0].Tool != "search" {
		t.Fatalf("newest entry: %+v", v.Entries[0])
	}
	if !v.Entries[0].Time.After(v.Entries[1].Time) {
		t.Fatal("not newest first")
	}
	if len(v.Refusals) != 2 || v.Refusals[0].What != "newer" || v.Refusals[1].What != "older" {
		t.Fatalf("refusals: %+v", v.Refusals)
	}
	if len(v.Records) != 2 || !v.Records[0].Intact || v.Records[0].Entries != client.MaxActivity+7+20 {
		t.Fatalf("records: %+v", v.Records)
	}
	// A numbered entry after the lines without a number carries on the record.
	if err := (&activity.Recorder{Dir: ops.directory}).Record(activity.Entry{Tool: "search", OK: true}); err != nil {
		t.Fatal(err)
	}
	if v, err = ops.Activity(ctx, 7); err != nil || !v.Records[0].Intact || v.Records[0].Last != 1 {
		t.Fatalf("records after a numbered entry: %+v, %v", v.Records, err)
	}
	// Ten days back is outside a week.
	for _, e := range v.Entries {
		if e.Time.Before(now.AddDate(0, 0, -8)) {
			t.Fatalf("entry from %v", e.Time)
		}
	}
}
