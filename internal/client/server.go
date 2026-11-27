// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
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

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// Config is how the Client is served.
type Config struct {
	Ops  Ops
	Port int // 0 picks a free port
	Log  *slog.Logger
	Now  func() time.Time
}

// Server is the Client's HTTP server, listening on 127.0.0.1 only.
type Server struct {
	ops     Ops
	log     *slog.Logger
	now     func() time.Time
	ln      net.Listener
	port    int
	srv     *http.Server
	handler http.Handler

	mu        sync.Mutex
	link      string // the one-time token; empty once used
	linkUntil time.Time
	session   string // the session token; empty until the link is used

	write sync.Mutex // serialises the handlers that change the node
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
	link, err := token()
	if err != nil {
		ln.Close()
		return nil, err
	}
	s := &Server{
		ops: cfg.Ops, log: cfg.Log, now: cfg.Now, ln: ln, port: ln.Addr().(*net.TCPAddr).Port,
		link: link, linkUntil: cfg.Now().Add(LinkLifetime),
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
	return s, nil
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

// URL is the one-time link to open. The token is in the fragment, so the browser never sends it
// in a request line, a log or a Referer.
// Port is the port the Client listens on.
func (s *Server) Port() int { return s.port }

func (s *Server) URL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprintf("http://127.0.0.1:%d/#t=%s", s.port, s.link)
}

// Handler is the Client's handler, with every check; for tests.
func (s *Server) Handler() http.Handler { return s.handler }

// Serve serves the Client until ctx is done, then shuts it down.
func (s *Server) Serve(ctx context.Context) error {
	done := make(chan error, 1)
	go func() { done <- s.srv.Serve(s.ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := s.srv.Shutdown(shut)
		<-done
		return err
	}
}

// exchange trades the one-time token for a session token. The link works once and only for
// LinkLifetime; a new session replaces the old one.
func (s *Server) exchange(t string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.link == "" || t == "" || s.now().After(s.linkUntil) ||
		subtle.ConstantTimeCompare([]byte(t), []byte(s.link)) != 1 {
		return "", false
	}
	s.link = "" // voided whatever follows
	session, err := token()
	if err != nil {
		return "", false
	}
	s.session = session
	return session, true
}

func (s *Server) authorised(r *http.Request) bool {
	t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	defer s.mu.Unlock()
	return ok && s.session != "" && subtle.ConstantTimeCompare([]byte(t), []byte(s.session)) == 1
}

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
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[strings.ToLower(r.Host)] {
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
		if o := r.Header.Get("Origin"); o != "" && !origins[strings.ToLower(o)] {
			fail(w, http.StatusForbidden, "requests from other sites are refused")
			return
		}
		if f := r.Header.Get("Sec-Fetch-Site"); f != "" && f != "same-origin" && f != "none" {
			fail(w, http.StatusForbidden, "requests from other sites are refused")
			return
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
			if !(r.Method == http.MethodPost && r.URL.Path == "/api/session") && !s.authorised(r) {
				fail(w, http.StatusUnauthorized, "open the link `incentru client` printed; each link works once")
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				mt, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
				if strings.TrimSpace(strings.ToLower(mt)) != "application/json" {
					fail(w, http.StatusUnsupportedMediaType, "send JSON")
					return
				}
				r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			}
		}
		next.ServeHTTP(w, r)
	})
}
