// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

const (
	// importBatch is the most connections one ImportConnections carries.
	importBatch = 50
	// importRetry is how long the agent waits for answers before it sends pending imports again.
	importRetry = time.Minute
)

// importTracker throttles ImportConnections; a.mu guards it.
type importTracker struct {
	sentAt  time.Time // the last send, zero when nothing is pending or unanswered
	seen    time.Time // local.json's modification time at the last check
	blocked bool      // the "may not hold the org key" warning was logged this session
}

// pendingImports returns the local connections the owner chose to import into this node's
// organisation that have no final answer yet, ready to send. Each secret field is opened with the
// local key and sealed to this agent's own encryption key, which only this agent can open: the
// control plane hands it back in a Seal task, which re-seals it under the org key. A field whose
// reference is not bound to its connection and field skips the whole connection.
func (a *Agent) pendingImports() ([]*agentv2.ImportedConnection, error) {
	a.mu.Lock()
	state := a.state
	a.mu.Unlock()
	if state.OrgID == "" || a.cfg.StateDir == "" {
		return nil, nil
	}
	store, err := local.Open(a.cfg.StateDir)
	if err != nil {
		return nil, err
	}
	data, err := store.Load()
	if err != nil {
		return nil, err
	}
	answers, err := local.LoadImports(a.cfg.StateDir)
	if err != nil {
		return nil, err
	}
	var (
		out  []*agentv2.ImportedConnection
		key  *secrets.Envelope
		spki []byte
	)
	for _, c := range data.Connections {
		if status, _ := local.ImportStatus(c, answers, state.OrgID); status != local.ImportPending {
			continue
		}
		config := make(map[string]any, len(c.Config))
		skip := false
		for field, v := range c.Config {
			if !local.IsSecret(v) {
				config[field] = v
				continue
			}
			// Opened only here: Key creates the key when there is none, and a connection with a
			// secret field means there is one.
			if key == nil {
				if key, err = store.Key(); err != nil {
					return nil, fmt.Errorf("the local key cannot be read: %w", err)
				}
				if spki, err = state.EncryptionPublicKey(); err != nil {
					return nil, errors.New("this node's encryption key is unusable")
				}
			}
			ref, _ := v.(map[string]any)["secret_ref"].(string)
			name, value, err := key.Get(ref)
			if err != nil || name != secrets.ConnectionSecretName(c.ID, field) {
				a.log.Warn("a chosen import is skipped: its secret does not open as its own",
					"connection", c.Name, "field", field)
				skip = true
				break
			}
			blob, err := secrets.Seal(spki, value, secrets.SealInfo)
			if err != nil {
				return nil, fmt.Errorf("encrypting %s of %s: %w", field, c.Name, err)
			}
			config[field] = map[string]any{"sealed": blob}
		}
		if skip {
			continue
		}
		raw, err := json.Marshal(config)
		if err != nil {
			return nil, err
		}
		out = append(out, &agentv2.ImportedConnection{
			LocalId: c.ID, Name: c.Name, Connector: c.Connector, ConfigJson: raw,
			Personal: c.Import.Personal,
		})
	}
	return out, nil
}

// countPendingImports returns how many local connections wait to be imported, without opening
// their secrets.
func (a *Agent) countPendingImports() int {
	a.mu.Lock()
	orgID := a.state.OrgID
	a.mu.Unlock()
	if orgID == "" {
		return 0
	}
	store, err := local.Open(a.cfg.StateDir)
	if err != nil {
		return 0
	}
	data, err := store.Load()
	if err != nil {
		return 0
	}
	answers, err := local.LoadImports(a.cfg.StateDir)
	if err != nil {
		return 0
	}
	n := 0
	for _, c := range data.Connections {
		if status, _ := local.ImportStatus(c, answers, orgID); status == local.ImportPending {
			n++
		}
	}
	return n
}

// maybeSendImports sends the pending imports when force is set (a Welcome), when the owner's
// choices changed, or when earlier ones are unanswered after importRetry. A node that may not
// hold the org key could not seal them, so it sends none and logs why once per session.
func (a *Agent) maybeSendImports(now time.Time, force bool) {
	if a.cfg.StateDir == "" {
		return
	}
	var mtime time.Time
	if info, err := os.Stat(filepath.Join(a.cfg.StateDir, local.DataFile)); err == nil {
		mtime = info.ModTime()
	} else {
		return // no local connections
	}
	a.mu.Lock()
	t := &a.imports
	if force {
		t.blocked = false
	}
	changed := !mtime.Equal(t.seen)
	t.seen = mtime
	due := !t.sentAt.IsZero() && now.Sub(t.sentAt) >= importRetry
	may := a.mayHoldKeyLocked() && a.cfg.Locks.OrgKey != locks.OrgKeyNever
	if !force && !changed && !due {
		a.mu.Unlock()
		return
	}
	logBlocked := !may && !t.blocked
	if !may {
		t.blocked = true
	}
	a.mu.Unlock()

	if !may {
		// Counted without opening a secret: nothing is sealed for a node that may not import.
		if n := a.countPendingImports(); logBlocked && n > 0 {
			a.log.Warn("chosen imports wait: this node may not hold the org key", "count", n)
		}
		return
	}
	pending, err := a.pendingImports()
	if err != nil {
		a.log.Warn("reading the chosen imports", "error", err)
		return
	}
	a.mu.Lock()
	if len(pending) == 0 {
		a.imports.sentAt = time.Time{}
	} else {
		a.imports.sentAt = now
	}
	a.mu.Unlock()
	for start := 0; start < len(pending); start += importBatch {
		end := min(start+importBatch, len(pending))
		a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_ImportConnections{
			ImportConnections: &agentv2.ImportConnections{Connections: pending[start:end]},
		}})
	}
	if len(pending) > 0 {
		a.log.Info("sent chosen local connections to import", "count", len(pending))
	}
}

// onImportResult records the control plane's answers in imports.json, only for connections this
// node still keeps. Answers kept for another organisation are dropped.
func (a *Agent) onImportResult(r *agentv2.ImportResult) {
	a.mu.Lock()
	orgID := a.state.OrgID
	a.mu.Unlock()
	if a.cfg.StateDir == "" || orgID == "" {
		return
	}
	store, err := local.Open(a.cfg.StateDir)
	if err != nil {
		a.log.Warn("recording import answers", "error", err)
		return
	}
	data, err := store.Load()
	if err != nil {
		a.log.Warn("recording import answers", "error", err)
		return
	}
	answers, err := local.LoadImports(a.cfg.StateDir)
	if err != nil {
		a.log.Warn("recording import answers: starting afresh", "error", err)
	}
	if answers.OrgID != orgID {
		answers = local.Imports{OrgID: orgID}
	}
	if answers.Done == nil {
		answers.Done = map[string]local.ImportOutcome{}
	}
	now := time.Now().UTC()
	changed := false
	for _, o := range r.GetOutcomes() {
		i := data.FindID(o.GetLocalId())
		if i < 0 {
			continue
		}
		name := data.Connections[i].Name
		answers.Done[o.GetLocalId()] = local.ImportOutcome{
			ConnectionID: o.GetConnectionId(), Name: o.GetName(), Problem: o.GetProblem(), At: now,
		}
		changed = true
		if o.GetConnectionId() != "" {
			a.log.Info("imported a local connection", "connection", name,
				"as", o.GetName(), "connection_id", o.GetConnectionId())
		} else {
			a.log.Warn("the organisation refused a local connection", "connection", name,
				"problem", o.GetProblem())
		}
	}
	if !changed {
		return
	}
	if err := local.SaveImports(a.cfg.StateDir, answers); err != nil {
		a.log.Warn("recording import answers", "error", err)
	}
}
