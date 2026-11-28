// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package admissiontest loads the setup key admission vectors in
// internal/roster/testdata/member-trust.json for tests.
package admissiontest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
)

// Vector is one admission case: Admission admits the node with EncryptionKey against Head at At,
// or, for a refusal, does not because of Reason.
type Vector struct {
	Name, Reason string
	// Pin is the fingerprint of the chain's first version, Head its last verified version.
	Pin  string
	Head *roster.Version
	At   time.Time
	// EncryptionKey is the node's encryption public key (SPKI DER).
	EncryptionKey []byte
	Admission     *agentv2.NodeAdmission
	// AdmissionJSON is the admission as the control plane sends it.
	AdmissionJSON json.RawMessage
}

type signed struct {
	Statement  string
	Signatures []struct{ Signer, Signature string }
}

type rawVector struct {
	Name, Reason        string
	Chain               []signed
	At                  time.Time
	EncryptionPublicKey string          `json:"encryption_public_key"`
	Admission           json.RawMessage `json:"admission"`
}

// Load returns the valid and the invalid admission vectors.
func Load(t testing.TB) (valid, invalid []Vector) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "roster", "testdata", "member-trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Org     string
		Valid   []rawVector `json:"valid_admissions"`
		Invalid []rawVector `json:"invalid_admissions"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	b64 := func(s string) []byte {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		return b
	}
	convert := func(c rawVector) Vector {
		chain := make([]roster.Signed, len(c.Chain))
		for i, s := range c.Chain {
			chain[i].Statement = b64(s.Statement)
			for _, sig := range s.Signatures {
				chain[i].Signatures = append(chain[i].Signatures, roster.Signature{Signer: sig.Signer, Signature: b64(sig.Signature)})
			}
		}
		sum := sha256.Sum256(chain[0].Statement)
		pin := hex.EncodeToString(sum[:16])
		got, err := roster.Walk(chain, pin, nil, v.Org)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		var a struct {
			SetupKey  signed `json:"setup_key"`
			Csr, Name string
			KeyProof  string `json:"key_proof"`
		}
		if err := json.Unmarshal(c.Admission, &a); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		m := &agentv2.NodeAdmission{
			SetupKey: &agentv2.SignedStatement{Statement: b64(a.SetupKey.Statement)},
			Csr:      b64(a.Csr), Name: a.Name, KeyProof: b64(a.KeyProof),
		}
		for _, sig := range a.SetupKey.Signatures {
			m.SetupKey.Signatures = append(m.SetupKey.Signatures, &agentv2.StatementSignature{Signer: sig.Signer, Signature: b64(sig.Signature)})
		}
		return Vector{
			Name: c.Name, Reason: c.Reason, Pin: pin, Head: got[len(got)-1], At: c.At,
			EncryptionKey: b64(c.EncryptionPublicKey), Admission: m, AdmissionJSON: c.Admission,
		}
	}
	for _, c := range v.Valid {
		valid = append(valid, convert(c))
	}
	for _, c := range v.Invalid {
		invalid = append(invalid, convert(c))
	}
	if len(valid) == 0 || len(invalid) == 0 {
		t.Fatal("no admission vectors")
	}
	return valid, invalid
}
