// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package cloudtoken checks short-lived access tokens with the keys the node received.
package cloudtoken

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"math/big"
	"net/url"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/aiaddress"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/strictjson"
)

func Issuer(keys *agentv2.SignIn) string {
	u, e := url.Parse(keys.GetIssuer())
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(keys.Keys) == 0 {
		return ""
	}
	return keys.Issuer
}
func parse(s string) strictjson.Object {
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	if err != nil {
		return nil
	}
	o, _ := strictjson.Parse(b, "token")
	return o
}

func Verify(keys *agentv2.SignIn, org, address, token string, now time.Time) (p aiaddress.Principal, expiry time.Time, ok bool) {
	if len(token) > 16384 || org == "" || address == "" || Issuer(keys) == "" {
		return
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return
	}
	h := parse(parts[0])
	kid, _ := h["kid"].(string)
	if h["typ"] != "at+jwt" || h["alg"] != "ES256" || kid == "" || h["crit"] != nil || h["b64"] != nil {
		return
	}
	var key *ecdsa.PublicKey
	for _, k := range keys.Keys {
		if k.GetId() != kid {
			continue
		}
		if key != nil {
			return
		}
		pk, e := x509.ParsePKIXPublicKey(k.PublicKey)
		if e != nil {
			return
		}
		key, _ = pk.(*ecdsa.PublicKey)
		if key == nil || key.Curve != elliptic.P256() {
			return
		}
	}
	sig, e := base64.RawURLEncoding.Strict().DecodeString(parts[2])
	if key == nil || e != nil || len(sig) != 64 {
		return
	}
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(key, hash[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return
	}
	c := parse(parts[1])
	if c["iss"] != keys.Issuer || c["org"] != org || c["aud"] != address {
		return
	}
	iat, i := strictjson.Integer(c, "iat")
	exp, x := strictjson.Integer(c, "exp")
	if !i || !x || exp <= now.Unix() || iat > now.Unix()+30 || iat < now.Unix()-900 || exp <= iat || exp-iat > 900 {
		return
	}
	if _, present := c["nbf"]; present {
		if nbf, v := strictjson.Integer(c, "nbf"); !v || nbf > now.Unix()+30 {
			return
		}
	}
	if scope, present := c["scope"]; present && scope != "incentru" {
		return
	}
	p.Person, _ = c["sub"].(string)
	p.Client, _ = c["client_id"].(string)
	p.Grant, _ = c["grant"].(string)
	return p, time.Unix(exp, 0), p.Person != "" && p.Client != "" && p.Grant != ""
}
