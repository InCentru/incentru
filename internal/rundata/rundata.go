// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package rundata seals run data under the org key in the `incentru-run-data:v1` format (see
// SealedData in agent.proto) and expands the `{"$sealed": id}` markers that stand for it.
package rundata

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

const (
	format  = "incentru-run-data:v1"
	saltLen = 32
	// Marker is the only member of a JSON object that stands for a sealed blob.
	Marker = "$sealed"
)

// ErrOpen is returned for a blob that is malformed, made under another key, or fails to decrypt.
// Its message never contains run data.
var ErrOpen = errors.New("the run's data could not be decrypted")

// Key is the org key as run data uses it.
type Key struct {
	id       string
	material []byte
}

// NewKey returns the Key for org key material.
func NewKey(material string) (*Key, error) {
	if strings.TrimSpace(material) == "" {
		return nil, errors.New("empty key material")
	}
	return &Key{id: secrets.KeyID(material), material: []byte(material)}, nil
}

// ID is the org key's id, as `incentru-env:v1` names it.
func (k *Key) ID() string { return k.id }

func (k *Key) aead(salt []byte) (cipher.AEAD, error) { return k.aeadInfo(salt, format) }

func (k *Key) aeadInfo(salt []byte, info string) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, k.material, salt, info, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (k *Key) aad() []byte { return []byte(format + ":" + k.id) }

// Seal encrypts plaintext under k with a fresh salt.
func Seal(k *Key, plaintext []byte) (*agentv2.SealedData, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return sealWithSalt(k, salt, plaintext)
}

func sealWithSalt(k *Key, salt, plaintext []byte) (*agentv2.SealedData, error) {
	aead, err := k.aead(salt)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	return &agentv2.SealedData{
		KeyId:      k.id,
		Salt:       salt,
		Ciphertext: aead.Seal(nil, nonce, plaintext, k.aad()),
	}, nil
}

// Open decrypts a blob sealed under k. A blob under another key is refused.
func Open(k *Key, d *agentv2.SealedData) ([]byte, error) {
	if k == nil || d == nil || d.GetKeyId() != k.id || len(d.GetSalt()) != saltLen {
		return nil, ErrOpen
	}
	aead, err := k.aead(d.GetSalt())
	if err != nil {
		return nil, ErrOpen
	}
	nonce := make([]byte, aead.NonceSize())
	out, err := aead.Open(nil, nonce, d.GetCiphertext(), k.aad())
	if err != nil {
		return nil, ErrOpen
	}
	return out, nil
}

// SealAs encrypts plaintext under k with a fresh salt, using context as both the HKDF info and
// the GCM additional data instead of the run-data format's own, so the blob opens only under the
// same context (see Chat in agent.proto for the context sealed chats use).
func SealAs(k *Key, context string, plaintext []byte) (*agentv2.SealedData, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return sealAsWithSalt(k, context, salt, plaintext)
}

func sealAsWithSalt(k *Key, context string, salt, plaintext []byte) (*agentv2.SealedData, error) {
	if k == nil {
		return nil, ErrOpen
	}
	aead, err := k.aeadInfo(salt, context)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	return &agentv2.SealedData{
		KeyId:      k.id,
		Salt:       salt,
		Ciphertext: aead.Seal(nil, nonce, plaintext, []byte(context)),
	}, nil
}

// OpenAs decrypts a blob SealAs made under k and context. A blob under another key or another
// context is refused with ErrOpen.
func OpenAs(k *Key, context string, d *agentv2.SealedData) ([]byte, error) {
	if k == nil || d == nil || d.GetKeyId() != k.id || len(d.GetSalt()) != saltLen {
		return nil, ErrOpen
	}
	aead, err := k.aeadInfo(d.GetSalt(), context)
	if err != nil {
		return nil, ErrOpen
	}
	nonce := make([]byte, aead.NonceSize())
	out, err := aead.Open(nil, nonce, d.GetCiphertext(), []byte(context))
	if err != nil {
		return nil, ErrOpen
	}
	return out, nil
}

// NewID returns a fresh marker id: 16 random bytes in lowercase hex.
func NewID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return hex.EncodeToString(b)
}

// MarkerOf returns the marker for id.
func MarkerOf(id string) map[string]any { return map[string]any{Marker: id} }

// markerID reports the id when v is a marker.
func markerID(v any) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return "", false
	}
	id, ok := m[Marker].(string)
	return id, ok
}

// Expand returns v with each marker whose id is a key of blobs replaced by that blob's value.
// Markers with other ids stay. Inserted values are not searched again.
func Expand(v any, blobs map[string]any) any {
	if len(blobs) == 0 {
		return v
	}
	if id, ok := markerID(v); ok {
		if b, found := blobs[id]; found {
			return b
		}
		return v
	}
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = Expand(e, blobs)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = Expand(e, blobs)
		}
		return out
	}
	return v
}
