// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/pairing"
)

func TestClientTurnsOnAReadyRoutine(t *testing.T) {
	env, directory := startIndexedDemo(t)
	getenv := func(name string) string { return env[name] }
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	ctx := context.Background()

	ready, err := ops.ReadyRoutines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(ready, func(r client.ReadyRoutine) bool {
		return r.Key == "someone_leaving" && r.Coverage > 0 && !r.On && r.Task == "recipe:someone_leaving"
	}) {
		t.Fatalf("ready: %+v", ready)
	}
	s, err := ops.SaveRoutine(ctx, client.RoutineSave{Ready: "someone_leaving"})
	if err != nil || !s.On || !s.Ask || s.When != "When someone is marked as leaving" || s.Last != "Has not run yet" {
		t.Fatalf("saved: %v %+v", err, s)
	}
	if s, err = ops.SetRoutineOn(ctx, s.ID, false); err != nil || s.On {
		t.Fatalf("off: %v %+v", err, s)
	}
	report, err := ops.SaveRoutine(ctx, client.RoutineSave{Ready: "monthly_report", Inputs: map[string]any{"to": "owner@example.org"}})
	if err != nil {
		t.Fatal(err)
	}
	if d, err := ops.Routine(ctx, report.ID); err != nil || len(d.Answers) != 1 || d.Answers[0].Value != "owner@example.org" {
		t.Fatalf("its answers: %v %+v", err, d.Answers)
	}
	if got := answerWords(float64(1000000)); got != "1000000" {
		t.Fatalf("a large number: %s", got)
	}
	if err := ops.DeleteRoutine(ctx, report.ID); err != nil {
		t.Fatal(err)
	}
	list, err := ops.Routines(ctx)
	if err != nil || len(list) != 1 || list[0].Ready != "someone_leaving" {
		t.Fatalf("list: %v %+v", err, list)
	}
}

func TestRoutinesCommandTurnsOnTheMorningCheck(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	getenv := func(string) string { return "" }
	var out, errOut bytes.Buffer
	if code := runRoutinesCmd(context.Background(), []string{"on", "morning_check", "--state-dir", dir}, &out, &errOut, getenv); code != 0 {
		t.Fatalf("on: %d %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Morning check is on") {
		t.Fatalf("on: %s", out.String())
	}
	out.Reset()
	if code := runRoutinesCmd(context.Background(), []string{"list", "--json", "--state-dir", dir}, &out, &errOut, getenv); code != 0 {
		t.Fatalf("list: %d %s", code, errOut.String())
	}
	var list []client.RoutineSummary
	if err := json.Unmarshal(out.Bytes(), &list); err != nil || len(list) != 1 || list[0].When != "Every day at 08:00" || !list[0].On {
		t.Fatalf("list: %v %s", err, out.String())
	}
}

func TestRoutinesRunOnceTheMachineHasAKey(t *testing.T) {
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	getenv := func(string) string { return "" }
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if _, err := ops.Routines(ctx); err != nil {
		t.Fatal(err)
	}
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Key(); err != nil {
		t.Fatal(err)
	}
	s, err := ops.SaveRoutine(ctx, client.RoutineSave{Ready: "morning_check"})
	if err != nil || !s.On {
		t.Fatalf("saved: %v %+v", err, s)
	}
	go ops.runRoutines(ctx, func(client.Notice) error { return nil })
	pair, err := pairing.OpenServer(directory, "home")
	if err != nil {
		t.Fatal(err)
	}
	startClient(t, client.Config{Ops: ops, Log: quietLog(), StateDir: directory, Pair: pair, PairListen: "127.0.0.1:0"})
	deadline := time.Now().Add(10 * time.Second)
	for {
		list, err := ops.Routines(ctx)
		if err == nil && len(list) == 1 && list[0].NextWords != "" {
			// `incentru server status` asks the running server, and says the same.
			var out bytes.Buffer
			var rows statusRows
			err := rows.addServerState(ctx, "en", directory)
			rows.print(&out)
			if err != nil || !strings.Contains(out.String(), "Routines:    1 on, next "+list[0].NextWords+"\n") {
				t.Fatalf("server status: %v\n%s", err, out.String())
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no next run: %v %+v", err, list)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestTasksFindPeopleOnceTheMachineHasAKey(t *testing.T) {
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(string) string { return "" }, log: quietLog()}
	before, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Key(); err != nil {
		t.Fatal(err)
	}
	after, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	if after == before || !ops.tasksKeyed {
		t.Fatal("the engine made before the key was kept")
	}
	if again, _ := ops.taskEngine(); again != after {
		t.Fatal("the keyed engine was made again")
	}
}
