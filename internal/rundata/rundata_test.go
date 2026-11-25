// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package rundata

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func key(t *testing.T, material string) *Key {
	t.Helper()
	k, err := NewKey(material)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestRoundTrip(t *testing.T) {
	k := key(t, "org-key-material")
	plain := []byte(`{"x":1}`)
	d, err := Seal(k, plain)
	if err != nil {
		t.Fatal(err)
	}
	if d.GetKeyId() != k.ID() || len(d.GetSalt()) != 32 || bytes.Contains(d.GetCiphertext(), plain) {
		t.Fatalf("unexpected blob %v", d)
	}
	got, err := Open(k, d)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("Open = %q, %v", got, err)
	}
}

func TestTamperAndWrongKeyFail(t *testing.T) {
	k := key(t, "org-key-material")
	d, _ := Seal(k, []byte(`"secret run data"`))
	bad := &agentv2.SealedData{KeyId: d.KeyId, Salt: d.Salt, Ciphertext: bytes.Clone(d.Ciphertext)}
	bad.Ciphertext[0] ^= 1
	if _, err := Open(k, bad); err != ErrOpen {
		t.Fatalf("tampered: %v", err)
	}
	other := key(t, "another-org-key")
	if _, err := Open(other, d); err != ErrOpen {
		t.Fatalf("other key: %v", err)
	}
	// The same material under a forged key id still fails: the id is authenticated.
	forged := &agentv2.SealedData{KeyId: other.ID(), Salt: d.Salt, Ciphertext: d.Ciphertext}
	if _, err := Open(other, forged); err != ErrOpen {
		t.Fatalf("forged id: %v", err)
	}
}

func TestExpand(t *testing.T) {
	in := map[string]any{
		"a":    MarkerOf("one"),
		"list": []any{1, map[string]any{"deep": MarkerOf("two")}},
		"keep": MarkerOf("unknown"),
		"not":  map[string]any{Marker: "one", "other": 1},
	}
	blobs := map[string]any{
		"one": "first",
		"two": MarkerOf("one"), // an inserted value is not expanded again
	}
	want := map[string]any{
		"a":    "first",
		"list": []any{1, map[string]any{"deep": MarkerOf("one")}},
		"keep": MarkerOf("unknown"),
		"not":  map[string]any{Marker: "one", "other": 1},
	}
	if got := Expand(in, blobs); !reflect.DeepEqual(got, want) {
		t.Fatalf("Expand = %#v", got)
	}
}

type vector struct {
	Material   string `json:"material"`
	KeyID      string `json:"key_id"`
	Salt       string `json:"salt"`
	Plaintext  string `json:"plaintext"`
	Ciphertext string `json:"ciphertext"`
}

// TestVector pins the format: a fixed material, salt and plaintext must give the recorded
// ciphertext. INCENTRU_WRITE_VECTOR=1 writes the file; that is done once, never to fix a failure.
func TestVector(t *testing.T) {
	const path = "testdata/vector.json"
	if os.Getenv("INCENTRU_WRITE_VECTOR") == "1" {
		k := key(t, "dGVzdC1vcmcta2V5LW1hdGVyaWFsLTMyLWJ5dGVzISE")
		salt := bytes.Repeat([]byte{0x5a}, 32)
		plain := []byte(`{"name":"Ada","n":3}`)
		d, err := sealWithSalt(k, salt, plain)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.MarshalIndent(vector{
			Material: "dGVzdC1vcmcta2V5LW1hdGVyaWFsLTMyLWJ5dGVzISE", KeyID: d.KeyId,
			Salt: hex.EncodeToString(salt), Plaintext: string(plain), Ciphertext: hex.EncodeToString(d.Ciphertext),
		}, "", "  ")
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v vector
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	k := key(t, v.Material)
	salt, _ := hex.DecodeString(v.Salt)
	ct, _ := hex.DecodeString(v.Ciphertext)
	if k.ID() != v.KeyID {
		t.Fatalf("key id %s, want %s", k.ID(), v.KeyID)
	}
	d, err := sealWithSalt(k, salt, []byte(v.Plaintext))
	if err != nil || !bytes.Equal(d.Ciphertext, ct) {
		t.Fatalf("ciphertext drifted: %x", d.GetCiphertext())
	}
	got, err := Open(k, &agentv2.SealedData{KeyId: v.KeyID, Salt: salt, Ciphertext: ct})
	if err != nil || string(got) != v.Plaintext {
		t.Fatalf("Open = %q, %v", got, err)
	}
}
