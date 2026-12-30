// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

// SessionIdle is how long a browser stays signed in to the Client without using it.
const SessionIdle = 30 * 24 * time.Hour

// ApprovalsIdle is how long a device that may only approve changes stays signed in without
// using it.
const ApprovalsIdle = 7 * 24 * time.Hour

// ScopeApprovals is the scope of a link or session that may only see and decide the changes
// waiting for approval. The empty scope may do everything the Client offers.
const ScopeApprovals = "approvals"

// scopeRoutes are the API requests each limited scope may make, as "METHOD /path", where
// "{id}" stands for one path segment. Anything not listed is refused, and a scope with no
// entry here may make no API request at all.
var scopeRoutes = map[string][]string{
	ScopeApprovals: {
		"GET /api/me",
		"GET /api/approvals",
		"GET /api/approvals/{id}",
		"GET /api/approvals/{id}/things/{id}",
		"GET /api/approvals/{id}/things/{id}/{id}",
		"POST /api/approvals/{id}",
		"POST /api/approvals/decide",
	},
}

func init() { scopeRoutes[ScopeDeviceApprovals] = scopeRoutes[ScopeApprovals] }

// ScopeDevice is the scope of an app paired with this server, which reaches it over the
// pairing listener. It may do what the Client offers except what acts on the server machine
// itself or needs someone at its screen: deviceDenied lists those.
const ScopeDevice = "device"

// ScopeDeviceApprovals is the scope of an app paired with this server that may only see and
// decide the changes waiting for approval (pairing.RightsApprove).
const ScopeDeviceApprovals = "device-approvals"

// deviceDenied are the API requests a paired app may not make, as "METHOD /path" like
// scopeRoutes; any path under /api/server and /api/servers is refused too, so a server is never
// a hop to another one.
var deviceDenied = []string{
	// The files AI tools on this computer can work with.
	"GET /api/files", "POST /api/files", "DELETE /api/files/{id}",
	"POST /api/files/{id}/column", "POST /api/files/{id}/flow", "POST /api/files/{id}/save",
	"POST /api/scripts/read", "POST /api/scripts", "GET /api/scripts/{id}", "DELETE /api/scripts/{id}",
	// Launch-key routes, for incentru processes on the server.
	"POST /api/session", "POST /api/link", "POST /api/stop", "GET /api/app", "POST /api/app/approve",
	"POST /api/app/copy-safe", "POST /api/app/names-back", "POST /api/app/shortcuts",
	// The server's program, addresses and desktop.
	"POST /api/machine/update", "PUT /api/machine/address", "POST /api/machine/address/link",
	"DELETE /api/machine/address/sessions", "PUT /api/machine/background",
	"PUT /api/machine/shortcuts",
	"PUT /api/node", "PUT /api/node/systems",
	// AI tools and local models set up on the server's own disk.
	"POST /api/mcp/setup", "POST /api/local-model/setup", "DELETE /api/local-model/setup",
	// What a system's sign-in sends back lands on the app's computer, not here.
	"GET /api/sign-in/{id}",
	// The server's membership of InCentru Cloud and its keys.
	"POST /api/join", "POST /api/leave", "POST /api/recover", "POST /api/trust",
	// Everything the server keeps, at once. A setup file may come in: it only adds.
	"POST /api/data/export", "POST /api/data/delete",
}

// allows reports whether a session of scope may make the API request method p.
func allows(scope, method, p string) bool {
	if scope == "" {
		return true
	}
	if p != path.Clean(p) {
		return false
	}
	if scope == ScopeDevice {
		if p == "/api/server" || p == "/api/servers" || strings.HasPrefix(p, "/api/server/") || strings.HasPrefix(p, "/api/servers/") {
			return false
		}
		return !matchesAny(deviceDenied, method, p)
	}
	return matchesAny(scopeRoutes[scope], method, p)
}

// matchesAny reports whether the API request method p is one of routes.
func matchesAny(routes []string, method, p string) bool {
	got := strings.Split(strings.TrimPrefix(p, "/"), "/")
	for _, route := range routes {
		m, pattern, _ := strings.Cut(route, " ")
		if m == method && segmentsMatch(strings.Split(strings.TrimPrefix(pattern, "/"), "/"), got) {
			return true
		}
	}
	return false
}

// segmentsMatch reports whether a path's segments fit a pattern's, "{id}" fitting any one
// segment but "", "." and "..".
func segmentsMatch(want, got []string) bool {
	if len(want) != len(got) {
		return false
	}
	for i, w := range want {
		g := got[i]
		if w == "{id}" {
			if g == "" || g == "." || g == ".." {
				return false
			}
		} else if w != g {
			return false
		}
	}
	return true
}

// idleLimit is how long a session of scope stays signed in without being used.
func idleLimit(scope string) time.Duration {
	if scope == "" {
		return SessionIdle
	}
	return ApprovalsIdle
}

const (
	maxLinks     = 8  // one-time links waiting to be opened
	maxSessions  = 20 // browsers signed in at once
	sessionsFile = "client-sessions.json"
	// usedEvery is how often a session's last use is written down.
	usedEvery = time.Hour
)

// session is a signed-in browser. Only the SHA-256 of its token is kept, in memory and on disk.
type session struct {
	Hash    string    `json:"hash"`
	Created time.Time `json:"created"`
	Used    time.Time `json:"used"`
	// Scope limits what the session may do; empty is everything.
	Scope string `json:"scope,omitempty"`
	// App marks the session of the incentru app's own window; it has only ever one.
	App bool `json:"app,omitempty"`

	saved time.Time // the Used last written down
}

// link is a one-time token waiting to be opened: when it expires, and the scope of the
// session it opens.
type link struct {
	until time.Time
	scope string
	app   bool // opens the incentru app's window
}

func hash(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// newLink makes a one-time token for a session of scope that works for LinkLifetime. Expired
// ones go first; past maxLinks the one closest to expiring goes too.
func (s *Server) newLink(scope string) (string, error) { return s.newLinkFor(scope, false) }

// newLinkFor is newLink for the incentru app's window when app is set: the session it opens
// ends the window's earlier one, so restarting the app never fills the sessions up.
func (s *Server) newLinkFor(scope string, app bool) (string, error) {
	t, err := token()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, l := range s.links {
		if now.After(l.until) {
			delete(s.links, k)
		}
	}
	for len(s.links) >= maxLinks {
		var oldest string
		for k, l := range s.links {
			if oldest == "" || l.until.Before(s.links[oldest].until) {
				oldest = k
			}
		}
		delete(s.links, oldest)
	}
	s.links[t] = link{until: now.Add(LinkLifetime), scope: scope, app: app}
	return t, nil
}

// exchange trades a one-time token for a session token with the link's scope. Each link works
// once and only for LinkLifetime.
func (s *Server) exchange(t string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var found string
	for k := range s.links {
		if subtle.ConstantTimeCompare([]byte(t), []byte(k)) == 1 {
			found = k
		}
	}
	if t == "" || found == "" {
		return "", false
	}
	l := s.links[found]
	delete(s.links, found) // voided whatever follows
	if now.After(l.until) {
		return "", false
	}
	tok, err := token()
	if err != nil {
		return "", false
	}
	if l.app {
		for k, v := range s.sessions {
			if v.App {
				delete(s.sessions, k)
			}
		}
	}
	for len(s.sessions) >= maxSessions {
		var oldest *session
		for _, v := range s.sessions {
			if oldest == nil || v.Used.Before(oldest.Used) {
				oldest = v
			}
		}
		delete(s.sessions, oldest.Hash)
	}
	h := hash(tok)
	s.sessions[h] = &session{Hash: h, Created: now, Used: now, Scope: l.scope, App: l.app, saved: now}
	s.saveSessions()
	return tok, true
}

// authorised reports whether r carries a session, and that session's scope.
func (s *Server) authorised(r *http.Request) (string, bool) {
	t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || t == "" {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.sessions[hash(t)]
	if v == nil {
		return "", false
	}
	now := s.now()
	if now.Sub(v.Used) > idleLimit(v.Scope) {
		delete(s.sessions, v.Hash)
		s.saveSessions()
		return "", false
	}
	v.Used = now
	if now.Sub(v.saved) >= usedEvery {
		v.saved = now
		s.saveSessions()
	}
	return v.Scope, true
}

// countSessions is the number of signed-in sessions of scope.
func (s *Server) countSessions(scope string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	n := 0
	for _, v := range s.sessions {
		if v.Scope == scope && now.Sub(v.Used) <= idleLimit(v.Scope) {
			n++
		}
	}
	return n
}

// endSessions signs out every session of a limited scope and says how many there were.
// Sessions with every right are never ended here.
func (s *Server) endSessions(scope string) int {
	if scope == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for k, v := range s.sessions {
		if v.Scope == scope {
			delete(s.sessions, k)
			n++
		}
	}
	if n > 0 {
		s.saveSessions()
	}
	return n
}

// launcher reports whether r carries the launch key.
func (s *Server) launcher(r *http.Request) bool {
	t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && subtle.ConstantTimeCompare([]byte(t), []byte(s.key)) == 1
}

// sessionsOnDisk is the sessions file. Sessions with every right are under "sessions", and
// sessions of a limited scope under "scoped_sessions". A Client that knows no scopes reads only
// "sessions", so it never takes a limited session for one with every right; it signs those
// browsers and apps out instead.
type sessionsOnDisk struct {
	Sessions []*session `json:"sessions"`
	Scoped   []*session `json:"scoped_sessions,omitempty"`
}

// loadSessions reads the sessions a Client on the same state directory handed out before.
func (s *Server) loadSessions() {
	if s.stateDir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.stateDir, sessionsFile))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.log.Warn("the Client cannot read its sessions; every browser signs in again", "error", err)
		}
		return
	}
	var v sessionsOnDisk
	if err := json.Unmarshal(raw, &v); err != nil {
		s.log.Warn("the Client cannot read its sessions; every browser signs in again", "error", err)
		return
	}
	now := s.now()
	for _, e := range append(v.Sessions, v.Scoped...) {
		if e == nil || len(e.Hash) != sha256.Size*2 || now.Sub(e.Used) > idleLimit(e.Scope) {
			continue
		}
		e.saved = e.Used
		s.sessions[e.Hash] = e
	}
}

// saveSessions writes the sessions down, s.mu held.
func (s *Server) saveSessions() {
	if s.stateDir == "" {
		return
	}
	v := sessionsOnDisk{Sessions: []*session{}}
	for _, e := range s.sessions {
		if e.Scope == "" {
			v.Sessions = append(v.Sessions, e)
		} else {
			v.Scoped = append(v.Scoped, e)
		}
	}
	raw, err := json.Marshal(v)
	if err == nil {
		err = fileutil.WriteAtomic(s.stateDir, sessionsFile, raw, 0o600)
	}
	if err != nil {
		s.log.Warn("the Client cannot keep its sessions; browsers sign in again after a restart", "error", err)
	}
}

// ForgetSessions signs every browser out of the Clients that use stateDir, from their next start.
func ForgetSessions(stateDir string) error {
	err := os.Remove(filepath.Join(stateDir, sessionsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
