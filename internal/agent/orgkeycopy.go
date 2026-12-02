// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/InCentru/incentru/internal/admission"
	"math/big"
	"slices"

	"github.com/InCentru/incentru/internal/identity"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// Signed copies of the org key. The control plane knows every agent's and the
// recovery kit's encryption key, so it could wrap a key of its own choosing to any of them, and
// a node with no key would then seal run data under a key the control plane knows. So every node
// signs the copies it makes with its admission key (identity.State.AdmissionKey), and a node
// pinned to the administrators' keys takes a copy only when an agent an administrator admitted
// signed it (OrgKeySigner in agent.proto), or when it opens to the key this node already had.

// orgKeyCopyContext names what a copy's signature covers.
const orgKeyCopyContext = "incentru-orgkey-copy:v1"

// copyMessage is what a copy's signature covers: the context, then the org id, the recipient's
// agent id, its encryption key (SPKI DER), the key id and the SHA-256 of the wrapped copy, each
// preceded by its length as a 4-byte big-endian integer.
func copyMessage(org, recipient string, encryptionKey []byte, keyID string, wrapped []byte) []byte {
	sum := sha256.Sum256(wrapped)
	var msg bytes.Buffer
	msg.WriteString(orgKeyCopyContext)
	for _, field := range [][]byte{[]byte(org), []byte(recipient), encryptionKey, []byte(keyID), sum[:]} {
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(field)))
		msg.Write(size[:])
		msg.Write(field)
	}
	return msg.Bytes()
}

// signCopy signs a copy for recipient with state's admission key: ECDSA P-256 / SHA-256 over
// copyMessage, raw r‖s.
func signCopy(state identity.State, recipient string, encryptionKey []byte, keyID string, wrapped []byte) ([]byte, error) {
	key, err := state.AdmissionSigner()
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(copyMessage(state.OrgID, recipient, encryptionKey, keyID, wrapped))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return nil, err
	}
	return append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...), nil
}

// verifyCopySignature checks signature over msg with the ECDSA P-256 key of csr, a signing
// request that must be signed by its own key.
func verifyCopySignature(csr, msg, signature []byte) error {
	req, err := x509.ParseCertificateRequest(csr)
	if err != nil {
		return fmt.Errorf("its signing request cannot be read: %w", err)
	}
	if err := req.CheckSignature(); err != nil {
		return fmt.Errorf("its signing request is not signed by its own key: %w", err)
	}
	pub, ok := req.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return errors.New("its signing request's key is not ECDSA P-256")
	}
	if len(signature) != 64 {
		return errors.New("its signature over the copy is missing or malformed")
	}
	digest := sha256.Sum256(msg)
	r, s := new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])
	if !ecdsa.Verify(pub, digest[:], r, s) {
		return errors.New("its signature over the copy doesn't verify")
	}
	return nil
}

// genuineCopy reports whether this node may take m, a copy of the org key for recipient whose
// encryption key is encryptionKey, which opened to material. An unpinned node takes any copy:
// trusted then reports that only the control plane vouches for it, and why says so. A pinned
// node takes a copy of a key it created, restored or took before (State.KnowsOrgKey), and any
// other copy only when its signer verifies against the current head (admission.Verify) and signed
// this copy, for this org, recipient, encryption key and key id.
func (a *Agent) genuineCopy(m *agentv2.OrgKey, recipient string, encryptionKey []byte, material string) (ok bool, why string, trusted bool) {
	a.mu.Lock()
	org, state := a.state.OrgID, a.state
	a.mu.Unlock()
	a.adminsMu.Lock()
	pin, head := a.admins.file.Pin, a.admins.file.Head
	a.adminsMu.Unlock()
	if pin == "" {
		return true, "this node has no administrators' keys pinned", true
	}
	if head == nil {
		return false, "this node has not verified the administrators' keys yet", false
	}
	if state.KnowsOrgKey(secrets.KeyID(material)) {
		return true, "", false
	}
	signer := m.GetSigner()
	if signer == nil {
		return false, "the copy is unsigned, and it is not a key this node had", false
	}
	name := "the agent that made it"
	if signer.GetAgentId() != "" {
		name = "the agent that made it (" + signer.GetAgentId() + ")"
	}
	if _, err := admission.Verify(head, signer.GetAdmission(), signer.GetEncryptionPublicKey()); err != nil {
		return false, name + ": " + err.Error(), false
	}
	msg := copyMessage(org, recipient, encryptionKey, m.GetKeyId(), m.GetWrapped())
	if err := verifyCopySignature(signer.GetAdmission().GetCsr(), msg, signer.GetSignature()); err != nil {
		return false, name + ": " + err.Error(), false
	}
	return true, "", false
}

// rememberOrgKey saves keyID among the org keys this node created, restored or verified, as the
// most recent one.
func (a *Agent) rememberOrgKey(keyID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if keyID == "" || a.state.KnowsOrgKey(keyID) || a.state.RetiredOrgKey(keyID) {
		return
	}
	next := a.state
	if next.OrgKeyID != "" {
		next.OrgKeyIDs = append(slices.Clone(next.OrgKeyIDs), next.OrgKeyID)
	}
	next.OrgKeyID = keyID
	if err := a.cfg.Store.Save(next); err != nil {
		a.log.Warn("saving the org key's id", "error", err)
		return
	}
	a.state = next
}
