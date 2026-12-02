// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"github.com/InCentru/incentru/internal/admission"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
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

// dropOrgKeyLocked forgets the org keys once the policy no longer lets this node hold them. a.mu
// must be held.
func (a *Agent) dropOrgKeyLocked() {
	a.pendingRecovery = nil
	a.rotation = nil
	if a.keys == nil {
		return
	}
	a.keys = nil
	a.log.Warn("dropped the org key: this node may no longer hold it")
}

// orgKeys is the org keys this node holds, or nil while it holds none.
func (a *Agent) orgKeys() *keyring {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.keys
}

// secretKeys opens and writes secret references.
type secretKeys interface {
	Get(ref string) (name, value string, err error)
	Put(name, value string) (string, error)
}

// keyFor is what a task's secrets open with: the local key for a RunLocal task, the org keys for
// a stream task. A reference sealed under one never opens under the other. It is nil while the
// node holds no current org key.
func (a *Agent) keyFor(local bool) secretKeys {
	if local {
		if a.cfg.Local == nil {
			return nil
		}
		return a.cfg.Local
	}
	ring := a.orgKeys()
	if ring.cur() == nil {
		return nil
	}
	return ring
}

// setOrgKey makes material the current org key. The previous current key, if another, is kept as
// an earlier one.
func (a *Agent) setOrgKey(material string) error {
	k, err := newOrgKey(material)
	if err != nil {
		return err
	}
	a.mu.Lock()
	if a.state.RetiredOrgKey(k.id()) {
		a.mu.Unlock()
		return errRetiredOrgKey
	}
	a.keys = a.keys.withCurrent(k)
	if a.rotation != nil && a.rotation.material == material {
		a.rotation = nil
	}
	a.mu.Unlock()
	return nil
}

// addEarlierOrgKey keeps material as an earlier org key, unless the node already holds it.
func (a *Agent) addEarlierOrgKey(material string) error {
	k, err := newOrgKey(material)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.RetiredOrgKey(k.id()) {
		return errRetiredOrgKey
	}
	a.keys = a.keys.withEarlier(k)
	return nil
}

// errRetiredOrgKey refuses a key the organisation retired, when its copy was checked before a
// concurrent RetireOrgKey saved the id.
var errRetiredOrgKey = errors.New("the org key was retired")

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
	// A copy opens only to the key its id names (UnwrapOrgKey checks), so the id is enough.
	if state.RetiredOrgKey(m.GetKeyId()) {
		a.cfg.Recorder.Record(locks.Refusal{Lock: locks.OrgKey, What: "a copy of a retired org key (" + m.GetKeyId() + ")"})
		return
	}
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
	what := "the org key"
	if m.GetEarlier() {
		what = "an earlier org key"
		err = a.addEarlierOrgKey(material)
	} else {
		err = a.setOrgKey(material)
	}
	if err != nil {
		a.log.Error("cannot use "+what, "error", err)
		return
	}
	a.mu.Lock()
	if m.GetEarlier() {
		delete(a.pendingRecovery, m.GetKeyId())
	} else {
		a.pendingRecovery = nil
	}
	a.mu.Unlock()
	if trusted {
		a.log.Warn("holding a copy of "+what+" only the control plane vouches for", "key_id", m.GetKeyId(), "reason", why)
		return
	}
	a.rememberOrgKey(secrets.KeyID(material))
	a.log.Info("holding "+what, "key_id", m.GetKeyId())
}

// onCreateOrgKey makes the org key if the agent holds no current one, and answers with its own
// copy.
func (a *Agent) onCreateOrgKey() {
	if a.refuseOrgKey(locks.OrgKeyNever, "creating the org key") || a.deniedOrgKey("creating the org key") {
		return
	}
	a.mu.Lock()
	ring, state := a.keys, a.state
	a.mu.Unlock()
	var material string
	if k := ring.cur(); k != nil {
		material = k.material
	} else {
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

// onShareOrgKey wraps an org key (the current one, or the earlier one ShareOrgKey.key_id names) to
// another agent of the org, unless the operator turned sharing off. It sends nothing when it holds
// no such key. A node the policy keeps from the key holds none, so it shares nothing. A node
// pinned to the administrators' keys wraps to a recovery kit only when its head lists that kit,
// and to another node only when an administrator of its head admitted that node, and records
// any other recipient as a refusal. An unpinned node, where only the control plane vouches for
// the recipient, shares and warns.
func (a *Agent) onShareOrgKey(m *agentv2.ShareOrgKey) {
	id := m.GetAgentId()
	if a.refuseOrgKey(locks.OrgKeyHold, "sharing the org key with agent "+id) {
		return
	}
	ring := a.orgKeys()
	k := ring.cur()
	if keyID := m.GetKeyId(); keyID != "" {
		k = ring.find(keyID)
	}
	if k == nil || id == "" {
		a.log.Debug("not sharing an org key this node does not hold", "agent_id", id, "key_id", m.GetKeyId())
		return
	}
	material := k.material
	ok, why, trusted := a.mayShareWith(id, m.GetEncryptionPublicKey(), m.GetAdmission())
	if !ok {
		a.cfg.Recorder.Record(locks.Refusal{Lock: locks.OrgKey, What: "sharing the org key with " + id + ": " + why})
		return
	}
	if !a.sendWrapped(id, m.GetEncryptionPublicKey(), material) {
		return
	}
	if !trusted {
		a.log.Info("shared the org key", "agent_id", id, "key_id", k.id())
		return
	}
	a.log.Warn("shared the org key with a recipient only the control plane vouches for", "agent_id", id, "key_id", k.id(), "reason", why)
}

// onRotateOrgKey makes a new org key to replace the current one, m.key_id, and sends the control
// plane this node's copy of it. The node keeps sealing under the current key: the new key becomes
// current only when the control plane sends it back as OrgKey, so this node never seals under a
// key the control plane holds no copy of. If that copy never comes, the new key is simply unused.
// A request naming another key than the current one, as a resent one does after the rotation,
// changes nothing. A request repeated before the new key comes back sends the same new key again.
func (a *Agent) onRotateOrgKey(m *agentv2.RotateOrgKey) {
	if a.refuseOrgKey(locks.OrgKeyNever, "rotating the org key") || a.deniedOrgKey("rotating the org key") {
		return
	}
	a.mu.Lock()
	cur, state := a.keys.cur(), a.state
	if cur == nil || cur.id() != m.GetKeyId() {
		a.mu.Unlock()
		a.log.Debug("not rotating the org key: it is not this node's current key", "key_id", m.GetKeyId())
		return
	}
	if a.rotation == nil || a.rotation.from != cur.id() {
		a.rotation = &pendingRotation{from: cur.id(), material: secrets.NewOrgKey()}
	}
	material := a.rotation.material
	a.mu.Unlock()
	spki, err := state.EncryptionPublicKey()
	if err != nil {
		a.log.Error("cannot wrap the org key", "error", err)
		return
	}
	keyID := secrets.KeyID(material)
	a.rememberOrgKey(keyID)
	if a.sendWrapped(state.AgentID, spki, material) {
		a.log.Info("made a new org key; it becomes current once the control plane sends it back",
			"key_id", keyID, "replaces", cur.id())
	}
}

// pendingRotation is a key RotateOrgKey made to replace the current key from.
type pendingRotation struct {
	from     string
	material string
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
