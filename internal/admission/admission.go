// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package admission checks that an administrator admitted a node: the node enrolled with a setup
// key that an administrator device of the verified administrators' keys signed, and its
// enrolment proof binds its encryption key to that setup key.
package admission

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/setupkey"
)

// LocalTag marks a node on someone's own machine, such as a laptop. It never holds the org key.
const LocalTag = "local"

// Admitted checks that an administrator of head admitted the node whose encryption key is
// encryptionKey, and that its setup key has not expired at now (see
// Verify). Callers pass the current head each time, so a removed administrator's setup
// keys stop admitting nodes at once.
func Admitted(head *roster.Version, m *agentv2.NodeAdmission, encryptionKey []byte, now time.Time) error {
	k, err := Verify(head, m, encryptionKey)
	if err != nil {
		return err
	}
	if !k.Expires.IsZero() && !now.Before(k.Expires) {
		return errors.New("its setup key has expired: an administrator can make a new one")
	}
	return nil
}

// Verify checks m whatever the time: its setup key statement is signed by an
// administrator device of head, for head's org, tags no node local and locks none from the org
// key, and the node's enrolment proof verifies with the statement's public key over
// encryptionKey. A node checks the signer of a copy of the org key this way: it was admitted when
// it enrolled, before its setup key expired.
func Verify(head *roster.Version, m *agentv2.NodeAdmission, encryptionKey []byte) (roster.SetupKey, error) {
	if m.GetSetupKey() == nil {
		return roster.SetupKey{}, errors.New("no administrator admitted it: its setup key was not made and signed in the console")
	}
	sigs := m.GetSetupKey().GetSignatures()
	if len(sigs) != 1 {
		return roster.SetupKey{}, fmt.Errorf("its setup key must carry exactly one signature, not %d", len(sigs))
	}
	k, err := head.VerifySetupKey(m.GetSetupKey().GetStatement(), sigs[0].GetSigner(), sigs[0].GetSignature())
	if err != nil {
		return roster.SetupKey{}, fmt.Errorf("its setup key does not verify: %w", err)
	}
	if slices.Contains(k.Tags, LocalTag) {
		return roster.SetupKey{}, errors.New("its setup key tags it local, and a local node never holds the org key")
	}
	l, err := locks.Parse(k.Locks)
	if err != nil {
		return roster.SetupKey{}, fmt.Errorf("its setup key's locks: %w", err)
	}
	if l.OrgKeyAtLeast(locks.OrgKeyNever) {
		return roster.SetupKey{}, errors.New("its setup key locks it from the org key")
	}
	if !setupkey.VerifyProof(k.PublicKey, k.ID, m.GetCsr(), encryptionKey, m.GetName(), m.GetKeyProof()) {
		return roster.SetupKey{}, errors.New("its enrolment proof doesn't verify with its setup key for this encryption key")
	}
	return k, nil
}
