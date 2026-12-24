// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/repeats"
	"github.com/InCentru/incentru/internal/tasks"
)

// withTask is cfg with a task on crm that removes a person.
func withTask(t *testing.T, cfg Config, p *people) Config {
	t.Helper()
	m, err := contract.Parse([]byte(`{"key":"people","language":6,"actions":{"find":{"read_only":true},"remove":{}},
		"tasks":[{"key":"remove","title":"Remove someone","inputs":[{"key":"person","label":"Who","type":"person","required":true}],
		"steps":[{"key":"find","title":"Find them","action":"find"},
		{"key":"remove","title":"Remove them","action":"remove","input":{"email":"input.person.email"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	tp := taskPeople{p, m}
	cfg.Registry = connector.NewRegistry(tp)
	cfg.Tasks = tasks.New(tasks.Config{Run: cfg.Run, Conns: func() ([]tasks.Conn, error) {
		return []tasks.Conn{{Connection: local.Connection{ID: "c1", Name: "crm", Connector: "people"}, C: tp}}, nil
	}})
	return cfg
}

func TestOnlyCallsThatRanAreKeptForRepeatedJobs(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, st, _ := holding(t, p, &ran)
	cfg = withTask(t, cfg, p)
	dir := t.TempDir()
	cfg.Jobs = func(c repeats.Call) {
		if err := repeats.Record(dir, c); err != nil {
			t.Error(err)
		}
	}
	run := `{"task":"task:crm:remove","inputs":{"person":"bob@example.com"}}`
	stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", `{"input":{"email":"bob@example.com"},"dry_run":true}`),
		call(4, "crm__remove", removeBob), // waits
		decide(t, st, true),
		call(5, "crm__remove", removeBob),
		call(6, "crm__remove", `{"input":{"email":"[email 99]"}}`), // refused
		call(7, "run_task", run),                                   // waits
		decide(t, st, true),
		call(8, "run_task", run),
		call(9, "connections", `{}`))
	calls, err := repeats.Read(dir, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, c := range calls {
		if !c.OK {
			t.Errorf("failed: %+v", c)
		}
		got = append(got, c.Connection+" "+c.Action+" "+strings.Join(c.Fits, ","))
	}
	want := "crm find task:crm:remove/find; crm remove task:crm:remove/remove+; " +
		" run_task task:crm:remove+"
	if s := strings.Join(got, "; "); s != want {
		t.Errorf("kept %q, want %q", s, want)
	}
	raw, err := os.ReadFile(filepath.Join(dir, repeats.RecordFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"bob", "ann", "example.com", "email"} {
		if strings.Contains(string(raw), v) {
			t.Errorf("the record holds %q: %s", v, raw)
		}
	}
}

func TestConnectionsNamesTheUsualJobs(t *testing.T) {
	p := &people{}
	ran := 0
	cfg, _, _ := holding(t, p, &ran)
	cfg = withTask(t, cfg, p)
	answers := func(cfg Config) (instructions, connections string) {
		got := session(t, cfg, initialize, call(2, "connections", `{}`))
		instructions, _ = got[1]["result"].(map[string]any)["instructions"].(string)
		connections, _ = resultText(t, got[2])
		return instructions, connections
	}
	plainText, plainList := answers(cfg)

	d, err := cfg.Tasks.Def(context.Background(), "task:crm:remove")
	if err != nil {
		t.Fatal(err)
	}
	jobs := []repeats.Job{}
	cfg.UsualJobs = func() []repeats.Job { return jobs }
	same := func(why string) {
		t.Helper()
		if text, list := answers(cfg); text != plainText || list != plainList {
			t.Errorf("%s: the answers are not as without repeated jobs", why)
		}
	}
	same("no job")
	jobs = []repeats.Job{{Key: d.ID, Task: &d, Times: 5, Calls: 2}}
	same("a job of two calls")

	jobs[0].Calls = 3
	text, list := answers(cfg)
	const hint = `,"usual_jobs":[{"task":"task:crm:remove","title":"Remove someone"}]`
	if !strings.Contains(list, hint) || len(list) != len(plainList)+len(hint) || !json.Valid([]byte(list)) {
		t.Errorf("connections: %s", list)
	}
	if text != strings.TrimSpace(strings.Replace(plainText+" ", aboutTasks, aboutTasks+aboutUsual, 1)) {
		t.Errorf("instructions: %s", text)
	}

	cfg.Locks.ReadOnly = true
	if _, list := answers(cfg); strings.Contains(list, "usual_jobs") {
		t.Error("a task that changes something is named under the read_only lock")
	}
}
