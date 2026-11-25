// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package secrets

import (
	"crypto/ecdh"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

// The view vectors are vendored from the control plane's contracts/conformance/view.json:
// blobs the control plane sealed to holder A of member-trust.json. Opening
// them here keeps the node's re-seal and the browser's open from drifting apart.
type viewCase struct {
	Name      string `json:"name"`
	BlobID    string `json:"blob_id"`
	Info      string `json:"info"`
	Plaintext string `json:"plaintext"`
	Sealed    string `json:"sealed"`
}

func TestViewVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/view.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Device struct {
			ID        string `json:"id"`
			PublicKey string `json:"encryption_public_key"`
			ScalarHex string `json:"encryption_scalar_hex"`
		} `json:"device"`
		Valid   []viewCase `json:"valid"`
		Invalid []viewCase `json:"invalid"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Valid) == 0 || len(f.Invalid) == 0 {
		t.Fatal("missing cases")
	}
	scalar, err := hex.DecodeString(f.Device.ScalarHex)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := ecdh.P256().NewPrivateKey(scalar)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := base64.StdEncoding.DecodeString(f.Device.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := x509.MarshalPKIXPublicKey(priv.PublicKey()); string(want) != string(spki) {
		t.Fatal("device public key does not match its scalar")
	}
	for _, c := range f.Valid {
		if info := ViewInfo(f.Device.ID, c.BlobID); info != c.Info {
			t.Fatalf("%s: info %q, want %q", c.Name, info, c.Info)
		}
		got, err := Unseal(priv, c.Sealed, c.Info)
		if err != nil || got != c.Plaintext {
			t.Fatalf("%s: opened %q (%v), want %q", c.Name, got, err, c.Plaintext)
		}
		// A blob the node seals opens with the same info, so both directions agree.
		resealed, err := Seal(spki, c.Plaintext, c.Info)
		if err != nil {
			t.Fatal(err)
		}
		if back, err := Unseal(priv, resealed, c.Info); err != nil || back != c.Plaintext {
			t.Fatalf("%s: re-sealed blob opened %q (%v)", c.Name, back, err)
		}
	}
	for _, c := range f.Invalid {
		if info := ViewInfo(f.Device.ID, c.BlobID); info != c.Info {
			t.Fatalf("%s: info %q, want %q", c.Name, info, c.Info)
		}
		if got, err := Unseal(priv, c.Sealed, c.Info); err == nil {
			t.Fatalf("%s: opened %q, want a refusal", c.Name, got)
		}
	}
}
