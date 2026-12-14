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
