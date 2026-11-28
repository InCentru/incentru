// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/locktrial"
)

// addAPI adds the connection the calls go to.
func addAPI(t *testing.T, ops *nodeOps) {
	t.Helper()
	if _, err := ops.SaveConnection(context.Background(), client.ConnectionEdit{New: true, Name: "api", Connector: "http",
		Set: map[string]any{"base_url": "https://api.example.com"}}); err != nil {
		t.Fatal(err)
	}
}

// seedCalls records a read and a change on api.
func seedCalls(t *testing.T, ops *nodeOps, at time.Time) {
	t.Helper()
	r := &activity.Recorder{Dir: ops.directory}
	for _, e := range []activity.Entry{
		{Time: at, Tool: "Example Tool", Connection: "api", Action: "get", OK: true, Reach: true, Hosts: []string{"api.example.com"}},
		{Time: at.Add(time.Second), Tool: "Example Tool", Connection: "api", Action: "post", Change: true, OK: true, Reach: true, Hosts: []string{"api.example.com"}},
	} {
		if err := r.Record(e); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClientTriesLocksBeforeTurningThemOn(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	addAPI(t, ops)
	seedCalls(t, ops, time.Now().Add(-time.Hour))
	v, err := ops.TryLocks(ctx, client.TryRequest{Locks: &client.UserLocks{ReadOnly: true}})
	if err != nil || v.Calls != 2 || v.RefusedN != 1 || v.Refused[0].Action != "post" || v.Refused[0].Lock != locktrial.ReadOnly {
		t.Fatalf("TryLocks = %+v, %v", v, err)
	}
	if mine, _ := locks.LoadUser(ops.directory); mine.ReadOnly {
		t.Fatal("trying a lock turned it on")
	}

	if _, err := ops.StartLockTrial(ctx, client.UserLocks{ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	seedCalls(t, ops, time.Now().Add(time.Minute))
	v, err = ops.LockTrial(ctx)
	if err != nil || !v.Running || !v.Trying.ReadOnly || v.Calls != 2 || v.RefusedN != 1 {
		t.Fatalf("LockTrial = %+v, %v", v, err)
	}
	if _, err := ops.EndLockTrial(ctx, true); err != nil {
		t.Fatal(err)
	}
	if mine, _ := locks.LoadUser(ops.directory); !mine.ReadOnly {
		t.Fatal("turning the trial on did not add its lock")
	}
	if tr, _ := locks.LoadTrial(ops.directory); tr != nil {
		t.Fatal("the trial is still running")
	}
}

func TestLocksTryCommand(t *testing.T) {
	ops := testOps(t, nil)
	addAPI(t, ops)
	seedCalls(t, ops, time.Now().Add(-time.Hour))
	var out, errOut bytes.Buffer
	args := []string{"try", "--read-only", "--json", "--state-dir", ops.directory}
	if code := runLocks(args, &out, &errOut, ops.getenv); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	var v client.TrialView
	if err := json.Unmarshal(out.Bytes(), &v); err != nil || v.RefusedN != 1 {
		t.Fatalf("%s: %v", out.String(), err)
	}
	out.Reset()
	if code := runLocks([]string{"try", "--read-only", "--state-dir", ops.directory}, &out, &errOut, ops.getenv); code != 0 ||
		!strings.Contains(out.String(), "1 would have been refused") || !strings.Contains(out.String(), "api post") {
		t.Fatalf("exit %d: %s", code, out.String())
	}
}
