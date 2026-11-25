// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// The masking the control plane sends is kept in the state directory for local clients.
func TestMaskingInForceIsSaved(t *testing.T) {
	dir := t.TempDir()
	if m, err := LoadMaskingInForce(dir); m != nil || err != nil {
		t.Fatalf("before: %v %v", m, err)
	}
	a, _ := newAgent(t, "agt_1", Config{StateDir: dir})
	a.applyConfig(&agentv2.AgentConfig{Masking: &agentv2.Masking{Level: "real"}})
	m, err := LoadMaskingInForce(dir)
	if err != nil || m.GetLevel() != "real" {
		t.Fatalf("after: %v %v", m, err)
	}
	if a.Masking().Level != "real" {
		t.Fatalf("Masking() %+v", a.Masking())
	}
}
