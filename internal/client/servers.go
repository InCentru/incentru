// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/pairing"
)

// PairCode is what `incentru server pair` shows: the code, until when it works, and how an app
// reaches this server.
type PairCode struct {
	Code        string    `json:"code"`
	Expires     time.Time `json:"expires"`
	Fingerprint string    `json:"fingerprint"`
	Port        int       `json:"port"`
	Name        string    `json:"name"`
}

// ServerView is a server this app is paired with, as the Server and team screen shows it.
type ServerView struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Address     string     `json:"address"`
	Fingerprint string     `json:"fingerprint"`
	Paired      time.Time  `json:"paired"`
	LastSeen    *time.Time `json:"last_seen,omitempty"`
	// Reachable says the server answered just now.
	Reachable bool `json:"reachable"`
}

// ServersView is the Server and team screen.
type ServersView struct {
	Servers []ServerView `json:"servers"`
}

// innerPath is the path a request to a paired server makes there, or p itself.
func innerPath(p string) string {
	rest, ok := strings.CutPrefix(p, "/api/servers/")
	if !ok {
		return p
	}
	if _, inner, ok := strings.Cut(rest, "/"); ok && strings.HasPrefix(inner, "api/") {
		return "/" + inner
	}
	return p
}

func (s *Server) serverRoutes(mux *http.ServeMux) {
	// On a server: `incentru server pair`, `server apps` and `server unpair` ask with the launch key.
	mux.HandleFunc("POST /api/server/pair-code", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) || s.pair == nil {
			fail(w, http.StatusUnauthorized, "This needs the incentru service on this machine.")
			return
		}
		code, expires, err := s.pair.NewCode()
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		port := 0
		if a, ok := s.PairAddress().(*net.TCPAddr); ok {
			port = a.Port
		}
		reply(w, PairCode{Code: code, Expires: expires, Fingerprint: s.pair.Fingerprint(), Port: port, Name: s.serverName})
	})
	mux.HandleFunc("GET /api/server/apps", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) || s.pair == nil {
			fail(w, http.StatusUnauthorized, "This needs the incentru service on this machine.")
			return
		}
		reply(w, map[string]any{"apps": s.pair.Apps()})
	})
	mux.HandleFunc("POST /api/server/unpair", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) || s.pair == nil {
			fail(w, http.StatusUnauthorized, "This needs the incentru service on this machine.")
			return
		}
		var in struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &in) {
			return
		}
		ok, err := s.pair.Unpair(in.Name)
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		reply(w, map[string]bool{"removed": ok})
	})

	// In the app: the servers it is paired with, pairing, and what it asks them.
	mux.HandleFunc("GET /api/servers", func(w http.ResponseWriter, r *http.Request) {
		if !s.fullSession(w, r) {
			return
		}
		reply(w, s.serversView(r.Context()))
	})
	mux.HandleFunc("GET /api/servers/nearby", func(w http.ResponseWriter, r *http.Request) {
		if !s.fullSession(w, r) {
			return
		}
		reply(w, map[string]any{"servers": s.nearbyServers(r.Context())})
	})
	mux.HandleFunc("POST /api/servers/pair", func(w http.ResponseWriter, r *http.Request) {
		if !s.fullSession(w, r) {
			return
		}
		var in struct {
			Address string `json:"address"`
			Code    string `json:"code"`
			Key     string `json:"key"`
		}
		if !decode(w, r, &in) {
			return
		}
		lang := i18n.From(r.Context())
		address, ok := serverAddress(in.Address)
		if !ok {
			fail(w, http.StatusBadRequest, i18n.T(lang, "Type the server's address, such as 192.168.1.20."))
			return
		}
		if _, ok := pairing.NormalCode(in.Code); !ok {
			fail(w, http.StatusBadRequest, i18n.T(lang, "The code has 16 letters and digits, such as 7KQ2-M4XD-9PRT-3HWN."))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		p, err := pairing.Pair(ctx, s.servers.Identity(), s.appName, address, in.Code, in.Key)
		switch {
		case errors.Is(err, pairing.ErrCode):
			fail(w, http.StatusForbidden, i18n.T(lang, "That code didn't work. Make a new one on the server and try again."))
			return
		case errors.Is(err, pairing.ErrUnreachable):
			fail(w, http.StatusBadGateway, i18n.T(lang, "Can't reach that address from this computer."))
			return
		case errors.Is(err, pairing.ErrNotServer):
			fail(w, http.StatusBadGateway, i18n.T(lang, "What answers at that address is not the server the code came from."))
			return
		case err != nil:
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		entry, err := s.servers.Add(p, address, s.now())
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		reply(w, viewOf(entry, true))
	})
	mux.HandleFunc("DELETE /api/servers/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !s.fullSession(w, r) {
			return
		}
		ok, err := s.servers.Remove(r.PathValue("id"))
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !ok {
			fail(w, http.StatusNotFound, i18n.Tc(r.Context(), "There is no such server."))
			return
		}
		reply(w, s.serversView(r.Context()))
	})
	for _, m := range []string{"GET", "POST", "PUT", "DELETE"} {
		mux.HandleFunc(m+" /api/servers/{id}/api/", s.proxy)
	}
}

// fullSession lets through only a session that may do everything on this computer: a browser
// or app window opened with its link. A device that may only approve changes, and a paired app
// reaching this machine as a server, may not reach the servers this app is paired with.
func (s *Server) fullSession(w http.ResponseWriter, r *http.Request) bool {
	if s.servers == nil {
		fail(w, http.StatusNotFound, i18n.Tc(r.Context(), "This incentru connects to no servers."))
		return false
	}
	if requestScope(r) != "" {
		fail(w, http.StatusForbidden, i18n.Tc(r.Context(), "Do this on the computer the app runs on."))
		return false
	}
	return true
}

// serverAddress reads a typed server address, adding the usual port when there is none.
func serverAddress(typed string) (string, bool) {
	typed = strings.TrimSpace(typed)
	typed = strings.TrimPrefix(strings.TrimPrefix(typed, "https://"), "http://")
	typed = strings.TrimSuffix(typed, "/")
	if typed == "" || strings.ContainsAny(typed, "/?#@ ") {
		return "", false
	}
	host, port, err := net.SplitHostPort(typed)
	if err != nil {
		host, port = strings.Trim(typed, "[]"), strconv.Itoa(pairing.DefaultPort)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || host == "" {
		return "", false
	}
	return net.JoinHostPort(host, port), true
}

func viewOf(p pairing.PairedServer, reachable bool) ServerView {
	v := ServerView{ID: p.ID, Name: p.Name, Address: p.Address, Fingerprint: pairing.ShowFingerprint(p.Fingerprint),
		Paired: p.Paired, Reachable: reachable}
	if !p.LastSeen.IsZero() {
		seen := p.LastSeen
		v.LastSeen = &seen
	}
	return v
}

// serversView asks every paired server, at once, whether it answers.
func (s *Server) serversView(ctx context.Context) ServersView {
	list := s.servers.List()
	out := ServersView{Servers: make([]ServerView, len(list))}
	done := make(chan struct{}, len(list))
	for i, p := range list {
		go func() {
			defer func() { done <- struct{}{} }()
			ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+p.Address+"/api/me", nil)
			reachable := false
			if err == nil {
				if resp, err := s.serverClient(p).Do(req); err == nil {
					resp.Body.Close()
					reachable = resp.StatusCode == http.StatusOK
				}
			}
			if reachable {
				s.servers.Seen(p.ID, s.now())
				p, _ = s.servers.Get(p.ID)
			}
			out.Servers[i] = viewOf(p, reachable)
		}()
	}
	for range list {
		<-done
	}
	return out
}

// serverClient is the HTTP client to a paired server, over mutual TLS with its pinned key.
func (s *Server) serverClient(p pairing.PairedServer) *http.Client {
	key := p.ID + " " + p.Fingerprint
	if c, ok := s.serverHTTP.Load(key); ok {
		return c.(*http.Client)
	}
	c := &http.Client{
		Transport: pairing.Transport(s.servers.Identity(), p.Fingerprint),
		Timeout:   90 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	actual, _ := s.serverHTTP.LoadOrStore(key, c)
	return actual.(*http.Client)
}

// proxyHeaders are the headers of a request the app passes on to a paired server; nothing else,
// such as the browser's session, leaves this computer.
var proxyHeaders = []string{"Content-Type", "Accept", "Accept-Language"}

// answerHeaders are the headers of a paired server's answer the app passes back.
var answerHeaders = []string{"Content-Type", "Content-Disposition", "Content-Length", "ETag"}

// proxy passes a request under /api/servers/{id}/api/ to that paired server's API and its
// answer back.
func (s *Server) proxy(w http.ResponseWriter, r *http.Request) {
	if !s.fullSession(w, r) {
		return
	}
	p, ok := s.servers.Get(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusNotFound, i18n.Tc(r.Context(), "There is no such server."))
		return
	}
	inner := innerPath(r.URL.Path)
	if !strings.HasPrefix(inner, "/api/") {
		fail(w, http.StatusNotFound, i18n.Tc(r.Context(), "There is no such server."))
		return
	}
	signIn := r.Method == http.MethodPost && inner == "/api/sign-in/start"
	if signIn {
		// The system's sign-in sends the browser back to this app, which must be opened on
		// this computer for that.
		if !loopback(r.Host) {
			fail(w, http.StatusBadRequest, "Signing in works when the Client is opened on this computer. Paste a key or password instead.")
			return
		}
		if s.signInsAwayFull() {
			fail(w, http.StatusTooManyRequests, "Too many sign-ins are open. Finish one or wait a few minutes.")
			return
		}
	}
	target := url.URL{Scheme: "https", Host: p.Address, Path: inner, RawQuery: r.URL.RawQuery}
	var body io.Reader
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		body = r.Body
	}
	out, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), body)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	for _, h := range proxyHeaders {
		if v := r.Header.Get(h); v != "" {
			out.Header.Set(h, v)
		}
	}
	if signIn {
		out.Header.Set(signInHostHeader, r.Host)
	}
	resp, err := s.serverClient(p).Do(out)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		fail(w, http.StatusBadGateway, i18n.Tc(r.Context(), "Can't reach %s from this computer. Check that it is on and on the same network.", p.Name))
		return
	}
	defer resp.Body.Close()
	s.servers.Seen(p.ID, s.now())
	for _, h := range answerHeaders {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	// What a server answers is data, never a page of this app: a browser runs nothing in it.
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	if signIn && resp.StatusCode == http.StatusOK {
		// Note the sign-in, so this app's /signed-in keeps what the system sends back for it.
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		var started SignInStarted
		if err != nil || json.Unmarshal(b, &started) != nil || started.State == "" {
			w.Header().Del("Content-Length")
			fail(w, http.StatusBadGateway, i18n.Tc(r.Context(), "Can't reach %s from this computer. Check that it is on and on the same network.", p.Name))
			return
		}
		s.noteSignInAway(started.State)
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(b)
		return
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// WatchServers asks each paired server every minute for the changes that wait for approval
// there, and notifies about each new one with the server's name. The app's count of what needs
// the owner includes them.
func (s *Server) WatchServers(ctx context.Context, every time.Duration, notify func(Notice) error) {
	if s.servers == nil {
		return
	}
	seen := map[string]bool{}
	first := true
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		waiting := 0
		for _, p := range s.servers.List() {
			changes, err := s.serverApprovals(ctx, p)
			if err != nil {
				continue
			}
			for _, c := range changes {
				if c.State != "pending" {
					continue
				}
				waiting++
				key := p.ID + "/" + c.ID
				if seen[key] {
					continue
				}
				seen[key] = true
				if first {
					continue
				}
				lang := s.ops.Language(ctx)
				summary := c.Summary
				if summary == "" {
					summary = AskText(c, lang)
				}
				_ = notify(Notice{
					ID: "server-" + key, Title: i18n.T(lang, "%s: a change waits for your OK", p.Name),
					Body: CleanText(summary), Route: "server",
				})
			}
		}
		s.serverWaiting.Store(int64(waiting))
		first = false
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) serverApprovals(ctx context.Context, p pairing.PairedServer) ([]ApprovalSummary, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+p.Address+"/api/approvals", nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.serverClient(p).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	var v ApprovalsView
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&v); err != nil {
		return nil, err
	}
	s.servers.Seen(p.ID, s.now())
	return v.Changes, nil
}

// NearbyServer is an incentru server found on the local network. Its address is only a hint
// for the form: pairing still checks the server with the code.
type NearbyServer struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Paired  bool   `json:"paired"` // this app is already paired with it
}

// nearbyServers looks for servers on the local network. A server, and an app that cannot
// pair, lists none; a search that fails lists none too, so the form just asks for the address.
func (s *Server) nearbyServers(ctx context.Context) []NearbyServer {
	out := []NearbyServer{}
	if s.pair != nil || s.servers == nil || s.browse == nil {
		return out
	}
	found, err := s.browse(ctx, 1500*time.Millisecond)
	if err != nil {
		s.log.Warn("cannot look for servers on the local network", "error", err)
		return out
	}
	paired := s.servers.List()
	for _, f := range found {
		out = append(out, NearbyServer{Name: f.Name, Address: f.Address,
			Paired: slices.ContainsFunc(paired, func(p pairing.PairedServer) bool { return pairing.SameFingerprint(p.Fingerprint, f.Key) })})
	}
	return out
}
