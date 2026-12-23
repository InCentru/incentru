// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

// taskPeople is the people connector with a module whose task joins "Someone is leaving".
type taskPeople struct {
	*people
	m *contract.Module
}

func (p taskPeople) Module() *contract.Module { return p.m }

func TestRunTaskWaitsForApprovalThenRunsTheSameCall(t *testing.T) {
	m, err := contract.Parse([]byte(`{"key":"people","language":6,"actions":{"find":{"read_only":true},"remove":{}},
		"tasks":[{"key":"leaving","title":"Remove them","recipe":"someone_leaving",
		"steps":[{"key":"remove","title":"Remove them","action":"remove","input":{"email":"input.person.email"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p := &people{}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	tp := taskPeople{p, m}
	cfg.Registry = connector.NewRegistry(tp)
	removed := 0
	counted := cfg.Run
	cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if !task.GetDryRun() && task.GetInvoke().GetAction() == "remove" {
			removed++
		}
		return counted(ctx, task)
	}
	cfg.Tasks = tasks.New(tasks.Config{Run: cfg.Run, Conns: func() ([]tasks.Conn, error) {
		return []tasks.Conn{{Connection: local.Connection{ID: "c1", Name: "crm", Connector: "people"}, C: tp}}, nil
	}})
	run := `{"task":"recipe:someone_leaving","inputs":{"person":"ann@example.com"}}`
	got := stepSession(t, cfg, initialize,
		call(2, "tasks", `{}`),
		call(3, "run_task", run),
		decide(t, st, true),
		call(4, "run_task", run),
		call(5, "tasks", `{"search":"Someone leaving"}`),
		call(6, "tasks", `{"search":"payroll"}`))
	if text, _ := resultText(t, got[2]); !strings.Contains(text, `{"id":"recipe:someone_leaving","title":"Someone is leaving"}`) {
		t.Fatalf("tasks: %s", text)
	}
	if text, _ := resultText(t, got[5]); !strings.Contains(text, `"required":["person"]`) || !strings.Contains(text, `"systems":["crm"]`) ||
		strings.Contains(text, "task:crm:leaving") {
		t.Fatalf("one task: %s", text)
	}
	if text, _ := resultText(t, got[6]); !strings.Contains(text, "no task has all these words") || !strings.Contains(text, "recipe:someone_leaving") {
		t.Fatalf("no task found: %s", text)
	}
	if text, isErr := resultText(t, got[3]); !isErr || !strings.Contains(text, "Not run yet") {
		t.Fatalf("held: %s", text)
	}
	// The held call ran nothing; the approved one ran the step once.
	if text, isErr := resultText(t, got[4]); isErr || !strings.Contains(text, `"state":"done"`) || removed != 1 || p.last["email"] != "ann@example.com" {
		t.Fatalf("approved: %s %v", text, p.last)
	}
	list, _ := st.List()
	if len(list) != 1 || list[0].State != approval.Used || list[0].Task != "Someone is leaving" || len(list[0].Steps) != 1 {
		t.Fatalf("kept: %+v", list)
	}
}

func TestRunTaskGivesAReportPageWithStandIns(t *testing.T) {
	m, err := contract.Parse([]byte(`{"key":"people","language":6,"category":"helpdesk","actions":{"find":{"read_only":true},"remove":{}},
		"tasks":[{"key":"tickets","title":"Tickets","recipe":"report","steps":[
		{"key":"count","title":"Count","action":"find","input":{"from":"input.period.from"},
		 "show":{"label":"Tickets","rows":"[out]","columns":[{"label":"Opened","value":"size(out.items)"},{"label":"Contact","value":"out.email"}]}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p := &people{}
	ran := 0
	cfg, _, _ := holding(t, p, &ran)
	tp := taskPeople{p, m}
	cfg.Registry = connector.NewRegistry(tp)
	cfg.Tasks = tasks.New(tasks.Config{Run: cfg.Run, Conns: func() ([]tasks.Conn, error) {
		return []tasks.Conn{{Connection: local.Connection{ID: "c1", Name: "crm", Connector: "people"}, C: tp}}, nil
	}})
	got := stepSession(t, cfg, initialize, call(2, "run_task", `{"task":"recipe:helpdesk_report","inputs":{"period":"last_week"}}`))
	text, isErr := resultText(t, got[2])
	if isErr || !strings.Contains(text, `"page"`) || !strings.Contains(text, "Opened") || !strings.Contains(text, `"before"`) {
		t.Fatalf("report: %s", text)
	}
	if !strings.Contains(text, `"label":"Opened","value":"25","was":"25"`) {
		t.Errorf("the count is not given: %s", text)
	}
	if strings.Contains(text, `"systems"`) {
		t.Errorf("the page comes with what its steps read: %s", text)
	}
	if strings.Contains(text, "ann@example.com") {
		t.Fatalf("the page names a person: %s", text)
	}
}
