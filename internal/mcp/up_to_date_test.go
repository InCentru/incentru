// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/tasks"
)

// An AI tool gets a change only where it can see that the systems differ, and only with a value it
// may carry from the one to the other.
func TestBringUpToDateUsesOnlyWhatTheAIToolMayCarry(t *testing.T) {
	hidden := []masking.Exception{{Field: "department", Rule: masking.Standin}}
	for name, c := range map[string]struct {
		crm, vault string
		exceptions []masking.Exception
		flow, want bool
	}{
		"readable":                       {"Finance", "Legal", nil, false, true},
		"hidden":                         {"Finance", "Legal", hidden, false, false},
		"hidden, with a flow":            {"Finance", "Legal", hidden, true, true},
		"hidden, empty in the right one": {"", "Legal", hidden, true, false},
		"never sent, with a flow":        {"Finance", "Legal", []masking.Exception{{Field: "department", Rule: masking.Never}}, true, false},
		"hidden in one, with a flow":     {"Finance", "Legal", []masking.Exception{{Field: "department", Conn: "c1", Rule: masking.Standin}}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := config(&people{}, locks.Locks{})
			cfg.Masking.Exceptions = c.exceptions
			comparing(t, &cfg, func(crm, vault, shop *index.Snapshot) {
				department(crm, c.crm)
				department(vault, c.vault)
				if c.crm == "" {
					crm.Accounts[0].Facts, crm.Accounts[0].Empty = nil, []string{"Department"}
				}
				shop.Accounts = nil
			})
			m := &contract.Module{Key: "people", Actions: map[string]*contract.Action{"find": {Title: "Find", ReadOnly: true}, "change": {Title: "Change"}},
				Index: &contract.Index{Kinds: []contract.IndexKind{{Kind: index.KindPerson, Label: "People", Action: "find",
					Fields: map[string]string{"id": "row.id", "title": "row.name", "email": "row.email"},
					Facts: []contract.IndexFact{{Label: "Department", Value: "row.department",
						Set: &contract.IndexSet{Action: "change", Input: map[string]string{"id": "id", "department": "value"}}}}}}}}
			conn := taskPeople{&people{}, m}
			cfg.Registry = connector.NewRegistry(conn)
			load := cfg.Load
			cfg.Load = func() (local.Data, error) {
				d, err := load()
				if c.flow {
					d.Connections[0].Flows = []local.Flow{{To: "c2"}}
				}
				return d, err
			}
			cfg.Tasks = tasks.New(tasks.Config{Run: cfg.Run, Index: func(context.Context) (*index.Searcher, error) {
				return cfg.Index.SearcherOf(func(string) (index.Kinds, bool) { return nil, true })
			},
				Conns: func() ([]tasks.Conn, error) {
					d, _ := load()
					var out []tasks.Conn
					for _, x := range d.Connections {
						out = append(out, tasks.Conn{Connection: x, C: conn})
					}
					return out, nil
				}})
			text, _ := resultText(t, session(t, cfg, initialize, call(2, "run_task",
				`{"task":"recipe:up_to_date","inputs":{"person":"ann@example.com","right":"crm"},"dry_run":true}`))[2])
			if got := strings.Contains(text, "vault/set_department"); got != c.want {
				t.Errorf("a change of the department: %v\n%s", got, text)
			}
			if c.exceptions != nil && (strings.Contains(text, "Finance") || !c.want && strings.Contains(strings.ToLower(text), "department")) {
				t.Errorf("it tells of the hidden value: %s", text)
			}
		})
	}
}
