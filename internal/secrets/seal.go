// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package secrets

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const (
	sealPrefix  = "incentru-seal"
	sealVersion = "v1"
	// SealInfo is the HKDF info and associated data of a value sealed in the console.
	SealInfo = "incentru-seal:v1"
	// RunSearchSealInfo is the HKDF info and associated data of a run-search term sealed in the
	// console to one node (contracts/fingerprints.md). It differs from SealInfo, so a term never
	// opens as a connection secret, nor a secret as a term.
	RunSearchSealInfo = "incentru-seal:v1:run-search"
	// ViewFilterSealInfo is the HKDF info of a View query's filter text, sealed in the browser to
	// one node. It differs from the others, so a filter never opens as anything else.
	ViewFilterSealInfo = "incentru-seal:v1:view-filter"
	// RunInputsSealInfo, BulkRowsSealInfo, WebhookSealInfo and DirectoryEditSealInfo are the
	// HKDF infos of run inputs sealed to one intake node (contracts/run-inputs.md): a JSON object
	// of input values from the browser, a JSON array of bulk rows from the browser, a webhook body
	// sealed by the control plane as it arrives, and a JSON object of one directory edit's inputs
	// from the browser.
	RunInputsSealInfo     = "incentru-seal:v1:run-inputs"
	BulkRowsSealInfo      = "incentru-seal:v1:bulk-rows"
	WebhookSealInfo       = "incentru-seal:v1:webhook"
	DirectoryEditSealInfo = "incentru-seal:v1:directory-edit"
	// ChatMessageSealInfo is the HKDF info of a message typed into a sealed assistant chat,
	// sealed in the browser to the chat's node (contracts/assistant-chat.md).
	ChatMessageSealInfo = "incentru-seal:v1:chat-message"
)

// OrgKeyInfo is the HKDF info and associated data of an org key copy for agentID.
func OrgKeyInfo(agentID, keyID string) string {
	return "incentru-orgkey:v1:" + agentID + ":" + keyID
}

// ViewInfo is the HKDF info and associated data of a blob of run data sealed for a member's
// device to show: it binds the ciphertext to that device and to the blob's id.
func ViewInfo(deviceID, blobID string) string {
	return "incentru-view:v1:" + deviceID + ":" + blobID
}

// SessionValuesInfo is the HKDF info and associated data of the values of an AI session, sealed for
// the device of somebody who opened them.
func SessionValuesInfo(deviceID, sessionID string) string {
	return "incentru-session-values:v1:" + deviceID + ":" + sessionID
}

// ViewQueryInfo is the HKDF info and associated data of a View query's page sealed for a
// member's device: it binds the page to that device and to the browser's nonce.
func ViewQueryInfo(deviceID, nonce string) string {
	return "incentru-view-query:v1:" + deviceID + ":" + nonce
}

// sealKey derives the AES key from an ECDH shared secret: HKDF-SHA256 with a 32-byte zero salt.
func sealKey(shared []byte, info string) ([]byte, error) {
	return hkdf.Key(sha256.New, shared, make([]byte, 32), info, 32)
}

// Seal encrypts secret to a P-256 public key (SubjectPublicKeyInfo DER) with an ephemeral key, in
// the `incentru-seal:v1` wire format, using info as HKDF info and associated data.
func Seal(recipientSPKI []byte, secret, info string) (string, error) {
	recipient, err := ecdhPublic(recipientSPKI)
	if err != nil {
		return "", fmt.Errorf("recipient key: %w", err)
	}
	if recipient.Curve() != ecdh.P256() {
		return "", errors.New("recipient key: not P-256")
	}
	eph, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	shared, err := eph.ECDH(recipient)
	if err != nil {
		return "", err
	}
	key, err := sealKey(shared, info)
	if err != nil {
		return "", err
	}
	aead, err := gcm(key)
	if err != nil {
		return "", err
	}
	ephSPKI, err := x509.MarshalPKIXPublicKey(eph.PublicKey())
	if err != nil {
		return "", err
	}
	nonce := random(nonceLen)
	ct := aead.Seal(nil, nonce, []byte(secret), []byte(info))
	enc := base64.URLEncoding.EncodeToString
	return strings.Join([]string{sealPrefix, sealVersion, enc(ephSPKI), enc(nonce), enc(ct)}, ":"), nil
}

// Unseal decrypts an `incentru-seal:v1` blob with the recipient's private key.
func Unseal(private *ecdh.PrivateKey, blob, info string) (string, error) {
	parts := strings.Split(blob, ":")
	if len(parts) != 5 || parts[0] != sealPrefix {
		return "", fmt.Errorf("%w: not an %s value", ErrSecret, sealPrefix)
	}
	if parts[1] != sealVersion {
		return "", fmt.Errorf("%w: unsupported version %q", ErrSecret, parts[1])
	}
	var raw [3][]byte
	for i := range raw {
		var err error
		if raw[i], err = b64(parts[2+i]); err != nil {
			return "", fmt.Errorf("%w: undecodable value", ErrSecret)
		}
	}
	if len(raw[1]) != nonceLen {
		return "", fmt.Errorf("%w: malformed value", ErrSecret)
	}
	eph, err := ecdhPublic(raw[0])
	if err != nil {
		return "", fmt.Errorf("%w: malformed value", ErrSecret)
	}
	if eph.Curve() != private.Curve() {
		return "", fmt.Errorf("%w: malformed value", ErrSecret)
	}
	shared, err := private.ECDH(eph)
	if err != nil {
		return "", ErrSecret
	}
	key, err := sealKey(shared, info)
	if err != nil {
		return "", ErrSecret
	}
	aead, err := gcm(key)
	if err != nil {
		return "", ErrSecret
	}
	plain, err := aead.Open(nil, raw[1], raw[2], []byte(info))
	if err != nil {
		return "", ErrSecret
	}
	return string(plain), nil
}

// ecdhPublic parses a SubjectPublicKeyInfo holding an EC key, which the standard library reads as
// an ECDSA key, into its ECDH form.
func ecdhPublic(spki []byte) (*ecdh.PublicKey, error) {
	parsed, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return nil, err
	}
	switch k := parsed.(type) {
	case *ecdh.PublicKey:
		return k, nil
	case *ecdsa.PublicKey:
		return k.ECDH()
	}
	return nil, errors.New("not an EC key")
}

// WrapOrgKey wraps org key material to an agent's encryption key (SubjectPublicKeyInfo DER).
func WrapOrgKey(recipientSPKI []byte, agentID, material string) (keyID string, wrapped []byte, err error) {
	keyID = KeyID(material)
	blob, err := Seal(recipientSPKI, material, OrgKeyInfo(agentID, keyID))
	if err != nil {
		return "", nil, err
	}
	return keyID, []byte(blob), nil
}

// UnwrapOrgKey opens this agent's copy of the org key and checks that it is the key keyID names.
func UnwrapOrgKey(private *ecdh.PrivateKey, agentID, keyID string, wrapped []byte) (string, error) {
	material, err := Unseal(private, string(wrapped), OrgKeyInfo(agentID, keyID))
	if err != nil {
		return "", err
	}
	if KeyID(material) != keyID {
		return "", fmt.Errorf("%w: the copy holds a different key", ErrSecret)
	}
	return material, nil
}
