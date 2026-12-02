// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"regexp"
	"slices"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/internal/history"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

// The refusals OrgKeyRetired reports (see RetireOrgKey in agent.proto).
const (
	retireInvalid  = "invalid"
	retireCurrent  = "current"
	retireRotating = "rotating"
	retireNotSaved = "not saved"
)

var orgKeyIDRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

// onRetireOrgKey forgets the earlier org key m.key_id: it first moves the node's run history
// under that key to the current key, then drops the key and any recovery kit copy of it, and
// saves the id among the retired keys, whose copies the node refuses from then on. It answers
// OrgKeyRetired. Retiring never loosens what the owner locked, so no lock is checked: a node
// under org_key: never holds no key and acknowledges at once.
func (a *Agent) onRetireOrgKey(m *agentv2.RetireOrgKey) {
	a.retireMu.Lock()
	defer a.retireMu.Unlock()
	id := m.GetKeyId()
	answer := func(refused string) {
		a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_OrgKeyRetired{
			OrgKeyRetired: &agentv2.OrgKeyRetired{KeyId: id, Refused: refused},
		}})
	}
	if !orgKeyIDRE.MatchString(id) {
		answer(retireInvalid)
		return
	}
	a.mu.Lock()
	if why := a.retireRefusalLocked(id); why != "" {
		a.mu.Unlock()
		a.log.Warn("did not retire an org key", "key_id", id, "reason", why)
		answer(why)
		return
	}
	ring := a.keys
	a.mu.Unlock()

	if old := ring.find(id); old != nil {
		if err := a.moveHistory(old, ring.cur()); err != nil {
			// Kept, so nothing the history holds is lost; the control plane asks again.
			a.log.Warn("did not retire an org key: cannot move the run history to the current key", "key_id", id, "error", err)
			answer(retireNotSaved)
			return
		}
	}

	a.mu.Lock()
	// A copy or a rotation may have arrived while the history moved.
	if why := a.retireRefusalLocked(id); why != "" {
		a.mu.Unlock()
		a.log.Warn("did not retire an org key", "key_id", id, "reason", why)
		answer(why)
		return
	}
	held := a.keys.find(id) != nil
	if a.keys = a.keys.without(id); a.keys.empty() {
		a.keys = nil
	}
	delete(a.pendingRecovery, id)
	next := a.state
	if !next.RetiredOrgKey(id) {
		next.RetiredOrgKeyIDs = append(slices.Clone(next.RetiredOrgKeyIDs), id)
	}
	next.OrgKeyIDs = slices.DeleteFunc(slices.Clone(next.OrgKeyIDs), func(k string) bool { return k == id })
	if next.OrgKeyID == id {
		next.OrgKeyID = ""
	}
	err := a.cfg.Store.Save(next)
	if err == nil {
		a.state = next
	}
	a.mu.Unlock()
	if err != nil {
		a.log.Warn("forgot an earlier org key but cannot save that it is retired", "key_id", id, "error", err)
		answer(retireNotSaved)
		return
	}
	if held {
		a.log.Info("retired an earlier org key", "key_id", id)
	}
	answer("")
}

// retireRefusalLocked is why the node keeps key id, or "" when it may forget it. a.mu must be held.
func (a *Agent) retireRefusalLocked(id string) string {
	if cur := a.keys.cur(); cur != nil && cur.id() == id {
		return retireCurrent
	}
	if a.rotation != nil && secrets.KeyID(a.rotation.material) == id {
		return retireRotating
	}
	return ""
}

// moveHistory seals each blob of the run history that names old again under cur, in the format
// it was sealed in. Without a current key, or for a blob that does not open, the blob stays as
// it is and can no longer be opened once old is forgotten; the count is logged. No value is
// logged. Its error is one reading or writing the history.
func (a *Agent) moveHistory(old, cur *orgKey) error {
	if !a.cfg.History.Enabled() {
		return nil
	}
	var moved, left int
	err := a.cfg.History.Rewrite(func(r *history.Record) (bool, error) {
		changed := false
		move := func(raw []byte, poll bool) []byte {
			var d agentv2.SealedData
			if proto.Unmarshal(raw, &d) != nil || d.GetKeyId() != old.id() {
				return raw
			}
			if cur == nil {
				left++
				return raw
			}
			var plain []byte
			var err error
			var next *agentv2.SealedData
			if poll {
				if plain, err = rundata.OpenAs(old.run, pollEventContext(old.id()), &d); err == nil {
					next, err = rundata.SealAs(cur.run, pollEventContext(cur.id()), plain)
				}
			} else if plain, err = rundata.Open(old.run, &d); err == nil {
				next, err = rundata.Seal(cur.run, plain)
			}
			if err != nil {
				left++
				return raw
			}
			b, err := proto.Marshal(next)
			if err != nil {
				left++
				return raw
			}
			moved++
			changed = true
			return b
		}
		// A Poll's events are sealed one by one as Poll events; anything else is run data.
		poll := r.Kind == "poll" && r.Outcome == "succeeded"
		for id, raw := range r.Sealed {
			r.Sealed[id] = move(raw, poll)
		}
		if len(r.MessageSealed) > 0 {
			r.MessageSealed = move(r.MessageSealed, false)
		}
		return changed, nil
	})
	if err != nil {
		return err
	}
	if moved > 0 {
		a.log.Info("moved the run history to the current org key", "key_id", cur.id(), "blobs", moved)
	}
	if left > 0 {
		a.log.Warn("run history sealed under a retired org key can no longer be opened; it ages out as usual",
			"key_id", old.id(), "blobs", left)
	}
	return nil
}
