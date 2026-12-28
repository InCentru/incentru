// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package pairing

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// The files a server keeps in its state directory.
const (
	ServerDir   = "server"
	keyFile     = "tls.json"
	devicesFile = "apps.json"
	nameFile    = "name"
)

// ErrCode is the answer to a code that is wrong, expired or spent.
var ErrCode = errors.New("that code didn't work")

// App is an app paired with the server.
type App struct {
	Name        string    `json:"name"`
	Fingerprint string    `json:"fingerprint"`
	Paired      time.Time `json:"paired"`
	// Rights is what the app may do on the server: RightsFull ("") or RightsApprove.
	Rights string `json:"rights,omitempty"`
}

// The rights a paired app can have.
const (
	// RightsFull lets the app do everything the server's own screens can, except manage the
	// server's pairing and relay.
	RightsFull = ""
	// RightsApprove lets the app only see and decide the changes waiting for approval.
	RightsApprove = "approve"
)

// ErrRights is the answer to rights that are neither RightsFull nor RightsApprove.
var ErrRights = errors.New(`rights must be "full" or "approve"`)

// ParseRights reads rights as a person or a request gives them: "", "full" or "approve".
func ParseRights(v string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "full":
		return RightsFull, nil
	case RightsApprove:
		return RightsApprove, nil
	}
	return "", ErrRights
}

// ApprovesOnly reports whether the app may only see and decide changes. Rights the server
// doesn't know count as approve only, so that an odd value in the apps' file grants nothing more.
func (a App) ApprovesOnly() bool { return a.Rights != RightsFull }

// RightsName is the app's rights as RightsHeader gives them: "full" or "approve".
func (a App) RightsName() string {
	if a.ApprovesOnly() {
		return RightsApprove
	}
	return "full"
}

// Server is the server's side of pairing: its key, the code it shows, and the apps paired with
// it.
type Server struct {
	id   Identity
	path string // the paired apps' file
	now  func() time.Time

	mu       sync.Mutex
	code     *pending
	apps     []App
	onChange func()
	relayURL func() string
}

type pending struct {
	key     [32]byte
	expires time.Time
	rights  string
}

// OpenServer reads the server's key and paired apps from dir/server, making a key on first use.
func OpenServer(dir, name string) (*Server, error) {
	base := filepath.Join(dir, ServerDir)
	id, err := LoadIdentity(filepath.Join(base, keyFile), name)
	if err != nil {
		return nil, err
	}
	s := &Server{id: id, path: filepath.Join(base, devicesFile), now: time.Now}
	raw, err := os.ReadFile(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(raw, &s.apps); err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
	}
	// ReadServer tells other processes the name. The server works without it.
	if was, err := os.ReadFile(filepath.Join(base, nameFile)); err != nil || string(was) != name {
		_ = writeFile(filepath.Join(base, nameFile), []byte(name))
	}
	return s, nil
}

// ServerInfo is what a server's state directory tells of it.
type ServerInfo struct {
	// ID is the server's id in the apps paired with it (PairedServer.ID).
	ID   string
	Name string
	Apps []App
}

// ReadServer tells of the server that runs on dir, for another process on the same directory. It
// reports false when no server ever ran there, and changes nothing.
func ReadServer(dir string) (ServerInfo, bool) {
	base := filepath.Join(dir, ServerDir)
	id, err := readIdentity(filepath.Join(base, keyFile))
	if err != nil {
		return ServerInfo{}, false
	}
	name, err := os.ReadFile(filepath.Join(base, nameFile))
	if err != nil || strings.TrimSpace(string(name)) == "" {
		name = []byte(cmp.Or(id.Cert.Leaf.Subject.CommonName, "incentru"))
	}
	info := ServerInfo{ID: ServerID(id.Fingerprint), Name: cleanName(string(name))}
	if raw, err := os.ReadFile(filepath.Join(base, devicesFile)); err == nil {
		_ = json.Unmarshal(raw, &info.Apps)
	}
	return info, true
}

// Fingerprint is the server key's fingerprint, which the app pins.
func (s *Server) Fingerprint() string { return s.id.Fingerprint }

// Identity is the server's key.
func (s *Server) Identity() Identity { return s.id }

// AppFingerprints are the fingerprints of the paired apps' keys.
func (s *Server) AppFingerprints() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.apps))
	for i, a := range s.apps {
		out[i] = a.Fingerprint
	}
	return out
}

// TLSConfig is the configuration of the listener for apps: TLS 1.3 only, with the server's key,
// asking every app for its certificate. Any certificate passes the handshake: whether it belongs
// to a paired app is checked on each request, so that unpairing takes effect at once.
func (s *Server) TLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{s.id.Cert},
		ClientAuth:   tls.RequireAnyClientCert,
	}
}

// NewCode makes a new pairing code, replacing the one there was. The app that pairs with it gets
// rights (RightsFull or RightsApprove). Only the code's hash is kept.
func (s *Server) NewCode(rights string) (code string, expires time.Time, err error) {
	if rights != RightsFull && rights != RightsApprove {
		return "", time.Time{}, ErrRights
	}
	code, err = NewCode()
	if err != nil {
		return "", time.Time{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	expires = s.now().Add(CodeLife)
	s.code = &pending{key: codeKey(code), expires: expires, rights: rights}
	return code, expires, nil
}

// Pending reports whether a code waits for an app: made, not yet spent and not expired.
func (s *Server) Pending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code != nil && s.now().Before(s.code.expires)
}

// PairRequest is what the app sends to pair.
type PairRequest struct {
	Name  string `json:"name"`
	Proof []byte `json:"proof"`
}

// PairAnswer is what the server answers to a pairing that worked.
type PairAnswer struct {
	Name  string `json:"name"`
	Proof []byte `json:"proof"`
	// Relay is the URL of the relay that reaches the server from other networks, or "".
	Relay string `json:"relay,omitempty"`
}

// RelayHeader is the header on every answer to a paired app that names the relay the server is
// reachable through, or RelayNone.
const RelayHeader = "Incentru-Relay"

// RelayNone is RelayHeader's value when the server is reachable through no relay.
const RelayNone = "none"

// RightsHeader is the header on every answer to a paired app that gives its rights on the server:
// "full" or "approve". It only shapes the app's screens: the server checks the rights itself on
// every request.
const RightsHeader = "Incentru-Rights"

// OnChange makes f run after an app is paired, unpaired or given other rights.
func (s *Server) OnChange(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onChange = f
}

// SetRelayURL makes f give the URL of the relay the server is reachable through ("" for none),
// which paired apps are told.
func (s *Server) SetRelayURL(f func() string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.relayURL = f
}

func (s *Server) relay() string {
	s.mu.Lock()
	f := s.relayURL
	s.mu.Unlock()
	if f == nil {
		return ""
	}
	return f()
}

// Pair checks an app's proof of the code on the connection r came on. The code is spent by this
// attempt whether it works or not. On success the app's key is pinned under its name and the
// server's proof returned.
func (s *Server) Pair(r *http.Request, in PairRequest, serverName string) (PairAnswer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code := s.code
	s.code = nil
	if code == nil || !s.now().Before(code.expires) {
		return PairAnswer{}, ErrCode
	}
	b, err := binding(r.TLS)
	if err != nil {
		return PairAnswer{}, err
	}
	fp, ok := peerFingerprint(r.TLS)
	if !ok {
		return PairAnswer{}, errors.New("the app showed no key")
	}
	if !hmac.Equal(in.Proof, proof(code.key, appContext, b)) {
		return PairAnswer{}, ErrCode
	}
	apps := slices.DeleteFunc(slices.Clone(s.apps), func(a App) bool { return a.Fingerprint == fp })
	apps = append(apps, App{Name: uniqueName(apps, cleanName(in.Name)), Fingerprint: fp, Paired: s.now().UTC(), Rights: code.rights})
	if err := s.save(apps); err != nil {
		return PairAnswer{}, err
	}
	s.apps = apps
	if s.onChange != nil {
		go s.onChange()
	}
	return PairAnswer{Name: serverName, Proof: proof(code.key, serverContext, b)}, nil
}

// cleanName keeps a name to one short line.
func cleanName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 64 {
		name = string(r[:64])
	}
	if name == "" {
		name = "App"
	}
	return name
}

// uniqueName is name, or name with a number after it when another paired app has it, so two
// computers with the same name both stay paired and each can be unpaired by its name.
func uniqueName(apps []App, name string) string {
	taken := func(n string) bool {
		return slices.ContainsFunc(apps, func(a App) bool { return a.Name == n })
	}
	for i := 2; taken(name); i++ {
		name = fmt.Sprintf("%s (%d)", strings.TrimSuffix(name, fmt.Sprintf(" (%d)", i-1)), i)
	}
	return name
}

// App is the paired app that made r, by the key it connected with.
func (s *Server) App(r *http.Request) (App, bool) {
	fp, ok := peerFingerprint(r.TLS)
	if !ok {
		return App{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.apps {
		if a.Fingerprint == fp {
			return a, true
		}
	}
	return App{}, false
}

// Apps are the paired apps, first paired first.
func (s *Server) Apps() []App {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.apps)
}

// Unpair removes the app of that name; the next request it makes is refused. It reports false
// when no app has the name.
func (s *Server) Unpair(name string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	apps := slices.DeleteFunc(slices.Clone(s.apps), func(a App) bool { return a.Name == name })
	if len(apps) == len(s.apps) {
		return false, nil
	}
	if err := s.save(apps); err != nil {
		return false, err
	}
	s.apps = apps
	if s.onChange != nil {
		go s.onChange()
	}
	return true, nil
}

// SetRights gives the app of that name other rights (RightsFull or RightsApprove), from its next
// request on. It reports false when no app has the name.
func (s *Server) SetRights(name, rights string) (bool, error) {
	if rights != RightsFull && rights != RightsApprove {
		return false, ErrRights
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.apps, func(a App) bool { return a.Name == name })
	if i < 0 {
		return false, nil
	}
	apps := slices.Clone(s.apps)
	apps[i].Rights = rights
	if err := s.save(apps); err != nil {
		return false, err
	}
	s.apps = apps
	if s.onChange != nil {
		go s.onChange()
	}
	return true, nil
}

func (s *Server) save(apps []App) error {
	raw, err := json.MarshalIndent(apps, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(s.path, raw)
}

// pairLimit is how many pairing attempts the server takes a minute, from everyone together.
const pairLimit = 10

// appKey holds, in a request's context, the paired app that made it.
type appKey struct{}

// AppOf is the paired app that made r, when Handler let it through.
func AppOf(r *http.Request) (App, bool) { return AppFrom(r.Context()) }

// AppFrom is the paired app whose request ctx comes from, when Handler let it through.
func AppFrom(ctx context.Context) (App, bool) {
	a, ok := ctx.Value(appKey{}).(App)
	return a, ok
}

// WithApp is ctx carrying app as the paired app that made the request, as Handler sets it.
func WithApp(ctx context.Context, app App) context.Context {
	return context.WithValue(ctx, appKey{}, app)
}

// Handler serves the listener for apps: POST /pair to anyone, a few times a minute, and every
// other request, to next, only from a paired app. name is the server's name, which a newly
// paired app shows.
func (s *Server) Handler(name func() string, next http.Handler) http.Handler {
	var mu sync.Mutex
	var window time.Time
	tries := 0
	allow := func() bool {
		mu.Lock()
		defer mu.Unlock()
		now := s.now()
		if now.Sub(window) >= time.Minute {
			window, tries = now, 0
		}
		tries++
		return tries <= pairLimit
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pair" {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			if !allow() {
				writeError(w, http.StatusTooManyRequests, "Too many tries. Wait a minute and make a new code.")
				return
			}
			var in PairRequest
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
				writeError(w, http.StatusBadRequest, "send JSON")
				return
			}
			answer, err := s.Pair(r, in, name())
			answer.Relay = s.relay()
			switch {
			case errors.Is(err, ErrCode):
				writeError(w, http.StatusForbidden, "That code didn't work. Make a new one on the server and try again.")
				return
			case err != nil:
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(answer)
			return
		}
		app, ok := s.App(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "This app is not paired with this server.")
			return
		}
		w.Header().Set(RelayHeader, cmp.Or(s.relay(), RelayNone))
		w.Header().Set(RightsHeader, app.RightsName())
		next.ServeHTTP(w, r.WithContext(WithApp(r.Context(), app)))
	})
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
