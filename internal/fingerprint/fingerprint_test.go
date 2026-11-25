// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package fingerprint

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/secrets"
)

type vectors struct {
	OrgKey string `json:"org_key"`
	Keys   []struct {
		Purpose string `json:"purpose"`
		Key     string `json:"key"`
	} `json:"keys"`
	Fingerprints []struct {
		Name        string `json:"name"`
		Purpose     string `json:"purpose"`
		Scope       string `json:"scope"`
		Value       string `json:"value"`
		Fingerprint string `json:"fingerprint"`
	} `json:"fingerprints"`
}

func load(t *testing.T) (vectors, []byte, string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/fingerprints.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	org, err := hex.DecodeString(v.OrgKey)
	if err != nil {
		t.Fatal(err)
	}
	return v, org, base64.RawURLEncoding.EncodeToString(org)
}

func TestConformanceVectors(t *testing.T) {
	v, org, material := load(t)
	if len(v.Keys) == 0 || len(v.Fingerprints) == 0 {
		t.Fatal("no vectors")
	}
	for _, k := range v.Keys {
		got, err := Key(org, k.Purpose)
		if err != nil || hex.EncodeToString(got) != k.Key {
			t.Errorf("Key(%s) = %x, %v; want %s", k.Purpose, got, err, k.Key)
		}
	}
	var scopeValues [][]byte
	var scopeWant []string
	for _, f := range v.Fingerprints {
		got, err := Hashes(material, f.Purpose, f.Scope, [][]byte{[]byte(f.Value)})
		if err != nil || len(got) != 1 || got[0] != f.Fingerprint {
			t.Errorf("%s: got %v, %v; want %s", f.Name, got, err, f.Fingerprint)
		}
		if f.Purpose == "bulk-row" && f.Scope == "workflow:42" {
			scopeValues = append(scopeValues, []byte(f.Value))
			scopeWant = append(scopeWant, f.Fingerprint)
		}
	}
	if len(scopeValues) < 2 {
		t.Fatalf("want several bulk-row vectors in workflow:42, got %d", len(scopeValues))
	}
	got, err := Hashes(material, "bulk-row", "workflow:42", scopeValues)
	if err != nil || strings.Join(got, ",") != strings.Join(scopeWant, ",") {
		t.Errorf("batch: got %v, %v; want %v", got, err, scopeWant)
	}
}

func TestRefusals(t *testing.T) {
	_, _, material := load(t)
	many := make([][]byte, MaxValues+1)
	for _, tc := range []struct {
		name    string
		purpose string
		values  [][]byte
		refused bool
	}{
		{"empty purpose", "", nil, true},
		{"wrong case", "Bulk-Row", nil, true},
		{"too many values", "bulk-row", many, true},
		{"value too large", "bulk-row", [][]byte{make([]byte, MaxValueBytes+1)}, true},
		{"value at the limit", "bulk-row", [][]byte{make([]byte, MaxValueBytes)}, false},
		{"no values", "run-search", [][]byte{}, false},
	} {
		got, err := Hashes(material, tc.purpose, "s", tc.values)
		var in *InputError
		if tc.refused != errors.As(err, &in) {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if !tc.refused && (got == nil || len(got) != len(tc.values)) {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
	_, err := Hashes(base64.RawURLEncoding.EncodeToString(make([]byte, 16)), "bulk-row", "s", nil)
	var in *InputError
	if err == nil || errors.As(err, &in) {
		t.Errorf("short org key: err = %v, want a key error", err)
	}
}

// TestSearchValueVectors runs every text case of the vectors' search_values through the Go
// normaliser. Numbers, lists and the rest are the control plane's (it turns them into texts);
// a node normalises only a search term, which is text.
func TestSearchValueVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/fingerprints.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		SearchValues []struct {
			Raw    any      `json:"raw"`
			Values []string `json:"values"`
		} `json:"search_values"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range v.SearchValues {
		text, isText := c.Raw.(string)
		if !isText {
			continue
		}
		n++
		got, ok := NormaliseSearch(text)
		var want []string
		if ok {
			want = []string{got}
		}
		if !slices.Equal(want, c.Values) {
			t.Errorf("NormaliseSearch(%q) = %q; want %q", text, want, c.Values)
		}
	}
	if n < 10 {
		t.Fatalf("only %d text vectors", n)
	}
}

// TestSealedTermVectors opens each sealed_terms blob with its recipient key, normalises it and
// fingerprints it as a run-search value.
func TestSealedTermVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/fingerprints.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		OrgKey      string `json:"org_key"`
		SealedTerms []struct {
			Name       string `json:"name"`
			PKCS8      string `json:"recipient_pkcs8_b64"`
			Info       string `json:"info"`
			Blob       string `json:"blob"`
			Normalised string `json:"normalised"`
			Hash       string `json:"hash"`
		} `json:"sealed_terms"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.SealedTerms) == 0 {
		t.Fatal("no sealed_terms vectors")
	}
	org, _ := hex.DecodeString(v.OrgKey)
	material := base64.RawURLEncoding.EncodeToString(org)
	for _, c := range v.SealedTerms {
		der, err := base64.StdEncoding.DecodeString(c.PKCS8)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := x509.ParsePKCS8PrivateKey(der)
		if err != nil {
			t.Fatal(err)
		}
		private, err := parsed.(*ecdsa.PrivateKey).ECDH()
		if err != nil {
			t.Fatal(err)
		}
		if c.Info != secrets.RunSearchSealInfo {
			t.Errorf("%s: info %q, want %q", c.Name, c.Info, secrets.RunSearchSealInfo)
		}
		text, err := secrets.Unseal(private, c.Blob, secrets.RunSearchSealInfo)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if _, err := secrets.Unseal(private, c.Blob, secrets.SealInfo); err == nil {
			t.Errorf("%s: the term opens as a connection secret", c.Name)
		}
		got, ok := NormaliseSearch(text)
		if !ok || got != c.Normalised {
			t.Fatalf("%s: normalised %q, %v; want %q", c.Name, got, ok, c.Normalised)
		}
		hashes, err := Hashes(material, "run-search", "runs", [][]byte{[]byte(got)})
		if err != nil || len(hashes) != 1 || hashes[0] != c.Hash {
			t.Errorf("%s: hash %v, %v; want %s", c.Name, hashes, err, c.Hash)
		}
	}
}
