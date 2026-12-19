// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package pairing

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrUnreachable is the answer when nothing answers at the server's address.
var ErrUnreachable = errors.New("can't reach that address")

// ErrNotServer is the answer when what answers is not the paired server, or not an incentru
// server at all.
var ErrNotServer = errors.New("what answers at that address is not the server")

// Paired is what the app learns by pairing: the server's name and the key it pins.
type Paired struct {
	Name        string
	Fingerprint string
	// Relay is the URL of the relay that reaches the server from other networks, or "".
	Relay string
}

// Pair pairs the app, with its identity, with the server at address using code. When want is
// not empty, the server's key must have that fingerprint (from a pairing link) before anything
// is sent.
func Pair(ctx context.Context, app Identity, appName, address, code, want string) (Paired, error) {
	code, ok := NormalCode(code)
	if !ok {
		return Paired{}, ErrCode
	}
	cfg := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		Certificates:       []tls.Certificate{app.Cert},
		InsecureSkipVerify: true, // no certificate authority: the server is checked below and by its proof
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if want == "" {
				return nil
			}
			return checkPinned(raw, want)
		},
	}
	dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 10 * time.Second}, Config: cfg}
	c, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		var verify *tls.CertificateVerificationError
		if errors.As(err, &verify) || errors.Is(err, ErrNotServer) {
			return Paired{}, ErrNotServer
		}
		return Paired{}, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	conn := c.(*tls.Conn)
	defer conn.Close()
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	} else {
		_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	}
	cs := conn.ConnectionState()
	b, err := binding(&cs)
	if err != nil {
		return Paired{}, err
	}
	fp, ok := peerFingerprint(&cs)
	if !ok {
		return Paired{}, ErrNotServer
	}
	key := codeKey(code)
	body, err := json.Marshal(PairRequest{Name: appName, Proof: proof(key, appContext, b)})
	if err != nil {
		return Paired{}, err
	}
	// The request is written on this very connection, whose keying material the proof binds.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+address+"/pair", bytes.NewReader(body))
	if err != nil {
		return Paired{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if err := req.Write(conn); err != nil {
		return Paired{}, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		return Paired{}, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden:
		return Paired{}, ErrCode
	case http.StatusTooManyRequests:
		return Paired{}, errors.New("too many tries: wait a minute, make a new code and try again")
	default:
		return Paired{}, fmt.Errorf("the server answered %s", resp.Status)
	}
	var answer PairAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&answer); err != nil {
		return Paired{}, ErrNotServer
	}
	if !hmac.Equal(answer.Proof, proof(key, serverContext, b)) {
		return Paired{}, ErrNotServer
	}
	relay, _ := RelayURL(answer.Relay)
	return Paired{Name: cleanName(answer.Name), Fingerprint: fp, Relay: relay}, nil
}

func checkPinned(raw [][]byte, want string) error {
	if len(raw) == 0 {
		return ErrNotServer
	}
	cert, err := x509.ParseCertificate(raw[0])
	if err != nil || !SameFingerprint(Fingerprint(cert), want) {
		return ErrNotServer
	}
	return nil
}

// Transport is an HTTP transport to a paired server: mutual TLS 1.3 with the app's key, which
// accepts only the server key pinned as fingerprint. When dial is set, it makes every connection
// in place of a TCP connection to the request's address; TLS runs over it just the same.
func Transport(app Identity, fingerprint string, dial func(ctx context.Context) (net.Conn, error)) *http.Transport {
	dialContext := (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	if dial != nil {
		dialContext = func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) }
	}
	return &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS13,
			Certificates:       []tls.Certificate{app.Cert},
			InsecureSkipVerify: true, // no certificate authority: the pinned key is checked instead
			VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
				return checkPinned(raw, fingerprint)
			},
		},
		DialContext:         dialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     90 * time.Second,
		MaxIdleConnsPerHost: 4,
		ForceAttemptHTTP2:   false,
	}
}

// RelayURL checks the URL of a relay: https, or http to a loopback address only. It gives the
// URL without a trailing slash, and false when it is not one the app may use.
func RelayURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	switch u.Scheme {
	case "https":
	case "http":
		ip := net.ParseIP(u.Hostname())
		if u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", false
		}
	default:
		return "", false
	}
	return strings.TrimSuffix(u.String(), "/"), true
}
