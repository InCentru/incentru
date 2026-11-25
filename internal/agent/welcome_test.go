// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/InCentru/incentru/internal/identity"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestWelcomeCarriesTagsAndTheOrgKeyDecision(t *testing.T) {
	store, err := identity.Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := newAgent(t, "agt_1", Config{Store: store})
	if a.MayHoldOrgKey() {
		t.Fatal("may hold the org key before any Welcome")
	}

	a.onWelcome(&agentv2.Welcome{Tags: []string{"office", "eu"}, MayHoldOrgKey: true})
	if !a.MayHoldOrgKey() {
		t.Fatal("the Welcome's decision was not taken")
	}
	saved, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(saved.Tags, []string{"office", "eu"}) {
		t.Fatalf("saved tags %v", saved.Tags)
	}

	a.onWelcome(&agentv2.Welcome{Tags: []string{"office", "eu"}})
	if a.MayHoldOrgKey() {
		t.Fatal("a Welcome without the flag still lets the node hold the org key")
	}
}

// The node takes the org key only while the control plane grants it, and never when tagged local.
func TestTheOrgKeyFollowsThePolicy(t *testing.T) {
	maker, makerOut := keyHolder(t, "agt_1", Config{})
	maker.onCreateOrgKey()
	wrapped(t, makerOut)

	store, err := identity.Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	a, out := newAgent(t, "agt_2", Config{Store: store})
	copyFor := func() *agentv2.OrgKey {
		spki, _ := a.state.EncryptionPublicKey()
		maker.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: "agt_2", EncryptionPublicKey: spki})
		w := wrapped(t, makerOut)
		return &agentv2.OrgKey{AgentId: w.GetAgentId(), KeyId: w.GetKeyId(), Wrapped: w.GetWrapped()}
	}

	a.onOrgKey(copyFor())
	a.onCreateOrgKey()
	if a.orgKey() != nil || len(out) != 0 {
		t.Fatal("took the org key before any grant")
	}
	a.onWelcome(&agentv2.Welcome{MayHoldOrgKey: true})
	a.onOrgKey(copyFor())
	if a.orgKey() == nil {
		t.Fatal("refused the org key with a grant")
	}
	a.onWelcome(&agentv2.Welcome{})
	if a.orgKey() != nil {
		t.Fatal("kept the org key once the grant was withdrawn")
	}

	a.onWelcome(&agentv2.Welcome{Tags: []string{"local"}, MayHoldOrgKey: true})
	a.onOrgKey(copyFor())
	if a.orgKey() != nil || slices.Contains(a.hello().GetCapabilities(), "org-key") {
		t.Fatalf("a node tagged local holds or declares the org key: %v", a.hello().GetCapabilities())
	}
}
