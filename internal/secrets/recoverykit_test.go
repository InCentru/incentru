// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package secrets

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type kitVector struct {
	SeedHex             string `json:"seed_hex"`
	KitText             string `json:"kit_text"`
	EncryptionScalarHex string `json:"encryption_scalar_hex"`
	EncryptionSPKIB64   string `json:"encryption_spki_b64"`
	SigningScalarHex    string `json:"signing_scalar_hex"`
	SigningSPKIB64      string `json:"signing_spki_b64"`
	Fingerprint         string `json:"fingerprint"`
	RecoveryID          string `json:"recovery_id"`
}

func kitVectors(t *testing.T) []kitVector {
	t.Helper()
	raw, err := os.ReadFile("testdata/recovery-kit.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Vectors []kitVector }
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Vectors) == 0 {
		t.Fatal("no vectors")
	}
	return f.Vectors
}

func TestRecoveryKitVectors(t *testing.T) {
	for _, v := range kitVectors(t) {
		seed, err := DecodeRecoveryKit([]byte(v.KitText))
		if err != nil {
			t.Fatal(err)
		}
		if hex.EncodeToString(seed) != v.SeedHex {
			t.Fatalf("seed %x, want %s", seed, v.SeedHex)
		}
		for info, want := range map[string]string{encryptionInfo: v.EncryptionScalarHex, signingInfo: v.SigningScalarHex} {
			s, err := kitScalar(seed, info)
			if err != nil || hex.EncodeToString(s) != want {
				t.Fatalf("%s scalar %x (%v), want %s", info, s, err, want)
			}
		}
		k, err := DeriveRecoveryKit(seed)
		if err != nil {
			t.Fatal(err)
		}
		if base64.StdEncoding.EncodeToString(k.EncryptionSPKI) != v.EncryptionSPKIB64 ||
			base64.StdEncoding.EncodeToString(k.SigningSPKI) != v.SigningSPKIB64 {
			t.Fatal("SPKIs differ from the vector")
		}
		if k.Fingerprint != v.Fingerprint || k.ID() != v.RecoveryID || !IsRecoveryID(k.ID()) {
			t.Fatalf("fingerprint %s id %s, want %s %s", k.Fingerprint, k.ID(), v.Fingerprint, v.RecoveryID)
		}

		// As a person might type it.
		typed := strings.NewReplacer("-", " ", "0", "o", "1", "l").Replace(strings.ToLower(v.KitText))
		if again, err := DecodeRecoveryKit([]byte(typed + "\n")); err != nil || !bytes.Equal(again, seed) {
			t.Fatalf("typed kit %q: %x %v", typed, again, err)
		}
		if again, err := DecodeRecoveryKit([]byte(strings.ReplaceAll(v.KitText, "1", "I"))); err != nil || !bytes.Equal(again, seed) {
			t.Fatalf("I for 1: %v", err)
		}

		material := NewOrgKey()
		keyID, wrapped, err := WrapOrgKey(k.EncryptionSPKI, k.ID(), material)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := k.OpenOrgKey(keyID, wrapped); err != nil || got != material {
			t.Fatalf("round trip: %v", err)
		}
	}
}

func TestRecoveryKitRefusals(t *testing.T) {
	kit := kitVectors(t)[0].KitText
	typo := []byte(kit)
	if typo[0] == '0' {
		typo[0] = '1'
	} else {
		typo[0] = '0'
	}
	for name, c := range map[string]struct{ text, want string }{
		"typo":     {string(typo), "checksum does not match"},
		"short":    {kit[:len(kit)-1], "this has 55"},
		"alphabet": {"U" + kit[1:], "not in its alphabet (at position 1)"},
	} {
		_, err := DecodeRecoveryKit([]byte(c.text))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: %v, want %q", name, err, c.want)
		}
		if strings.Contains(err.Error(), kit[5:9]) {
			t.Fatalf("%s: the error repeats the kit: %v", name, err)
		}
	}
	if IsRecoveryID("recovery-ABC") || IsRecoveryID("agt_1") {
		t.Fatal("accepted a malformed recovery id")
	}
}
