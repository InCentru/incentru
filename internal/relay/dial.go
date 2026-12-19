// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package relay

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/InCentru/incentru/internal/pairing"
)

// DialTimeout is how long Dial waits, all told, for the relay and the server.
const DialTimeout = 20 * time.Second

// Dial asks the relay at relayURL for a connection to the paired server whose key has
// fingerprint serverFP, proving the app's key. The connection is a raw byte stream: the app
// runs its TLS with the pinned keys over it, which is what keeps the relay out. Every failure
// wraps pairing.ErrUnreachable.
func Dial(ctx context.Context, relayURL string, app pairing.Identity, serverFP string, hc *http.Client) (net.Conn, error) {
	u, ok := pairing.RelayURL(relayURL)
	if !ok {
		return nil, fmt.Errorf("%w: the relay's address is not one the app uses", pairing.ErrUnreachable)
	}
	ctx, cancel := context.WithTimeout(ctx, DialTimeout)
	defer cancel()
	c, _, err := websocket.Dial(ctx, endpoint(u, pathConnect), &websocket.DialOptions{HTTPClient: hc})
	if err != nil {
		return nil, fmt.Errorf("%w: the relay: %v", pairing.ErrUnreachable, err)
	}
	c.SetReadLimit(maxMessage)
	fail := func(err error) (net.Conn, error) {
		c.CloseNow()
		return nil, fmt.Errorf("%w: %v", pairing.ErrUnreachable, err)
	}
	var h hello
	if err := readJSON(ctx, c, DialTimeout, &h); err != nil {
		return fail(err)
	}
	if h.V != protocolVersion || len(h.Challenge) < 16 {
		return fail(errors.New("the relay speaks a version this incentru does not"))
	}
	fp := pairing.NormalFingerprint(serverFP)
	sig, err := sign(app.Cert.PrivateKey, digest(connectContext, h.Challenge, relayHost(u), fp))
	if err != nil {
		return fail(err)
	}
	if err := writeJSON(ctx, c, connectRequest{Server: fp, Cert: app.Cert.Certificate[0], Sig: sig}); err != nil {
		return fail(err)
	}
	var m message
	if err := readJSON(ctx, c, DialTimeout, &m); err != nil {
		return fail(err)
	}
	if !m.OK {
		switch m.Error {
		case errOffline:
			return fail(errors.New("the server is not connected to the relay"))
		case errRefused:
			return fail(errors.New("the relay does not let this app through to the server"))
		case errBusy:
			return fail(errors.New("too many connections through the relay"))
		}
		return fail(errors.New(cleanName(m.Error, 300)))
	}
	c.SetReadLimit(-1)
	// The stream outlives ctx: it ends when the app closes it.
	return websocket.NetConn(context.Background(), c, websocket.MessageBinary), nil
}
