// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package relay lets an app reach a paired server from another network.
//
// The server keeps a WebSocket open to a relay. When an app connects to the relay and names the
// server, the relay asks the server for a second WebSocket and joins the two. The app and the
// server then run over the joined stream the same mutual TLS they run on the local network, each
// checking the other's key pinned at pairing.
//
// The relay therefore sees the server's key fingerprint and name, the fingerprints of the apps
// paired with it, IP addresses, times and the volume of traffic. It cannot see the requests and
// answers, which are encrypted end to end, and it cannot stand in for the server or an app,
// because it holds neither key. Pairing itself never goes through a relay.
package relay

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// The paths a relay serves.
const (
	pathServe   = "/relay/v1/serve"
	pathConnect = "/relay/v1/connect"
	pathAccept  = "/relay/v1/accept"
	pathHealth  = "/relay/v1/health"
)

const (
	protocolVersion = 1
	// The contexts the signatures are made in, so a signature for one purpose serves no other.
	serveContext   = "incentru relay v1 serve\x00"
	connectContext = "incentru relay v1 connect\x00"

	handshakeTimeout = 10 * time.Second
	maxMessage       = 128 << 10
	maxApps          = 1000
	pingEvery        = 30 * time.Second
	// pongWithin is how long a ping may wait for its answer: with pingEvery, a connection that
	// goes quiet is dropped within 75 seconds.
	pongWithin = 45 * time.Second
)

// hello is the relay's first message on every connection but accept.
type hello struct {
	V         int    `json:"v"`
	Challenge []byte `json:"challenge"`
}

// serveRequest is the server's answer to hello on its control connection.
type serveRequest struct {
	Cert  []byte   `json:"cert"`
	Sig   []byte   `json:"sig"`
	Token string   `json:"token"`
	Name  string   `json:"name"`
	Apps  []string `json:"apps"`
}

// connectRequest is the app's answer to hello.
type connectRequest struct {
	Server string `json:"server"`
	Cert   []byte `json:"cert"`
	Sig    []byte `json:"sig"`
}

// acceptRequest is the server's first message on an accept connection.
type acceptRequest struct {
	ID string `json:"id"`
}

// message is every other message: the relay's answers, and what passes on the control
// connection.
type message struct {
	OK      bool   `json:"ok,omitempty"`
	Error   string `json:"error,omitempty"`
	Refused bool   `json:"refused,omitempty"`
	// Open asks the server to accept a connection with this id.
	Open string `json:"open,omitempty"`
	// Apps, from the server, are the fingerprints of the apps paired with it; nil when absent.
	Apps []string `json:"apps,omitempty"`
}

// appsMessage carries the apps list even when it is empty.
type appsMessage struct {
	Apps []string `json:"apps"`
}

// The errors the relay gives an app.
const (
	errOffline = "offline"
	errRefused = "refused"
	errBusy    = "busy"
)

// digest is what a signature covers: the purpose, the relay's challenge, the relay's host and,
// for an app, the server it asks for.
func digest(purpose string, challenge []byte, relayHost, extra string) []byte {
	h := sha256.New()
	h.Write([]byte(purpose))
	h.Write(challenge)
	h.Write([]byte(strings.ToLower(relayHost)))
	h.Write([]byte{0})
	h.Write([]byte(extra))
	return h.Sum(nil)
}

func sign(key crypto.PrivateKey, d []byte) ([]byte, error) {
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, errors.New("the key cannot sign")
	}
	return signer.Sign(rand.Reader, d, crypto.SHA256)
}

// verify checks that sig over d was made with the key of the certificate der, and gives the
// certificate.
func verify(der, sig, d []byte) (*x509.Certificate, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || !ecdsa.VerifyASN1(pub, d, sig) {
		return nil, errors.New("bad signature")
	}
	return cert, nil
}

func challenge() ([]byte, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return b, err
}

// endpoint is the WebSocket URL of a relay path.
func endpoint(relayURL, path string) string { return strings.TrimSuffix(relayURL, "/") + path }

// relayHost is the host a relay's URL names, in lower case.
func relayHost(relayURL string) string {
	u, err := url.Parse(relayURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

func writeJSON(ctx context.Context, c *websocket.Conn, v any) error {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	return wsjson.Write(ctx, c, v)
}

func readJSON(ctx context.Context, c *websocket.Conn, timeout time.Duration, v any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return wsjson.Read(ctx, c, v)
}

// keepAlive pings c every pingEvery and cancels when an answer does not come in time. Pings
// keep NAT mappings and proxies open; the answers show the other side is still there.
func keepAlive(ctx context.Context, c *websocket.Conn, cancel context.CancelFunc) {
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pctx, pcancel := context.WithTimeout(ctx, pongWithin)
			err := c.Ping(pctx)
			pcancel()
			if err != nil {
				cancel()
				return
			}
		}
	}
}
