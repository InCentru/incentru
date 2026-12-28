// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package pairing connects the incentru app on someone's computer to an incentru server, end to
// end encrypted, with no certificate authority and no account.
//
// Each side has its own key: an ECDSA P-256 key with a self-signed certificate. The server shows
// a one-time code (80 random bits, valid for 10 minutes, spent by the first attempt). The app
// connects over TLS 1.3 and proves it knows the code with an HMAC over the connection's exported
// keying material (RFC 9266 style channel binding); the server answers with its own proof the
// same way. A relay in the middle would hold two different TLS connections, with two different
// exported values, so neither proof would fit, and the code would be spent. After that, each side
// pins the other's key: every later connection is mutual TLS 1.3 in which the app accepts only
// the pinned server key and the server only the keys of the apps paired with it.
package pairing

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// exporterLabel is the TLS exporter label both sides derive the channel binding with.
const exporterLabel = "EXPORTER-incentru-pair"

// The contexts each side's proof is made in, so one side's proof never serves as the other's.
const (
	appContext    = "incentru pair app"
	serverContext = "incentru pair server"
)

// CodeLife is how long a pairing code works.
const CodeLife = 10 * time.Minute

// DefaultPort is the port a server listens on for paired apps.
const DefaultPort = 7438

// Identity is one side's key and self-signed certificate.
type Identity struct {
	Cert tls.Certificate
	// Fingerprint is the SHA-256 of the certificate's public key, as Fingerprint writes it.
	Fingerprint string
}

type identityFile struct {
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

// LoadIdentity reads the identity kept at path, making and saving a new one (owner-only) when
// there is none.
func LoadIdentity(path, name string) (Identity, error) {
	id, err := readIdentity(path)
	if errors.Is(err, os.ErrNotExist) {
		return newIdentity(path, name)
	}
	return id, err
}

// readIdentity reads the identity kept at path and never makes one.
func readIdentity(path string) (Identity, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Identity{}, err
	}
	var f identityFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return Identity{}, fmt.Errorf("%s: %w", path, err)
	}
	cert, err := tls.X509KeyPair([]byte(f.Cert), []byte(f.Key))
	if err != nil {
		return Identity{}, fmt.Errorf("%s: %w", path, err)
	}
	return identityOf(cert)
}

func newIdentity(path, name string) (Identity, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Identity{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return Identity{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(100, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return Identity{}, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return Identity{}, err
	}
	f := identityFile{
		Cert: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		Key:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})),
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return Identity{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Identity{}, err
	}
	if err := writeFile(path, raw); err != nil {
		return Identity{}, err
	}
	cert, err := tls.X509KeyPair([]byte(f.Cert), []byte(f.Key))
	if err != nil {
		return Identity{}, err
	}
	return identityOf(cert)
}

func identityOf(cert tls.Certificate) (Identity, error) {
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return Identity{}, err
	}
	cert.Leaf = leaf
	return Identity{Cert: cert, Fingerprint: Fingerprint(leaf)}, nil
}

// writeFile writes data to path owner-only, through a file beside it, so a reader never sees
// half of it.
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

var fingerprintEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// Fingerprint is the SHA-256 of a certificate's public key (its SubjectPublicKeyInfo), in
// base32: 52 letters and digits.
func Fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return fingerprintEncoding.EncodeToString(sum[:])
}

// ShowFingerprint writes a fingerprint in groups of four, for reading aloud.
func ShowFingerprint(fp string) string {
	return groups(fp, " ")
}

// SameFingerprint reports whether two fingerprints are the same, however they are spaced or
// cased.
func SameFingerprint(a, b string) bool {
	na, nb := normalFingerprint(a), normalFingerprint(b)
	return na != "" && hmac.Equal([]byte(na), []byte(nb))
}

// NormalFingerprint is a fingerprint as Fingerprint writes it, from one written in any case,
// with or without spaces and dashes.
func NormalFingerprint(s string) string { return normalFingerprint(s) }

func normalFingerprint(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '2' && r <= '7') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func groups(s, sep string) string {
	var parts []string
	for len(s) > 4 {
		parts, s = append(parts, s[:4]), s[4:]
	}
	return strings.Join(append(parts, s), sep)
}

// crockford is Crockford's base32 alphabet: no I, L, O or U, so a code is hard to misread.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

var codeEncoding = base32.NewEncoding(crockford).WithPadding(base32.NoPadding)

// NewCode makes a pairing code: 16 characters of 80 random bits.
func NewCode() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return codeEncoding.EncodeToString(b), nil
}

// ShowCode writes a code as XXXX-XXXX-XXXX-XXXX.
func ShowCode(code string) string { return groups(code, "-") }

// NormalCode reads a code as someone typed it: any case, with or without dashes and spaces,
// O for 0 and I or L for 1. It reports false when it is not a code.
func NormalCode(typed string) (string, bool) {
	var b strings.Builder
	for _, r := range strings.ToUpper(typed) {
		switch {
		case r == '-' || r == ' ':
			continue
		case r == 'O':
			r = '0'
		case r == 'I' || r == 'L':
			r = '1'
		}
		if !strings.ContainsRune(crockford, r) {
			return "", false
		}
		b.WriteRune(r)
	}
	if b.Len() != 16 {
		return "", false
	}
	return b.String(), true
}

// codeKey is the key the proofs are made with: the SHA-256 of the code, which is all a server
// keeps of it.
func codeKey(code string) [32]byte { return sha256.Sum256([]byte(code)) }

func proof(key [32]byte, context string, binding []byte) []byte {
	m := hmac.New(sha256.New, key[:])
	m.Write([]byte(context))
	m.Write(binding)
	return m.Sum(nil)
}

// binding is the connection's exported keying material, which differs on each TLS connection.
func binding(cs *tls.ConnectionState) ([]byte, error) {
	if cs == nil || cs.Version != tls.VersionTLS13 {
		return nil, errors.New("pairing needs TLS 1.3")
	}
	return cs.ExportKeyingMaterial(exporterLabel, nil, 32)
}

// peerFingerprint is the fingerprint of the key the other side of a connection showed.
func peerFingerprint(cs *tls.ConnectionState) (string, bool) {
	if cs == nil || len(cs.PeerCertificates) == 0 {
		return "", false
	}
	return Fingerprint(cs.PeerCertificates[0]), true
}
