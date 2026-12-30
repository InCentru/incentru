// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/InCentru/incentru/internal/admission"
	"slices"
	"strings"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/secrets"
)

// The administrators' keys (contracts/member-trust.md). The node trusts the version its owner
// pinned (the setup key's admins field, or `incentru trust`), verifies each roster the
// control plane sends from there, and keeps the newest version as its head. An unpinned node
// trusts no roster and so no member device.

// ErrNotPinned means the node has no verified administrators' keys, so it trusts no member
// device.
var ErrNotPinned = errors.New("this node has no verified administrators' keys, so it trusts no member device")

// adminState is the node's trust state; guarded by Agent.adminsMu.
type adminState struct {
	file    roster.File
	last    []roster.Signed // the last AdminKeys received, kept for Trust
	problem string          // why the last AdminKeys was refused
	logged  bool            // the unpinned notice was logged
}

func (a *Agent) onAdminKeys(m *agentv2.AdminKeys) {
	chain := make([]roster.Signed, 0, len(m.GetVersions()))
	for _, v := range m.GetVersions() {
		s := roster.Signed{Statement: v.GetStatement()}
		for _, sig := range v.GetSignatures() {
			s.Signatures = append(s.Signatures, roster.Signature{Signer: sig.GetSigner(), Signature: sig.GetSignature()})
		}
		chain = append(chain, s)
	}
	a.adminsMu.Lock()
	a.admins.last = chain
	if a.admins.file.Pin == "" {
		if !a.admins.logged {
			a.admins.logged = true
			a.log.Info("this node is not pinned to the administrators' keys, so it trusts no member device; " +
				"its owner can pin it with `incentru trust <fingerprint>`, the fingerprint is in the console under Organisation → Security → Member approvals")
		}
		a.adminsMu.Unlock()
		a.sendAdminKeysStatus()
		return
	}
	if err := a.adoptLocked(a.admins.file.Pin, chain); err != nil {
		a.admins.problem = err.Error()
		if errors.Is(err, roster.ErrFork) {
			a.log.Error("refused the administrators' keys: they fork from the version this node verified", "error", err)
		} else {
			a.log.Warn("refused the administrators' keys", "error", err)
		}
	} else {
		a.admins.problem = ""
	}
	a.adminsMu.Unlock()
	a.sendAdminKeysStatus()
	a.retryRules()
	a.retryOversight()
}

// adoptLocked verifies chain from pin and, when it moves the head, saves the new state before
// adopting it, so a restart never goes back to an older chain. Called with adminsMu held.
func (a *Agent) adoptLocked(pin string, chain []roster.Signed) error {
	a.mu.Lock()
	org := a.state.OrgID
	a.mu.Unlock()
	head := a.admins.file.Head
	if pin != a.admins.file.Pin {
		// A new pin: Trust has checked the chain verifies from the old pin and head, and that the
		// new pin is a version of it, so walking from the new pin only drops versions before it.
		head = nil
	}
	got, err := roster.Walk(chain, pin, head, org)
	if err != nil {
		return err
	}
	next := got[len(got)-1]
	if pin == a.admins.file.Pin && head != nil && next.Digest == head.Digest {
		return nil
	}
	file := roster.File{Pin: pin, Head: next}
	if a.cfg.StateDir != "" {
		if err := roster.Save(a.cfg.StateDir, file); err != nil {
			a.log.Error("saving the administrators' keys", "error", err)
			return fmt.Errorf("saving the administrators' keys: %w", err)
		}
	}
	a.admins.file = file
	a.log.Info("administrators' keys verified", "version", next.Seq, "code", roster.Code(next.Fingerprint()))
	return nil
}

// Trust pins the node to the administrators' fingerprint fp, for its owner (the control
// socket). An unpinned node takes fp if the last roster the control plane sent verifies from it.
// A pinned node moves its pin only forward: fp must be a version the chain verifies from its
// current pin. It returns the administrators' code of the new head.
func (a *Agent) Trust(fp string) (string, error) {
	if !roster.ValidFingerprint(fp) {
		return "", errors.New("that is not an administrators' fingerprint: 32 hex characters")
	}
	a.adminsMu.Lock()
	defer func() {
		a.adminsMu.Unlock()
		a.sendAdminKeysStatus()
		a.retryRules()
		a.retryOversight()
	}()
	if a.admins.last == nil {
		return "", errors.New("InCentru Cloud hasn't sent the administrators' keys yet: try again once the node is connected")
	}
	if pin := a.admins.file.Pin; pin != "" && pin != fp {
		a.mu.Lock()
		org := a.state.OrgID
		a.mu.Unlock()
		got, err := roster.Walk(a.admins.last, pin, a.admins.file.Head, org)
		if err != nil {
			return "", fmt.Errorf("the administrators' keys don't verify from this node's pin: %w", err)
		}
		if !slices.ContainsFunc(got, func(v *roster.Version) bool { return v.Fingerprint() == fp }) {
			return "", errors.New("that version doesn't follow the one this node is pinned to: a pin only moves forward")
		}
	}
	if err := a.adoptLocked(fp, a.admins.last); err != nil {
		return "", err
	}
	a.admins.problem = ""
	return roster.Code(a.admins.file.Head.Fingerprint()), nil
}

// adminHead returns the verified head, or ErrNotPinned.
func (a *Agent) adminHead() (*roster.Version, error) {
	a.adminsMu.Lock()
	defer a.adminsMu.Unlock()
	if a.admins.file.Pin == "" || a.admins.file.Head == nil {
		return nil, ErrNotPinned
	}
	return a.admins.file.Head, nil
}

// VerifyDeviceApproval verifies an administrator's approval of a member's device against the
// current head and returns the device. Callers check Device.User is the person they encrypt for,
// and call it each time instead of caching the result, so a removed administrator's approvals
// stop counting at once.
func (a *Agent) VerifyDeviceApproval(statement []byte, signer string, signature []byte) (roster.Device, error) {
	head, err := a.adminHead()
	if err != nil {
		return roster.Device{}, err
	}
	return head.VerifyApproval(statement, signer, signature)
}

// AdminDevices returns the administrator devices of the head that belong to user: they count as
// approved for their own user without an approval.
func (a *Agent) AdminDevices(user string) ([]roster.Device, error) {
	head, err := a.adminHead()
	if err != nil {
		return nil, err
	}
	return head.RosterDevices(user), nil
}

// AdminKeysStatus is where the node stands with the administrators' keys.
func (a *Agent) AdminKeysStatus() *agentv2.AdminKeysStatus {
	a.adminsMu.Lock()
	defer a.adminsMu.Unlock()
	s := &agentv2.AdminKeysStatus{Pin: a.admins.file.Pin, Problem: a.admins.problem}
	if a.admins.file.Head != nil {
		s.Head = a.admins.file.Head.Fingerprint()
	}
	return s
}

func (a *Agent) sendAdminKeysStatus() {
	a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_AdminKeysStatus{AdminKeysStatus: a.AdminKeysStatus()}})
}

// mayShareWith reports whether this node may wrap the org key to id with encryptionKey. A
// pinned node wraps to a recovery kit only when its verified head lists that kit, with that
// kit's encryption key, and to another node only when m shows an administrator of that head
// admitted it (admission.Admitted). trusted reports that the answer rests on the control plane's word
// alone (the node is unpinned), and why then says so.
func (a *Agent) mayShareWith(id string, encryptionKey []byte, m *agentv2.NodeAdmission) (ok bool, why string, trusted bool) {
	a.adminsMu.Lock()
	defer a.adminsMu.Unlock()
	if a.admins.file.Pin == "" {
		return true, "this node has no administrators' keys pinned", true
	}
	head := a.admins.file.Head
	if head == nil {
		return false, "this node has not verified the administrators' keys yet", false
	}
	if !strings.HasPrefix(id, secrets.RecoveryIDPrefix) {
		if err := admission.Admitted(head, m, encryptionKey, time.Now()); err != nil {
			return false, err.Error(), false
		}
		return true, "", false
	}
	kit, ok := head.Kit()
	if !ok || kit.ID != id {
		return false, "the administrators' keys don't list this recovery kit", false
	}
	if !bytes.Equal(kit.EncryptionKey, encryptionKey) {
		return false, "the encryption key is not the one the administrators' keys list for this kit", false
	}
	return true, "", false
}

// viewDevice resolves the device a View seals for: the device an administrator's
// approval names, verified against the current head, or an administrator device of user in that
// head when there is no approval. It returns the device and who approved it. The encryption key
// always comes from the approval or the head, never from the control plane.
func (a *Agent) viewDevice(user, device string, approval *agentv2.SignedStatement) (roster.Device, string, error) {
	notPinned := func(err error) error {
		if errors.Is(err, ErrNotPinned) {
			return errors.New("this node has no administrators' keys pinned, so it shows the run's data to no device")
		}
		return err
	}
	if approval == nil {
		devices, err := a.AdminDevices(user)
		if err != nil {
			return roster.Device{}, "", notPinned(err)
		}
		for _, d := range devices {
			if d.ID == device {
				return d, "administrator device", nil
			}
		}
		return roster.Device{}, "", errors.New("the device has no approval and is not an administrator device of the user")
	}
	sigs := approval.GetSignatures()
	if len(sigs) != 1 {
		return roster.Device{}, "", fmt.Errorf("an approval must carry exactly one signature, not %d", len(sigs))
	}
	d, err := a.VerifyDeviceApproval(approval.GetStatement(), sigs[0].GetSigner(), sigs[0].GetSignature())
	if err != nil {
		if errors.Is(err, ErrNotPinned) {
			return roster.Device{}, "", notPinned(err)
		}
		return roster.Device{}, "", fmt.Errorf("the device's approval does not verify: %w", err)
	}
	if d.User != user || d.ID != device {
		return roster.Device{}, "", errors.New("the approval is for another user or device")
	}
	return d, sigs[0].GetSigner(), nil
}
