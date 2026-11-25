// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package roster

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"
)

// TestSetupKeyVectors reads every valid setup key in the member-trust vectors as
// the console wrote it. The refusals are checked where a holder decides, in agent.admitted.
func TestSetupKeyVectors(t *testing.T) {
	data, err := os.ReadFile("testdata/member-trust.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Org   string `json:"org"`
		Valid []struct {
			Name      string      `json:"name"`
			Chain     []vecSigned `json:"chain"`
			Admission struct {
				SetupKey vecSigned `json:"setup_key"`
			} `json:"admission"`
			Key struct {
				Org       string          `json:"org"`
				KeyID     string          `json:"key_id"`
				PublicKey string          `json:"public_key"`
				Tags      []string        `json:"tags"`
				Locks     json.RawMessage `json:"locks"`
				ExpiresAt string          `json:"expires_at"`
			} `json:"key"`
		} `json:"valid_admissions"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Valid) == 0 {
		t.Fatal("no valid_admissions in the vectors")
	}
	for _, c := range v.Valid {
		t.Run(c.Name, func(t *testing.T) {
			head := headOf(t, v.Org, c.Chain)
			sk := c.Admission.SetupKey
			if len(sk.Signatures) != 1 {
				t.Fatalf("%d signatures", len(sk.Signatures))
			}
			k, err := head.VerifySetupKey(mustB64(t, sk.Statement), sk.Signatures[0].Signer, mustB64(t, sk.Signatures[0].Signature))
			if err != nil {
				t.Fatal(err)
			}
			pub, _ := base64.StdEncoding.DecodeString(c.Key.PublicKey)
			if k.ID != c.Key.KeyID || k.Org != c.Key.Org || !slices.Equal(k.PublicKey, pub) || !slices.Equal(k.Tags, c.Key.Tags) {
				t.Errorf("read %+v, want %+v", k, c.Key)
			}
			var got, want any
			if json.Unmarshal(k.Locks, &got) != nil || json.Unmarshal(c.Key.Locks, &want) != nil || !jsonEqual(got, want) {
				t.Errorf("locks %s, want %s", k.Locks, c.Key.Locks)
			}
			var wantExp time.Time
			if c.Key.ExpiresAt != "" {
				wantExp, _ = time.Parse(time.RFC3339, c.Key.ExpiresAt)
			}
			if !k.Expires.Equal(wantExp) {
				t.Errorf("expires %v, want %v", k.Expires, wantExp)
			}
		})
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
