// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"errors"
	"fmt"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
)

// The organisation's rules about who may do what in which system. The control plane only passes
// the document on: the node takes it when an administrator of the head it verified signed it.

// rulesState is what the node knows of the last rules document it received; guarded by
// Agent.adminsMu.
type rulesState struct {
	// waiting is a document that didn't verify yet: its signer may be in a list of
	// administrators that is still to come.
	waiting *agentv2.SignedStatement
	problem string // why the last document was refused
}

func (a *Agent) onRules(m *agentv2.Rules) {
	if m.GetDocument() == nil {
		return
	}
	a.adminsMu.Lock()
	a.rules.waiting = m.GetDocument()
	a.takeRulesLocked()
	a.adminsMu.Unlock()
	a.sendRulesStatus()
}

// retryRules tries a document that didn't verify again, after the administrators' keys changed.
func (a *Agent) retryRules() {
	a.adminsMu.Lock()
	waiting := a.rules.waiting != nil
	if waiting {
		a.takeRulesLocked()
	}
	a.adminsMu.Unlock()
	if waiting {
		a.sendRulesStatus()
	}
}

// takeRulesLocked puts the waiting document in force if it may be. Called with adminsMu held.
func (a *Agent) takeRulesLocked() {
	number, changed, err := a.takeRules(a.rules.waiting)
	if err == nil || errors.Is(err, rules.ErrOlder) {
		a.rules.waiting = nil
	}
	a.rules.problem = ""
	if err != nil {
		a.rules.problem = err.Error()
		a.log.Warn("refused the organisation's rules", "error", err)
	} else if changed {
		a.log.Info("the organisation's rules are in force", "number", number)
	}
}

func (a *Agent) takeRules(s *agentv2.SignedStatement) (number int64, changed bool, err error) {
	if a.cfg.StateDir == "" {
		return 0, false, errors.New("this node has no state directory to keep the rules in")
	}
	// The document in force needs no administrator any more: its signer may have left since.
	if doc, held, err := rules.Load(a.cfg.StateDir); err == nil && doc != nil && bytes.Equal(held.Statement, s.GetStatement()) {
		return doc.Number, false, nil
	}
	head := a.admins.file.Head
	switch {
	case a.admins.file.Pin == "":
		return 0, false, errors.New("this node has no administrators' keys pinned, so it takes no rules")
	case head == nil:
		return 0, false, errors.New("this node has not verified the administrators' keys yet")
	}
	sigs := s.GetSignatures()
	if len(sigs) != 1 {
		return 0, false, fmt.Errorf("the rules must carry exactly one signature, not %d", len(sigs))
	}
	doc, key, err := head.VerifyRules(s.GetStatement(), sigs[0].GetSigner(), sigs[0].GetSignature())
	if err != nil {
		return 0, false, err
	}
	changed, err = rules.Take(a.cfg.StateDir, doc, rules.Signed{Statement: s.GetStatement(), Signature: sigs[0].GetSignature(), Key: key})
	return doc.Number, changed, err
}

// RulesStatus is where the node stands with the organisation's rules.
func (a *Agent) RulesStatus() *agentv2.RulesStatus {
	a.adminsMu.Lock()
	defer a.adminsMu.Unlock()
	s := &agentv2.RulesStatus{Problem: a.rules.problem}
	if a.cfg.StateDir == "" {
		return s
	}
	doc, held, err := rules.Load(a.cfg.StateDir)
	switch {
	case err != nil:
		s.Problem = err.Error()
	case doc != nil:
		s.Number, s.Digest = uint64(doc.Number), held.Digest()
	}
	return s
}

func (a *Agent) sendRulesStatus() {
	a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_RulesStatus{RulesStatus: a.RulesStatus()}})
}
