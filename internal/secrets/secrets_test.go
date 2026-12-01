// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package secrets

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

type fixtures struct {
	Material     string `json:"material"`
	KeyID        string `json:"key_id"`
	Ref          string `json:"ref"`
	RefName      string `json:"ref_name"`
	RefValue     string `json:"ref_value"`
	RecipientKey string `json:"recipient_pkcs8_b64"`
	Sealed       string `json:"sealed"`
	SealedValue  string `json:"sealed_value"`
}

func load(t *testing.T) fixtures {
	t.Helper()
	raw, err := os.ReadFile("testdata/fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixtures
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func ecdhKey(t *testing.T, pkcs8 []byte) *ecdh.PrivateKey {
	t.Helper()
	parsed, err := x509.ParsePKCS8PrivateKey(pkcs8)
	if err != nil {
		t.Fatal(err)
	}
	k, err := parsed.(*ecdsa.PrivateKey).ECDH()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// The formats are stable, so references and seals written earlier stay readable.
func TestReadsStoredFormats(t *testing.T) {
	f := load(t)
	if got := KeyID(f.Material); got != f.KeyID {
		t.Fatalf("key id %s, want %s", got, f.KeyID)
	}
	env, err := NewEnvelope(f.Material)
	if err != nil {
		t.Fatal(err)
	}
	name, value, err := env.Get(f.Ref)
	if err != nil || name != f.RefName || value != f.RefValue {
		t.Fatalf("Get = %q, %q, %v", name, value, err)
	}
	der, _ := base64.StdEncoding.DecodeString(f.RecipientKey)
	plain, err := Unseal(ecdhKey(t, der), f.Sealed, SealInfo)
	if err != nil || plain != f.SealedValue {
		t.Fatalf("Unseal = %q, %v", plain, err)
	}
}

func TestEnvelopeRoundTripAndBinding(t *testing.T) {
	env, _ := NewEnvelope(NewOrgKey())
	ref, err := env.Put("connection/7/token", "abc")
	if err != nil {
		t.Fatal(err)
	}
	if name, value, err := env.Get(ref); err != nil || name != "connection/7/token" || value != "abc" {
		t.Fatalf("Get = %q, %q, %v", name, value, err)
	}
	other, _ := NewEnvelope(NewOrgKey())
	if _, _, err := other.Get(ref); !errors.Is(err, ErrSecret) {
		t.Fatalf("another key read the reference: %v", err)
	}
}

func TestRefKeyID(t *testing.T) {
	m := NewOrgKey()
	env, _ := NewEnvelope(m)
	ref, err := env.Put("db.password", "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if id, err := RefKeyID(ref); err != nil || id != KeyID(m) {
		t.Fatalf("RefKeyID = %q, %v; want %q", id, err, KeyID(m))
	}
	for _, bad := range []string{"", "incentru-env:v1:!!", "incentru-env:v9:e30", "other:v1:e30"} {
		if _, err := RefKeyID(bad); !errors.Is(err, ErrSecret) {
			t.Errorf("RefKeyID(%q) = %v, want ErrSecret", bad, err)
		}
	}
}

func TestOrgKeyCopyOpensOnlyForItsAgent(t *testing.T) {
	private, _ := ecdh.P256().GenerateKey(rand.Reader)
	spki, _ := x509.MarshalPKIXPublicKey(private.PublicKey())
	material := NewOrgKey()
	keyID, wrapped, err := WrapOrgKey(spki, "agt_new", material)
	if err != nil {
		t.Fatal(err)
	}
	got, err := UnwrapOrgKey(private, "agt_new", keyID, wrapped)
	if err != nil || got != material {
		t.Fatalf("UnwrapOrgKey = %v", err)
	}
	// A copy relabelled for another agent, or another key id, does not open.
	if _, err := UnwrapOrgKey(private, "agt_other", keyID, wrapped); !errors.Is(err, ErrSecret) {
		t.Fatalf("a copy opened under another agent id: %v", err)
	}
	if _, err := UnwrapOrgKey(private, "agt_new", KeyID(NewOrgKey()), wrapped); !errors.Is(err, ErrSecret) {
		t.Fatalf("a copy opened under another key id: %v", err)
	}
	// A browser seal is not an org key copy, whatever it holds.
	blob, _ := Seal(spki, material, SealInfo)
	if _, err := UnwrapOrgKey(private, "agt_new", keyID, []byte(blob)); !errors.Is(err, ErrSecret) {
		t.Fatalf("a console seal opened as an org key copy: %v", err)
	}
}

func TestViewInfo(t *testing.T) {
	if got := ViewInfo("device-abc", "b1"); got != "incentru-view:v1:device-abc:b1" {
		t.Fatal(got)
	}
}
