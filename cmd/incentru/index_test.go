// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

// startIndexedDemo starts the demo systems and refreshes the index from them.
func startIndexedDemo(t *testing.T) (map[string]string, string) {
	t.Helper()
	env := standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if _, err := startDemo(ctx, store, directory, "", getenv, "127.0.0.1:0", "127.0.0.1:0", func(string) {}); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := invoke(t, env, "index", "refresh"); code != 0 {
		t.Fatalf("index refresh: %d %s%s", code, out, errOut)
	}
	return env, directory
}

func TestIndexListsTheDemoSystems(t *testing.T) {
	env, directory := startIndexedDemo(t)
	code, out, errOut := invoke(t, env, "index", "status")
	if code != 0 || !strings.Contains(out, "demo-directory") || !strings.Contains(out, "up to date") {
		t.Fatalf("status: %d %s%s", code, out, errOut)
	}
	st, err := openIndex(directory)
	if err != nil {
		t.Fatal(err)
	}
	snaps := []*index.Snapshot{}
	for id := range st.Stamps() {
		s, err := st.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		snaps = append(snaps, s)
	}
	s := index.NewSearcher(snaps, nil)
	g := s.Search("mei chen", index.Options{})
	if len(g) == 0 || g[0].Kind != index.KindPerson {
		t.Fatalf("mei chen: %+v", g)
	}
	mei := g[0].Hits[0].Person
	if len(mei.Accounts) != 1 || mei.Email != "mei.chen@example.org" {
		t.Fatalf("mei: %+v", mei)
	}
	if g := s.Search("laptop", index.Options{Kinds: []string{"ticket"}}); len(g) != 1 || g[0].Label != "Tickets" {
		t.Fatalf("laptop: %+v", g)
	}
}
