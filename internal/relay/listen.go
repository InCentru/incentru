// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package relay

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/InCentru/incentru/internal/pairing"
)

// Options are what a server needs to be reachable through a relay.
type Options struct {
	Key      Key
	Identity pairing.Identity
	// Name is the server's name, which the relay records.
	Name string
	// Apps gives the fingerprints of the apps paired with the server: the only apps the relay
	// joins to it.
	Apps func() []string
	// HTTPClient makes the WebSocket connections to the relay; nil uses the default.
	HTTPClient *http.Client
	Log        *slog.Logger
}

// Status is how a server stands with its relay.
type Status struct {
	// Host is the relay's host.
	Host      string    `json:"host"`
	Connected bool      `json:"connected"`
	Since     time.Time `json:"since,omitzero"`
	// Error is why the server is not connected, or "".
	Error string `json:"error,omitempty"`
	// Refused says the relay refused the key: the server tries again only after a while.
	Refused bool `json:"refused,omitempty"`
}

// Listener keeps a server connected to its relay and gives the connections apps make through
// it. They are the raw byte streams: the server runs TLS over them as on any other listener.
type Listener struct {
	opt    Options
	ctx    context.Context
	cancel context.CancelFunc
	conns  chan net.Conn
	apps   chan struct{}

	mu     sync.Mutex
	status Status
}

// After a refusal, a server asks the relay again only this long after.
const refusedWait = 10 * time.Minute

// Listen starts keeping the server connected to the relay of opt.Key, until Close.
func Listen(ctx context.Context, opt Options) *Listener {
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	if opt.Apps == nil {
		opt.Apps = func() []string { return nil }
	}
	ctx, cancel := context.WithCancel(ctx)
	l := &Listener{
		opt: opt, ctx: ctx, cancel: cancel,
		conns: make(chan net.Conn), apps: make(chan struct{}, 1),
		status: Status{Host: opt.Key.Host(), Since: time.Now()},
	}
	go l.run()
	return l
}

// Accept waits for the next connection through the relay.
func (l *Listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.ctx.Done():
		return nil, net.ErrClosed
	}
}

// Close disconnects from the relay, with every connection made through it.
func (l *Listener) Close() error {
	l.cancel()
	return nil
}

// Addr names the relay.
func (l *Listener) Addr() net.Addr { return Addr(l.opt.Key.Host()) }

// Addr is the address of a connection through a relay: the relay's host.
type Addr string

func (Addr) Network() string  { return "relay" }
func (a Addr) String() string { return string(a) }

// Status is how the server stands with the relay now.
func (l *Listener) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

// Key is the relay key the listener uses.
func (l *Listener) Key() Key { return l.opt.Key }

// AppsChanged tells the relay the paired apps again, after one was paired or unpaired.
func (l *Listener) AppsChanged() {
	select {
	case l.apps <- struct{}{}:
	default:
	}
}

func (l *Listener) setStatus(connected bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if connected != l.status.Connected || err != nil {
		l.status.Since = time.Now()
	}
	l.status.Connected = connected
	l.status.Error, l.status.Refused = "", false
	if err != nil {
		l.status.Error = err.Error()
		var no *Refused
		l.status.Refused = errors.As(err, &no)
	}
}

func (l *Listener) run() {
	wait := time.Second
	for {
		start := time.Now()
		err := l.session()
		if l.ctx.Err() != nil {
			return
		}
		l.setStatus(false, err)
		l.opt.Log.Warn("not connected to the relay", "relay", l.opt.Key.Host(), "error", err)
		if time.Since(start) > time.Minute {
			wait = time.Second
		}
		pause := wait/2 + rand.N(wait/2+1)
		var no *Refused
		if errors.As(err, &no) {
			pause = refusedWait
		} else {
			wait = min(wait*2, time.Minute)
		}
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

// handshake connects the control connection and proves the server's key.
func handshake(ctx context.Context, opt Options) (*websocket.Conn, error) {
	c, _, err := websocket.Dial(ctx, endpoint(opt.Key.URL, pathServe), &websocket.DialOptions{HTTPClient: opt.HTTPClient})
	if err != nil {
		return nil, fmt.Errorf("can't reach the relay at %s: %w", opt.Key.Host(), err)
	}
	c.SetReadLimit(maxMessage)
	fail := func(err error) (*websocket.Conn, error) {
		c.CloseNow()
		return nil, err
	}
	var h hello
	if err := readJSON(ctx, c, handshakeTimeout, &h); err != nil {
		return fail(fmt.Errorf("the relay at %s did not answer: %w", opt.Key.Host(), err))
	}
	if h.V != protocolVersion || len(h.Challenge) < 16 {
		return fail(fmt.Errorf("the relay at %s speaks a version this incentru does not", opt.Key.Host()))
	}
	sig, err := sign(opt.Identity.Cert.PrivateKey, digest(serveContext, h.Challenge, relayHost(opt.Key.URL), ""))
	if err != nil {
		return fail(err)
	}
	apps := []string{}
	if opt.Apps != nil {
		apps = append(apps, opt.Apps()...)
	}
	req := serveRequest{Cert: opt.Identity.Cert.Certificate[0], Sig: sig, Token: opt.Key.Token, Name: opt.Name, Apps: apps}
	if err := writeJSON(ctx, c, req); err != nil {
		return fail(fmt.Errorf("the relay at %s closed the connection: %w", opt.Key.Host(), err))
	}
	var m message
	if err := readJSON(ctx, c, handshakeTimeout, &m); err != nil {
		return fail(fmt.Errorf("the relay at %s did not answer: %w", opt.Key.Host(), err))
	}
	switch {
	case m.OK:
		return c, nil
	case m.Refused:
		return fail(&Refused{Message: cleanName(m.Error, 300)})
	default:
		return fail(errors.New(cleanName(m.Error, 300)))
	}
}

// Check connects to the relay once with key and closes again: it tells whether the relay takes
// the key.
func Check(ctx context.Context, opt Options) error {
	c, err := handshake(ctx, opt)
	if err != nil {
		return err
	}
	c.Close(websocket.StatusNormalClosure, "")
	return nil
}

func (l *Listener) session() error {
	c, err := handshake(l.ctx, l.opt)
	if err != nil {
		return err
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(l.ctx)
	defer cancel()
	l.setStatus(true, nil)
	l.opt.Log.Info("connected to the relay", "relay", l.opt.Key.Host())
	go keepAlive(ctx, c, cancel)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-l.apps:
				apps := l.opt.Apps()
				if apps == nil {
					apps = []string{}
				}
				if writeJSON(ctx, c, appsMessage{Apps: apps}) != nil {
					cancel()
					return
				}
			}
		}
	}()
	for {
		var m message
		if err := wsjson.Read(ctx, c, &m); err != nil {
			if ctx.Err() != nil && l.ctx.Err() == nil {
				return errors.New("the relay stopped answering")
			}
			return fmt.Errorf("the relay at %s closed the connection", l.opt.Key.Host())
		}
		switch {
		case m.Open != "":
			go l.accept(m.Open)
		case m.Refused:
			return &Refused{Message: cleanName(m.Error, 300)}
		case m.Error != "":
			return errors.New(cleanName(m.Error, 300))
		}
	}
}

// accept takes a connection an app asked for and hands it to Accept.
func (l *Listener) accept(id string) {
	ctx, cancel := context.WithTimeout(l.ctx, handshakeTimeout)
	defer cancel()
	c, _, err := websocket.Dial(ctx, endpoint(l.opt.Key.URL, pathAccept), &websocket.DialOptions{HTTPClient: l.opt.HTTPClient})
	if err != nil {
		return
	}
	c.SetReadLimit(maxMessage)
	if writeJSON(ctx, c, acceptRequest{ID: id}) != nil {
		c.CloseNow()
		return
	}
	var m message
	if readJSON(ctx, c, handshakeTimeout, &m) != nil || !m.OK {
		c.CloseNow()
		return
	}
	c.SetReadLimit(-1)
	// The stream lives until either side closes it, or the relay is turned off.
	nc := websocket.NetConn(l.ctx, c, websocket.MessageBinary)
	select {
	case l.conns <- nc:
	case <-l.ctx.Done():
		nc.Close()
	case <-time.After(handshakeTimeout):
		nc.Close()
	}
}
