// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package identity

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)

// issuer is a throwaway certificate authority for the tests.
type issuer struct {
	t    *testing.T
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
}

func newIssuer(t *testing.T) *issuer {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test issuer"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &issuer{t: t, key: key, cert: cert}
}

// sign issues a client certificate for the key of csr, as an issuer does: the subject comes
// from the issuer, never from the request.
func (i *issuer) sign(csr []byte, commonName string, notBefore, notAfter time.Time) []byte {
	i.t.Helper()
	request, err := x509.ParseCertificateRequest(csr)
	if err != nil {
		i.t.Fatal(err)
	}
	if err := request.CheckSignature(); err != nil {
		i.t.Fatalf("the signing request is not signed by its own key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, i.cert, request.PublicKey, i.key)
	if err != nil {
		i.t.Fatal(err)
	}
	return der
}

func (i *issuer) valid(csr []byte, commonName string) []byte {
	return i.sign(csr, commonName, now.Add(-time.Minute), now.Add(90*time.Minute))
}

func enrolled(t *testing.T, ca *issuer) State {
	t.Helper()
	state, err := New("https://cp.example.test", "host-1")
	if err != nil {
		t.Fatal(err)
	}
	state, err = state.AcceptEnrolment(Enrolment{
		AgentID:        "agt_1",
		OrgID:          "7",
		Chain:          [][]byte{ca.valid(state.Current.CSR, "agt_1")},
		StreamEndpoint: "agents.example.test:443",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestNewPreparesKeysAndARequest(t *testing.T) {
	state, err := New("https://cp.example.test", "host-1")
	if err != nil {
		t.Fatal(err)
	}
	if state.Enrolled() {
		t.Error("a new identity claims to be enrolled")
	}
	if _, err := state.ClientCertificate(); err == nil {
		t.Error("a new identity offers a client certificate")
	}

	request, err := x509.ParseCertificateRequest(state.Current.CSR)
	if err != nil {
		t.Fatal(err)
	}
	if err := request.CheckSignature(); err != nil {
		t.Errorf("the request is not signed by its key: %v", err)
	}
	public, ok := request.PublicKey.(*ecdsa.PublicKey)
	if !ok || public.Curve != elliptic.P256() {
		t.Errorf("the request's key is %T, want ECDSA P-256", request.PublicKey)
	}
	if request.Subject.String() != "" {
		t.Errorf("the request names a subject: %q", request.Subject)
	}

	spki, err := state.EncryptionPublicKey()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		t.Fatal(err)
	}
	// An ECDH key on P-256 is encoded as an EC public key; it must convert to ECDH.
	encryption, ok := parsed.(*ecdsa.PublicKey)
	if !ok {
		t.Fatalf("the encryption key is %T", parsed)
	}
	if converted, err := encryption.ECDH(); err != nil || converted.Curve() != ecdh.P256() {
		t.Errorf("the encryption key is not usable for ECDH P-256: %v", err)
	}

	other, err := New("https://cp.example.test", "host-1")
	if err != nil {
		t.Fatal(err)
	}
	if string(other.Current.Key) == string(state.Current.Key) ||
		string(other.EncryptionKey) == string(state.EncryptionKey) {
		t.Error("two identities share a key")
	}
	if string(state.Current.Key) == string(state.EncryptionKey) {
		t.Error("the encryption key is the certificate's key")
	}
}

func TestAcceptEnrolment(t *testing.T) {
	ca := newIssuer(t)
	fresh, err := New("https://cp.example.test", "host-1")
	if err != nil {
		t.Fatal(err)
	}
	someoneElse, err := New("https://cp.example.test", "host-2")
	if err != nil {
		t.Fatal(err)
	}
	good := ca.valid(fresh.Current.CSR, "agt_1")

	state, err := fresh.AcceptEnrolment(Enrolment{
		AgentID:        "agt_1",
		OrgID:          "7",
		Chain:          [][]byte{good, ca.cert.Raw},
		ServerRoots:    [][]byte{ca.cert.Raw},
		StreamEndpoint: "agents.example.test:443",
		Tags:           []string{"office"},
		ImportDefault:  true,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Enrolled() || state.AgentID != "agt_1" || state.OrgID != "7" ||
		state.StreamEndpoint != "agents.example.test:443" || len(state.ServerRoots) != 1 ||
		len(state.Tags) != 1 || state.Tags[0] != "office" || !state.ImportDefault {
		t.Errorf("enrolment stored as %+v", state)
	}
	if fresh.Enrolled() {
		t.Error("accepting changed the state it was called on")
	}

	refused := []struct {
		name string
		e    Enrolment
		says string
	}{
		{"no certificate", Enrolment{AgentID: "agt_1", OrgID: "7"}, "no certificate"},
		{"no agent id", Enrolment{OrgID: "7", Chain: [][]byte{good}}, "names no agent"},
		{"no organisation", Enrolment{AgentID: "agt_1", Chain: [][]byte{good}}, "names no agent"},
		{"no stream endpoint", Enrolment{AgentID: "agt_1", OrgID: "7", Chain: [][]byte{good}},
			"stream endpoint"},
		{
			"certificate for another key",
			Enrolment{AgentID: "agt_1", OrgID: "7",
				Chain: [][]byte{ca.valid(someoneElse.Current.CSR, "agt_1")}},
			"not for the key",
		},
		{
			"certificate names another agent",
			Enrolment{AgentID: "agt_1", OrgID: "7",
				Chain: [][]byte{ca.valid(fresh.Current.CSR, "agt_2")}},
			`names "agt_2"`,
		},
		{
			"already expired",
			Enrolment{AgentID: "agt_1", OrgID: "7", Chain: [][]byte{
				ca.sign(fresh.Current.CSR, "agt_1", now.Add(-2*time.Hour), now.Add(-time.Hour))}},
			"not valid now",
		},
		{
			"not valid yet",
			Enrolment{AgentID: "agt_1", OrgID: "7", Chain: [][]byte{
				ca.sign(fresh.Current.CSR, "agt_1", now.Add(time.Hour), now.Add(2*time.Hour))}},
			"not valid now",
		},
		{
			"unreadable intermediate",
			Enrolment{AgentID: "agt_1", OrgID: "7", Chain: [][]byte{good, []byte("junk")}},
			"intermediate",
		},
		{
			"unreadable leaf",
			Enrolment{AgentID: "agt_1", OrgID: "7", Chain: [][]byte{[]byte("junk")}},
			"cannot be read",
		},
	}
	for _, c := range refused {
		t.Run(c.name, func(t *testing.T) {
			got, err := fresh.AcceptEnrolment(c.e, now)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), c.says) {
				t.Errorf("message %q does not mention %q", err, c.says)
			}
			if got.Enrolled() || got.AgentID != "" {
				t.Errorf("a refused answer was stored: %+v", got)
			}
		})
	}

	if _, err := state.AcceptEnrolment(Enrolment{AgentID: "agt_9", OrgID: "7",
		Chain: [][]byte{ca.valid(state.Current.CSR, "agt_9")}}, now); err == nil {
		t.Error("an enrolled agent accepted a second enrolment")
	}
}

func TestRenewalKeepsThePreviousCredentialUntilTheNewOneIsWelcomed(t *testing.T) {
	ca := newIssuer(t)
	state := enrolled(t, ca)
	before, err := state.ClientCertificate()
	if err != nil {
		t.Fatal(err)
	}

	renewing, err := state.BeginRenewal()
	if err != nil {
		t.Fatal(err)
	}
	if renewing.Next == nil || string(renewing.Next.Key) == string(renewing.Current.Key) {
		t.Fatal("renewal did not generate a new key")
	}
	// Asking again repeats the same request instead of starting over.
	again, err := renewing.BeginRenewal()
	if err != nil {
		t.Fatal(err)
	}
	if string(again.Next.CSR) != string(renewing.Next.CSR) {
		t.Error("a second request during a renewal carries a different signing request")
	}
	// Until the certificate arrives the agent keeps connecting with the current one.
	if renewing.Trying() {
		t.Error("the new key is used before it has a certificate")
	}
	if got, _ := renewing.ClientCertificate(); string(got.Certificate[0]) != string(before.Certificate[0]) {
		t.Error("the certificate in use changed before the new one arrived")
	}

	// A certificate for any other key is ignored, as are ones that fail the usual checks.
	stranger, _ := New("https://cp.example.test", "x")
	for name, chain := range map[string][][]byte{
		"another key":   {ca.valid(stranger.Current.CSR, "agt_1")},
		"the old key":   {ca.valid(renewing.Current.CSR, "agt_1")},
		"another agent": {ca.valid(renewing.Next.CSR, "agt_2")},
		"expired": {ca.sign(renewing.Next.CSR, "agt_1",
			now.Add(-2*time.Hour), now.Add(-time.Hour))},
	} {
		got, err := renewing.AcceptCertificate(chain, now)
		if err == nil || got.Trying() {
			t.Errorf("%s: accepted", name)
		}
		if (name == "another key" || name == "the old key") && !errors.Is(err, ErrOtherKey) {
			t.Errorf("%s: got %v, want ErrOtherKey", name, err)
		}
	}
	if _, err := state.AcceptCertificate([][]byte{ca.valid(state.Current.CSR, "agt_1")}, now); !errors.Is(err, ErrOtherKey) {
		t.Errorf("a certificate nobody asked for: got %v, want ErrOtherKey", err)
	}

	issued := ca.valid(renewing.Next.CSR, "agt_1")
	trying, err := renewing.AcceptCertificate([][]byte{issued}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !trying.Trying() {
		t.Fatal("the new certificate is not being tried")
	}
	if got, _ := trying.ClientCertificate(); string(got.Certificate[0]) != string(issued) {
		t.Error("the agent does not connect with the new certificate")
	}
	if string(trying.Current.Chain[0]) != string(before.Certificate[0]) {
		t.Error("the previous certificate was dropped before the new one was welcomed")
	}

	// Refused: back to the previous credential, nothing lost.
	back := trying.Discard()
	if back.Trying() || back.Next != nil {
		t.Error("the refused credential was kept")
	}
	if got, _ := back.ClientCertificate(); string(got.Certificate[0]) != string(before.Certificate[0]) {
		t.Error("the agent did not go back to the previous certificate")
	}

	// Welcomed: the new credential replaces the old one.
	promoted := trying.Promote()
	if promoted.Next != nil || string(promoted.Current.Chain[0]) != string(issued) {
		t.Error("the welcomed credential did not become the current one")
	}
	// Promote does nothing while there is nothing to promote.
	if got := renewing.Promote(); got.Next == nil || string(got.Current.Key) != string(renewing.Current.Key) {
		t.Error("a renewal without a certificate was promoted")
	}

	if _, err := (State{}).BeginRenewal(); err == nil {
		t.Error("an agent that is not enrolled started a renewal")
	}
}

func TestClientCertificateCompletesAMutualTLSHandshake(t *testing.T) {
	ca := newIssuer(t)
	state := enrolled(t, ca)
	client, err := state.ClientCertificate()
	if err != nil {
		t.Fatal(err)
	}

	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "server"},
		DNSNames:     []string{"cp.example.test"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, template, ca.cert, &serverKey.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca.cert)

	// A real TCP connection: an in-memory pipe has no buffer, and the server's post-handshake
	// messages would block against a client that is not reading yet.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	// The certificates' validity is fixed around `now`, not the wall clock.
	clock := func() time.Time { return now }
	type accepted struct {
		conn *tls.Conn
		err  error
	}
	done := make(chan accepted, 1)
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			done <- accepted{err: err}
			return
		}
		server := tls.Server(raw, &tls.Config{
			Certificates: []tls.Certificate{{Certificate: [][]byte{serverDER}, PrivateKey: serverKey}},
			ClientAuth:   tls.RequireAndVerifyClientCert,
			ClientCAs:    roots,
			Time:         clock,
		})
		_ = server.SetDeadline(time.Now().Add(10 * time.Second))
		done <- accepted{conn: server, err: server.Handshake()}
	}()

	pool, err := state.AdoptRoots([][]byte{ca.cert.Raw}).RootPool()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := net.DialTimeout("tcp", listener.Addr().String(), 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	conn := tls.Client(raw, &tls.Config{
		Certificates: []tls.Certificate{client},
		RootCAs:      pool,
		ServerName:   "cp.example.test",
		Time:         clock,
	})
	if err := conn.Handshake(); err != nil {
		t.Fatalf("client handshake: %v", err)
	}
	result := <-done
	if result.err != nil {
		t.Fatalf("server handshake: %v", result.err)
	}
	server := result.conn
	defer server.Close()
	peers := server.ConnectionState().PeerCertificates
	if len(peers) == 0 || peers[0].Subject.CommonName != "agt_1" {
		t.Errorf("the server saw %v, want the agent's certificate", peers)
	}
}

func TestRootPool(t *testing.T) {
	ca := newIssuer(t)
	state := enrolled(t, ca)
	if pool, err := state.RootPool(); err != nil || pool != nil {
		t.Errorf("no roots given: got %v, %v; want the system roots (nil)", pool, err)
	}
	if _, err := state.AdoptRoots([][]byte{[]byte("junk")}).RootPool(); err == nil {
		t.Error("an unreadable root was accepted")
	}
}

func TestExpiryAndRenewalTiming(t *testing.T) {
	ca := newIssuer(t)
	fresh, err := New("https://cp.example.test", "host-1")
	if err != nil {
		t.Fatal(err)
	}
	issuedAt := now.Add(-time.Minute)
	// Valid for 90 minutes: renewal falls due when 30 minutes remain.
	state, err := fresh.AcceptEnrolment(Enrolment{AgentID: "agt_1", OrgID: "7",
		StreamEndpoint: "agents.example.test:443",
		Chain:          [][]byte{ca.sign(fresh.Current.CSR, "agt_1", issuedAt, issuedAt.Add(90*time.Minute))}}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		at           time.Duration // after issue
		due, expired bool
	}{
		{1 * time.Minute, false, false},
		{59 * time.Minute, false, false},
		{60 * time.Minute, true, false},
		{89 * time.Minute, true, false},
		{91 * time.Minute, true, true},
	} {
		at := issuedAt.Add(c.at)
		if got := state.RenewalDue(at); got != c.due {
			t.Errorf("%v after issue: RenewalDue = %v, want %v", c.at, got, c.due)
		}
		if got := state.Expired(at); got != c.expired {
			t.Errorf("%v after issue: Expired = %v, want %v", c.at, got, c.expired)
		}
	}
	if fresh.RenewalDue(now) {
		t.Error("an agent with no certificate wants a renewal")
	}
	if !fresh.Expired(now) {
		t.Error("an agent with no certificate is not treated as unable to connect")
	}
}

// A server on 127.0.0.1 with a certificate from ca, accepting this agent's certificate.
func tlsServer(t *testing.T, ca *issuer, trusted *x509.CertPool) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		Subject:      pkix.Name{CommonName: "edge"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    trusted,
		Time:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.(*tls.Conn).Handshake()
			_ = conn.Close()
		}
	}()
	return listener.Addr().String()
}

func TestANewStreamAddressIsBelievedOnlyWhenItsServerIsTrusted(t *testing.T) {
	ca := newIssuer(t)
	state := enrolled(t, ca).AdoptRoots([][]byte{ca.cert.Raw})
	roots := x509.NewCertPool()
	roots.AddCert(ca.cert)
	cfg, err := state.StreamTLS("")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Time = func() time.Time { return now }
	ctx := context.Background()

	if err := Reaches(ctx, tlsServer(t, ca, roots), cfg); err != nil {
		t.Fatalf("the edge this agent trusts: %v", err)
	}
	// A server whose certificate another CA signed is not this control plane's edge.
	if err := Reaches(ctx, tlsServer(t, newIssuer(t), roots), cfg); err == nil {
		t.Fatal("an untrusted server was believed")
	}
	// Nothing listening: the address in use is kept.
	if err := Reaches(ctx, "127.0.0.1:1", cfg); err == nil {
		t.Fatal("an unreachable address was believed")
	}
}
