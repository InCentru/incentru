// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package identity holds what makes an agent this agent: its keys, its certificate and where it
// connects. It implements the identity rules of the protocol (enrolment, renewal with a fallback
// to the previous certificate) as changes to one value, State, which the Store writes to disk in
// a single atomic step.
package identity

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"slices"
	"time"
)

// Credential is a client key with the certificate issued for it, if any.
type Credential struct {
	// Key is the PKCS #8 encoding of an ECDSA P-256 private key.
	Key []byte `json:"key"`
	// CSR is the signing request that was sent for Key. It is kept so that a repeated request
	// is byte for byte the same.
	CSR []byte `json:"csr,omitempty"`
	// Chain is the certificate for Key, leaf first. Empty until one is issued.
	Chain [][]byte `json:"chain,omitempty"`
}

// State is everything the agent keeps about its identity.
type State struct {
	// URL is the control plane's base URL.
	URL string `json:"url"`
	// Name is the display name the agent enrolled with.
	Name string `json:"name"`
	// EncryptionKey is the PKCS #8 encoding of the ECDH P-256 key that secrets for this agent
	// are encrypted to. It outlives every certificate.
	EncryptionKey []byte `json:"encryption_key"`

	AgentID        string   `json:"agent_id,omitempty"`
	OrgID          string   `json:"org_id,omitempty"`
	StreamEndpoint string   `json:"stream_endpoint,omitempty"`
	ServerRoots    [][]byte `json:"server_roots,omitempty"`

	// Tags are the node's tags: the ones enrolment gave, then the latest Welcome's.
	Tags []string `json:"tags,omitempty"`
	// ImportDefault is whether credentials are imported by default, from the setup key.
	ImportDefault bool `json:"import_default,omitempty"`

	// AdmissionKey is the PKCS #8 encoding of the ECDSA P-256 key of the signing request the
	// agent enrolled with, kept after renewals. The node's admission (its setup key's proof)
	// covers that request, so other nodes can check what the node signs with it: the copies of
	// the org key it makes. Empty for an agent that enrolled before agents kept it.
	AdmissionKey []byte `json:"admission_key,omitempty"`
	// OrgKeyID is the id of the most recent org key this node created, restored or took as
	// genuine, and OrgKeyIDs the ids of the others. A node pinned to the administrators' keys
	// takes a later copy of any of these keys unsigned.
	OrgKeyID  string   `json:"org_key_id,omitempty"`
	OrgKeyIDs []string `json:"org_key_ids,omitempty"`
	// RetiredOrgKeyIDs are the org keys the organisation retired (RetireOrgKey). The node has
	// forgotten them and refuses every later copy of them.
	RetiredOrgKeyIDs []string `json:"retired_org_key_ids,omitempty"`

	// Current is the credential in use. Before enrolment completes it has no chain.
	Current Credential `json:"current"`
	// Next is a renewal in progress: a new key, and its certificate once issued.
	Next *Credential `json:"next,omitempty"`
}

// New prepares an identity for enrolment: fresh keys and the signing request to send. The state
// must be saved before the request is first sent, so that a later process repeats the same one.
func New(url, name string) (State, error) {
	encryption, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return State{}, err
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(encryption)
	if err != nil {
		return State{}, err
	}
	current, err := newCredential()
	if err != nil {
		return State{}, err
	}
	return State{URL: url, Name: name, EncryptionKey: encoded, Current: current, AdmissionKey: current.Key}, nil
}

// AdmissionSigner is the key of the signing request the agent enrolled with (AdmissionKey).
func (s State) AdmissionSigner() (*ecdsa.PrivateKey, error) {
	if len(s.AdmissionKey) == 0 {
		return nil, errors.New("this agent enrolled before agents kept their admission key")
	}
	key, err := x509.ParsePKCS8PrivateKey(s.AdmissionKey)
	if err != nil {
		return nil, fmt.Errorf("admission key: %w", err)
	}
	private, ok := key.(*ecdsa.PrivateKey)
	if !ok || private.Curve != elliptic.P256() {
		return nil, errors.New("admission key: not an ECDSA P-256 key")
	}
	return private, nil
}

func newCredential() (Credential, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Credential{}, err
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return Credential{}, err
	}
	// The subject is left empty: the certificate's subject is chosen by the issuer.
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
	if err != nil {
		return Credential{}, err
	}
	return Credential{Key: encoded, CSR: csr}, nil
}

// KnowsOrgKey reports whether id names an org key this node created, restored or took as
// genuine.
func (s State) KnowsOrgKey(id string) bool {
	if id == "" {
		return false
	}
	return id == s.OrgKeyID || slices.Contains(s.OrgKeyIDs, id)
}

// RetiredOrgKey reports whether id names an org key the organisation retired.
func (s State) RetiredOrgKey(id string) bool {
	return id != "" && slices.Contains(s.RetiredOrgKeyIDs, id)
}

// Enrolled reports whether the agent has a certificate.
func (s State) Enrolled() bool { return len(s.Current.Chain) > 0 }

// EncryptionPublicKey returns the SubjectPublicKeyInfo of the encryption key.
func (s State) EncryptionPublicKey() ([]byte, error) {
	private, err := s.encryptionKey()
	if err != nil {
		return nil, err
	}
	return x509.MarshalPKIXPublicKey(private.PublicKey())
}

// EncryptionPrivateKey is the agent's encryption key, which opens values sealed to it.
func (s State) EncryptionPrivateKey() (*ecdh.PrivateKey, error) { return s.encryptionKey() }

// encryptionKey decodes the encryption key. PKCS #8 has one encoding for a P-256 key whatever it
// is used for, and the standard library reads it back as an ECDSA key.
func (s State) encryptionKey() (*ecdh.PrivateKey, error) {
	key, err := x509.ParsePKCS8PrivateKey(s.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("encryption key: %w", err)
	}
	switch private := key.(type) {
	case *ecdh.PrivateKey:
		if private.Curve() == ecdh.P256() {
			return private, nil
		}
	case *ecdsa.PrivateKey:
		if private.Curve == elliptic.P256() {
			return private.ECDH()
		}
	}
	return nil, errors.New("encryption key: not a P-256 key")
}

// Enrolment is the control plane's answer to an enrolment request.
type Enrolment struct {
	AgentID        string
	OrgID          string
	Chain          [][]byte
	ServerRoots    [][]byte
	StreamEndpoint string
	Tags           []string
	ImportDefault  bool
	// Locks are the lock names the setup key adds. They are not kept in State: the caller saves
	// them with the node's locks.
	Locks []string
}

// AcceptEnrolment completes enrolment. It refuses an answer whose certificate is not for this
// agent's key, does not name the agent, or is not valid at now, and one that names no stream
// endpoint: the stream is not assumed to be served where enrolment was.
func (s State) AcceptEnrolment(e Enrolment, now time.Time) (State, error) {
	if s.Enrolled() {
		return s, errors.New("already enrolled")
	}
	if e.AgentID == "" || e.OrgID == "" {
		return s, errors.New("the answer names no agent or organisation")
	}
	if err := checkLeaf(e.Chain, s.Current.Key, e.AgentID, now); err != nil {
		return s, err
	}
	if e.StreamEndpoint == "" {
		return s, errors.New("the answer names no stream endpoint")
	}
	s.AgentID, s.OrgID = e.AgentID, e.OrgID
	s.StreamEndpoint = e.StreamEndpoint
	s.ServerRoots = e.ServerRoots
	s.Tags, s.ImportDefault = e.Tags, e.ImportDefault
	s.Current.Chain = e.Chain
	return s, nil
}

// BeginRenewal starts a renewal with a new key, or returns the one already in progress: the
// request for it is repeated unchanged until its certificate arrives.
func (s State) BeginRenewal() (State, error) {
	if !s.Enrolled() {
		return s, errors.New("not enrolled")
	}
	if s.Next != nil {
		return s, nil
	}
	next, err := newCredential()
	if err != nil {
		return s, err
	}
	s.Next = &next
	return s, nil
}

// ErrOtherKey means a certificate arrived that is not for the key of the renewal in progress.
// The protocol says to ignore it.
var ErrOtherKey = errors.New("the certificate is not for the key that was requested")

// AcceptCertificate stores the certificate issued for the renewal in progress. The previous
// credential stays in place until Promote.
func (s State) AcceptCertificate(chain [][]byte, now time.Time) (State, error) {
	if s.Next == nil {
		return s, ErrOtherKey
	}
	if err := checkLeaf(chain, s.Next.Key, s.AgentID, now); err != nil {
		return s, err
	}
	next := *s.Next
	next.Chain = chain
	s.Next = &next
	return s, nil
}

// Trying reports whether the credential to connect with is a new one that the control plane has
// not accepted yet.
func (s State) Trying() bool { return s.Next != nil && len(s.Next.Chain) > 0 }

// Promote makes the new credential the current one. Call it once a stream opened with the new
// credential has been welcomed.
func (s State) Promote() State {
	if s.Trying() {
		s.Current, s.Next = *s.Next, nil
	}
	return s
}

// Discard drops the new credential and goes back to the previous one. Call it when the new one
// is refused.
func (s State) Discard() State {
	s.Next = nil
	return s
}

// AdoptRoots replaces the roots trusted for control plane endpoints. Call it only after a
// connection has verified under them.
func (s State) AdoptRoots(roots [][]byte) State {
	s.ServerRoots = roots
	return s
}

// ClientCertificate returns the credential to connect with: the new one while it is being
// tried, otherwise the current one.
func (s State) ClientCertificate() (tls.Certificate, error) {
	credential := s.Current
	if s.Trying() {
		credential = *s.Next
	}
	if len(credential.Chain) == 0 {
		return tls.Certificate{}, errors.New("not enrolled")
	}
	key, err := x509.ParsePKCS8PrivateKey(credential.Key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("client key: %w", err)
	}
	leaf, err := x509.ParseCertificate(credential.Chain[0])
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("client certificate: %w", err)
	}
	return tls.Certificate{Certificate: credential.Chain, PrivateKey: key, Leaf: leaf}, nil
}

// RootPool returns the roots to verify control plane endpoints with, or nil for the system
// roots.
func (s State) RootPool() (*x509.CertPool, error) {
	if len(s.ServerRoots) == 0 {
		return nil, nil
	}
	pool := x509.NewCertPool()
	for _, der := range s.ServerRoots {
		root, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("server root: %w", err)
		}
		pool.AddCert(root)
	}
	return pool, nil
}

// Validity returns the validity period of the current certificate.
func (s State) Validity() (notBefore, notAfter time.Time, err error) {
	if !s.Enrolled() {
		return time.Time{}, time.Time{}, errors.New("not enrolled")
	}
	leaf, err := x509.ParseCertificate(s.Current.Chain[0])
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return leaf.NotBefore, leaf.NotAfter, nil
}

// Expired reports whether the current certificate is no longer valid at now.
func (s State) Expired(now time.Time) bool {
	_, notAfter, err := s.Validity()
	return err != nil || now.After(notAfter)
}

// RenewalDue reports whether a third or less of the current certificate's lifetime remains.
func (s State) RenewalDue(now time.Time) bool {
	notBefore, notAfter, err := s.Validity()
	if err != nil {
		return false
	}
	return notAfter.Sub(now) <= notAfter.Sub(notBefore)/3
}

// checkLeaf verifies that the first certificate of chain carries the public key of the PKCS #8
// private key, has agentID as its subject common name and is valid at now.
func checkLeaf(chain [][]byte, privateKey []byte, agentID string, now time.Time) error {
	if len(chain) == 0 {
		return errors.New("the answer carries no certificate")
	}
	leaf, err := x509.ParseCertificate(chain[0])
	if err != nil {
		return fmt.Errorf("the certificate cannot be read: %w", err)
	}
	for _, der := range chain[1:] {
		if _, err := x509.ParseCertificate(der); err != nil {
			return fmt.Errorf("an intermediate certificate cannot be read: %w", err)
		}
	}
	key, err := x509.ParsePKCS8PrivateKey(privateKey)
	if err != nil {
		return fmt.Errorf("client key: %w", err)
	}
	private, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return errors.New("client key: not an ECDSA key")
	}
	want, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	if err != nil {
		return err
	}
	if !bytes.Equal(leaf.RawSubjectPublicKeyInfo, want) {
		return ErrOtherKey
	}
	if leaf.Subject.CommonName != agentID {
		return fmt.Errorf("the certificate names %q, not this agent (%q)",
			leaf.Subject.CommonName, agentID)
	}
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return fmt.Errorf("the certificate is not valid now: it is valid from %s to %s and "+
			"this machine's clock reads %s",
			leaf.NotBefore.UTC().Format(time.RFC3339), leaf.NotAfter.UTC().Format(time.RFC3339),
			now.UTC().Format(time.RFC3339))
	}
	return nil
}

// StreamTLS is the TLS this agent speaks on the stream: its own certificate (the one being tried,
// during a renewal), checked against the server roots it holds, for the server serverName.
func (s State) StreamTLS(serverName string) (*tls.Config, error) {
	cert, err := s.ClientCertificate()
	if err != nil {
		return nil, err
	}
	roots, err := s.RootPool()
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}, RootCAs: roots,
		ServerName: serverName,
	}, nil
}

// Reaches reports whether a TLS handshake to endpoint (host:port) succeeds with cfg, the server
// named by endpoint's host. A control plane that gives a new stream address is believed only
// once it does: an address the agent cannot reach, or a server its roots do not trust, is never
// adopted.
func Reaches(ctx context.Context, endpoint string, cfg *tls.Config) error {
	host, _, err := net.SplitHostPort(endpoint)
	if err != nil {
		return fmt.Errorf("stream endpoint %q: %w", endpoint, err)
	}
	if host == "" {
		return fmt.Errorf("stream endpoint %q has no host", endpoint)
	}
	c := cfg.Clone()
	c.ServerName = host
	c.NextProtos = []string{"h2"}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 10 * time.Second}, Config: c}
	conn, err := d.DialContext(ctx, "tcp", endpoint)
	if err != nil {
		return err
	}
	return conn.Close()
}
