// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package setupkey reads the setup key an operator gives the agent and produces the proof of
// possession that enrolment sends in place of the key's secret.
//
// A setup key is the text "inc_" followed by the unpadded base64url encoding of a JSON object and
// a 4-byte checksum (the first four bytes of the object's SHA-256). The checksum lets the agent
// tell a truncated or mistyped key from one the control plane refused.
package setupkey

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"

	"github.com/InCentru/incentru/internal/locks"
)

const (
	prefix      = "inc_"
	version     = 1
	checksumLen = 4
	maxLen      = 4096
	maxIDLen    = 128

	// Protocol constant shared with the control plane; not a product name.
	// proofContext separates enrolment signatures from any other use of the key.
	proofContext = "incentru-agent-enroll-v2"
)

// Key is a parsed setup key.
type Key struct {
	// URL is the control plane's base URL, without a trailing slash. Always https.
	URL string
	// ID names the key to the control plane.
	ID string
	// CAPin is the SHA-256 of the SubjectPublicKeyInfo of the certificate authority that the
	// control plane's enrolment endpoint must chain to. Nil means the system roots apply.
	CAPin []byte
	// Locks are locks the key adds to every node that enrols with it. A key may add locks but
	// never remove them.
	Locks locks.Locks
	// Admins is the administrators' fingerprint the key pins (contracts/member-trust.md): 32
	// lowercase hex naming a version of the administrators' keys. "" when the key pins none.
	Admins string

	secret [ed25519.SeedSize]byte
}

type payload struct {
	Version int             `json:"v"`
	URL     string          `json:"url"`
	ID      string          `json:"id"`
	Secret  string          `json:"secret"`
	CAPin   string          `json:"ca,omitempty"`
	Locks   json.RawMessage `json:"locks,omitempty"`
	Admins  string          `json:"admins,omitempty"`
}

var (
	// ErrNotSetupKey means the text is not a setup key at all.
	ErrNotSetupKey = errors.New("not an InCentru setup key: it must start with " + prefix)
	// ErrDamaged means the text was a setup key once: it is truncated or mistyped.
	ErrDamaged = errors.New("the setup key is incomplete or mistyped: copy it again in full")
)

// Parse reads a setup key. Surrounding white space is ignored.
func Parse(text string) (Key, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, prefix) {
		return Key{}, ErrNotSetupKey
	}
	if len(text) > maxLen {
		return Key{}, ErrDamaged
	}
	raw, err := base64.RawURLEncoding.DecodeString(text[len(prefix):])
	if err != nil || len(raw) <= checksumLen {
		return Key{}, ErrDamaged
	}
	defer clear(raw)
	body, sum := raw[:len(raw)-checksumLen], raw[len(raw)-checksumLen:]
	want := sha256.Sum256(body)
	if subtle.ConstantTimeCompare(sum, want[:checksumLen]) != 1 {
		return Key{}, ErrDamaged
	}

	if err := readsOneWay(body); err != nil {
		return Key{}, err
	}
	var p payload
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&p); err != nil {
		return Key{}, ErrDamaged
	}
	if p.Version != version {
		return Key{}, fmt.Errorf(
			"this version of incentru does not understand setup keys of version %d: update incentru", p.Version)
	}
	if p.ID == "" || len(p.ID) > maxIDLen {
		return Key{}, errors.New("the setup key carries no usable key id")
	}

	key := Key{ID: p.ID}
	if key.URL, err = baseURL(p.URL); err != nil {
		return Key{}, err
	}
	secret, err := base64.RawURLEncoding.DecodeString(p.Secret)
	if err != nil || len(secret) != len(key.secret) {
		return Key{}, errors.New("the setup key carries no usable secret")
	}
	copy(key.secret[:], secret)
	clear(secret)
	if p.CAPin != "" {
		pin, err := base64.RawURLEncoding.DecodeString(p.CAPin)
		if err != nil || len(pin) != sha256.Size {
			return Key{}, errors.New("the setup key carries a malformed certificate pin")
		}
		key.CAPin = pin
	}
	if p.Admins != "" {
		if !adminsRE.MatchString(p.Admins) {
			return Key{}, errors.New("the setup key carries a malformed administrators' fingerprint")
		}
		key.Admins = p.Admins
	}
	if len(p.Locks) > 0 {
		if key.Locks, err = locks.Parse(p.Locks); err == nil {
			err = key.Locks.ForSetupKey()
		}
		if err != nil {
			return Key{}, fmt.Errorf("the setup key's locks: %w", err)
		}
	}
	return key, nil
}

var adminsRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ErrAmbiguous means the setup key could be read two ways. Its checksum matched, so it is not a
// typo: whoever made it wrote it so.
var ErrAmbiguous = errors.New("the setup key names one of its fields twice, perhaps in another case, " +
	"so it can be read two ways: don't use it, and tell your administrators")

// payloadFields are the names payload reads.
var payloadFields = []string{"v", "url", "id", "secret", "ca", "locks", "admins"}

// maxDepth bounds the nesting readsOneWay follows.
const maxDepth = 32

// readsOneWay refuses a body that encoding/json and the console could read differently. The
// console reads the key's admins with JSON.parse (exact names, the last of a repeated one) and
// shows the key only if it pins the administrators' keys it verified. encoding/json also takes a
// name in another case as the field, folding some non-ASCII letters too ("adminſ" is admins), so
// {"admins":"<verified>","Admins":"<other>"} would pass the console's check and pin the node to
// administrators the control plane chose. So no object may hold two names equal regardless of
// case, no top-level name may match a field only regardless of case, and nothing may follow the
// object (JSON.parse refuses that; Decode ignores it).
func readsOneWay(body []byte) error {
	d := json.NewDecoder(bytes.NewReader(body))
	tok, err := d.Token()
	if err != nil {
		return ErrDamaged
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return ErrDamaged
	}
	if err := oneWayObject(d, true, 1); err != nil {
		return err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return ErrAmbiguous
	}
	return nil
}

func oneWayObject(d *json.Decoder, top bool, depth int) error {
	var names []string
	for d.More() {
		tok, err := d.Token()
		if err != nil {
			return ErrDamaged
		}
		name, _ := tok.(string)
		for _, n := range names {
			if strings.EqualFold(n, name) {
				return ErrAmbiguous
			}
		}
		names = append(names, name)
		if top {
			for _, f := range payloadFields {
				if name != f && strings.EqualFold(name, f) {
					return ErrAmbiguous
				}
			}
		}
		if err := oneWayValue(d, depth); err != nil {
			return err
		}
	}
	if _, err := d.Token(); err != nil { // the closing brace
		return ErrDamaged
	}
	return nil
}

func oneWayValue(d *json.Decoder, depth int) error {
	tok, err := d.Token()
	if err != nil {
		return ErrDamaged
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	if depth >= maxDepth {
		return ErrDamaged
	}
	if delim == '{' {
		return oneWayObject(d, false, depth+1)
	}
	for d.More() {
		if err := oneWayValue(d, depth+1); err != nil {
			return err
		}
	}
	if _, err := d.Token(); err != nil { // the closing bracket
		return ErrDamaged
	}
	return nil
}

// baseURL accepts only what the agent will connect to: an https URL with a host and nothing that
// could carry credentials or redirect the request.
func baseURL(text string) (string, error) {
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", errors.New("the setup key carries no usable InCentru Cloud address")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

// Proof signs an enrolment request with the key derived from the setup key's secret, so that the
// secret itself is never sent. The signed bytes are the context text followed by the key id, the
// signing request, the encryption public key and the name, each preceded by its length as a
// 4-byte big-endian integer.
func (k Key) Proof(csr, encryptionPublicKey []byte, name string) []byte {
	return ed25519.Sign(ed25519.NewKeyFromSeed(k.secret[:]), proofMessage(k.ID, csr, encryptionPublicKey, name))
}

// PublicKey is the Ed25519 public key of the setup key's secret: what the console gives the
// control plane, and names in the setup key's signed statement.
func (k Key) PublicKey() ed25519.PublicKey {
	return ed25519.NewKeyFromSeed(k.secret[:]).Public().(ed25519.PublicKey)
}

// VerifyProof reports whether proof is the enrolment proof that the setup key keyID, whose
// public key is publicKey, made over csr, encryptionPublicKey and name. A key-holding node uses
// it to check that another node enrolled with a setup key an administrator signed.
func VerifyProof(publicKey ed25519.PublicKey, keyID string, csr, encryptionPublicKey []byte, name string, proof []byte) bool {
	if len(publicKey) != ed25519.PublicKeySize {
		return false
	}
	return ed25519.Verify(publicKey, proofMessage(keyID, csr, encryptionPublicKey, name), proof)
}

func proofMessage(keyID string, csr, encryptionPublicKey []byte, name string) []byte {
	var msg bytes.Buffer
	msg.WriteString(proofContext)
	for _, field := range [][]byte{[]byte(keyID), csr, encryptionPublicKey, []byte(name)} {
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(field)))
		msg.Write(size[:])
		msg.Write(field)
	}
	return msg.Bytes()
}

// Wipe zeroes the key's secret. Proof and PublicKey are meaningless after it.
func (k *Key) Wipe() { clear(k.secret[:]) }

// String never reveals the secret.
func (k Key) String() string {
	return fmt.Sprintf("setup key %s for %s", k.ID, k.URL)
}

// GoString keeps the secret out of %#v as well.
func (k Key) GoString() string { return k.String() }
