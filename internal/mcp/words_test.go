// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"fmt"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/scripts"
)

func TestATaskIsHandedOverToBeChanged(t *testing.T) {
	cfg, _, _, _ := jobConfig(t)
	st := scripts.Store{WrittenStore: cfg.Tasks.Written()}
	task, err := contract.ReadOwnTask([]byte(`{"version":2,"name":"Post for Ana","systems":{"site":{"integration":"site","id":"c1"}},
	 "steps":[{"key":"post","system":"site","action":"write_post","input":{"title":{"always":"To ana@example.org"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	scan := func(s string, tab *masking.Table) string {
		for value, field := range map[string]string{"ana@example.org": "email", "Ana": "name"} {
			if strings.Contains(s, value) {
				s = strings.ReplaceAll(s, value, tab.Token(value, field))
			}
		}
		return s
	}
	x, err := scripts.HandOver(task, "Write to ana@example.org twice", scan)
	if err != nil {
		t.Fatal(err)
	}
	if x, err = st.Save(scripts.Preview{Script: x}); err != nil {
		t.Fatal(err)
	}
	if text := x.Request(); strings.Contains(text, "ana@") || strings.Contains(text, "Ana") || !strings.Contains(text, "To [mail 1]") || !strings.Contains(text, "Write to [mail 1] twice") {
		t.Fatalf("the request: %s", text)
	}
	got := stepSession(t, cfg, initialize,
		call(2, "tasks", fmt.Sprintf(`{"script":%q}`, x.ID)),
		call(3, "run_task", fmt.Sprintf(`{"dry_run":true,"job":{"version":2,"script":%q,"name":"Post for [person 1]","steps":[{"key":"post","system":"site","action":"write_post","input":{"title":{"always":"Hello [mail 1]"}}}]}}`, x.ID)))
	for id, r := range got {
		if strings.Contains(compactJSON(r), "ana@") {
			t.Errorf("call %v disclosed a value: %v", id, r)
		}
	}
	if s := compactJSON(got[2]); !strings.Contains(s, "write_post") || !strings.Contains(s, "Write to [mail 1] twice") {
		t.Errorf("what it reads: %s", s)
	}
	jobs := st.WrittenStore.List()
	if len(jobs) != 1 || jobs[0].For != x.ID || jobs[0].Task.Script != nil || jobs[0].Task.Name != "Post for Ana" || jobs[0].Task.Steps[0].Input["title"].Always != "Hello ana@example.org" {
		t.Fatalf("what came back: %+v %v", jobs, got[3])
	}
	// It is not run, neither when it comes back nor later.
	if s := compactJSON(got[3]); !strings.Contains(s, "keeps it or not") || strings.Contains(s, "isError\":true") {
		t.Errorf("the answer to the changed task: %s", s)
	}
	for _, args := range []string{`{"task":"written:%s","dry_run":true}`, `{"task":"written:%s"}`} {
		later := stepSession(t, cfg, initialize, call(2, "run_task", fmt.Sprintf(args, jobs[0].ID)))
		if s := compactJSON(later[2]); !strings.Contains(s, "there is no task") {
			t.Errorf("the changed task ran: %s", s)
		}
	}
	if jobs = st.WrittenStore.List(); jobs[0].Runs != 0 {
		t.Errorf("the changed task ran %d times", jobs[0].Runs)
	}
	task.Steps[0].Input["title"] = contract.OwnValue{Formula: "'ana@example.org'"}
	if _, err := scripts.HandOver(task, "x", scan); err != scripts.ErrFormulaNames {
		t.Errorf("a formula with a value: %v", err)
	}
}
