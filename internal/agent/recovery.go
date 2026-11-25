// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// Restoring the org key from a recovery kit (contracts/recovery-kit.md in the incentru repo).
// When no key-holding node is connected, the control plane sends a node that declares
// org-key-recovery and holds no copy the kit's copy of the org key, under the agent id
// recovery-<fingerprint>. The node keeps it until its owner types the kit (`incentru
// recover`, through the local control socket), then opens it, holds the key and sends the control
// plane its own copy, as a node that just created the key would.
//
// The kit never goes to disk, logs or the control plane. The control plane knows the kit's public
// key, so it could wrap a key of its own choosing to it. A node pinned to the administrators'
// keys therefore restores only a copy an admitted node signed (genuineCopy); an unpinned node
// cannot tell, which is the limit for any copy of the org key the control plane hands it.

// onRecoveryCopy keeps the kit's copy of the org key for RestoreOrgKey. The policy checks already
// passed (onOrgKey).
func (a *Agent) onRecoveryCopy(m *agentv2.OrgKey) {
	if !secrets.IsRecoveryID(m.GetAgentId()) {
		a.log.Warn("ignored a recovery copy of the org key with a malformed id")
		return
	}
	a.mu.Lock()
	material, state := a.orgKeyMaterial, a.state
	a.mu.Unlock()
	if material != "" {
		// The control plane sends the kit's copy only to a node it thinks has none: this node's
		// own copy was lost (say, the stream dropped after a restore), so send it again.
		spki, err := state.EncryptionPublicKey()
		if err != nil {
			a.log.Error("cannot wrap the org key", "error", err)
			return
		}
		a.sendWrapped(state.AgentID, spki, material)
		a.log.Info("sent this node's copy of the org key again: the control plane had none")
		return
	}
	a.mu.Lock()
	a.pendingRecovery = proto.Clone(m).(*agentv2.OrgKey)
	a.mu.Unlock()
	a.log.Info("received the recovery copy of the org key; restore it with `incentru recover`",
		"recovery_id", m.GetAgentId(), "key_id", m.GetKeyId())
}

// RestoreOrgKey opens the pending recovery copy with kit (as the owner typed it), holds the org key
// and sends the control plane this node's own copy. It returns the key id. The caller wipes kit.
func (a *Agent) RestoreOrgKey(kit []byte) (string, error) {
	if a.refuseOrgKey(locks.OrgKeyNever, "restoring the org key from a recovery kit") {
		return "", errors.New("this node's owner locked the org key out (org_key: never)")
	}
	if a.deniedOrgKey("restoring the org key from a recovery kit") {
		return "", errors.New("this node may not hold the org key (the organisation does not grant it, or the node is tagged local)")
	}
	a.mu.Lock()
	held, connected, pending, state := a.orgKeyMaterial != "", a.out != nil, a.pendingRecovery, a.state
	a.mu.Unlock()
	switch {
	case held:
		return "", errors.New("this node already holds the org key")
	case !connected:
		return "", errors.New("not connected to the control plane; try again once it is")
	case pending == nil:
		return "", errors.New("no recovery copy received (a node that holds the key may be online)")
	}

	seed, err := secrets.DecodeRecoveryKit(kit)
	if err != nil {
		return "", err
	}
	defer secrets.Wipe(seed)
	rk, err := secrets.DeriveRecoveryKit(seed)
	if err != nil {
		return "", err
	}
	if rk.ID() != pending.GetAgentId() {
		return "", errors.New("this is not your organisation's current kit")
	}
	material, err := rk.OpenOrgKey(pending.GetKeyId(), pending.GetWrapped())
	if err != nil {
		return "", errors.New("the recovery copy does not open with this kit")
	}
	genuine, why, trusted := a.genuineCopy(pending, rk.ID(), rk.EncryptionSPKI, material)
	if !genuine {
		a.cfg.Recorder.Record(locks.Refusal{Lock: locks.OrgKey, What: "restoring the org key (" + pending.GetKeyId() + ") from a recovery kit: " + why})
		return "", errors.New("the recovery copy is not your organisation's key as far as this node can tell: " + why)
	}
	spki, err := state.EncryptionPublicKey()
	if err != nil {
		return "", err
	}
	if err := a.setOrgKey(material); err != nil {
		return "", err
	}
	if !a.sendWrapped(state.AgentID, spki, material) {
		a.mu.Lock()
		a.envelope, a.orgKeyMaterial, a.runKey = nil, "", nil
		a.mu.Unlock()
		return "", errors.New("the control plane did not take this node's copy; try again")
	}
	a.mu.Lock()
	if a.pendingRecovery == pending {
		a.pendingRecovery = nil
	}
	a.mu.Unlock()
	keyID := secrets.KeyID(material)
	if !trusted {
		a.rememberOrgKey(keyID)
	}
	a.log.Info("restored the org key from the recovery kit", "key_id", keyID, "recovery_id", rk.ID())
	return keyID, nil
}
