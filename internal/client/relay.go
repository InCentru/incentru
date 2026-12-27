// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/relay"
)

// relayFile, in the server's folder of the state directory, holds the relay key the server
// uses. It is a secret.
const relayFile = "relay.json"

type relayFileBody struct {
	Key string `json:"key"`
}

// RelayView is how the server stands with a relay, as `incentru server relay` shows it. It
// never carries the key.
type RelayView struct {
	On bool `json:"on"`
	relay.Status
}

// forwardListener gives the relayed http.Server the connections of whichever relay listener
// is current, so a relay can be turned on, off or replaced while it serves.
type forwardListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func newForwardListener() *forwardListener {
	return &forwardListener{conns: make(chan net.Conn), done: make(chan struct{})}
}

func (f *forwardListener) Accept() (net.Conn, error) {
	select {
	case c := <-f.conns:
		return c, nil
	case <-f.done:
		return nil, net.ErrClosed
	}
}

func (f *forwardListener) Close() error {
	f.once.Do(func() { close(f.done) })
	return nil
}

func (f *forwardListener) Addr() net.Addr { return relay.Addr("relay") }

// forward passes the connections of ln on until ln is closed.
func (f *forwardListener) forward(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case f.conns <- c:
		case <-f.done:
			c.Close()
			return
		}
	}
}

func (s *Server) relayPath() string {
	return filepath.Join(s.stateDir, pairing.ServerDir, relayFile)
}

// loadRelay starts the relay listener of the key saved on this server, if any.
func (s *Server) loadRelay() {
	if s.stateDir == "" {
		return
	}
	raw, err := os.ReadFile(s.relayPath())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var f relayFileBody
	if err == nil {
		err = json.Unmarshal(raw, &f)
	}
	var key relay.Key
	if err == nil {
		key, err = relay.ParseKey(f.Key)
	}
	if err != nil {
		s.log.Warn("this server is reachable only on its own network: its relay key cannot be read", "error", err)
		return
	}
	s.startRelay(key)
}

func (s *Server) relayOptions(key relay.Key) relay.Options {
	return relay.Options{
		Key: key, Identity: s.pair.Identity(), Name: s.serverName,
		Apps: s.pair.AppFingerprints, Log: s.log,
	}
}

// startRelay connects the server to the relay of key, in place of any relay it used.
func (s *Server) startRelay(key relay.Key) {
	ln := relay.Listen(context.Background(), s.relayOptions(key))
	s.relayMu.Lock()
	old := s.relayLn
	s.relayLn = ln
	s.relayMu.Unlock()
	if old != nil {
		old.Close()
	}
	go s.relayFwd.forward(ln)
}

// stopRelay disconnects the server from its relay.
func (s *Server) stopRelay() {
	s.relayMu.Lock()
	old := s.relayLn
	s.relayLn = nil
	s.relayMu.Unlock()
	if old != nil {
		old.Close()
	}
}

func (s *Server) currentRelay() *relay.Listener {
	s.relayMu.Lock()
	defer s.relayMu.Unlock()
	return s.relayLn
}

// relayURL is the URL of the relay the server uses, which paired apps are told, or "".
func (s *Server) relayURL() string {
	if ln := s.currentRelay(); ln != nil {
		return ln.Key().URL
	}
	return ""
}

func (s *Server) relayView() RelayView {
	if ln := s.currentRelay(); ln != nil {
		return RelayView{On: true, Status: ln.Status()}
	}
	return RelayView{}
}

// relayedHandler serves apps that come through the relay: everything the listener on the local
// network serves but pairing, which needs the same network.
func relayedHandler(apps http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pair" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Pair on the same network as the server."})
			return
		}
		apps.ServeHTTP(w, r)
	})
}

func (s *Server) relayRoutes(mux *http.ServeMux) {
	// `incentru server relay` asks with the launch key.
	mux.HandleFunc("GET /api/server/relay", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) || s.pair == nil {
			fail(w, http.StatusUnauthorized, "This needs the incentru service on this machine.")
			return
		}
		reply(w, s.relayView())
	})
	mux.HandleFunc("POST /api/server/relay", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) || s.pair == nil {
			fail(w, http.StatusUnauthorized, "This needs the incentru service on this machine.")
			return
		}
		var in struct {
			Key string `json:"key"`
		}
		if !decode(w, r, &in) {
			return
		}
		key, err := relay.ParseKey(in.Key)
		if err != nil {
			fail(w, http.StatusBadRequest, sentence(err.Error()))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := relay.Check(ctx, s.relayOptions(key)); err != nil {
			var no *relay.Refused
			if errors.As(err, &no) {
				fail(w, http.StatusForbidden, i18n.Tc(r.Context(), "The relay refused this key: %s", no.Message))
				return
			}
			fail(w, http.StatusBadGateway, sentence(err.Error()))
			return
		}
		if s.stateDir != "" {
			raw, _ := json.MarshalIndent(relayFileBody{Key: key.String()}, "", "  ")
			if err := writeSecret(s.relayPath(), raw); err != nil {
				fail(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
		s.startRelay(key)
		reply(w, s.relayView())
	})
	mux.HandleFunc("DELETE /api/server/relay", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) || s.pair == nil {
			fail(w, http.StatusUnauthorized, "This needs the incentru service on this machine.")
			return
		}
		s.stopRelay()
		if s.stateDir != "" {
			if err := os.Remove(s.relayPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
				fail(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
		reply(w, s.relayView())
	})
}

// writeSecret writes a file only its owner can read, replacing it whole.
func writeSecret(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(filepath.Dir(path), filepath.Base(path), data, 0o600)
}

// sentence starts an error's words with a capital letter.
func sentence(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + strings.TrimPrefix(s, string(r))
}
