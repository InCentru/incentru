// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// testCA is a certificate authority that exists only for one test.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newTestCA(t *testing.T) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Example Test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &testCA{cert: cert, key: key, pool: pool}
}

// issue makes a server certificate for the given host names.
func (ca *testCA) issue(t *testing.T, names ...string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: names[0]},
		DNSNames: names, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// fakeRelay listens on a loopback port and hands every connection to serve.
func fakeRelay(t *testing.T, serve func(net.Conn)) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				serve(c)
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// dialTo connects to the fake relay whatever the host name, so the tests can use names a
// certificate is issued for.
func dialTo(port int) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+strconv.Itoa(port))
	}
}

// scriptedRelay speaks enough SMTP for the connector: it offers STARTTLS when it has a
// certificate and is not on implicit TLS, offers AUTH PLAIN when authReply is set, and records the
// commands it receives.
type scriptedRelay struct {
	cert          *tls.Certificate
	implicit      bool
	authReply     string
	afterStartTLS string // the answer to the client's TLS hello after STARTTLS, in place of TLS

	mu   sync.Mutex
	seen []string
}

func (r *scriptedRelay) commands() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.seen...)
}

func (r *scriptedRelay) serve(c net.Conn) {
	secure := false
	if r.implicit {
		tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{*r.cert}})
		if tc.Handshake() != nil {
			return
		}
		c, secure = tc, true
	}
	_, _ = io.WriteString(c, "220 relay.example.org ready\r\n")
	br := bufio.NewReader(c)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.Fields(line + " x")[0])
		r.mu.Lock()
		r.seen = append(r.seen, cmd)
		r.mu.Unlock()
		switch cmd {
		case "EHLO":
			reply := "250-relay.example.org\r\n"
			if r.cert != nil && !secure {
				reply += "250-STARTTLS\r\n"
			}
			if r.authReply != "" {
				reply += "250-AUTH PLAIN\r\n"
			}
			_, _ = io.WriteString(c, reply+"250 8BITMIME\r\n")
		case "STARTTLS":
			if r.cert == nil || secure {
				_, _ = io.WriteString(c, "502 not offered\r\n")
				continue
			}
			_, _ = io.WriteString(c, "220 go ahead\r\n")
			if r.afterStartTLS != "" {
				_, _ = br.ReadByte()
				_, _ = io.WriteString(c, r.afterStartTLS)
				_, _ = io.Copy(io.Discard, c)
				return
			}
			tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{*r.cert}})
			if tc.Handshake() != nil {
				return
			}
			c, br, secure = tc, bufio.NewReader(tc), true
		case "AUTH":
			_, _ = io.WriteString(c, r.authReply+"\r\n")
		case "QUIT":
			_, _ = io.WriteString(c, "221 bye\r\n")
			return
		default:
			_, _ = io.WriteString(c, "250 ok\r\n")
		}
	}
}

func wantSMTPError(t *testing.T, err error, code agentv2.ErrorCode, text string) {
	t.Helper()
	e, ok := err.(*Error)
	if !ok || e.Code != code || !e.NoSideEffects || !strings.Contains(e.Message, text) {
		t.Fatalf("want %v %q, got %v", code, text, err)
	}
}

func refuseDial(t *testing.T) func(context.Context, string, string) (net.Conn, error) {
	return func(context.Context, string, string) (net.Conn, error) {
		t.Error("the connector dialed the relay")
		return nil, io.EOF
	}
}

func TestSMTPRefusesAnUnknownSecurityMode(t *testing.T) {
	_, err := SMTP{Dial: refuseDial(t)}.Test(context.Background(),
		map[string]any{"host": "mail.example.org", "security": "ssl"})
	wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "security must be")
}

func TestSMTPRefusesALoginWithoutEncryption(t *testing.T) {
	_, err := SMTP{Dial: refuseDial(t)}.Test(context.Background(), map[string]any{"host": "127.0.0.1",
		"security": "none", "username": "mailer", "password": "test-smtp-pass"})
	wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, "encrypted connection")
}

func TestSMTPStopsWhenTheRelayOffersNoSTARTTLS(t *testing.T) {
	relay := &scriptedRelay{authReply: "235 ok"}
	port := fakeRelay(t, relay.serve)
	_, err := SMTP{Dial: dialTo(port)}.Invoke(context.Background(), Call{Action: "send",
		Connection: map[string]any{"host": "mail.example.org", "from_address": "it@example.org",
			"username": "mailer", "password": "test-smtp-pass"},
		Input: map[string]any{"to": "ann@example.org", "subject": "Hello", "body": "Hi"}})
	wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "did not complete STARTTLS")
	for _, cmd := range relay.commands() {
		if cmd == "AUTH" || cmd == "MAIL" {
			t.Fatalf("the relay received %s without encryption", cmd)
		}
	}
}

func TestSMTPGivesUpOnASilentRelay(t *testing.T) {
	port := fakeRelay(t, func(c net.Conn) { _, _ = io.Copy(io.Discard, c) })
	for _, security := range []string{"none", "tls", "starttls"} {
		t.Run(security, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			start := time.Now()
			_, err := SMTP{Dial: dialTo(port)}.Test(ctx,
				map[string]any{"host": "mail.example.org", "security": security})
			wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "cannot reach")
			if time.Since(start) > 5*time.Second {
				t.Fatalf("gave up after %v", time.Since(start))
			}
		})
	}
}

func TestSMTPReportsAFailedHandshake(t *testing.T) {
	ca := newTestCA(t)
	cert := ca.issue(t, "mail.example.org")
	plain := fakeRelay(t, (&scriptedRelay{}).serve)
	_, err := SMTP{Dial: dialTo(plain), RootCAs: ca.pool}.Test(context.Background(),
		map[string]any{"host": "mail.example.org", "security": "tls"})
	wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "cannot reach")

	garbled := fakeRelay(t, (&scriptedRelay{cert: &cert, afterStartTLS: "this is not TLS\r\n"}).serve)
	_, err = SMTP{Dial: dialTo(garbled), RootCAs: ca.pool}.Test(context.Background(),
		map[string]any{"host": "mail.example.org", "security": "starttls"})
	wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "did not complete STARTTLS")
}

func TestSMTPChecksTheRelayCertificate(t *testing.T) {
	ca := newTestCA(t)
	right := ca.issue(t, "mail.example.org")
	wrongName := ca.issue(t, "other.example.org")
	for _, security := range []string{"tls", "starttls"} {
		for _, tc := range []struct {
			name  string
			cert  tls.Certificate
			roots *x509.CertPool
			ok    bool
		}{
			{"trusted", right, ca.pool, true},
			{"unknown authority", right, nil, false},
			{"wrong host name", wrongName, ca.pool, false},
		} {
			t.Run(security+"/"+tc.name, func(t *testing.T) {
				relay := &scriptedRelay{cert: &tc.cert, implicit: security == "tls", authReply: "235 ok"}
				port := fakeRelay(t, relay.serve)
				out, err := SMTP{Dial: dialTo(port), RootCAs: tc.roots}.Test(context.Background(),
					map[string]any{"host": "mail.example.org", "security": security,
						"username": "mailer", "password": "test-smtp-pass"})
				if tc.ok {
					if err != nil {
						t.Fatal(err)
					}
					if checks := out["checks"].([]any); len(checks) != 2 {
						t.Fatalf("checks: %v", checks)
					}
					return
				}
				wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_UNREACHABLE,
					"certificate is not trusted for mail.example.org")
				for _, cmd := range relay.commands() {
					if cmd == "AUTH" {
						t.Fatal("the login went to an untrusted relay")
					}
				}
			})
		}
	}
}

func TestSMTPKeepsTheRelaysWordsOut(t *testing.T) {
	ca := newTestCA(t)
	cert := ca.issue(t, "mail.example.org")
	relay := &scriptedRelay{cert: &cert, implicit: true,
		authReply: "535 5.7.8 bad password for mailer test-smtp-pass"}
	port := fakeRelay(t, relay.serve)
	_, err := SMTP{Dial: dialTo(port), RootCAs: ca.pool}.Test(context.Background(),
		map[string]any{"host": "mail.example.org", "security": "tls",
			"username": "mailer", "password": "test-smtp-pass"})
	wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, "refused the login")
	if msg := err.Error(); strings.Contains(msg, "test-smtp-pass") || strings.Contains(msg, "535") {
		t.Fatalf("the error repeats the relay: %q", msg)
	}
}

// Against relays that require encryption and a login. INCENTRU_TEST_SMTP_TLS holds JSON:
//
//	{"ca": "<CA certificate file>", "starttls": "host:smtp-port:api-port",
//	 "tls": "host:smtp-port:api-port", "username": "...", "password": "..."}
//
// The relays' certificate is issued by that CA for the name localhost. The connectors job in
// .github/workflows/ci.yml shows how to start them with Mailpit.
type smtpTLSSpec struct {
	CA, STARTTLS, TLS, Username, Password string
}

func smtpTLSRelays(t *testing.T) (smtpTLSSpec, *x509.CertPool) {
	t.Helper()
	raw := os.Getenv("INCENTRU_TEST_SMTP_TLS")
	if raw == "" {
		t.Skip("INCENTRU_TEST_SMTP_TLS is not set")
	}
	var spec smtpTLSSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		t.Fatal(err)
	}
	pem, err := os.ReadFile(spec.CA)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("no certificate in the CA file")
	}
	return spec, pool
}

// smtpTLSModes gives, for each security mode, the relay's SMTP port and its API address.
func smtpTLSModes(spec smtpTLSSpec) []struct{ security, port, api string } {
	var out []struct{ security, port, api string }
	for _, m := range [][2]string{{"starttls", spec.STARTTLS}, {"tls", spec.TLS}} {
		p := strings.Split(m[1], ":")
		out = append(out, struct{ security, port, api string }{m[0], p[1], p[0] + ":" + p[2]})
	}
	return out
}

func smtpSend(s SMTP, conn map[string]any, subject string) error {
	_, err := s.Invoke(context.Background(), Call{Action: "send", Connection: conn, Input: map[string]any{
		"to": "ann@example.org", "subject": subject, "body": "Your account is ready."}})
	return err
}

func TestSMTPSendsThroughEncryptionWithALogin(t *testing.T) {
	spec, pool := smtpTLSRelays(t)
	for _, m := range smtpTLSModes(spec) {
		t.Run(m.security, func(t *testing.T) {
			port, _ := strconv.Atoi(m.port)
			conn := map[string]any{"host": "localhost", "port": float64(port), "security": m.security,
				"username": spec.Username, "password": spec.Password, "from_address": "it@example.org"}
			s := SMTP{Dial: GuardedDial, RootCAs: pool}
			subject := "Welcome over " + m.security + " " + strconv.Itoa(os.Getpid())
			if err := smtpSend(s, conn, subject); err != nil {
				t.Fatal(err)
			}
			if n := len(mailpitMessages(t, m.api, subject)); n != 1 {
				t.Fatalf("the relay holds %d messages", n)
			}
			out, err := s.Test(context.Background(), conn)
			if err != nil {
				t.Fatal(err)
			}
			if checks := out["checks"].([]any); len(checks) != 2 ||
				checks[1].(map[string]any)["title"] != "Signed in as "+spec.Username {
				t.Fatalf("checks: %v", checks)
			}
		})
	}
}

func TestSMTPRefusesABadCertificateAgainstMailpit(t *testing.T) {
	spec, pool := smtpTLSRelays(t)
	for _, m := range smtpTLSModes(spec) {
		for _, tc := range []struct {
			name, host string
			roots      *x509.CertPool
		}{
			{"unknown authority", "localhost", nil},
			{"wrong host name", "127.0.0.1", pool},
		} {
			t.Run(m.security+"/"+tc.name, func(t *testing.T) {
				port, _ := strconv.Atoi(m.port)
				conn := map[string]any{"host": tc.host, "port": float64(port), "security": m.security,
					"username": spec.Username, "password": spec.Password, "from_address": "it@example.org"}
				subject := "Untrusted " + m.security + " " + tc.name + " " + strconv.Itoa(os.Getpid())
				err := smtpSend(SMTP{Dial: GuardedDial, RootCAs: tc.roots}, conn, subject)
				wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, "certificate is not trusted")
				if n := len(mailpitMessages(t, m.api, subject)); n != 0 {
					t.Fatalf("the relay holds %d messages", n)
				}
			})
		}
	}
}

func TestSMTPRefusesAWrongPasswordAgainstMailpit(t *testing.T) {
	spec, pool := smtpTLSRelays(t)
	for _, m := range smtpTLSModes(spec) {
		t.Run(m.security, func(t *testing.T) {
			port, _ := strconv.Atoi(m.port)
			_, err := SMTP{Dial: GuardedDial, RootCAs: pool}.Test(context.Background(), map[string]any{
				"host": "localhost", "port": float64(port), "security": m.security,
				"username": spec.Username, "password": "not-the-password"})
			wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, "refused the login")
			if strings.Contains(err.Error(), "not-the-password") {
				t.Fatal("the error repeats the password")
			}
		})
	}
}

func TestSMTPSendsNothingWithoutALoginAgainstMailpit(t *testing.T) {
	spec, pool := smtpTLSRelays(t)
	m := smtpTLSModes(spec)[0]
	port, _ := strconv.Atoi(m.port)
	conn := map[string]any{"host": "localhost", "port": float64(port), "security": m.security,
		"from_address": "it@example.org"}
	subject := "No login " + strconv.Itoa(os.Getpid())
	err := smtpSend(SMTP{Dial: GuardedDial, RootCAs: pool}, conn, subject)
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_PERMANENT ||
		!strings.Contains(e.Message, "refused the message (sender)") {
		t.Fatalf("got %v", err)
	}
	if n := len(mailpitMessages(t, m.api, subject)); n != 0 {
		t.Fatalf("the relay holds %d messages", n)
	}
}
