// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"errors"
	"fmt"
	"time"

	"github.com/InCentru/incentru/internal/oversight"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Whether the organisation collects records of its people's AI sessions. As with the rules, the
// control plane only passes the document on: the node takes it when an administrator of the head
// it verified signed it.

// oversightState is what the node knows of the last oversight document it received; guarded by
// Agent.adminsMu.
type oversightState struct {
	// waiting is a document that didn't verify yet: its signer may be in a list of
	// administrators that is still to come.
	waiting *agentv2.SignedStatement
	problem string // why the last document was refused
}

func (a *Agent) onOversight(m *agentv2.Oversight) {
	if m.GetDocument() == nil {
		return
	}
	a.adminsMu.Lock()
	a.oversight.waiting = m.GetDocument()
	a.takeOversightLocked()
	a.adminsMu.Unlock()
	a.sendOversightStatus()
}

// retryOversight tries a document that didn't verify again, after the administrators' keys changed.
func (a *Agent) retryOversight() {
	a.adminsMu.Lock()
	waiting := a.oversight.waiting != nil
	if waiting {
		a.takeOversightLocked()
	}
	a.adminsMu.Unlock()
	if waiting {
		a.sendOversightStatus()
	}
}

// takeOversightLocked puts the waiting document in force if it may be. Called with adminsMu held.
func (a *Agent) takeOversightLocked() {
	number, changed, err := a.takeOversight(a.oversight.waiting)
	if err == nil || errors.Is(err, oversight.ErrOlder) {
		a.oversight.waiting = nil
	}
	a.oversight.problem = ""
	if err != nil {
		a.oversight.problem = err.Error()
		a.log.Warn("refused the organisation's setting for session records", "error", err)
	} else if changed {
		a.log.Info("the organisation's setting for session records is in force", "number", number)
	}
}

func (a *Agent) takeOversight(s *agentv2.SignedStatement) (number int64, changed bool, err error) {
	if a.cfg.StateDir == "" {
		return 0, false, errors.New("this node has no state directory to keep the oversight document in")
	}
	// The document in force needs no administrator any more: its signer may have left since.
	if doc, held, err := oversight.Load(a.cfg.StateDir); err == nil && doc != nil && bytes.Equal(held.Statement, s.GetStatement()) {
		return doc.Number, false, nil
	}
	head := a.admins.file.Head
	switch {
	case a.admins.file.Pin == "":
		return 0, false, errors.New("this node has no administrators' keys pinned, so it takes no oversight document")
	case head == nil:
		return 0, false, errors.New("this node has not verified the administrators' keys yet")
	}
	sigs := s.GetSignatures()
	if len(sigs) != 1 {
		return 0, false, fmt.Errorf("the oversight document must carry exactly one signature, not %d", len(sigs))
	}
	doc, key, err := head.VerifyOversight(s.GetStatement(), sigs[0].GetSigner(), sigs[0].GetSignature())
	if err != nil {
		return 0, false, err
	}
	changed, err = oversight.Take(a.cfg.StateDir, doc,
		oversight.Signed{Statement: s.GetStatement(), Signature: sigs[0].GetSignature(), Key: key}, time.Now())
	return doc.Number, changed, err
}

// OversightStatus is where the node stands with the organisation's oversight document.
func (a *Agent) OversightStatus() *agentv2.OversightStatus {
	a.adminsMu.Lock()
	defer a.adminsMu.Unlock()
	s := &agentv2.OversightStatus{Problem: a.oversight.problem}
	if a.cfg.StateDir == "" {
		return s
	}
	doc, held, err := oversight.Load(a.cfg.StateDir)
	switch {
	case err != nil:
		s.Problem = err.Error()
		return s
	case doc == nil:
		return s
	}
	s.Number, s.Digest = uint64(doc.Number), held.Digest()
	if t, ok := a.collected.terms.Here(); ok {
		s.Person, s.SinceUnixMs = t.Person, uint64(t.Since.UnixMilli())
		if at := oversight.Shown(a.cfg.StateDir, t); !at.IsZero() {
			s.ShownUnixMs = uint64(at.UnixMilli())
		}
	}
	return s
}

func (a *Agent) sendOversightStatus() {
	a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_OversightStatus{OversightStatus: a.OversightStatus()}})
}
