// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package cloudtoken

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"maps"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestOnlyTokensForThisAddressAndOrganisation(t *testing.T) {
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	pub, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	keys := &agentv2.SignIn{Issuer: "https://cloud.example.org", Keys: []*agentv2.SignInKey{{Id: "one", PublicKey: pub}}}
	now := time.Now()
	const address = "https://office.example.org/mcp"
	header := map[string]any{"typ": "at+jwt", "alg": "ES256", "kid": "one"}
	claims := map[string]any{"iss": keys.Issuer, "org": "org", "aud": address, "exp": now.Unix() + 600, "iat": now.Unix(), "sub": "anna", "grant": "sign-in", "client_id": "test"}
	enc := base64.RawURLEncoding.EncodeToString
	part := func(v any) string { b, _ := json.Marshal(v); return enc(b) }
	for name, v := range map[string]any{"valid": nil, "aud": "https://other.example.org/mcp", "two": []string{address, "other"}, "org": "other", "exp": now.Unix() - 1, "iat": now.Unix() - 303, "alg": "none", "typ": "JWT", "kid": "other", "iss": "other", "sub": "", "grant": "", "client_id": "", "nbf": now.Unix() + 300} {
		t.Run(name, func(t *testing.T) {
			h, c := maps.Clone(header), maps.Clone(claims)
			if _, ok := h[name]; ok {
				h[name] = v
			} else if name == "two" {
				c["aud"] = v
			} else if v != nil {
				c[name] = v
			}
			msg := part(h) + "." + part(c)
			hash := sha256.Sum256([]byte(msg))
			r, s, e := ecdsa.Sign(rand.Reader, key, hash[:])
			if e != nil {
				t.Fatal(e)
			}
			sig := make([]byte, 64)
			r.FillBytes(sig[:32])
			s.FillBytes(sig[32:])
			p, _, ok := Verify(keys, "org", address, msg+"."+enc(sig), now)
			if ok != (name == "valid") || ok && p.Person != "anna" {
				t.Fatalf("accepted=%v", ok)
			}
		})
	}
}
