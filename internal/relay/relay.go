// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package relay

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/InCentru/incentru/internal/pairing"
)

// Relay joins apps to the servers they are paired with. It is an http.Handler for the paths
// under /relay/v1/, and keeps who is connected in memory.
type Relay struct {
	// Authority decides which servers may use the relay.
	Authority Authority
	// PublicURL is the address servers and apps reach the relay at. Its host is what their
	// signatures name; when it is empty, the request's Host is used.
	PublicURL string
	Log       *slog.Logger

	// AcceptTimeout is how long an app waits for its server to take the connection (15 s).
	AcceptTimeout time.Duration
	// IdleTimeout closes a joined connection that carries no bytes for this long (10 min).
	IdleTimeout time.Duration

	mu      sync.Mutex
	servers map[string]*serverConn // by fingerprint
	pending map[string]*pendingConn
	perApp  map[string]int // joined or pending connections, by app fingerprint
}

// The most joined connections, counting those waiting for the server.
const (
	maxPerServer = 64
	maxPerApp    = 16
)

type serverConn struct {
	fp     string
	c      *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	apps    []string
	streams int
}

type pendingConn struct {
	server *serverConn
	ready  chan *websocket.Conn
}

func (rl *Relay) log() *slog.Logger {
	if rl.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return rl.Log
}

func (rl *Relay) host(r *http.Request) string {
	if rl.PublicURL != "" {
		return relayHost(rl.PublicURL)
	}
	return strings.ToLower(r.Host)
}

// ServeHTTP serves the relay's paths.
func (rl *Relay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case pathHealth:
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "ok\n")
	case pathServe:
		rl.serve(w, r)
	case pathConnect:
		rl.connect(w, r)
	case pathAccept:
		rl.accept(w, r)
	default:
		http.NotFound(w, r)
	}
}

func upgrade(w http.ResponseWriter, r *http.Request) (*websocket.Conn, bool) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return nil, false
	}
	c.SetReadLimit(maxMessage)
	return c, true
}

// refuse sends an error and closes c.
func refuse(c *websocket.Conn, m message) {
	_ = writeJSON(context.Background(), c, m)
	c.Close(websocket.StatusPolicyViolation, "")
}

// serve is a server's control connection.
func (rl *Relay) serve(w http.ResponseWriter, r *http.Request) {
	c, ok := upgrade(w, r)
	if !ok {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := challenge()
	if err != nil {
		return
	}
	if writeJSON(ctx, c, hello{V: protocolVersion, Challenge: ch}) != nil {
		return
	}
	var in serveRequest
	if readJSON(ctx, c, handshakeTimeout, &in) != nil {
		return
	}
	cert, err := verify(in.Cert, in.Sig, digest(serveContext, ch, rl.host(r), ""))
	if err != nil {
		refuse(c, message{Error: "The server's signature does not match its key.", Refused: true})
		return
	}
	if len(in.Apps) > maxApps {
		refuse(c, message{Error: "This server has more paired apps than the relay takes.", Refused: true})
		return
	}
	fp := pairing.Fingerprint(cert)
	name := cleanName(in.Name, 64)
	actx, acancel := context.WithTimeout(ctx, handshakeTimeout)
	grant, err := rl.Authority.Allow(actx, in.Token, fp, name)
	acancel()
	if err != nil {
		var no *Refused
		if errors.As(err, &no) {
			refuse(c, message{Error: no.Message, Refused: true})
			return
		}
		rl.log().Warn("the relay authority could not decide", "error", err)
		refuse(c, message{Error: errCannotCheck})
		return
	}
	if writeJSON(ctx, c, message{OK: true}) != nil {
		return
	}
	sc := &serverConn{fp: fp, c: c, ctx: ctx, cancel: cancel, apps: normalApps(in.Apps)}
	rl.mu.Lock()
	if rl.servers == nil {
		rl.servers = map[string]*serverConn{}
	}
	old := rl.servers[fp]
	rl.servers[fp] = sc
	rl.mu.Unlock()
	if old != nil {
		old.cancel()
	}
	defer func() {
		rl.mu.Lock()
		if rl.servers[fp] == sc {
			delete(rl.servers, fp)
		}
		rl.mu.Unlock()
	}()
	rl.log().Info("server connected", "server", fp, "name", name)
	go keepAlive(ctx, c, cancel)
	go rl.recheck(ctx, sc, in.Token, name, grant.Recheck)
	go func() {
		<-ctx.Done()
		c.CloseNow()
	}()
	for {
		var m message
		if wsjson.Read(ctx, c, &m) != nil {
			return
		}
		if m.Apps != nil {
			if len(m.Apps) > maxApps {
				refuse(c, message{Error: "This server has more paired apps than the relay takes.", Refused: true})
				return
			}
			sc.mu.Lock()
			sc.apps = normalApps(m.Apps)
			sc.mu.Unlock()
		}
	}
}

// recheck asks the authority again every so often, and closes the control connection when it
// says no. A failure to decide leaves the server connected.
func (rl *Relay) recheck(ctx context.Context, sc *serverConn, token, name string, every time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		actx, cancel := context.WithTimeout(ctx, handshakeTimeout)
		grant, err := rl.Authority.Allow(actx, token, sc.fp, name)
		cancel()
		var no *Refused
		switch {
		case errors.As(err, &no):
			refuse(sc.c, message{Error: no.Message, Refused: true})
			sc.cancel()
			return
		case err != nil:
			rl.log().Warn("the relay authority could not decide", "error", err)
		default:
			every = grant.Recheck
		}
	}
}

func normalApps(apps []string) []string {
	out := make([]string, 0, len(apps))
	for _, a := range apps {
		if n := pairing.NormalFingerprint(a); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func (sc *serverConn) allows(appFP string) bool {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return slices.Contains(sc.apps, appFP)
}

// connect is an app asking for a server.
func (rl *Relay) connect(w http.ResponseWriter, r *http.Request) {
	c, ok := upgrade(w, r)
	if !ok {
		return
	}
	defer c.CloseNow()
	ctx := context.Background()
	ch, err := challenge()
	if err != nil {
		return
	}
	if writeJSON(ctx, c, hello{V: protocolVersion, Challenge: ch}) != nil {
		return
	}
	var in connectRequest
	if readJSON(ctx, c, handshakeTimeout, &in) != nil {
		return
	}
	serverFP := pairing.NormalFingerprint(in.Server)
	cert, err := verify(in.Cert, in.Sig, digest(connectContext, ch, rl.host(r), serverFP))
	if err != nil || serverFP == "" {
		refuse(c, message{Error: errRefused})
		return
	}
	appFP := pairing.Fingerprint(cert)
	rl.mu.Lock()
	sc := rl.servers[serverFP]
	rl.mu.Unlock()
	if sc == nil {
		refuse(c, message{Error: errOffline})
		return
	}
	if !sc.allows(appFP) {
		refuse(c, message{Error: errRefused})
		return
	}
	if !rl.take(sc, appFP) {
		refuse(c, message{Error: errBusy})
		return
	}
	defer rl.give(sc, appFP)
	id, err := newID()
	if err != nil {
		return
	}
	p := &pendingConn{server: sc, ready: make(chan *websocket.Conn, 1)}
	rl.mu.Lock()
	if rl.pending == nil {
		rl.pending = map[string]*pendingConn{}
	}
	rl.pending[id] = p
	rl.mu.Unlock()
	drop := func() {
		rl.mu.Lock()
		delete(rl.pending, id)
		rl.mu.Unlock()
		// accept hands over its connection under the lock, so one handed over is here now.
		select {
		case late := <-p.ready:
			late.CloseNow()
		default:
		}
	}
	if writeJSON(sc.ctx, sc.c, message{Open: id}) != nil {
		drop()
		refuse(c, message{Error: errOffline})
		return
	}
	wait := rl.AcceptTimeout
	if wait == 0 {
		wait = 15 * time.Second
	}
	var sconn *websocket.Conn
	select {
	case sconn = <-p.ready:
	case <-time.After(wait):
		drop()
		refuse(c, message{Error: errOffline})
		return
	case <-sc.ctx.Done():
		drop()
		refuse(c, message{Error: errOffline})
		return
	}
	defer sconn.CloseNow()
	rl.join(c, sconn)
}

// take counts a connection for the server and the app, when both are under their limits.
func (rl *Relay) take(sc *serverConn, appFP string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.streams >= maxPerServer || rl.perApp[appFP] >= maxPerApp {
		return false
	}
	if rl.perApp == nil {
		rl.perApp = map[string]int{}
	}
	sc.streams++
	rl.perApp[appFP]++
	return true
}

func (rl *Relay) give(sc *serverConn, appFP string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.streams--
	if rl.perApp[appFP]--; rl.perApp[appFP] <= 0 {
		delete(rl.perApp, appFP)
	}
}

// accept is a server taking a connection an app asked for.
func (rl *Relay) accept(w http.ResponseWriter, r *http.Request) {
	c, ok := upgrade(w, r)
	if !ok {
		return
	}
	var in acceptRequest
	if readJSON(context.Background(), c, handshakeTimeout, &in) != nil {
		c.CloseNow()
		return
	}
	rl.mu.Lock()
	p := rl.pending[in.ID]
	delete(rl.pending, in.ID)
	if p != nil {
		// The app's handler joins the two and closes this connection when it ends. The channel
		// has room for one, and each id is handed over once.
		p.ready <- c
	}
	rl.mu.Unlock()
	if p == nil {
		refuse(c, message{Error: "That connection is gone."})
	}
}

// join tells both sides they are joined, then copies bytes both ways until either side ends or
// nothing passes for the idle time.
func (rl *Relay) join(app, server *websocket.Conn) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if writeJSON(ctx, server, message{OK: true}) != nil || writeJSON(ctx, app, message{OK: true}) != nil {
		return
	}
	app.SetReadLimit(-1)
	server.SetReadLimit(-1)
	a := websocket.NetConn(ctx, app, websocket.MessageBinary)
	s := websocket.NetConn(ctx, server, websocket.MessageBinary)
	defer a.Close()
	defer s.Close()
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	idle := rl.IdleTimeout
	if idle == 0 {
		idle = 10 * time.Minute
	}
	done := make(chan struct{}, 2)
	pipe := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, &activity{r: src, last: &last})
		done <- struct{}{}
	}
	go pipe(a, s)
	go pipe(s, a)
	t := time.NewTicker(min(idle/4, time.Minute))
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			if time.Since(time.Unix(0, last.Load())) >= idle {
				return
			}
		}
	}
}

// activity notes when bytes last passed.
type activity struct {
	r    io.Reader
	last *atomic.Int64
}

func (a *activity) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if n > 0 {
		a.last.Store(time.Now().UnixNano())
	}
	return n, err
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// cleanName keeps a text to one line of at most n characters.
func cleanName(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}
