// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"slices"
	"strings"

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

// onRecoveryCopy keeps a kit's copy of an org key for RestoreOrgKey. The policy checks already
// passed (onOrgKey).
func (a *Agent) onRecoveryCopy(m *agentv2.OrgKey) {
	if !secrets.IsRecoveryID(m.GetAgentId()) {
		a.log.Warn("ignored a recovery copy of the org key with a malformed id")
		return
	}
	a.mu.Lock()
	held, state := a.keys.find(m.GetKeyId()), a.state
	a.mu.Unlock()
	if held != nil {
		// The control plane sends the kit's copy only to a node it thinks has none: this node's
		// own copy was lost (say, the stream dropped after a restore), so send it again.
		spki, err := state.EncryptionPublicKey()
		if err != nil {
			a.log.Error("cannot wrap the org key", "error", err)
			return
		}
		a.sendWrapped(state.AgentID, spki, held.material)
		a.log.Info("sent this node's copy of the org key again: the control plane had none", "key_id", held.id())
		return
	}
	a.mu.Lock()
	if a.pendingRecovery == nil {
		a.pendingRecovery = map[string]*agentv2.OrgKey{}
	}
	if !m.GetEarlier() {
		// Only the latest copy of the current key stays pending as current.
		for id, p := range a.pendingRecovery {
			if !p.GetEarlier() {
				delete(a.pendingRecovery, id)
			}
		}
	}
	a.pendingRecovery[m.GetKeyId()] = proto.Clone(m).(*agentv2.OrgKey)
	a.mu.Unlock()
	a.log.Info("received the recovery copy of the org key; restore it with `incentru recover`",
		"recovery_id", m.GetAgentId(), "key_id", m.GetKeyId(), "earlier", m.GetEarlier())
}

// restoredKey is one key RestoreOrgKey opened from the kit.
type restoredKey struct {
	copy    *agentv2.OrgKey
	key     *orgKey
	trusted bool // only the control plane vouches for it
}

// RestoreOrgKey opens the pending recovery copies with kit (as the owner typed it), holds their
// keys (the current one and any earlier ones) and sends the control plane this node's own copy of
// each. It returns the current key's id, or the first earlier key's when the kit restored only
// earlier keys. The caller wipes kit.
func (a *Agent) RestoreOrgKey(kit []byte) (string, error) {
	if a.refuseOrgKey(locks.OrgKeyNever, "restoring the org key from a recovery kit") {
		return "", errors.New("this node's owner locked the org key out (org_key: never)")
	}
	if a.deniedOrgKey("restoring the org key from a recovery kit") {
		return "", errors.New("this node may not hold the org key (the organisation does not grant it, or the node is tagged local)")
	}
	a.mu.Lock()
	held, connected, state := a.keys.cur() != nil, a.out != nil, a.state
	pending := make([]*agentv2.OrgKey, 0, len(a.pendingRecovery))
	for _, p := range a.pendingRecovery {
		if !state.RetiredOrgKey(p.GetKeyId()) {
			pending = append(pending, p)
		}
	}
	a.mu.Unlock()
	switch {
	case held && len(pending) == 0:
		return "", errors.New("this node already holds the org key")
	case !connected:
		return "", errors.New("not connected to the control plane; try again once it is")
	case len(pending) == 0:
		return "", errors.New("no recovery copy received (a node that holds the key may be online)")
	}
	// The current key first, then earlier keys in a fixed order.
	slices.SortFunc(pending, func(x, y *agentv2.OrgKey) int {
		if x.GetEarlier() != y.GetEarlier() {
			if !x.GetEarlier() {
				return -1
			}
			return 1
		}
		return strings.Compare(x.GetKeyId(), y.GetKeyId())
	})

	seed, err := secrets.DecodeRecoveryKit(kit)
	if err != nil {
		return "", err
	}
	defer secrets.Wipe(seed)
	rk, err := secrets.DeriveRecoveryKit(seed)
	if err != nil {
		return "", err
	}
	for _, p := range pending {
		if rk.ID() != p.GetAgentId() {
			return "", errors.New("this is not your organisation's current kit")
		}
	}
	var restored []restoredKey
	var skipped string
	for _, p := range pending {
		k, trusted, err := a.openRecoveryCopy(rk, p)
		if err != nil {
			if !p.GetEarlier() {
				return "", err
			}
			// An earlier key that does not restore leaves what names it unopened, nothing more.
			a.log.Warn("did not restore an earlier org key from the recovery kit", "key_id", p.GetKeyId(), "error", err)
			if skipped == "" {
				skipped = err.Error()
			}
			continue
		}
		restored = append(restored, restoredKey{copy: p, key: k, trusted: trusted})
	}
	if len(restored) == 0 {
		return "", errors.New(skipped)
	}
	spki, err := state.EncryptionPublicKey()
	if err != nil {
		return "", err
	}

	a.mu.Lock()
	prev := a.keys
	next := prev
	for _, r := range restored {
		if a.state.RetiredOrgKey(r.key.id()) {
			continue // retired while the kit was being opened
		}
		if r.copy.GetEarlier() {
			next = next.withEarlier(r.key)
		} else {
			next = next.withCurrent(r.key)
		}
	}
	a.keys = next
	a.mu.Unlock()
	for i, r := range restored {
		if a.sendWrapped(state.AgentID, spki, r.key.material) {
			continue
		}
		if i == 0 {
			a.mu.Lock()
			if a.keys == next {
				a.keys = prev
			}
			a.mu.Unlock()
			return "", errors.New("the control plane did not take this node's copy; try again")
		}
		a.log.Warn("the control plane did not take this node's copy of an earlier org key", "key_id", r.key.id())
	}
	a.mu.Lock()
	for _, r := range restored {
		if a.pendingRecovery[r.copy.GetKeyId()] == r.copy {
			delete(a.pendingRecovery, r.copy.GetKeyId())
		}
	}
	a.mu.Unlock()
	// Remember earlier keys first, so the current one is the most recent.
	for i := len(restored) - 1; i >= 0; i-- {
		if !restored[i].trusted {
			a.rememberOrgKey(restored[i].key.id())
		}
	}
	for _, r := range restored {
		a.log.Info("restored an org key from the recovery kit", "key_id", r.key.id(), "earlier", r.copy.GetEarlier(), "recovery_id", rk.ID())
	}
	return restored[0].key.id(), nil
}

// openRecoveryCopy opens one of the kit's copies and checks that it is genuine (genuineCopy). A
// copy that is not is recorded as a refusal.
func (a *Agent) openRecoveryCopy(rk *secrets.RecoveryKit, p *agentv2.OrgKey) (*orgKey, bool, error) {
	material, err := rk.OpenOrgKey(p.GetKeyId(), p.GetWrapped())
	if err != nil {
		return nil, false, errors.New("the recovery copy does not open with this kit")
	}
	genuine, why, trusted := a.genuineCopy(p, rk.ID(), rk.EncryptionSPKI, material)
	if !genuine {
		a.cfg.Recorder.Record(locks.Refusal{Lock: locks.OrgKey, What: "restoring the org key (" + p.GetKeyId() + ") from a recovery kit: " + why})
		return nil, false, errors.New("the recovery copy is not your organisation's key as far as this node can tell: " + why)
	}
	k, err := newOrgKey(material)
	if err != nil {
		return nil, false, err
	}
	return k, trusted, nil
}
