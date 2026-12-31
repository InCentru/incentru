// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package aiaddress serves an authenticated MCP resource at one configured URL.
package aiaddress

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/mcp"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/version"
)

const modern = "2026-07-28"

var legacy = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

var authPaths = []string{"/authorize", "/token", "/register", "/revoke", "/.well-known/oauth-authorization-server", "/.well-known/openid-configuration"}

const metadata = "/.well-known/oauth-protected-resource"
const sessionHeader = "Mcp-Session-Id"
const ns = "io.modelcontextprotocol/"

// Principal identifies a sign-in across access token renewals. App is the
// fingerprint of the paired app for a standalone sign-in.
type Principal struct{ Person, Client, Grant, App string }
type Config struct {
	URL, Dir      string
	Issuer        func() string
	Authorization http.Handler
	Verify        func(token string) (Principal, time.Time, bool)
	Allowed       func(Principal) bool
	Session       func(Principal) (mcp.Config, error)
}

func Parse(raw string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil {
		return nil, errors.New("invalid AI address")
	}
	local := net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost"
	reserved := strings.HasPrefix(u.Path, "/.well-known/") || slices.Contains(authPaths, u.Path)
	if u.Hostname() == "" || u.User != nil || u.Path == "" || u.Path == "/" || reserved ||
		path.Clean(u.Path) != u.Path || strings.ContainsAny(raw, "?#%\\") || u.String() != raw ||
		(u.Scheme != "https" && !(u.Scheme == "http" && local)) {
		return nil, errors.New("use an HTTPS address with a path and no query or fragment, such as https://incentru.example.org/mcp")
	}
	return u, nil
}

type handler struct {
	Config
	u        *url.URL
	origin   string
	mu       sync.Mutex
	sessions map[string]*session
	calls    chan struct{}
	streams  chan struct{}
	ctx      context.Context
	ending   sync.WaitGroup // the watch over the sessions and the records being closed
}
type session struct {
	*mcp.Session
	who           Principal
	created, last time.Time
	ctx           context.Context
	stop          context.CancelFunc
	calls         chan struct{}
	mu            sync.Mutex
	pending       map[string]context.CancelFunc
	numbers       *numbers
	watching      bool
	listeners     map[chan [32]byte]bool
}

// New answers AI tools until ctx ends.
func New(ctx context.Context, c Config) (*handler, error) {
	u, err := Parse(c.URL)
	if err != nil {
		return nil, err
	}
	h := &handler{Config: c, u: u, origin: u.Scheme + "://" + u.Host, sessions: map[string]*session{}, calls: make(chan struct{}, 64), streams: make(chan struct{}, 128), ctx: ctx}
	h.ending.Go(h.sweep)
	return h, nil
}

// Wait returns once every session has ended and its record is closed, after the handler's context
// ended. A call that does not stop holds it up for a few seconds at most.
func (h *handler) Wait() {
	done := make(chan struct{})
	go func() { h.ending.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

func (h *handler) sweep() {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-h.ctx.Done():
		case <-tick.C:
		}
		h.mu.Lock()
		for id, s := range h.sessions {
			if h.ctx.Err() != nil || time.Since(s.last) > 12*time.Hour || !h.Allowed(s.who) {
				h.remove(id)
			} else {
				s.poll()
			}
		}
		h.mu.Unlock()
		if h.ctx.Err() != nil {
			return
		}
	}
}

// poll shares one digest computation between every listener for the session.
// A slow call must not hold up the checks for other people.
func (s *session) poll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watching || len(s.listeners) == 0 {
		return
	}
	s.watching = true
	go func() {
		digest, err := s.ToolsDigest(s.ctx)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.watching = false
		if err != nil {
			return
		}
		for ch := range s.listeners {
			select {
			case ch <- digest:
			default:
			}
		}
	}()
}

func (h *handler) remove(id string) {
	if s := h.sessions[id]; s != nil {
		delete(h.sessions, id)
		s.stop()
		h.ending.Go(s.End)
	}
}
func (h *handler) get(who Principal, id string, init, current bool) (string, *session, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ctx.Err() != nil {
		return "", nil, 503
	}
	if current {
		key, _ := json.Marshal(who)
		id = ":" + string(key)
	} else if strings.HasPrefix(id, ":") {
		return "", nil, 404
	}
	if !init {
		if id == "" {
			return "", nil, 400
		}
		if s := h.sessions[id]; s != nil && s.who == who {
			s.last = time.Now()
			return id, s, 200
		}
		if !current {
			return "", nil, 404
		}
	}
	if init {
		count := 0
		old := ""
		for k, s := range h.sessions {
			if s.who == who && !strings.HasPrefix(k, ":") {
				count++
				if old == "" || s.created.Before(h.sessions[old].created) {
					old = k
				}
			}
		}
		if count >= 20 {
			h.remove(old)
		}
		id = rand.Text()
	}
	if len(h.sessions) >= 512 {
		return "", nil, 429
	}
	cfg, err := h.Session(who)
	if err != nil {
		return "", nil, 503
	}
	cfg.Caller = &rules.Caller{Person: who.Person}
	cfg.Org = nil
	cfg.UsualJobs = nil
	cfg.Jobs = nil
	cfg.ListChanged = true
	ctx, stop := context.WithCancel(h.ctx)
	n := &numbers{dir: h.Dir}
	cfg.Number = n.next
	machine := cfg.Machine
	cfg.Machine = func(c *mcp.Config) error {
		if n.failed.Load() || !h.Allowed(who) {
			return errors.New("session unavailable")
		}
		if machine != nil {
			return machine(c)
		}
		return nil
	}
	s := &session{Session: mcp.New(cfg), who: who, last: time.Now(), created: time.Now(), ctx: ctx, stop: stop, calls: make(chan struct{}, 4), pending: make(map[string]context.CancelFunc), numbers: n}
	h.sessions[id] = s
	return id, s, 200
}

type object = map[string]any

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !strings.EqualFold(r.Host, h.u.Host) {
		w.WriteHeader(421)
		return
	}
	p := r.URL.EscapedPath()
	protected := p == metadata+h.u.Path || p == metadata
	if p != h.u.Path && !protected && (h.Authorization == nil || !slices.Contains(authPaths, p)) {
		w.WriteHeader(404)
		return
	}
	if o := r.Header.Values("Origin"); len(o) > 0 && (len(o) != 1 || o[0] != h.origin) {
		w.WriteHeader(403)
		return
	}
	auth := r.Header.Values("Authorization")
	r.Header.Del("Authorization")
	if protected {
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		issuer := h.Issuer()
		if issuer == "" {
			w.WriteHeader(503)
			return
		}
		write(w, 200, object{"resource": h.URL, "authorization_servers": []string{issuer}, "scopes_supported": []string{"incentru"}, "bearer_methods_supported": []string{"header"}})
		return
	}
	if p != h.u.Path {
		h.Authorization.ServeHTTP(w, r)
		return
	}
	var who Principal
	var expiry time.Time
	var ok bool
	if len(auth) == 1 {
		scheme, raw, _ := strings.Cut(auth[0], " ")
		if strings.EqualFold(scheme, "Bearer") && raw != "" {
			who, expiry, ok = h.Verify(raw)
		}
	}
	if !ok || who.Grant == "" || who.Client == "" || !expiry.After(time.Now()) {
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s%s%s", scope="incentru"`, h.origin, metadata, h.u.Path))
		w.WriteHeader(401)
		return
	}
	if !h.Allowed(who) {
		w.WriteHeader(403)
		return
	}
	id := r.Header.Get(sessionHeader)
	if len(r.Header.Values(sessionHeader)) > 1 {
		w.WriteHeader(400)
		return
	}
	if r.Method != "POST" {
		if id == "" || (r.Method != "GET" && r.Method != "DELETE") {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(405)
			return
		}
		_, s, status := h.get(who, id, false, false)
		if s == nil {
			w.WriteHeader(status)
			return
		}
		if r.Method == "DELETE" {
			h.mu.Lock()
			h.remove(id)
			h.mu.Unlock()
			w.WriteHeader(204)
			return
		}
		h.listen(w, r, s, nil, true, expiry)
		return
	}
	h.post(w, r, who, id, expiry)
}

func (h *handler) post(w http.ResponseWriter, r *http.Request, who Principal, id string, expiry time.Time) {
	held := true
	select {
	case h.calls <- struct{}{}:
		defer func() {
			if held {
				<-h.calls
			}
		}()
	default:
		w.WriteHeader(429)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		w.WriteHeader(413)
		return
	}
	var q struct {
		JSONRPC, Method string
		ID, Params      json.RawMessage
	}
	fail := func(status, code int, msg string) {
		e := object{"code": code, "message": msg}
		if code == -32022 {
			e["data"] = object{"supported": []string{modern}}
		}
		write(w, status, object{"jsonrpc": "2.0", "id": q.ID, "error": e})
	}
	if !json.Valid(body) {
		fail(400, -32700, "Parse error")
		return
	}
	if !jsontext.Value(body).IsValid() || json.Unmarshal(body, &q) != nil || q.JSONRPC != "2.0" || q.Method == "" {
		fail(400, -32600, "Invalid request")
		return
	}
	var params struct {
		Name string
		Meta struct {
			Version string                         `json:"io.modelcontextprotocol/protocolVersion"`
			Client  struct{ Name, Version string } `json:"io.modelcontextprotocol/clientInfo"`
			Caps    object                         `json:"io.modelcontextprotocol/clientCapabilities"`
		} `json:"_meta"`
		Notifications struct {
			Tools bool `json:"toolsListChanged"`
		}
		RequestID json.RawMessage
	}
	if len(q.Params) > 0 && json.Unmarshal(q.Params, &params) != nil {
		fail(400, -32602, "Invalid parameters")
		return
	}
	v := r.Header.Get("MCP-Protocol-Version")
	init := q.Method == "initialize"
	current := params.Meta.Version != "" || v == modern || (!init && id == "" && r.Header.Get("Mcp-Method") != "")
	if current {
		m := params.Meta
		if m.Version == "" || m.Client.Name == "" || m.Client.Version == "" || m.Caps == nil {
			fail(400, -32602, "Missing request metadata")
			return
		}
		header := r.Header.Get("Mcp-Name")
		if strings.HasPrefix(header, "=?base64?") && strings.HasSuffix(header, "?=") {
			b, e := base64.StdEncoding.DecodeString(strings.TrimSuffix(strings.TrimPrefix(header, "=?base64?"), "?="))
			if e != nil {
				fail(400, -32020, "Header mismatch")
				return
			}
			header = string(b)
		}
		needsName := q.Method == "tools/call" || q.Method == "prompts/get"
		if id != "" || v != m.Version || r.Header.Get("Mcp-Method") != q.Method ||
			len(r.Header.Values("Mcp-Method")) != 1 || len(r.Header.Values("MCP-Protocol-Version")) != 1 ||
			len(r.Header.Values("Mcp-Name")) > 1 || needsName && (header == "" || header != params.Name) ||
			!needsName && header != "" {
			fail(400, -32020, "Header mismatch")
			return
		}
		if v != modern {
			fail(400, -32022, "Unsupported protocol version")
			return
		}
	} else if !init && v != "" && !slices.Contains(legacy, v) || init && id != "" {
		w.WriteHeader(400)
		return
	}
	notification := strings.HasPrefix(q.Method, "notifications/")
	var rpcID any
	if notification != (len(q.ID) == 0) || !notification && (json.Unmarshal(q.ID, &rpcID) != nil || !validID(rpcID)) {
		fail(400, -32600, "Invalid request id")
		return
	}
	supported := slices.Contains([]string{"tools/list", "tools/call", "prompts/list", "prompts/get"}, q.Method)
	if current {
		supported = supported || q.Method == "server/discover" || q.Method == "subscriptions/listen"
	} else {
		supported = supported || init || q.Method == "ping"
	}
	if !notification && !supported {
		fail(404, -32601, "Method not found")
		return
	}
	key, s, status := h.get(who, id, init, current)
	if s == nil {
		w.WriteHeader(status)
		return
	}
	if init {
		w.Header().Set(sessionHeader, key)
	}
	if notification {
		if q.Method == "notifications/cancelled" {
			s.mu.Lock()
			if cancel := s.pending[string(params.RequestID)]; cancel != nil {
				cancel()
			}
			s.mu.Unlock()
		}
		w.WriteHeader(202)
		return
	}
	if q.Method == "subscriptions/listen" {
		<-h.calls
		held = false
		h.listen(w, r, s, q.ID, params.Notifications.Tools, expiry)
		return
	}
	if q.Method == "server/discover" {
		write(w, 200, object{"jsonrpc": "2.0", "id": q.ID, "result": object{"resultType": "complete", "supportedVersions": []string{modern}, "capabilities": object{"tools": object{"listChanged": true}, "prompts": object{}}, "_meta": object{ns + "serverInfo": object{"name": "incentru", "version": version.Version}}, "ttlMs": 0, "cacheScope": "private"}})
		return
	}
	select {
	case s.calls <- struct{}{}:
		defer func() { <-s.calls }()
	default:
		w.WriteHeader(429)
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	if current {
		defer context.AfterFunc(r.Context(), cancel)()
	} else {
		k := string(q.ID)
		s.mu.Lock()
		if _, exists := s.pending[k]; exists {
			s.mu.Unlock()
			fail(400, -32600, "Duplicate request id")
			return
		}
		s.pending[k] = cancel
		s.mu.Unlock()
		defer func() { s.mu.Lock(); delete(s.pending, k); s.mu.Unlock() }()
	}
	answer := make(chan object, 1)
	go func() {
		result, err := s.Handle(ctx, params.Meta.Client.Name, q.Method, q.Params)
		out := object{"jsonrpc": "2.0", "id": q.ID}
		if err != nil || s.numbers.failed.Load() {
			var rpc *mcp.RPCError
			if !errors.As(err, &rpc) {
				rpc = &mcp.RPCError{Code: -32603, Message: "Request failed"}
			}
			out["error"] = rpc
		} else {
			if current {
				if m, ok := result.(object); ok {
					m["resultType"] = "complete"
					if strings.HasSuffix(q.Method, "/list") {
						m["ttlMs"] = 0
						m["cacheScope"] = "private"
					}
				}
			}
			out["result"] = result
		}
		answer <- out
	}()
	slow := time.NewTimer(5 * time.Second)
	defer slow.Stop()
	select {
	case a := <-answer:
		write(w, 200, a)
	case <-slow.C:
		stream(w)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case a := <-answer:
				event(w, a)
				return
			case <-ticker.C:
				comment(w)
			}
		}
	}
}

func validID(id any) bool {
	switch id.(type) {
	case string, float64:
		return true
	}
	return false
}

func stream(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	comment(w)
}
func comment(w http.ResponseWriter) {
	fmt.Fprint(w, ":\n\n")
	_ = http.NewResponseController(w).Flush()
}
func event(w http.ResponseWriter, v object) {
	b, _ := json.Marshal(v)
	fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
	_ = http.NewResponseController(w).Flush()
}
func (h *handler) listen(w http.ResponseWriter, r *http.Request, s *session, id json.RawMessage, tools bool, expiry time.Time) {
	select {
	case h.streams <- struct{}{}:
		defer func() { <-h.streams }()
	default:
		w.WriteHeader(429)
		return
	}
	type answer struct {
		digest [32]byte
		err    error
	}
	first := make(chan answer, 1)
	go func() {
		d, err := s.ToolsDigest(s.ctx)
		first <- answer{d, err}
	}()
	// The digest waits for the session's running call. After a second the stream opens without it,
	// and the first check afterwards tells the client, whose list may be older.
	var now answer
	select {
	case now = <-first:
		if now.err != nil {
			w.WriteHeader(503)
			return
		}
	case <-time.After(time.Second):
	}
	digest := now.digest
	stream(w)
	notify := func(method string) {
		m := object{"jsonrpc": "2.0", "method": "notifications/" + method}
		if id != nil {
			p := object{"_meta": object{ns + "subscriptionId": id}}
			if method == "subscriptions/acknowledged" {
				p["notifications"] = object{"toolsListChanged": tools}
			}
			m["params"] = p
		}
		event(w, m)
	}
	if id != nil {
		notify("subscriptions/acknowledged")
	}
	var changes chan [32]byte
	if tools {
		changes = make(chan [32]byte, 1)
		s.mu.Lock()
		if s.listeners == nil {
			s.listeners = map[chan [32]byte]bool{}
		}
		s.listeners[changes] = true
		s.mu.Unlock()
		defer func() { s.mu.Lock(); delete(s.listeners, changes); s.mu.Unlock() }()
	}
	expires := time.NewTimer(time.Until(expiry))
	defer expires.Stop()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.ctx.Done():
			return
		case <-expires.C:
			return
		case <-ping.C:
			comment(w)
		case next := <-changes:
			if next != digest {
				digest = next
				notify("tools/list_changed")
			}
		}
	}
}
