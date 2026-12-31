// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

func TestATaskThatAsksAModelIsNotRunByAnAITool(t *testing.T) {
	cfg, _, p, removed := ownConfig(t, false)
	m, err := contract.Parse([]byte(`{"key":"people","language":9,"actions":{"find":{"title":"Find people","read_only":true},
		"chat":{"title":"Ask","read_only":true,"input_schema":{"type":"object","properties":{"messages":{"type":"array"}}}},
		"remove":{"title":"Remove them","input_schema":{"type":"object","properties":{"email":{"type":"string"},"note":{"type":"string"}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	tp := taskPeople{p, m}
	cfg.Registry = connector.NewRegistry(tp)
	own := tasks.NewOwnStore(t.TempDir(), nil)
	task, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Sort","systems":{"a":{"integration":"people","name":"crm"},"b":{"integration":"people","name":"desk"}},"steps":[
		{"key":"find","system":"a","action":"find"},
		{"key":"ask","system":"b","ask_model":{"question":"Who is it?","look_at":[{"name":"Email","value":{"from":{"step":"find","value":"email"}}}],"write":{}}},
		{"key":"remove","system":"a","action":"remove","input":{"note":{"from":{"step":"ask","value":"answer"}}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	task.ID = "sort"
	if _, err := own.Save(task); err != nil {
		t.Fatal(err)
	}
	asked := 0
	cfg.Tasks = tasks.New(tasks.Config{Own: own, ModelHere: func(tasks.Conn) bool { return true },
		Run: func(ctx context.Context, x *agentv2.Task) (*agentv2.Result, string) {
			if x.GetInvoke().GetAction() == "chat" {
				asked++
			}
			return cfg.Run(ctx, x)
		},
		Conns: func() ([]tasks.Conn, error) {
			return []tasks.Conn{{Connection: local.Connection{ID: "c1", Name: "crm", Connector: "people"}, C: tp}, {Connection: local.Connection{ID: "c2", Name: "desk", Connector: "people"}, C: tp}}, nil
		}})
	got := stepSession(t, cfg, initialize, call(2, "run_task", `{"task":"own:sort","dry_run":true}`), call(3, "run_task", `{"task":"own:sort"}`),
		call(4, "tasks", `{"write":["crm/find"]}`))
	for _, id := range []float64{2, 3} {
		if text, _ := resultText(t, got[id]); !strings.Contains(text, "only the user can run it") || !strings.Contains(text, "Nothing was read or changed") {
			t.Errorf("call %v: %s", id, text)
		}
	}
	if text, _ := resultText(t, got[4]); !strings.Contains(text, "ask_model") {
		t.Errorf("the format does not explain the step: %s", text)
	}
	if asked != 0 || *removed != 0 {
		t.Errorf("asked %d, removed %d", asked, *removed)
	}
}
