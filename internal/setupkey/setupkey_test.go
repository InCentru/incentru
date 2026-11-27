// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package setupkey

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Reference keys produced by an independent implementation. The secret is the bytes 0..31 and
// the pin is the bytes 32..63.
const (
	plainKey  = "inc_eyJ2IjoxLCJ1cmwiOiJodHRwczovL2NwLmV4YW1wbGUudGVzdCIsImlkIjoia183SHEyIiwic2VjcmV0IjoiQUFFQ0F3UUZCZ2NJQ1FvTERBME9EeEFSRWhNVUZSWVhHQmthR3h3ZEhoOCJ9m5IVTg"
	pinnedKey = "inc_eyJ2IjoxLCJ1cmwiOiJodHRwczovL2NwLmludGVybmFsOjg0NDMvIiwiaWQiOiJrX3Bpbm5lZCIsInNlY3JldCI6IkFBRUNBd1FGQmdjSUNRb0xEQTBPRHhBUkVoTVVGUllYR0JrYUd4d2RIaDgiLCJjYSI6IklDRWlJeVFsSmljb0tTb3JMQzB1THpBeE1qTTBOVFkzT0RrNk96dzlQajgiffAYmUY"
)

// proofVector is testdata/enroll_proof.json: one enrolment proof, signed by an independent
// implementation, that every implementation of either side must reproduce.
type proofVector struct {
	SetupKey            string `json:"setup_key"`
	KeyID               string `json:"key_id"`
	PublicKeyHex        string `json:"public_key_hex"`
	CSRHex              string `json:"csr_hex"`
	EncryptionPublicHex string `json:"encryption_public_key_hex"`
	Name                string `json:"name"`
	SignedBytesHex      string `json:"signed_bytes_hex"`
	ProofHex            string `json:"proof_hex"`
}

func loadVector(t *testing.T) proofVector {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "enroll_proof.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v proofVector
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func unhex(t *testing.T, text string) []byte {
	t.Helper()
	out, err := hex.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func seq(from, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = byte(from + i)
	}
	return out
}

// encode builds a setup key from a JSON object, for the tests only.
func encode(t *testing.T, fields map[string]any) string {
	t.Helper()
	body, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	return prefix + base64.RawURLEncoding.EncodeToString(append(body, sum[:checksumLen]...))
}

func valid() map[string]any {
	return map[string]any{
		"v":      1,
		"url":    "https://cp.example.test",
		"id":     "k_1",
		"secret": base64.RawURLEncoding.EncodeToString(seq(0, 32)),
	}
}

func TestParseReferenceKeys(t *testing.T) {
	plain, err := Parse("  " + plainKey + "\n")
	if err != nil {
		t.Fatalf("plain key: %v", err)
	}
	if plain.URL != "https://cp.example.test" || plain.ID != "k_7Hq2" || plain.CAPin != nil {
		t.Errorf("plain key parsed as %+v", plain)
	}
	if !bytes.Equal(plain.secret[:], seq(0, 32)) {
		t.Error("plain key: wrong secret")
	}

	pinned, err := Parse(pinnedKey)
	if err != nil {
		t.Fatalf("pinned key: %v", err)
	}
	// The trailing slash is dropped so that paths can be appended.
	if pinned.URL != "https://cp.internal:8443" || pinned.ID != "k_pinned" {
		t.Errorf("pinned key parsed as %+v", pinned)
	}
	if !bytes.Equal(pinned.CAPin, seq(32, 32)) {
		t.Errorf("pinned key: wrong pin %x", pinned.CAPin)
	}
}

func TestParseRejects(t *testing.T) {
	with := func(key string, value any) string {
		fields := valid()
		if value == nil {
			delete(fields, key)
		} else {
			fields[key] = value
		}
		return encode(t, fields)
	}
	flipped := []byte(plainKey)
	flipped[40] ^= 1

	cases := []struct {
		name string
		text string
		is   error  // the exact error, when one is promised
		says string // otherwise, a phrase the message must contain
	}{
		{name: "empty", text: "", is: ErrNotSetupKey},
		{name: "another product's token", text: "ghp_abcdef", is: ErrNotSetupKey},
		{name: "prefix only", text: "inc_", is: ErrDamaged},
		{name: "truncated", text: plainKey[:len(plainKey)-9], is: ErrDamaged},
		{name: "one character changed", text: string(flipped), is: ErrDamaged},
		{name: "not base64", text: "inc_!!!!", is: ErrDamaged},
		{name: "too long", text: prefix + strings.Repeat("A", maxLen), is: ErrDamaged},
		{name: "newer version", text: with("v", 2), says: "version 2"},
		{name: "no id", text: with("id", nil), says: "key id"},
		{name: "oversized id", text: with("id", strings.Repeat("k", maxIDLen+1)), says: "key id"},
		{name: "no secret", text: with("secret", nil), says: "secret"},
		{name: "short secret", text: with("secret", "AAEC"), says: "secret"},
		{name: "plain http", text: with("url", "http://cp.example.test"), says: "address"},
		{name: "no host", text: with("url", "https://"), says: "address"},
		{name: "credentials in the address", text: with("url", "https://u:p@cp.example.test"), says: "address"},
		{name: "query in the address", text: with("url", "https://cp.example.test/?x=1"), says: "address"},
		{name: "no address", text: with("url", nil), says: "address"},
		{name: "short pin", text: with("ca", "AAEC"), says: "pin"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			key, err := Parse(c.text)
			if err == nil {
				t.Fatalf("accepted as %v", key)
			}
			if c.is != nil && !errors.Is(err, c.is) {
				t.Errorf("got %q, want %q", err, c.is)
			}
			if c.says != "" && !strings.Contains(err.Error(), c.says) {
				t.Errorf("message %q does not mention %q", err, c.says)
			}
			if strings.Contains(err.Error(), base64.RawURLEncoding.EncodeToString(seq(0, 32))) {
				t.Error("the error repeats the secret")
			}
		})
	}
}

func TestParseKeepsABasePath(t *testing.T) {
	fields := valid()
	fields["url"] = "https://example.test/incentru/"
	key, err := Parse(encode(t, fields))
	if err != nil {
		t.Fatal(err)
	}
	if key.URL != "https://example.test/incentru" {
		t.Errorf("URL = %q", key.URL)
	}
}

func TestProofMatchesTheReferenceVector(t *testing.T) {
	v := loadVector(t)
	key, err := Parse(v.SetupKey)
	if err != nil {
		t.Fatal(err)
	}
	if key.ID != v.KeyID {
		t.Fatalf("key id = %q, want %q", key.ID, v.KeyID)
	}
	proof := key.Proof(unhex(t, v.CSRHex), unhex(t, v.EncryptionPublicHex), v.Name)
	if got := hex.EncodeToString(proof); got != v.ProofHex {
		t.Errorf("proof = %s, want %s", got, v.ProofHex)
	}
	// The vector's signed bytes are what a verifier rebuilds from the request it received.
	if !ed25519.Verify(unhex(t, v.PublicKeyHex), unhex(t, v.SignedBytesHex), proof) {
		t.Error("the proof does not verify over the vector's signed bytes")
	}
}

func TestProofCoversEveryFieldAndItsBoundaries(t *testing.T) {
	key, err := Parse(plainKey)
	if err != nil {
		t.Fatal(err)
	}
	public := unhex(t, loadVector(t).PublicKeyHex)
	signed := func(id string, csr, enc []byte, name string) []byte {
		var msg bytes.Buffer
		msg.WriteString(proofContext)
		for _, f := range [][]byte{[]byte(id), csr, enc, []byte(name)} {
			msg.Write([]byte{byte(len(f) >> 24), byte(len(f) >> 16), byte(len(f) >> 8), byte(len(f))})
			msg.Write(f)
		}
		return msg.Bytes()
	}

	proof := key.Proof([]byte("ab"), []byte("c"), "n")
	if !ed25519.Verify(public, signed(key.ID, []byte("ab"), []byte("c"), "n"), proof) {
		t.Fatal("the proof does not verify under the key derived from the secret")
	}
	// The same bytes split differently between two fields are a different request.
	for name, other := range map[string][]byte{
		"boundary moved":     signed(key.ID, []byte("a"), []byte("bc"), "n"),
		"other csr":          signed(key.ID, []byte("ax"), []byte("c"), "n"),
		"other encryption":   signed(key.ID, []byte("ab"), []byte("x"), "n"),
		"other name":         signed(key.ID, []byte("ab"), []byte("c"), "m"),
		"other key id":       signed("k_other", []byte("ab"), []byte("c"), "n"),
		"without the prefix": signed(key.ID, []byte("ab"), []byte("c"), "n")[len(proofContext):],
	} {
		if ed25519.Verify(public, other, proof) {
			t.Errorf("%s: the proof also verifies for a different request", name)
		}
	}
}

func TestFormattingNeverShowsTheSecret(t *testing.T) {
	key, err := Parse(plainKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		for _, text := range []string{fmt.Sprintf(verb, key), fmt.Sprintf(verb, &key)} {
			for _, leak := range []string{
				base64.RawURLEncoding.EncodeToString(seq(0, 32)), // as in the key
				hex.EncodeToString(seq(0, 32)),
				"[0 1 2 3", // the array, element by element
			} {
				if strings.Contains(text, leak) {
					t.Errorf("%s prints the secret: %s", verb, text)
				}
			}
		}
	}
}

func TestParseKeyWithLocks(t *testing.T) {
	fields := valid()
	fields["locks"] = map[string]any{"org_key": "never", "read_only": true}
	key, err := Parse(encode(t, fields))
	if err != nil {
		t.Fatal(err)
	}
	if key.Locks.OrgKey != "never" || !key.Locks.ReadOnly {
		t.Errorf("locks = %+v", key.Locks)
	}
	if strings.Contains(key.String(), "never") {
		t.Errorf("String() = %q", key.String())
	}

	for name, bad := range map[string]map[string]any{
		"unknown":  {"loosen": true},
		"allow":    {"egress": map[string]any{"allow": []string{"example.org"}}},
		"pinned":   {"pinned_version": "1.0.0"},
		"badlevel": {"masking_floor": "loose"},
	} {
		fields := valid()
		fields["locks"] = bad
		if _, err := Parse(encode(t, fields)); err == nil || errors.Is(err, ErrDamaged) || !strings.Contains(err.Error(), "locks") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestParseKeyWithAdmins(t *testing.T) {
	key, err := Parse(encode(t, valid()))
	if err != nil || key.Admins != "" {
		t.Fatalf("no admins: %q %v", key.Admins, err)
	}
	fields := valid()
	fields["admins"] = "356de411c0ffee00356de411c0ffee00"
	if key, err = Parse(encode(t, fields)); err != nil || key.Admins != "356de411c0ffee00356de411c0ffee00" {
		t.Fatalf("admins: %q %v", key.Admins, err)
	}
	for _, bad := range []string{"356DE411C0FFEE00356DE411C0FFEE00", "356de411c0ffee00", "356d-e411", "356de411c0ffee00356de411c0ffee00a"} {
		fields["admins"] = bad
		if _, err := Parse(encode(t, fields)); err == nil || !strings.Contains(err.Error(), "administrators' fingerprint") {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

// encodeRaw builds a setup key around body exactly as written.
func encodeRaw(body string) string {
	sum := sha256.Sum256([]byte(body))
	return prefix + base64.RawURLEncoding.EncodeToString(append([]byte(body), sum[:checksumLen]...))
}

// A key the console and the node would read differently is refused: the console checks the
// admins it reads with JSON.parse (exact names, the last repeat) before it shows a key, and
// encoding/json alone would take another case, or a folded letter, as the same field.
func TestParseRefusesAKeyThatReadsTwoWays(t *testing.T) {
	const genuine, other = "356de411c0ffee00356de411c0ffee00", "0000000000000000000000000000beef"
	head := `{"v":1,"url":"https://cp.example.test","id":"k_1","secret":"` +
		base64.RawURLEncoding.EncodeToString(seq(0, 32)) + `"`
	for _, body := range []string{
		head + `,"admins":"` + genuine + `","Admins":"` + other + `"}`,
		head + `,"admins":"` + genuine + `","ADMINS":"` + other + `"}`,
		head + `,"admins":"` + genuine + `","adminſ":"` + other + `"}`, // ſ folds to s
		head + `,"admins":"` + genuine + `","admins":"` + other + `"}`,
		head + `,"admins":"` + genuine + `","admins":"` + other + `"}`,
		head + `,"Admins":"` + other + `"}`, // the console reads no admins at all
		head + `,"admins":"` + genuine + `","locks":{"org_key":"never","ORG_KEY":"share"}}`,
		head + `,"admins":"` + genuine + `"} {"admins":"` + other + `"}`,
	} {
		if key, err := Parse(encodeRaw(body)); !errors.Is(err, ErrAmbiguous) {
			t.Errorf("%s: admins %q, err %v", body, key.Admins, err)
		}
	}
	// A name the agent doesn't know is still ignored, so a newer control plane can add one.
	key, err := Parse(encodeRaw(head + `,"admins":"` + genuine + `","pool":"edge"}`))
	if err != nil || key.Admins != genuine {
		t.Fatalf("unknown field: %q %v", key.Admins, err)
	}
}

func TestWipeZeroesTheSecret(t *testing.T) {
	key, err := Parse(plainKey)
	if err != nil {
		t.Fatal(err)
	}
	public := key.PublicKey()
	csr, enc := []byte("csr"), []byte("encryption key")
	if !VerifyProof(public, key.ID, csr, enc, "node", key.Proof(csr, enc, "node")) {
		t.Fatal("the proof does not verify before Wipe")
	}
	key.Wipe()
	if key.secret != [ed25519.SeedSize]byte{} {
		t.Fatal("Wipe left the secret in place")
	}
	if VerifyProof(public, key.ID, csr, enc, "node", key.Proof(csr, enc, "node")) {
		t.Fatal("a proof made after Wipe still verifies")
	}
}
