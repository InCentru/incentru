// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LinkLifetime is how long the one-time link works when nobody opens it.
const LinkLifetime = 10 * time.Minute

// maxBody is the largest request body the Client reads.
const maxBody = 64 << 10

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; " +
	"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// Config is how the Client is served.
type Config struct {
	Ops  Ops
	Port int // 0 picks a free port
	Log  *slog.Logger
	Now  func() time.Time
	// StateDir is where the browser sessions are kept, so they outlive a restart. Empty keeps
	// them in memory only.
	StateDir string
	// Host is an address of this machine on another network that the Client also listens on,
	// so a browser on another device can open it; "" listens on 127.0.0.1 only.
	Host string
}

// Server is the Client's HTTP server, listening on 127.0.0.1 and, when set, one more address
// of this machine.
type Server struct {
	ops     Ops
	log     *slog.Logger
	now     func() time.Time
	ln      net.Listener
	port    int
	srv     *http.Server
	handler http.Handler

	key      string // the launch key, for the incentru processes on this machine
	stateDir string
	stop     chan struct{}
	stopOnce sync.Once

	mu       sync.Mutex
	first    string               // the one-time token made at start
	links    map[string]time.Time // one-time tokens not yet used, and when each expires
	sessions map[string]*session  // by the SHA-256 of the session token

	write sync.Mutex // serialises the handlers that change the node

	signIns     map[string]pendingSignIn  // sign-ins started and not yet finished, by state
	signedIn    map[string]signedInTokens // tokens of finished sign-ins, by handle
	tokenClient *http.Client              // exchanges sign-in codes; nil means the default

	hostMu sync.Mutex
	host   string       // the other address the Client listens on, or ""
	hostLn net.Listener // its listener
}

// Start listens on 127.0.0.1 and makes the one-time link. Serve then serves it.
func Start(cfg Config) (*Server, error) {
	if cfg.Ops == nil {
		return nil, errors.New("client: no Ops")
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port)))
	if err != nil {
		return nil, fmt.Errorf("the Client cannot listen on 127.0.0.1: %w", err)
	}
	key, err := token()
	if err != nil {
		ln.Close()
		return nil, err
	}
	s := &Server{
		ops: cfg.Ops, log: cfg.Log, now: cfg.Now, ln: ln, port: ln.Addr().(*net.TCPAddr).Port,
		key: key, stateDir: cfg.StateDir, stop: make(chan struct{}),
		links: map[string]time.Time{}, sessions: map[string]*session{},
	}
	s.loadSessions()
	if s.first, err = s.newLink(); err != nil {
		ln.Close()
		return nil, err
	}
	s.handler = s.guard(s.routes())
	s.srv = &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second, // joining can take up to a minute
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(cfg.Log.Handler(), slog.LevelWarn),
	}
	if cfg.Host != "" {
		if err := s.SetHost(cfg.Host); err != nil {
			cfg.Log.Warn("the Client listens on 127.0.0.1 only", "address", cfg.Host, "error", err)
		}
	}
	return s, nil
}

// CheckHost says whether host can be the Client's other address: one IP address of this
// machine, not a name, a loopback address or every address at once.
func CheckHost(host string) error {
	ip := net.ParseIP(host)
	switch {
	case ip == nil:
		return fmt.Errorf("%q is not an IP address: give one, such as 192.168.1.20", host)
	case ip.IsUnspecified():
		return errors.New("give one address of this machine, not every address at once")
	case ip.IsLoopback():
		return errors.New("the Client always listens on 127.0.0.1")
	}
	return nil
}

// SetHost makes the Client listen on host as well as on 127.0.0.1, on the same port, in place
// of the other address it had; "" stops listening anywhere but 127.0.0.1.
func (s *Server) SetHost(host string) error {
	var ln net.Listener
	if host != "" {
		if err := CheckHost(host); err != nil {
			return err
		}
		var err error
		if ln, err = net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(s.port))); err != nil {
			return fmt.Errorf("the Client cannot listen on %s: %w", host, err)
		}
	}
	s.hostMu.Lock()
	old := s.hostLn
	s.host, s.hostLn = host, ln
	s.hostMu.Unlock()
	if old != nil {
		old.Close()
	}
	if ln != nil {
		go func() {
			if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				s.log.Warn("the Client stopped listening on its other address", "error", err)
			}
		}()
	}
	return nil
}

// Host is the other address the Client listens on, or "".
func (s *Server) Host() string {
	s.hostMu.Lock()
	defer s.hostMu.Unlock()
	return s.host
}

// HostLink makes a one-time link to the Client at its other address, for a browser on another
// device; "" when there is no other address.
func (s *Server) HostLink() (string, error) {
	host := s.Host()
	if host == "" {
		return "", nil
	}
	t, err := s.newLink()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("http://%s/#t=%s", net.JoinHostPort(host, strconv.Itoa(s.port)), t), nil
}

func token() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("client: no randomness: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Addr is the address the Client listens on.
func (s *Server) Addr() net.Addr { return s.ln.Addr() }

// Port is the port the Client listens on.
func (s *Server) Port() int { return s.port }

// Key is the launch key: with it, another incentru process on this machine asks the running
// Client for a new link or tells it to stop. It is never sent to a browser.
func (s *Server) Key() string { return s.key }

// URL is the one-time link made at start. The token is in the fragment, so the browser never
// sends it in a request line, a log or a Referer.
func (s *Server) URL() string { return s.linkURL(s.first) }

func (s *Server) linkURL(t string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/#t=%s", s.port, t)
}

// Handler is the Client's handler, with every check; for tests.
func (s *Server) Handler() http.Handler { return s.handler }

// Serve serves the Client until ctx is done or it is told to stop, then shuts it down.
func (s *Server) Serve(ctx context.Context) error {
	done := make(chan error, 1)
	go func() { done <- s.srv.Serve(s.ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	case <-s.stop:
	}
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.srv.Shutdown(shut)
	<-done
	return err
}

// keyless are the routes that need no session: the link exchange, and the two that need the
// launch key instead.
var keyless = map[string]bool{"/api/session": true, "/api/link": true, "/api/stop": true}

// guard applies the Client's protections to every request: the Host must be this listener (no
// DNS rebinding), nothing cross-origin is allowed, and /api needs the session.
func (s *Server) guard(next http.Handler) http.Handler {
	hosts := map[string]bool{
		fmt.Sprintf("127.0.0.1:%d", s.port): true,
		fmt.Sprintf("localhost:%d", s.port): true,
	}
	origins := map[string]bool{}
	for h := range hosts {
		origins["http://"+h] = true
	}
	// other is the Client's other address with its port, when it has one.
	other := func() string {
		if h := s.Host(); h != "" {
			return strings.ToLower(net.JoinHostPort(h, strconv.Itoa(s.port)))
		}
		return ""
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := other()
		if !hosts[strings.ToLower(r.Host)] && (at == "" || strings.ToLower(r.Host) != at) {
			w.WriteHeader(http.StatusMisdirectedRequest)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if o := strings.ToLower(r.Header.Get("Origin")); o != "" && !origins[o] && (at == "" || o != "http://"+at) {
			fail(w, http.StatusForbidden, "requests from other sites are refused")
			return
		}
		// The system's sign-in page sends the browser back to /signed-in, a static page that
		// passes what it got to the Client's own tab; that one navigation comes from another site.
		comingBack := r.Method == http.MethodGet && r.URL.Path == signedInPath
		if f := r.Header.Get("Sec-Fetch-Site"); f != "" && f != "same-origin" && f != "none" && !comingBack {
			fail(w, http.StatusForbidden, "requests from other sites are refused")
			return
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			if !(r.Method == http.MethodPost && keyless[r.URL.Path]) && !s.authorised(r) {
				fail(w, http.StatusUnauthorized, "run `incentru` to open the Client; each link works once")
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				mt, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
				if strings.TrimSpace(strings.ToLower(mt)) != "application/json" {
					fail(w, http.StatusUnsupportedMediaType, "send JSON")
					return
				}
				limit := int64(maxBody)
				if r.URL.Path == "/api/openapi/summary" {
					limit = maxOpenAPIBody // an API's whole description
				}
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
		}
		next.ServeHTTP(w, r)
	})
}
