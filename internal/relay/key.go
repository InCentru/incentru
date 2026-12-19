// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package relay

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/InCentru/incentru/internal/pairing"
)

const (
	keyPrefix      = "inr_"
	setupKeyPrefix = "inc_"
	checksumLen    = 4
	maxKeyLen      = 2048
	tokenLen       = 32
)

// Key is a relay key: the relay's URL and the token that lets a server use it.
//
// It is written as "inr_" followed by the unpadded base64url encoding of a JSON object
// {"url": …, "token": …} and the first four bytes of that object's SHA-256, so that a key
// copied in part or mistyped is told apart from one the relay refuses.
type Key struct {
	// URL is the relay's base URL, without a trailing slash: https, or http to a loopback
	// address.
	URL string
	// Token is what the relay checks; it is a secret.
	Token string
}

type keyPayload struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

var (
	// ErrNotKey means the text is not a relay key at all.
	ErrNotKey = errors.New("that is not a relay key: a relay key starts with " + keyPrefix)
	// ErrSetupKey means the text is a setup key, which is something else.
	ErrSetupKey = errors.New("that is a setup key, which makes this machine an InCentru Cloud node. A relay key starts with " + keyPrefix)
	// ErrDamagedKey means the text was a relay key once: it is cut short or mistyped.
	ErrDamagedKey = errors.New("the relay key is mistyped or cut short: copy it again in full")
)

// NewKey makes a key for the relay at relayURL with a new random token.
func NewKey(relayURL string) (Key, error) {
	u, ok := pairing.RelayURL(relayURL)
	if !ok {
		return Key{}, errors.New("the relay's URL must start with https:// (http:// only for this machine)")
	}
	var b [tokenLen]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Key{}, err
	}
	return Key{URL: u, Token: base64.RawURLEncoding.EncodeToString(b[:])}, nil
}

// ParseKey reads a relay key. Surrounding white space is ignored.
func ParseKey(text string) (Key, error) {
	text = strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(text, setupKeyPrefix):
		return Key{}, ErrSetupKey
	case !strings.HasPrefix(text, keyPrefix):
		return Key{}, ErrNotKey
	case len(text) > maxKeyLen:
		return Key{}, ErrDamagedKey
	}
	raw, err := base64.RawURLEncoding.DecodeString(text[len(keyPrefix):])
	if err != nil || len(raw) <= checksumLen {
		return Key{}, ErrDamagedKey
	}
	body, sum := raw[:len(raw)-checksumLen], raw[len(raw)-checksumLen:]
	want := sha256.Sum256(body)
	if subtle.ConstantTimeCompare(sum, want[:checksumLen]) != 1 {
		return Key{}, ErrDamagedKey
	}
	var p keyPayload
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Key{}, ErrDamagedKey
	}
	u, ok := pairing.RelayURL(p.URL)
	if !ok {
		return Key{}, errors.New("the relay key names a relay without https: ask whoever runs the relay for a new key")
	}
	if p.Token == "" || len(p.Token) > 256 {
		return Key{}, errors.New("the relay key carries no usable token")
	}
	return Key{URL: u, Token: p.Token}, nil
}

// String writes the key as ParseKey reads it.
func (k Key) String() string {
	body, _ := json.Marshal(keyPayload{URL: k.URL, Token: k.Token})
	sum := sha256.Sum256(body)
	return keyPrefix + base64.RawURLEncoding.EncodeToString(append(body, sum[:checksumLen]...))
}

// Host is the relay's host, as people read it.
func (k Key) Host() string { return host(k.URL) }

// host is the host of a URL, or the URL itself when it has none.
func host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Host
}
