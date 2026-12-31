// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/discovery"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/relay"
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
	// Pair, on a server, is its side of pairing: the Client then also listens on PairListen
	// for paired apps.
	Pair       *pairing.Server
	PairListen string
	// PairDiscovery, on a server, lets apps on the local network find it: it answers multicast
	// DNS queries for its name and pairing port.
	PairDiscovery bool
	// ServerName is the name a paired app shows for this server.
	ServerName string
	// Servers, in the app, are the servers it is paired with.
	Servers *pairing.Servers
	// AppName is the name this app pairs under, such as the computer's name.
	AppName string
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
	closing  context.Context // ends when the server starts to shut down
	close    context.CancelFunc

	mu       sync.Mutex
	first    string              // the one-time token made at start
	links    map[string]link     // one-time tokens not yet used
	sessions map[string]*session // by the SHA-256 of the session token

	write sync.Mutex // serialises the handlers that change the node

	signIns     map[string]pendingSignIn  // sign-ins started and not yet finished, by state
	signInsAway map[string]signInAway     // sign-ins this app started on paired servers, by state
	signedIn    map[string]signedInTokens // tokens of finished sign-ins, by handle
	tokenClient *http.Client              // asks the systems people sign in to; nil means the sign-in's own
	// signInBack are the answers the system's sign-in sent back to /signed-in, by state, for a
	// page that cannot hear the sign-in tab, such as the incentru app's window.
	signInBack map[string]SignInBack

	notices  notices  // notifications for the incentru app
	problems problems // what the app's menu lists beside the changes

	pair   *pairing.Server
	pairLn net.Listener // the listener for paired apps, or nil
	// relayFwd gives the relayed listener the connections of the current relay, relayLn.
	relayFwd *forwardListener
	relayMu  sync.Mutex
	relayLn  *relay.Listener
	// serverPaths records how the app last reached each paired server, by id.
	serverPaths sync.Map
	discover    bool // announce the pairing listener on the local network
	// browse looks for servers on the local network.
	browse     func(context.Context, time.Duration) ([]discovery.Found, error)
	serverName string
	servers    *pairing.Servers
	appName    string
	serverHTTP sync.Map // *http.Client to each paired server, by id and fingerprint
	// serverWaiting counts the changes waiting for approval on the paired servers.
	serverWaiting atomic.Int64

	hostMu sync.Mutex
	host   string       // the other address the Client listens on, or ""
	hostLn net.Listener // its listener
	// wantHost is the other address the Client was given; it differs from host while the
	// Client could not listen there.
	wantHost string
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
		links: map[string]link{}, sessions: map[string]*session{},
		pair: cfg.Pair, discover: cfg.PairDiscovery, browse: discovery.Browse, serverName: cfg.ServerName, servers: cfg.Servers, appName: cfg.AppName,
	}
	s.closing, s.close = context.WithCancel(context.Background())
	s.loadSessions()
	if s.first, err = s.newLink(""); err != nil {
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
	if cfg.Pair != nil {
		addr := cfg.PairListen
		if addr == "" {
			addr = ":" + strconv.Itoa(pairing.DefaultPort)
		}
		pl, err := net.Listen("tcp", addr)
		if err != nil {
			ln.Close()
			return nil, fmt.Errorf("the server cannot listen for apps on %s: %w", addr, err)
		}
		s.pairLn = tls.NewListener(pl, cfg.Pair.TLSConfig())
		s.relayFwd = newForwardListener()
		cfg.Pair.SetRelayURL(s.relayURL)
		cfg.Pair.OnChange(func() {
			if p, ok := s.ops.(aiProvider); ok {
				p.AppsChanged()
			}
			if ln := s.currentRelay(); ln != nil {
				ln.AppsChanged()
			}
		})
		s.loadRelay()
	}
	if cfg.Host != "" {
		if err := s.SetHost(cfg.Host); err != nil {
			s.hostMu.Lock()
			s.wantHost = cfg.Host
			s.hostMu.Unlock()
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

// PrivateAddresses are this machine's private IPv4 addresses (RFC 1918 and 100.64.0.0/10) on
// the network interfaces that are up and running, sorted: the addresses a device on the same
// network can reach it at. Container and virtual machine bridges are left out.
func PrivateAddresses() []string {
	var addrs []net.Addr
	for _, i := range discovery.LANInterfaces() {
		a, err := i.Addrs()
		if err == nil {
			addrs = append(addrs, a...)
		}
	}
	return privateIPv4(addrs)
}

// privateIPv4 keeps the private IPv4 addresses among addrs, once each and sorted.
func privateIPv4(addrs []net.Addr) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		ip4 := ip.To4()
		if a, ok := netip.AddrFromSlice(ip4); !ok || !discovery.IsPrivate(a) {
			continue
		}
		if s := ip4.String(); !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return bytes.Compare(net.ParseIP(a).To4(), net.ParseIP(b).To4())
	})
	return out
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
	s.host, s.hostLn, s.wantHost = host, ln, host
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

// HostProblem says the Client was given an other address but could not listen on it, and
// which address that is.
func (s *Server) HostProblem() (string, bool) {
	s.hostMu.Lock()
	defer s.hostMu.Unlock()
	return s.wantHost, s.wantHost != "" && s.host != s.wantHost
}

// HostLink makes a one-time link to the Client at its other address, for a browser on another
// device, opening a session of scope; "" when there is no other address.
func (s *Server) HostLink(scope string) (string, error) {
	host := s.Host()
	if host == "" {
		return "", nil
	}
	t, err := s.newLink(scope)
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
	var apps, relayed *http.Server
	if s.pairLn != nil {
		handler := s.pair.Handler(func() string { return s.serverName }, s.deviceGuard(s.routes()))
		appServer := func(h http.Handler) *http.Server {
			return &http.Server{
				Handler:           h,
				ReadHeaderTimeout: 10 * time.Second,
				ReadTimeout:       60 * time.Second,
				WriteTimeout:      120 * time.Second,
				IdleTimeout:       90 * time.Second,
				MaxHeaderBytes:    16 << 10,
				ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelError),
			}
		}
		apps = appServer(handler)
		go func() { _ = apps.Serve(s.pairLn) }()
		// Apps on other networks come through the relay, over the same TLS with pinned keys.
		relayed = appServer(relayedHandler(handler))
		go func() { _ = relayed.Serve(tls.NewListener(s.relayFwd, s.pair.TLSConfig())) }()
		s.announce(ctx)
	}
	defer s.stopRelay()
	select {
	case err := <-done:
		if apps != nil {
			apps.Close()
			relayed.Close()
		}
		return err
	case <-ctx.Done():
	case <-s.stop:
	}
	s.close()
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if apps != nil {
		_ = apps.Shutdown(shut)
		_ = relayed.Shutdown(shut)
	}
	err := s.srv.Shutdown(shut)
	<-done
	return err
}

// announce lets apps on the local network find the pairing listener until ctx is done or the
// Client stops. A listener on a loopback address is not announced.
func (s *Server) announce(ctx context.Context) {
	if !s.discover {
		return
	}
	tcp, ok := s.pairLn.Addr().(*net.TCPAddr)
	if !ok {
		return
	}
	a := discovery.Announcement{Name: s.serverName, Key: s.pair.Fingerprint(), Port: tcp.Port}
	if ip, ok := netip.AddrFromSlice(tcp.IP); ok && !ip.IsUnspecified() {
		if ip = ip.Unmap(); ip.IsLoopback() || !ip.Is4() {
			return
		}
		a.IP = ip
	}
	actx, cancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-s.stop:
			cancel()
		case <-actx.Done():
		}
	}()
	go func() {
		defer cancel()
		if err := discovery.Announce(actx, a, s.log); err != nil {
			s.log.Warn("apps on the local network cannot find this server; they type its address instead", "error", err)
		}
	}()
}

// PairAddress is the address the server listens on for paired apps, or nil.
func (s *Server) PairAddress() net.Addr {
	if s.pairLn == nil {
		return nil
	}
	return s.pairLn.Addr()
}

// deviceGuard lets a paired app, which the pairing listener let through, reach the API routes
// its scope allows: ScopeDeviceApprovals when the app may only approve changes (or, failing
// closed, when no paired app is known for the request), ScopeDevice otherwise. No browser is
// involved: the app's key stands for the session.
func (s *Server) deviceGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		lang := i18n.Pick(r.Header.Get("Accept-Language"))
		if lang == "" {
			lang = i18n.English
		}
		r = r.WithContext(i18n.WithLang(r.Context(), lang))
		w = &langWriter{ResponseWriter: w, lang: lang}
		scope := ScopeDevice
		if app, ok := pairing.AppOf(r); !ok || app.ApprovesOnly() {
			scope = ScopeDeviceApprovals
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") || !allows(scope, r.Method, r.URL.Path) {
			if scope == ScopeDeviceApprovals {
				fail(w, http.StatusForbidden, "This app may only approve changes on this server.")
			} else {
				fail(w, http.StatusForbidden, "Do this on the server itself.")
			}
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), scopeKey{}, scope))
		var ok bool
		if r, ok = s.ruled(w, r); !ok || !checkBody(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// keyless are the routes that need no session: the link exchange, and those that need the
// launch key instead.
var keyless = map[string]bool{
	"POST /api/session": true, "POST /api/link": true, "POST /api/stop": true,
	"GET /api/app": true, "POST /api/app/approve": true,
	"POST /api/app/copy-safe": true, "POST /api/app/names-back": true, "POST /api/app/shortcuts": true,
	"POST /api/server/pair-code": true, "GET /api/server/apps": true, "POST /api/server/unpair": true,
	"GET /api/server/relay": true, "POST /api/server/relay": true, "DELETE /api/server/relay": true,
	"POST /api/server/rights": true, "GET /api/server/routines": true,
}

// langWriter carries the language of the request it answers, so errors are written in it.
type langWriter struct {
	http.ResponseWriter
	lang string
}

func (w *langWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// writerLang is the language an answer is written in.
func writerLang(w http.ResponseWriter) string {
	if lw, ok := w.(*langWriter); ok {
		return lw.lang
	}
	return i18n.English
}

// scopeKey holds, in a request's context, the scope of the session that made it.
type scopeKey struct{}

// requestScope is the scope of the session that made r; "" is every right.
func requestScope(r *http.Request) string {
	v, _ := r.Context().Value(scopeKey{}).(string)
	return v
}

// fromApp reports whether r came from an app paired with this server, whatever its rights.
func fromApp(r *http.Request) bool {
	scope := requestScope(r)
	return scope == ScopeDevice || scope == ScopeDeviceApprovals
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
			fail(w, http.StatusForbidden, "Requests from other websites are refused.")
			return
		}
		// The system's sign-in page sends the browser back to /signed-in, a static page that
		// passes what it got to the Client's own tab; that one navigation comes from another site.
		comingBack := r.Method == http.MethodGet && r.URL.Path == signedInPath
		if f := r.Header.Get("Sec-Fetch-Site"); f != "" && f != "same-origin" && f != "none" && !comingBack && !opensPage(r) {
			fail(w, http.StatusForbidden, "Requests from other websites are refused.")
			return
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		// The page sends the language it shows in Accept-Language; answers use the same one.
		lang := i18n.Pick(r.Header.Get("Accept-Language"))
		if lang == "" {
			lang = i18n.English
		}
		r = r.WithContext(i18n.WithLang(r.Context(), lang))
		w = &langWriter{ResponseWriter: w, lang: lang}
		if isAPI(r.URL.Path) {
			h.Set("Cache-Control", "no-store")
			if !keyless[r.Method+" "+r.URL.Path] {
				scope, ok := s.authorised(r)
				if !ok {
					fail(w, http.StatusUnauthorized, "Run `incentru` to open the Client. Each link works once.")
					return
				}
				// A limited session reaches only the routes its scope lists.
				if !allows(scope, r.Method, r.URL.Path) {
					fail(w, http.StatusForbidden, "This device can only approve changes.")
					return
				}
				r = r.WithContext(context.WithValue(r.Context(), scopeKey{}, scope))
			}
			var ok bool
			if r, ok = s.ruled(w, r); !ok || !checkBody(w, r) {
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// opensPage reports whether r is a browser opening the app's page in a tab, as when someone clicks
// a link to it in webmail. The page is the same for everyone and holds no data; what it shows comes
// from /api, which stays closed to other sites.
func opensPage(r *http.Request) bool {
	return r.Method == http.MethodGet && !isAPI(r.URL.Path) &&
		r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-Dest") == "document"
}

// isAPI reports whether path belongs to the API.
func isAPI(path string) bool { return path == "/api" || strings.HasPrefix(path, "/api/") }

// checkBody refuses an API request that changes something unless it sends JSON, and limits how
// much it may send. A request to a paired server is limited as the server limits it.
func checkBody(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	mt, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
	if strings.TrimSpace(strings.ToLower(mt)) != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "send JSON")
		return false
	}
	limit := int64(maxBody)
	path := innerPath(r.URL.Path)
	if strings.HasPrefix(path, "/api/own-tasks/") && strings.Contains(path, "/messages/") {
		limit = 4 * contract.MaxOwnFile
	}
	switch path {
	case "/api/openapi/summary":
		limit = maxOpenAPIBody // an API's whole description
	case "/api/data/import":
		limit = maxImportBody // a whole setup file
	case "/api/offers", "/api/own-tasks", "/api/own-tasks/open", "/api/own-tasks/sample", "/api/own-tasks/draft", "/api/own-tasks/examples", "/api/own-tasks/answers", "/api/own-tasks/words", "/api/messages/look", "/api/messages/test":
		limit = 4 * contract.MaxOwnFile // a task's file, as text in JSON
	case "/api/own-actions", "/api/own-actions/check", "/api/own-actions/try":
		limit = 256 << 10 // a form with all its rows
	case "/api/scripts/read", "/api/scripts":
		limit = 1 << 20
	case "/api/copies/open", "/api/files":
		limit = maxCopyFile // a file to open
	case "/api/lists/read", "/api/tables/read", "/api/sites/read":
		limit = maxListBody // a spreadsheet
	case "/api/copies/words":
		limit = maxWordsBody
	case "/api/copies/text", "/api/copies/names-back", "/api/app/copy-safe", "/api/app/names-back":
		limit = maxCopyTextBody // a pasted text
	default:
		if strings.HasPrefix(path, "/api/tasks/") && strings.HasSuffix(path, "/beside/read") {
			limit = maxListBody // the file a script wrote
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	return true
}
