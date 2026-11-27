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
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

// SessionIdle is how long a browser stays signed in to the Client without using it.
const SessionIdle = 30 * 24 * time.Hour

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
	saved   time.Time // the Used last written down
}

func hash(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// newLink makes a one-time token that works for LinkLifetime. Expired ones go first; past
// maxLinks the one closest to expiring goes too.
func (s *Server) newLink() (string, error) {
	t, err := token()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, until := range s.links {
		if now.After(until) {
			delete(s.links, k)
		}
	}
	for len(s.links) >= maxLinks {
		var oldest string
		for k, until := range s.links {
			if oldest == "" || until.Before(s.links[oldest]) {
				oldest = k
			}
		}
		delete(s.links, oldest)
	}
	s.links[t] = now.Add(LinkLifetime)
	return t, nil
}

// exchange trades a one-time token for a session token. Each link works once and only for
// LinkLifetime.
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
	until := s.links[found]
	delete(s.links, found) // voided whatever follows
	if now.After(until) {
		return "", false
	}
	tok, err := token()
	if err != nil {
		return "", false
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
	s.sessions[h] = &session{Hash: h, Created: now, Used: now, saved: now}
	s.saveSessions()
	return tok, true
}

func (s *Server) authorised(r *http.Request) bool {
	t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || t == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.sessions[hash(t)]
	if v == nil {
		return false
	}
	now := s.now()
	if now.Sub(v.Used) > SessionIdle {
		delete(s.sessions, v.Hash)
		s.saveSessions()
		return false
	}
	v.Used = now
	if now.Sub(v.saved) >= usedEvery {
		v.saved = now
		s.saveSessions()
	}
	return true
}

// launcher reports whether r carries the launch key.
func (s *Server) launcher(r *http.Request) bool {
	t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && subtle.ConstantTimeCompare([]byte(t), []byte(s.key)) == 1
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
	var v struct {
		Sessions []*session `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		s.log.Warn("the Client cannot read its sessions; every browser signs in again", "error", err)
		return
	}
	now := s.now()
	for _, e := range v.Sessions {
		if e == nil || len(e.Hash) != sha256.Size*2 || now.Sub(e.Used) > SessionIdle {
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
	v := struct {
		Sessions []*session `json:"sessions"`
	}{Sessions: []*session{}}
	for _, e := range s.sessions {
		v.Sessions = append(v.Sessions, e)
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
