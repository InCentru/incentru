// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const SignInFile = "sign-in.json"

type signIn struct {
	Org    string
	SignIn *agentv2.SignIn
}

func (a *Agent) onSignIn(m *agentv2.SignIn) {
	if a.cfg.StateDir == "" {
		return
	}
	a.mu.Lock()
	org := a.state.OrgID
	a.mu.Unlock()
	b, e := json.Marshal(signIn{org, m})
	if e == nil {
		e = fileutil.WriteAtomic(a.cfg.StateDir, SignInFile, b, 0600)
	}
	if e != nil {
		a.log.Error("cannot store the sign-in keys", "error", e)
		_ = os.Remove(filepath.Join(a.cfg.StateDir, SignInFile))
	}
}

// SignInKeys returns only keys received over this organisation's node connection.
func SignInKeys(dir, org string) *agentv2.SignIn {
	var s signIn
	b, e := os.ReadFile(filepath.Join(dir, SignInFile))
	if e != nil || json.Unmarshal(b, &s) != nil || s.Org != org {
		return nil
	}
	return s.SignIn
}
func (a *Agent) sendAIAddress(previous *string) {
	if a.cfg.StateDir == "" {
		return
	}
	store, e := local.Open(a.cfg.StateDir)
	if e != nil {
		return
	}
	data, e := store.Load()
	if e != nil {
		return
	}
	url := data.Settings.AIAddress.URL
	if url != *previous && a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_AiAddress{AiAddress: &agentv2.AiAddress{Url: url}}}) {
		*previous = url
	}
}
