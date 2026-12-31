// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/secrets"
)

func TestFindTakesPlaceholdersFromEarlierReads(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	store := index.NewStore(t.TempDir(), env)
	if err := store.Save(&index.Snapshot{Conn: "c1", ConnName: "crm", Connector: "people",
		Accounts: []index.Account{{ID: "u1", Name: "Ann Example", Email: "ann@example.com"}}}); err != nil {
		t.Fatal(err)
	}
	cfg := config(&people{}, locks.Locks{})
	cfg.Index = &index.Cache{Store: store}
	got := session(t, cfg, initialize,
		call(2, "read_crm__find", `{"input":{}}`),
		call(3, "find", `{"query":"[email 1]"}`))
	text, isErr := resultText(t, got[3])
	if isErr || !strings.Contains(text, `"connection":"crm"`) || !strings.Contains(text, "[email 1]") ||
		strings.Contains(text, "ann@example.com") || strings.Contains(text, "Ann Example") {
		t.Fatalf("got %s", text)
	}
}

func TestFindUnderstandsPlainWordsAndShowsNoMore(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	store := index.NewStore(t.TempDir(), env)
	if err := store.Save(&index.Snapshot{Conn: "c1", ConnName: "crm", Connector: "people", Accounts: []index.Account{
		{ID: "u1", Name: "Ann Example", Email: "ann@example.com", Facts: []index.Fact{{Label: "Department", Value: "Finance and legal"}}},
		{ID: "u2", Name: "Bo Example", Email: "bo@example.com", Off: true}}}); err != nil {
		t.Fatal(err)
	}
	cfg := config(&people{}, locks.Locks{})
	cfg.Index = &index.Cache{Store: store}
	got := session(t, cfg, initialize, call(2, "find", `{"query":"who is in finance"}`), call(3, "find", `{"query":"disabled accounts"}`))
	for id, want := range map[float64]string{2: `"off":false`, 3: `"off":true`} {
		text, isErr := resultText(t, got[id])
		if isErr || !strings.Contains(text, want) || strings.Count(text, `"id"`) != 1 {
			t.Errorf("call %v got %s", id, text)
		}
		for _, hidden := range []string{"Example", "example.com", "legal", "Department"} {
			if strings.Contains(text, hidden) {
				t.Errorf("call %v shows %q: %s", id, hidden, text)
			}
		}
	}
	// The start of a value finds nobody, so no value can be spelled out.
	got = session(t, cfg, initialize, call(2, "find", `{"query":"fina"}`), call(3, "find", `{"query":"department: leg"}`))
	for _, id := range []float64{2, 3} {
		if text, isErr := resultText(t, got[id]); isErr || strings.Contains(text, `"id"`) {
			t.Errorf("call %v got %s", id, text)
		}
	}
}
