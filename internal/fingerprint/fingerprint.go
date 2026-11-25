// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package fingerprint computes keyed fingerprints of values under a key derived from the org
// key (incentru `contracts/fingerprints.md`, the Fingerprint task in agent.proto):
//
//	K = HKDF-SHA256(ikm = org key (32 bytes), salt = empty, info = "incentru-fingerprint:v1:" + purpose, L = 32)
//	fingerprint = HMAC-SHA256(K, u32be(len(scope)) || scope || value), lower-case hex
//
// The control plane keeps the fingerprints but never holds the org key, so it cannot test a
// guess against one.
package fingerprint

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	info = "incentru-fingerprint:v1:"
	// MaxValues is the most values one task may carry.
	MaxValues = 1000
	// MaxValueBytes is the largest value the agent fingerprints.
	MaxValueBytes = 64 << 10
)

// purposes are the purposes the agent computes fingerprints for.
var purposes = map[string]bool{
	"bulk-row":   true,
	"run-search": true,
}

// InputError is a refusal of the task's input (purpose, count or size), as opposed to a
// problem with the org key. Its message never quotes a value.
type InputError struct{ msg string }

func (e *InputError) Error() string { return e.msg }

func inputErr(format string, args ...any) error {
	return &InputError{msg: fmt.Sprintf(format, args...)}
}

// Key derives the fingerprint key for purpose from the org key's raw bytes.
func Key(orgKey []byte, purpose string) ([]byte, error) {
	return hkdf.Key(sha256.New, orgKey, nil, info+purpose, 32)
}

// Of returns the fingerprint of value in scope under key, in lower-case hex.
func Of(key []byte, scope string, value []byte) string {
	m := hmac.New(sha256.New, key)
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(scope)))
	m.Write(n[:])
	m.Write([]byte(scope))
	m.Write(value)
	return hex.EncodeToString(m.Sum(nil))
}

// OrgKeyBytes decodes org key material (32 bytes in unpadded base64url, as secrets.NewOrgKey
// makes it) to the raw bytes the fingerprint key is derived from.
func OrgKeyBytes(material string) ([]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(material, "="))
	if err != nil {
		return nil, errors.New("the org key is not base64url")
	}
	if len(b) != 32 {
		clear(b)
		return nil, fmt.Errorf("the org key is %d bytes, not 32", len(b))
	}
	return b, nil
}

// Hashes checks the input and returns the fingerprint of each value, in order, under the org
// key given as material. A refused input is an *InputError.
func Hashes(material, purpose, scope string, values [][]byte) ([]string, error) {
	if !purposes[purpose] {
		p := purpose
		if len(p) > 64 {
			p = p[:64]
		}
		return nil, inputErr("unknown fingerprint purpose %q", p)
	}
	if len(values) > MaxValues {
		return nil, inputErr("a fingerprint task takes at most %d values, not %d", MaxValues, len(values))
	}
	for i, v := range values {
		if len(v) > MaxValueBytes {
			return nil, inputErr("value %d is larger than 64 KiB", i)
		}
	}
	org, err := OrgKeyBytes(material)
	if err != nil {
		return nil, err
	}
	defer clear(org)
	key, err := Key(org, purpose)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, Of(key, scope, v))
	}
	return out, nil
}
