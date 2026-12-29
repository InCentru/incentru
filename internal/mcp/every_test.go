// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

// several is a machine with n connections of one kind, with a job each can do, one about a
// record, and one of them that knows its people.
func several(t *testing.T, n int) (Config, *int) {
	t.Helper()
	m, err := contract.Parse([]byte(`{"key":"people","language":6,"category":"website","actions":{"find":{"read_only":true},"remove":{}},
		"tasks":[{"key":"clean","title":"Clean up","steps":[{"key":"clean","title":"Clean","action":"remove"}]},
		{"key":"refund","title":"Refund it","inputs":[{"key":"order","label":"Order","type":"order","required":true}],
		 "steps":[{"key":"refund","title":"Refund","action":"remove","input":{"id":"input.order.id"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p, ran := &people{}, 0
	cfg, _, _ := holding(t, p, &ran)
	cfg.Locks.ApproveChanges = false
	// Several systems are asked at once, and the fakes take one call at a time.
	var one sync.Mutex
	run := cfg.Run
	cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		one.Lock()
		defer one.Unlock()
		return run(ctx, task)
	}
	tp := taskPeople{p, m}
	cfg.Registry = connector.NewRegistry(tp)
	var conns []local.Connection
	var on []tasks.Conn
	for i := range n {
		c := local.Connection{ID: fmt.Sprintf("c%d", i+1), Name: fmt.Sprintf("site-%d", i+1), Connector: "people"}
		conns, on = append(conns, c), append(on, tasks.Conn{Connection: c, C: tp})
	}
	cfg.Load = func() (local.Data, error) { return local.Data{Connections: conns}, nil }
	snap := &index.Snapshot{Conn: "c1", ConnName: "site-1", Accounts: []index.Account{
		{ID: "1", Name: "Ann Example", Email: "ann@example.com", Login: "annexample", Admin: true}}}
	cfg.Tasks = tasks.New(tasks.Config{Run: cfg.Run, Conns: func() ([]tasks.Conn, error) { return on, nil },
		Index: func(context.Context) (*index.Searcher, error) {
			return index.NewSearcher([]*index.Snapshot{snap}, nil), nil
		}})
	return cfg, &ran
}

func TestATaskForManySystemsIsListedOnce(t *testing.T) {
	cfg, _ := several(t, 25)
	got := stepSession(t, cfg, initialize, call(2, "tasks", `{"search":"clean refund"}`))
	text, _ := resultText(t, got[2])
	for _, want := range []string{`"id":"every:people:clean"`, `"id":"task:<system>:refund"`, `"site-25"`} {
		if strings.Count(text, want) == 0 {
			t.Errorf("the list lacks %s: %s", want, text)
		}
	}
	if strings.Contains(text, "task:site-3:") || strings.Count(text, `"Refund it"`) != 1 {
		t.Errorf("the list repeats a task for each system: %s", text)
	}
}

func TestRunTaskRunsOnTheSystemsNamed(t *testing.T) {
	cfg, ran := several(t, 5)
	got := stepSession(t, cfg, initialize,
		call(2, "run_task", `{"task":"every:people:clean","systems":["site-2","gone"]}`),
		call(3, "run_task", `{"task":"every:people:clean","systems":["site-2","site-4"]}`))
	if refused := fmt.Sprint(got[2]["error"]); !strings.Contains(refused, `"gone"`) {
		t.Errorf("a system that is not there: %v", got[2])
	}
	text, isErr := resultText(t, got[3])
	if isErr || !strings.Contains(text, "site-2/clean") || !strings.Contains(text, "site-4/clean") || strings.Contains(text, "site-1") || strings.Contains(text, "site-3") {
		t.Errorf("run: %s", text)
	}
	if *ran < 2 {
		t.Errorf("it ran %d times", *ran)
	}
}

func TestAdministratorsReachTheAIAsStandIns(t *testing.T) {
	cfg, _ := several(t, 2)
	got := stepSession(t, cfg, initialize, call(2, "run_task", `{"task":"recipe:administrators"}`))
	text, isErr := resultText(t, got[2])
	if isErr || !strings.Contains(text, "administrators") || !strings.Contains(text, "site-1") {
		t.Fatalf("answer: %s", text)
	}
	for _, who := range []string{"Ann", "ann@example.com", "annexample"} {
		if strings.Contains(text, who) {
			t.Errorf("the answer names %q: %s", who, text)
		}
	}
}
