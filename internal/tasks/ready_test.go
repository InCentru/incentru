// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
)

var updateReady = flag.Bool("update-ready", false, "write testdata/ready.json from what the ready-made tasks are now")

// everyIntegration is one connection of each integration incentru ships.
func everyIntegration(t *testing.T) []Conn {
	t.Helper()
	ms, err := contract.LoadAll(connector.BundledModules(), "modules")
	if err != nil {
		t.Fatal(err)
	}
	var cs []Conn
	for _, m := range ms {
		cs = append(cs, Conn{Connection: local.Connection{ID: "c-" + m.Key, Name: m.Key, Connector: m.Key}, C: fakeConn{m}})
	}
	if len(cs) < 30 {
		t.Fatalf("only %d integrations", len(cs))
	}
	return cs
}

// TestReadyMadeTasksOnEveryIntegration holds what each ready-made task and each job is with one
// connection of every integration incentru ships: its texts, what it asks for, and the steps in each
// system. A routine, a saved run and a task somebody made name these by id.
func TestReadyMadeTasksOnEveryIntegration(t *testing.T) {
	type part struct {
		System string            `json:"system"`
		Task   string            `json:"task"`
		Steps  []string          `json:"steps"`
		From   map[string]string `json:"from,omitempty"`
	}
	type task struct {
		ID          string               `json:"id"`
		Title       string               `json:"title"`
		Description string               `json:"description"`
		Family      string               `json:"family"`
		Inputs      []contract.TaskInput `json:"inputs"`
		Parts       []part               `json:"parts"`
	}
	cs := everyIntegration(t)
	e := New(Config{Conns: func() ([]Conn, error) { return cs, nil }})
	defs, err := e.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var got []task
	for _, d := range defs {
		if !strings.HasPrefix(d.ID, PrefixRecipe) && !strings.HasPrefix(d.ID, PrefixJob) {
			continue
		}
		x := task{ID: d.ID, Title: d.Title, Description: d.Description, Family: d.Family, Inputs: d.Inputs}
		for _, p := range d.Parts {
			y := part{System: p.Conn.Name, Task: p.Task.Key, From: p.From}
			for _, s := range p.Task.Steps {
				words := s.Key + " " + s.Action
				if s.Optional {
					words += ", optional"
				}
				if s.Off {
					words += ", off"
				}
				if s.Admin {
					words += ", admin"
				}
				y.Steps = append(y.Steps, words)
			}
			x.Parts = append(x.Parts, y)
		}
		got = append(got, x)
	}
	raw, err := json.MarshalIndent(got, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	path := filepath.Join("testdata", "ready.json")
	if *updateReady {
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, want) {
		a, b := strings.Split(string(want), "\n"), strings.Split(string(raw), "\n")
		for i := range min(len(a), len(b)) {
			if a[i] != b[i] {
				t.Fatalf("line %d of %s is\n%s\nand the ready-made tasks give\n%s", i+1, path, a[i], b[i])
			}
		}
		t.Fatalf("%s has %d lines, and the ready-made tasks give %d", path, len(a), len(b))
	}
}
