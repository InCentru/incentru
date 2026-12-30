// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package secrets holds the agent's secret formats: `incentru-env:v1` references under the org key,
// `incentru-seal:v1` values sealed to an agent's encryption key, and the org key's wrapped copies.
// Both formats are stable, so references and seals written earlier stay readable.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	envPrefix  = "incentru-env"
	envVersion = "v1"
	nonceLen   = 12
)

var (
	infoKey   = []byte("incentru/envelope/aes-key/v1")
	infoKeyID = []byte("incentru/envelope/key-id/v1")
)

// ErrSecret is returned for a reference or blob that is malformed or fails to decrypt. Its message
// never contains secret material.
var ErrSecret = errors.New("secret could not be decrypted")

// hkdf1 is HKDF-SHA256 with a zero salt and a single expand block, as `incentru-env:v1` defines it.
func hkdf1(ikm, info []byte, length int) []byte {
	extract := hmac.New(sha256.New, make([]byte, 32))
	extract.Write(ikm)
	prk := extract.Sum(nil)
	expand := hmac.New(sha256.New, prk)
	expand.Write(info)
	expand.Write([]byte{1})
	return expand.Sum(nil)[:length]
}

// KeyID is the `incentru-env:v1` key id of key material: a non-reversible tag.
func KeyID(material string) string {
	return hex.EncodeToString(hkdf1([]byte(material), infoKeyID, 16))
}

// NewOrgKey returns fresh org key material: 32 random bytes in unpadded base64url.
func NewOrgKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Envelope encrypts and decrypts `incentru-env:v1` references under one key.
type Envelope struct {
	aead  cipher.AEAD
	keyID string
}

// NewEnvelope returns an Envelope for key material.
func NewEnvelope(material string) (*Envelope, error) {
	if strings.TrimSpace(material) == "" {
		return nil, errors.New("empty key material")
	}
	aead, err := gcm(hkdf1([]byte(material), infoKey, 32))
	if err != nil {
		return nil, err
	}
	return &Envelope{aead: aead, keyID: KeyID(material)}, nil
}

// KeyID names the Envelope's key.
func (e *Envelope) KeyID() string { return e.keyID }

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// The JSON body of a reference. Its field names are part of the format.
type envBody struct {
	CT   string `json:"ct"`
	K    string `json:"k"`
	KID  string `json:"kid"`
	VN   string `json:"vn"`
	WDEK string `json:"wdek"`
	WN   string `json:"wn"`
}

func random(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

// Put encrypts value under a fresh data key bound to name, and returns the reference.
func (e *Envelope) Put(name, value string) (string, error) {
	if name == "" {
		return "", errors.New("a secret needs a name")
	}
	aad := []byte(name)
	dek := random(32)
	valueAEAD, err := gcm(dek)
	if err != nil {
		return "", err
	}
	vn, wn := random(nonceLen), random(nonceLen)
	body := envBody{
		CT:   base64.URLEncoding.EncodeToString(valueAEAD.Seal(nil, vn, []byte(value), aad)),
		K:    name,
		KID:  e.keyID,
		VN:   base64.URLEncoding.EncodeToString(vn),
		WDEK: base64.URLEncoding.EncodeToString(e.aead.Seal(nil, wn, dek, aad)),
		WN:   base64.URLEncoding.EncodeToString(wn),
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	return envPrefix + ":" + envVersion + ":" + base64.URLEncoding.EncodeToString(raw), nil
}

// parseRef reads the body of an incentru-env:v1 reference without decrypting it.
func parseRef(ref string) (envBody, error) {
	var body envBody
	parts := strings.SplitN(ref, ":", 3)
	if len(parts) != 3 || parts[0] != envPrefix {
		return body, fmt.Errorf("%w: not an %s reference", ErrSecret, envPrefix)
	}
	if parts[1] != envVersion {
		return body, fmt.Errorf("%w: unsupported version %q", ErrSecret, parts[1])
	}
	raw, err := b64(parts[2])
	if err != nil {
		return body, fmt.Errorf("%w: undecodable reference", ErrSecret)
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.K == "" || body.KID == "" {
		return body, fmt.Errorf("%w: malformed reference", ErrSecret)
	}
	return body, nil
}

// RefKeyID returns the id of the key an incentru-env:v1 reference is encrypted under, without
// decrypting it.
func RefKeyID(ref string) (string, error) {
	body, err := parseRef(ref)
	if err != nil {
		return "", err
	}
	return body.KID, nil
}

// Get decrypts a reference and returns the name it is bound to and its value.
func (e *Envelope) Get(ref string) (name, value string, err error) {
	body, err := parseRef(ref)
	if err != nil {
		return "", "", err
	}
	if body.KID != e.keyID {
		return "", "", fmt.Errorf("%w: encrypted under key %s, not the org key", ErrSecret, body.KID)
	}
	fields := make([][]byte, 4)
	for i, f := range []string{body.WN, body.WDEK, body.VN, body.CT} {
		if fields[i], err = b64(f); err != nil {
			return "", "", fmt.Errorf("%w: malformed reference", ErrSecret)
		}
	}
	aad := []byte(body.K)
	if len(fields[0]) != nonceLen || len(fields[2]) != nonceLen {
		return "", "", fmt.Errorf("%w: malformed reference", ErrSecret)
	}
	dek, err := e.aead.Open(nil, fields[0], fields[1], aad)
	if err != nil {
		return "", "", ErrSecret
	}
	valueAEAD, err := gcm(dek)
	if err != nil {
		return "", "", ErrSecret
	}
	plain, err := valueAEAD.Open(nil, fields[2], fields[3], aad)
	if err != nil {
		return "", "", ErrSecret
	}
	return body.K, string(plain), nil
}

// b64 decodes base64url with or without padding.
func b64(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// WorkflowsTokenName is the name the MCP server's API token (local.Workflows) is bound to.
const WorkflowsTokenName = "settings/workflows/token"

// LocalModelKeyName is the name the local model's API key (local.LocalModel) is bound to.
const LocalModelKeyName = "settings/local-model/key"

// ConnectionSecretName is the name a connection secret is bound to: a reference to it
// opens only into that connection's field.
func ConnectionSecretName(connectionID, field string) string {
	return "connection/" + connectionID + "/" + field
}

// Derive returns a 32-byte HKDF-SHA256 key for a distinct purpose.
func Derive(material, info string) []byte {
	return hkdf1([]byte(material), []byte(info), 32)
}
