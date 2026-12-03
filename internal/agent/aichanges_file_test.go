// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"slices"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// The organisation's rule for AI changes is kept in the state directory for `incentru mcp`.
func TestAIChangesInForceIsSaved(t *testing.T) {
	dir := t.TempDir()
	if r, err := LoadAIChangesInForce(dir); r != nil || err != nil {
		t.Fatalf("before: %v %v", r, err)
	}
	a, _ := newAgent(t, "agt_1", Config{StateDir: dir})
	a.applyConfig(&agentv2.AgentConfig{AiChanges: &agentv2.AiChanges{
		RequireApproval: true, ExemptConnections: []string{"conn-a"}}})
	r, err := LoadAIChangesInForce(dir)
	if err != nil || !r.GetRequireApproval() || !slices.Equal(r.GetExemptConnections(), []string{"conn-a"}) {
		t.Fatalf("after: %v %v", r, err)
	}
	// A config without the rule keeps the file as it is.
	a.applyConfig(&agentv2.AgentConfig{StatusIntervalMs: 1000})
	if r, err := LoadAIChangesInForce(dir); err != nil || !r.GetRequireApproval() {
		t.Fatalf("kept: %v %v", r, err)
	}
	// An explicit rule that asks for nothing replaces it.
	a.applyConfig(&agentv2.AgentConfig{AiChanges: &agentv2.AiChanges{}})
	if r, err := LoadAIChangesInForce(dir); err != nil || r == nil || r.GetRequireApproval() {
		t.Fatalf("replaced: %v %v", r, err)
	}
	if !slices.Contains(a.hello().GetCapabilities(), "ai-changes") {
		t.Fatalf("capabilities %v", a.hello().GetCapabilities())
	}
}
