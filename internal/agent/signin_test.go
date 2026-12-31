// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"path/filepath"
	"testing"

	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestSignInTrustIsBoundToTheOrganisation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	store, e := local.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	a, out := newAgent(t, "office", Config{StateDir: dir})
	a.state.OrgID = "example"
	for _, issuer := range []string{"https://one.example.org", "https://two.example.org"} {
		a.onSignIn(&agentv2.SignIn{Issuer: issuer})
		if SignInKeys(dir, "example").GetIssuer() != issuer || SignInKeys(dir, "other") != nil {
			t.Fatal("wrong issuer")
		}
	}
	previous := "-"
	for _, addr := range []string{"", "https://office.example.org/mcp", ""} {
		var d local.Data
		d.Settings.AIAddress.URL = addr
		if err := store.Save(d); err != nil {
			t.Fatal(err)
		}
		a.sendAIAddress(&previous)
		a.sendAIAddress(&previous)
		if len(out) != 1 || (<-out).GetAiAddress().GetUrl() != addr {
			t.Fatal("wrong address report")
		}
	}
}
