// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package secrets

import (
	"crypto/ecdh"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// A recovery kit (contracts/recovery-kit.md in the incentru repo) is a 32-byte seed the
// organisation's owner keeps on paper. The control plane holds only its public keys and asks a
// key-holding node for a copy of the org key wrapped to the kit's encryption key, under the agent
// id RecoveryIDPrefix + fingerprint. A node with no copy restores the org key from that copy and
// the kit.
//
// Wiping is best effort: Go may copy memory (big.Int, the garbage collector), so the kit and the
// seed stay in []byte, never string, and what this package owns is cleared after use.

// RecoveryIDPrefix starts the agent id of a recovery kit's copy of the org key.
const RecoveryIDPrefix = "recovery-"

const (
	kitAlphabet      = "0123456789ABCDEFGHJKMNPQRSTVWXYZ" // Crockford base32
	kitSymbols       = 56                                 // 35 bytes: the seed and a 3-byte checksum
	kitSeedLen       = 32
	kitChecksumLen   = 3
	encryptionInfo   = "incentru-recovery-kit:v1:encryption"
	signingInfo      = "incentru-recovery-kit:v1:signing"
	fingerprintChars = 32
)

// spkiP256Prefix is the DER of a P-256 SubjectPublicKeyInfo up to its 65-byte uncompressed point.
var spkiP256Prefix = []byte{
	0x30, 0x59, 0x30, 0x13, 0x06, 0x07, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x02, 0x01, 0x06, 0x08, 0x2a,
	0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07, 0x03, 0x42, 0x00,
}

// DecodeRecoveryKit reads the kit as a person types it (any case, spaces and dashes ignored, I
// and L read as 1, O as 0) and returns its seed. Errors never repeat the kit.
func DecodeRecoveryKit(text []byte) ([]byte, error) {
	symbols := make([]byte, 0, len(text))
	defer Wipe(symbols[:cap(symbols)])
	for _, c := range text {
		switch {
		case c == ' ' || c == '-' || c == '\r' || c == '\n' || c == '\t':
			continue
		case c >= 'a' && c <= 'z':
			c -= 'a' - 'A'
		}
		switch c {
		case 'I', 'L':
			c = '1'
		case 'O':
			c = '0'
		}
		symbols = append(symbols, c)
	}
	if len(symbols) != kitSymbols {
		return nil, fmt.Errorf("a recovery kit has %d characters (this has %d)", kitSymbols, len(symbols))
	}
	raw := make([]byte, kitSymbols*5/8)
	defer Wipe(raw)
	var acc uint64
	bits, n := 0, 0
	for i, c := range symbols {
		v := -1
		for j := range len(kitAlphabet) {
			if kitAlphabet[j] == c {
				v = j
			}
		}
		if v < 0 {
			return nil, fmt.Errorf("the kit has a character that is not in its alphabet (at position %d)", i+1)
		}
		acc = acc<<5 | uint64(v)
		bits += 5
		for bits >= 8 {
			bits -= 8
			raw[n] = byte(acc >> bits)
			n++
		}
	}
	acc = 0
	sum := sha256.Sum256(raw[:kitSeedLen])
	if subtle.ConstantTimeCompare(sum[:kitChecksumLen], raw[kitSeedLen:]) != 1 {
		return nil, errors.New("the kit's checksum does not match: check for a typo")
	}
	return append([]byte(nil), raw[:kitSeedLen]...), nil
}

// kitScalar derives a P-256 private scalar from the seed: HKDF-SHA256 (empty salt) to 48 bytes,
// then (OS2IP mod (n − 1)) + 1 (FIPS 186-5 A.2.1).
func kitScalar(seed []byte, info string) ([]byte, error) {
	okm, err := hkdf.Key(sha256.New, seed, nil, info, 48)
	if err != nil {
		return nil, err
	}
	defer Wipe(okm)
	nMinus1 := new(big.Int).Sub(elliptic.P256().Params().N, big.NewInt(1))
	k := new(big.Int).SetBytes(okm)
	k.Mod(k, nMinus1).Add(k, big.NewInt(1))
	out := k.FillBytes(make([]byte, 32))
	k.SetInt64(0)
	return out, nil
}

func kitKey(seed []byte, info string) (*ecdh.PrivateKey, error) {
	scalar, err := kitScalar(seed, info)
	if err != nil {
		return nil, err
	}
	defer Wipe(scalar)
	return ecdh.P256().NewPrivateKey(scalar)
}

func p256SPKI(public *ecdh.PublicKey) []byte {
	return append(append([]byte(nil), spkiP256Prefix...), public.Bytes()...)
}

// RecoveryKit is the keys a kit's seed derives. Only the encryption key is kept private: it opens
// the kit's copy of the org key.
type RecoveryKit struct {
	encryption     *ecdh.PrivateKey
	EncryptionSPKI []byte
	SigningSPKI    []byte
	Fingerprint    string
}

// DeriveRecoveryKit derives the kit's keys and fingerprint from its seed.
func DeriveRecoveryKit(seed []byte) (*RecoveryKit, error) {
	if len(seed) != kitSeedLen {
		return nil, errors.New("a recovery kit seed has 32 bytes")
	}
	encryption, err := kitKey(seed, encryptionInfo)
	if err != nil {
		return nil, err
	}
	signing, err := kitKey(seed, signingInfo)
	if err != nil {
		return nil, err
	}
	k := &RecoveryKit{
		encryption:     encryption,
		EncryptionSPKI: p256SPKI(encryption.PublicKey()),
		SigningSPKI:    p256SPKI(signing.PublicKey()),
	}
	sum := sha256.Sum256(append(append([]byte(nil), k.EncryptionSPKI...), k.SigningSPKI...))
	k.Fingerprint = hex.EncodeToString(sum[:])[:fingerprintChars]
	return k, nil
}

// ID is the agent id the kit's copy of the org key is wrapped under.
func (k *RecoveryKit) ID() string { return RecoveryIDPrefix + k.Fingerprint }

// OpenOrgKey unwraps the kit's copy of the org key.
func (k *RecoveryKit) OpenOrgKey(keyID string, wrapped []byte) (string, error) {
	return UnwrapOrgKey(k.encryption, k.ID(), keyID, wrapped)
}

// IsRecoveryID reports whether id is a well-formed recovery id: the prefix and 32 lowercase hex.
func IsRecoveryID(id string) bool {
	fp, ok := strings.CutPrefix(id, RecoveryIDPrefix)
	if !ok || len(fp) != fingerprintChars {
		return false
	}
	for _, c := range fp {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Wipe clears b (best effort; see the package note on recovery kits).
func Wipe(b []byte) { clear(b) }
