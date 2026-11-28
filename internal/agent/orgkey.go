// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"github.com/InCentru/incentru/internal/admission"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

// localTag marks a node on someone's own machine, such as a laptop. It never holds the org key.
const localTag = admission.LocalTag

// mayHoldKeyLocked reports whether this node may hold the org key now: the control plane's latest
// Welcome said so (deny by default: false before any Welcome) and the node is not tagged local.
// The owner's org_key lock is checked on its own (refuseOrgKey). a.mu must be held.
func (a *Agent) mayHoldKeyLocked() bool {
	return a.mayHoldOrgKey && !a.taggedLocalLocked()
}

// taggedLocalLocked reports whether the node's tags, from the latest Welcome or as saved, include
// local. a.mu must be held.
func (a *Agent) taggedLocalLocked() bool {
	return slices.Contains(a.tags, localTag) || slices.Contains(a.state.Tags, localTag)
}

// deniedOrgKey reports, and logs, when the policy does not let this node hold the org key, so it
// does not take what (something the control plane sent). The control plane enforces the same
// policy; this is the node's own check.
func (a *Agent) deniedOrgKey(what string) bool {
	a.mu.Lock()
	ok := a.mayHoldKeyLocked()
	a.mu.Unlock()
	if !ok {
		a.log.Warn("refused "+what+": this node may not hold the org key",
			"reason", "the control plane did not grant it, or the node is tagged local")
	}
	return !ok
}

// dropOrgKeyLocked forgets the org key once the policy no longer lets this node hold it. a.mu must
// be held.
func (a *Agent) dropOrgKeyLocked() {
	a.pendingRecovery = nil
	if a.envelope == nil && a.orgKeyMaterial == "" {
		return
	}
	a.envelope, a.orgKeyMaterial, a.runKey = nil, "", nil
	a.log.Warn("dropped the org key: this node may no longer hold it")
}

// orgKey is the envelope for the org key, or nil while the agent holds none.
func (a *Agent) orgKey() *secrets.Envelope {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.envelope
}

// runDataKey is the org key as run data uses it, or nil while the agent holds none.
func (a *Agent) runDataKey() *rundata.Key {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runKey
}

// keyFor is the envelope a task's secrets open with: the local key for a RunLocal task, the org
// key for a stream task. A reference sealed under one never opens under the other.
func (a *Agent) keyFor(local bool) *secrets.Envelope {
	if local {
		return a.cfg.Local
	}
	return a.orgKey()
}

func (a *Agent) setOrgKey(material string) error {
	env, err := secrets.NewEnvelope(material)
	if err != nil {
		return err
	}
	runKey, err := rundata.NewKey(material)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.envelope, a.orgKeyMaterial, a.runKey = env, material, runKey
	a.mu.Unlock()
	return nil
}

// refuseOrgKey records and reports true when the owner's org_key lock forbids what (an
// operation the control plane asked for) at strictness at or above level.
func (a *Agent) refuseOrgKey(level, what string) bool {
	if !a.cfg.Locks.OrgKeyAtLeast(level) {
		return false
	}
	a.cfg.Recorder.Record(locks.Refusal{Lock: locks.OrgKey, What: what})
	return true
}

// onOrgKey opens this agent's copy of the org key, or keeps the recovery kit's copy for
// RestoreOrgKey.
func (a *Agent) onOrgKey(m *agentv2.OrgKey) {
	if a.refuseOrgKey(locks.OrgKeyNever, "a copy of the org key") || a.deniedOrgKey("a copy of the org key") {
		return
	}
	a.mu.Lock()
	state := a.state
	a.mu.Unlock()
	if strings.HasPrefix(m.GetAgentId(), secrets.RecoveryIDPrefix) {
		a.onRecoveryCopy(m)
		return
	}
	if m.GetAgentId() != state.AgentID {
		a.log.Warn("ignored an org key copy made for another agent")
		return
	}
	private, err := state.EncryptionPrivateKey()
	if err != nil {
		a.log.Error("cannot open the org key", "error", err)
		return
	}
	material, err := secrets.UnwrapOrgKey(private, state.AgentID, m.GetKeyId(), m.GetWrapped())
	if err != nil {
		a.log.Warn("cannot open the org key copy", "error", err)
		return
	}
	spki, err := state.EncryptionPublicKey()
	if err != nil {
		a.log.Error("cannot check the org key copy", "error", err)
		return
	}
	ok, why, trusted := a.genuineCopy(m, state.AgentID, spki, material)
	if !ok {
		a.cfg.Recorder.Record(locks.Refusal{Lock: locks.OrgKey, What: "a copy of the org key (" + m.GetKeyId() + "): " + why})
		return
	}
	if err := a.setOrgKey(material); err != nil {
		a.log.Error("cannot use the org key", "error", err)
		return
	}
	a.mu.Lock()
	a.pendingRecovery = nil
	a.mu.Unlock()
	if trusted {
		a.log.Warn("holding a copy of the org key only the control plane vouches for", "key_id", m.GetKeyId(), "reason", why)
		return
	}
	a.rememberOrgKey(secrets.KeyID(material))
	a.log.Info("holding the org key", "key_id", m.GetKeyId())
}

// onCreateOrgKey makes the org key if the agent holds none, and answers with its own copy.
func (a *Agent) onCreateOrgKey() {
	if a.refuseOrgKey(locks.OrgKeyNever, "creating the org key") || a.deniedOrgKey("creating the org key") {
		return
	}
	a.mu.Lock()
	material, state := a.orgKeyMaterial, a.state
	a.mu.Unlock()
	if material == "" {
		material = secrets.NewOrgKey()
		if err := a.setOrgKey(material); err != nil {
			a.log.Error("cannot create the org key", "error", err)
			return
		}
		a.rememberOrgKey(secrets.KeyID(material))
		a.log.Info("created the org key", "key_id", secrets.KeyID(material))
	}
	spki, err := state.EncryptionPublicKey()
	if err != nil {
		a.log.Error("cannot wrap the org key", "error", err)
		return
	}
	a.sendWrapped(state.AgentID, spki, material)
}

// onShareOrgKey wraps the org key to another agent of the org, unless the operator turned
// sharing off. A node the policy keeps from the key holds none, so it shares nothing. A node
// pinned to the administrators' keys wraps to a recovery kit only when its head lists that kit,
// and to another node only when an administrator of its head admitted that node, and records
// any other recipient as a refusal. An unpinned node, where only the control plane vouches for
// the recipient, shares and warns.
func (a *Agent) onShareOrgKey(m *agentv2.ShareOrgKey) {
	id := m.GetAgentId()
	if a.refuseOrgKey(locks.OrgKeyHold, "sharing the org key with agent "+id) {
		return
	}
	a.mu.Lock()
	material := a.orgKeyMaterial
	a.mu.Unlock()
	if material == "" || id == "" {
		return
	}
	ok, why, trusted := a.mayShareWith(id, m.GetEncryptionPublicKey(), m.GetAdmission())
	if !ok {
		a.cfg.Recorder.Record(locks.Refusal{Lock: locks.OrgKey, What: "sharing the org key with " + id + ": " + why})
		return
	}
	if !a.sendWrapped(id, m.GetEncryptionPublicKey(), material) {
		return
	}
	if !trusted {
		a.log.Info("shared the org key", "agent_id", id)
		return
	}
	a.log.Warn("shared the org key with a recipient only the control plane vouches for", "agent_id", id, "reason", why)
}

// sendWrapped wraps the org key to agentID, signs the copy (signCopy) and sends it. It reports
// whether the stream took it.
func (a *Agent) sendWrapped(agentID string, spki []byte, material string) bool {
	keyID, wrapped, err := secrets.WrapOrgKey(spki, agentID, material)
	if err != nil {
		a.log.Warn("cannot wrap the org key", "agent_id", agentID, "error", err)
		return false
	}
	a.mu.Lock()
	state := a.state
	a.mu.Unlock()
	signature, err := signCopy(state, agentID, spki, keyID, wrapped)
	if err != nil {
		a.log.Warn("sending an unsigned copy of the org key: a node pinned to the administrators' keys won't take it",
			"agent_id", agentID, "error", err)
	}
	return a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_OrgKeyWrapped{
		OrgKeyWrapped: &agentv2.OrgKeyWrapped{AgentId: agentID, KeyId: keyID, Wrapped: wrapped, Signature: signature},
	}})
}
