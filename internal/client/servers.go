// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/relay"
	"github.com/InCentru/incentru/internal/rules"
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

// ServerRoutines is what `incentru server status` says of the server's routines: how many are on,
// and when the next one runs, such as "tomorrow at 08:00", or "" when none is on a schedule.
type ServerRoutines struct {
	On   int    `json:"on"`
	Next string `json:"next,omitempty"`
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
	// Via is how the app last reached the server: "direct" on the same network, or "relay".
	Via string `json:"via,omitempty"`
	// Relay is the host of the relay the server is reachable through from other networks, or "".
	Relay string `json:"relay,omitempty"`
	// Rights is "approve" when the server lets this app only see and decide changes, "" when it
	// lets it do everything.
	Rights string `json:"rights,omitempty"`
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
	s.aiRoutes(mux)
	s.relayRoutes(mux)
	// On a server: `incentru server pair`, `server apps`, `server rights`, `server unpair` and
	// `server status` ask with the launch key.
	mux.HandleFunc("POST /api/server/pair-code", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) || s.pair == nil {
			fail(w, http.StatusUnauthorized, "This needs the incentru service on this machine.")
			return
		}
		// An empty body asks for a code that pairs an app with full rights.
		var in struct {
			Rights string `json:"rights"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			fail(w, http.StatusBadRequest, "The request could not be read.")
			return
		}
		rights, err := pairing.ParseRights(in.Rights)
		if err != nil {
			fail(w, http.StatusBadRequest, `Rights must be "full" or "approve".`)
			return
		}
		code, expires, err := s.pair.NewCode(rights)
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
	// Only the count and the time: what the routines are and do needs a session.
	mux.HandleFunc("GET /api/server/routines", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) || s.pair == nil {
			fail(w, http.StatusUnauthorized, "This needs the incentru service on this machine.")
			return
		}
		answer(w, s, call(func() (ServerRoutines, error) {
			rs, err := s.ops.Routines(rules.OnMachine(r.Context()))
			if err != nil {
				return ServerRoutines{}, err
			}
			var out ServerRoutines
			for _, one := range rs {
				if one.On {
					out.On++
				}
			}
			if next := nextRoutine(rs); next != nil {
				out.Next = next.NextWords
			}
			return out, nil
		}))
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
	mux.HandleFunc("POST /api/server/rights", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) || s.pair == nil {
			fail(w, http.StatusUnauthorized, "This needs the incentru service on this machine.")
			return
		}
		var in struct {
			Name   string `json:"name"`
			Rights string `json:"rights"`
		}
		if !decode(w, r, &in) {
			return
		}
		rights, err := pairing.ParseRights(in.Rights)
		if err != nil {
			fail(w, http.StatusBadRequest, `Rights must be "full" or "approve".`)
			return
		}
		ok, err := s.pair.SetRights(in.Name, rights)
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		reply(w, map[string]bool{"changed": ok})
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
		reply(w, viewOf(entry, true, "direct"))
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
	mux.HandleFunc("GET /api/servers/my-setup", func(w http.ResponseWriter, r *http.Request) {
		if !s.fullSession(w, r) {
			return
		}
		answer(w, s, call(func() (MySetup, error) { return s.mySetup(r.Context()) }))
	})
	mux.HandleFunc("GET /api/servers/set-up", func(w http.ResponseWriter, r *http.Request) {
		if !s.fullSession(w, r) {
			return
		}
		reply(w, serverSetUp)
	})
	mux.HandleFunc("POST /api/servers/{id}/copy-setup", s.copySetup)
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

func viewOf(p pairing.PairedServer, reachable bool, via string) ServerView {
	v := ServerView{ID: p.ID, Name: p.Name, Address: p.Address, Fingerprint: pairing.ShowFingerprint(p.Fingerprint),
		Paired: p.Paired, Reachable: reachable, Rights: p.Rights}
	if reachable {
		v.Via = via
	}
	if u, err := url.Parse(p.Relay); err == nil && p.Relay != "" {
		v.Relay = u.Host
	}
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
			wait := 4 * time.Second
			if p.Relay != "" || len(s.knownRelays(p)) > 0 {
				// Time for the direct attempt and then the relay.
				wait = directTimeout + relay.DialTimeout
			}
			ctx, cancel := context.WithTimeout(ctx, wait)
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
			out.Servers[i] = viewOf(p, reachable, s.pathOf(p.ID).last())
		}()
	}
	for range list {
		<-done
	}
	return out
}

// serverClient is the HTTP client to a paired server, over mutual TLS with its pinned key: on
// the same network, or through the relay the server named.
func (s *Server) serverClient(p pairing.PairedServer) *http.Client {
	key := p.ID + " " + p.Fingerprint + " " + p.Address + " " + p.Relay
	if c, ok := s.serverHTTP.Load(key); ok {
		return c.(*http.Client)
	}
	dial := func(ctx context.Context) (net.Conn, error) { return s.dialServer(ctx, p) }
	c := &http.Client{
		Transport: &relayNews{
			next: pairing.Transport(s.servers.Identity(), p.Fingerprint, dial),
			id:   p.ID, servers: s.servers,
		},
		Timeout: 90 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	actual, loaded := s.serverHTTP.LoadOrStore(key, c)
	if !loaded {
		// Drop the clients for the server's earlier address or relay.
		s.serverHTTP.Range(func(k, _ any) bool {
			if k != key && strings.HasPrefix(k.(string), p.ID+" ") {
				s.serverHTTP.Delete(k)
			}
			return true
		})
	}
	return actual.(*http.Client)
}

// directTimeout is how long the app tries a server's address on the local network before the
// relay.
const directTimeout = 3 * time.Second

// relayFirstFor is how long after a failed direct attempt the app tries the relay first.
const relayFirstFor = 5 * time.Minute

// serverPath is how the app reaches a paired server.
type serverPath struct {
	mu         sync.Mutex
	via        string
	relayFirst time.Time // until then, try the relay first
}

func (sp *serverPath) last() string {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return sp.via
}

func (s *Server) pathOf(id string) *serverPath {
	sp, _ := s.serverPaths.LoadOrStore(id, &serverPath{})
	return sp.(*serverPath)
}

// knownRelays are the relays the app may try for a paired server that has not named one, or
// whose own relay fails: those its other paired servers named, and this computer's own server
// relay. People usually put all their servers on one relay, so an app that knows any of them
// finds the rest. Trying one is safe: the relay only passes bytes, the app checks the server's
// pinned key over it, and the relay lets through only the apps the server allows. What a relay
// learns is that this app asked for that server's fingerprint.
func (s *Server) knownRelays(p pairing.PairedServer) []string {
	seen := map[string]bool{"": true, p.Relay: true}
	var out []string
	add := func(u string) {
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	for _, o := range s.servers.List() {
		if o.ID != p.ID {
			add(o.Relay)
		}
	}
	add(s.relayURL())
	sort.Strings(out)
	return out
}

// dialRelays connects to a paired server through any of the relays, all tried at once; the
// first to connect wins and the others are closed.
func (s *Server) dialRelays(ctx context.Context, p pairing.PairedServer, urls []string) (net.Conn, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		c   net.Conn
		err error
	}
	results := make(chan result, len(urls))
	for _, u := range urls {
		go func() {
			c, err := relay.Dial(ctx, u, s.servers.Identity(), p.Fingerprint, nil)
			results <- result{c, err}
		}()
	}
	var errs []error
	for i := range urls {
		r := <-results
		if r.err == nil {
			if left := len(urls) - i - 1; left > 0 {
				go func() {
					for range left {
						if r := <-results; r.c != nil {
							r.c.Close()
						}
					}
				}()
			}
			return r.c, nil
		}
		errs = append(errs, r.err)
	}
	return nil, errors.Join(errs...)
}

// dialServer connects to a paired server: at its address on the local network, then through
// the relay it named, or the relays the app knows of when it named none or that one fails.
// After the address fails, the relays are tried first for a while, so that an app away from
// the office does not wait for the address every time. A relay found this way is recorded only
// when the server itself names it on its answer (relayNews).
func (s *Server) dialServer(ctx context.Context, p pairing.PairedServer) (net.Conn, error) {
	sp := s.pathOf(p.ID)
	direct := func() (net.Conn, error) {
		return (&net.Dialer{Timeout: directTimeout}).DialContext(ctx, "tcp", p.Address)
	}
	others := s.knownRelays(p)
	viaRelay := func() (net.Conn, error) {
		var errs []error
		if p.Relay != "" {
			c, err := relay.Dial(ctx, p.Relay, s.servers.Identity(), p.Fingerprint, nil)
			if err == nil {
				return c, nil
			}
			errs = append(errs, err)
		}
		if len(others) > 0 {
			c, err := s.dialRelays(ctx, p, others)
			if err == nil {
				return c, nil
			}
			errs = append(errs, err)
		}
		return nil, errors.Join(errs...)
	}
	took := func(via string, c net.Conn) (net.Conn, error) {
		sp.mu.Lock()
		sp.via = via
		if via == "direct" {
			sp.relayFirst = time.Time{}
		}
		sp.mu.Unlock()
		return c, nil
	}
	if p.Relay == "" && len(others) == 0 {
		c, err := direct()
		if err != nil {
			return nil, err
		}
		return took("direct", c)
	}
	sp.mu.Lock()
	relayFirst := s.now().Before(sp.relayFirst)
	sp.mu.Unlock()
	if relayFirst {
		if c, err := viaRelay(); err == nil {
			return took("relay", c)
		}
	}
	c, err := direct()
	if err == nil {
		return took("direct", c)
	}
	if relayFirst {
		return nil, err
	}
	sp.mu.Lock()
	sp.relayFirst = s.now().Add(relayFirstFor)
	sp.mu.Unlock()
	c, rerr := viaRelay()
	if rerr != nil {
		return nil, errors.Join(err, rerr)
	}
	return took("relay", c)
}

// unreachable is the error shown when the app reaches a paired server neither directly nor
// through a relay.
func unreachable(ctx context.Context, p pairing.PairedServer) string {
	if p.Relay != "" {
		return i18n.Tc(ctx, "Can't reach %s from this computer, on this network or through its relay. Check that it is on.", p.Name)
	}
	return i18n.Tc(ctx, "Can't reach %s from this computer. Check that it is on and on the same network. If it has a relay now, open this app once on that network so it learns of it.", p.Name)
}

// relayNews records the relay a paired server names on its answers, and the rights it gives this
// app. Only answers over TLS with the server's pinned key reach it, so no one else can point the
// app at a relay.
type relayNews struct {
	next    http.RoundTripper
	id      string
	servers *pairing.Servers
}

func (rn *relayNews) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := rn.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if v := resp.Header.Get(pairing.RelayHeader); v != "" {
		if v == pairing.RelayNone {
			v = ""
		}
		rn.servers.SetRelay(rn.id, v)
	}
	if v := resp.Header.Get(pairing.RightsHeader); v != "" {
		rn.servers.SetRights(rn.id, v)
	}
	return resp, nil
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
	if r.Method == http.MethodPost && inner == "/api/sign-in/finish" {
		b, ok := s.finishAway(w, r, p.ID)
		if !ok {
			return
		}
		body = bytes.NewReader(b)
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
	if signIn && loopback(r.Host) {
		// Where the system's sign-in sends the browser back to. Without it, the server refuses
		// the sign-ins that need to come back.
		out.Header.Set(signInHostHeader, r.Host)
	}
	resp, err := s.serverClient(p).Do(out)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		fail(w, http.StatusBadGateway, unreachable(r.Context(), p))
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
			fail(w, http.StatusBadGateway, unreachable(r.Context(), p))
			return
		}
		s.noteSignInAway(p.ID, started)
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(b)
		return
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// finishAway is the finish of a sign-in started on the paired server, as it is passed on: the
// state and code the page sent, and what a WordPress site sent back to this computer for that
// server's sign-in, which the page never sees. ok is false when the request was answered.
func (s *Server) finishAway(w http.ResponseWriter, r *http.Request, server string) (body []byte, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	var f SignInFinish
	if !decode(w, r, &f) {
		return nil, false
	}
	f.SiteAnswer = s.takeSiteAnswer(f.State, server)
	b, err := json.Marshal(f)
	if err != nil {
		fail(w, http.StatusBadRequest, "The request could not be read.")
		return nil, false
	}
	return b, true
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
				if c.State != "pending" || c.NotYours {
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
				route := "on/" + p.ID + "/approvals/" + c.ID
				if _, err := applink.ParseRoute(route); err != nil { // the server chose the id
					route = "server"
				}
				_ = notify(Notice{
					ID: "server-" + key, Title: i18n.T(lang, "%s: a change waits for your OK", p.Name),
					Body: CleanText(summary), Route: route,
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
