// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package aisignin implements authorization code sign-in for a standalone server.
package aisignin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/aiaddress"
	"github.com/InCentru/incentru/internal/fileutil"
)

var enc = base64.RawURLEncoding

func digest(s string) string { sum := sha256.Sum256([]byte(s)); return enc.EncodeToString(sum[:]) }

const file = "ai-signins.json"

type Tool struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	Last time.Time `json:"last"`
}
type grant struct {
	Tool
	App, Client, Resource, Access, Refresh string
	Expires, Until                         time.Time
	Used                                   map[string]time.Time
	Previous                               string
}
type saved struct {
	Key    []byte
	Grants map[string]*grant
}
type code struct {
	app   string
	until time.Time
}
type request struct {
	client                          client
	redirect, challenge, state, app string
	until                           time.Time
}
type Server struct {
	metadata              *http.Client
	dir, resource, issuer string
	full                  func(string) bool
	mu                    sync.Mutex
	state                 saved
	codes                 map[string]code
	requests, tickets     map[string]request
	minute                time.Time
	attempts              int
	limit                 chan struct{}
}

func Open(dir, resource string, full func(string) bool) (*Server, error) {
	u, e := aiaddress.Parse(resource)
	if e != nil {
		return nil, e
	}
	dir = filepath.Join(dir, "server")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	s := &Server{metadata: metadataClient(), dir: dir, resource: resource, issuer: u.Scheme + "://" + u.Host, full: full, codes: map[string]code{}, requests: map[string]request{}, tickets: map[string]request{}, limit: make(chan struct{}, 16)}
	data, e := os.ReadFile(filepath.Join(dir, file))
	if errors.Is(e, os.ErrNotExist) {
		s.state = saved{Key: make([]byte, 32), Grants: map[string]*grant{}}
		rand.Read(s.state.Key)
		e = s.save()
	} else if e == nil {
		e = json.Unmarshal(data, &s.state)
	}
	if e != nil || len(s.state.Key) != 32 || s.state.Grants == nil {
		return nil, errors.New("cannot open server sign-ins")
	}
	return s, nil
}
func (s *Server) save() error {
	b, e := json.Marshal(s.state)
	if e != nil {
		return e
	}
	return fileutil.WriteAtomic(s.dir, file, b, 0600)
}
func (s *Server) Code(app string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.full(app) {
		return ""
	}
	for k, c := range s.codes {
		if c.app == app || time.Now().After(c.until) {
			delete(s.codes, k)
		}
	}
	v := strings.ToUpper(rand.Text()[:8])
	s.codes[digest(v)] = code{app, time.Now().Add(10 * time.Minute)}
	return v
}
func (s *Server) Tools() []Tool {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []Tool
	for _, g := range s.state.Grants {
		if s.valid(g) {
			list = append(list, g.Tool)
		}
	}
	return list
}
func (s *Server) Disconnect(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.state.Grants, id)
	return s.save()
}
func (s *Server) valid(g *grant) bool {
	return g != nil && g.Resource == s.resource && time.Now().Before(g.Until) && s.full(g.App)
}
func (s *Server) Allowed(p aiaddress.Principal) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.state.Grants[p.Grant]
	return s.valid(g) && p.App == g.App && p.Client == g.Client
}

// Prune invalidates grants and outstanding codes when an app loses full access.
func (s *Server) Prune() {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for id, g := range s.state.Grants {
		if !s.valid(g) {
			delete(s.state.Grants, id)
			changed = true
		}
	}
	for k, c := range s.codes {
		if !s.full(c.app) || time.Now().After(c.until) {
			delete(s.codes, k)
		}
	}
	for k, t := range s.tickets {
		if !s.full(t.app) || time.Now().After(t.until) {
			delete(s.tickets, k)
		}
	}
	if changed {
		_ = s.save()
	}
}
func (s *Server) Verify(token string) (aiaddress.Principal, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hash := digest(token)
	for _, g := range s.state.Grants {
		if g.Access == hash && time.Now().Before(g.Expires) && s.valid(g) {
			if time.Since(g.Last) > time.Minute {
				g.Last = time.Now()
				_ = s.save()
			}
			return aiaddress.Principal{Client: g.Client, Grant: g.ID, App: g.App}, g.Expires, true
		}
	}
	return aiaddress.Principal{}, time.Time{}, false
}

type object = map[string]any

func send(w http.ResponseWriter, status int, v object) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func bad(w http.ResponseWriter) { send(w, 400, object{"error": "invalid_request"}) }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	select {
	case s.limit <- struct{}{}:
		defer func() { <-s.limit }()
	default:
		w.WriteHeader(429)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	if r.Method == "GET" {
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server", "/.well-known/openid-configuration":
			i := s.issuer
			send(w, 200, object{"issuer": i, "authorization_endpoint": i + "/authorize", "registration_endpoint": i + "/register", "token_endpoint": i + "/token", "revocation_endpoint": i + "/revoke", "response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"}, "token_endpoint_auth_methods_supported": []string{"none"}, "code_challenge_methods_supported": []string{"S256"}, "scopes_supported": []string{"incentru"}, "authorization_response_iss_parameter_supported": true, "client_id_metadata_document_supported": true})
			return
		case "/authorize":
			s.authorize(w, r)
			return
		}
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	if r.URL.Path == "/register" {
		var c client
		if json.NewDecoder(r.Body).Decode(&c) != nil || len(c.Redirects) == 0 || len(c.Redirects) > 16 || len(c.Name) > 200 || c.Auth != "" && c.Auth != "none" {
			bad(w)
			return
		}
		for _, uri := range c.Redirects {
			if !validRedirect(uri) || len(uri) > 1024 {
				bad(w)
				return
			}
		}
		c.Auth = "none"
		id := s.clientID(c)
		send(w, 201, object{"client_id": id, "client_name": c.Name, "redirect_uris": c.Redirects, "token_endpoint_auth_method": "none", "grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}})
		return
	}
	if r.ParseForm() != nil || r.URL.RawQuery != "" {
		bad(w)
		return
	}
	for _, v := range r.PostForm {
		if len(v) != 1 {
			bad(w)
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.URL.Path {
	case "/authorize":
		s.confirm(w, r)
	case "/token":
		s.token(w, r.PostForm)
	case "/revoke":
		hash := digest(r.PostForm.Get("token"))
		for id, g := range s.state.Grants {
			if g.Refresh == hash || g.Access == hash {
				delete(s.state.Grants, id)
			}
		}
		if s.save() != nil {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(200)
	default:
		w.WriteHeader(405)
	}
}

var page = template.Must(template.New("sign-in").Parse(`<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>incentru</title>
<main><h1>incentru</h1>{{if .ro}}<p>Permiți aplicației <bdi>{{.name}}</bdi> să folosească sistemele tale? Verifică adresa la care revii.</p>{{else}}<p>Allow <bdi>{{.name}}</bdi> to use your systems? Check where you will return.</p>{{end}}
<p><strong><bdi>{{.host}}</bdi></strong></p>
{{if .local}}<p>{{if .ro}}Continuă numai dacă ai pornit conectarea pe acest calculator.{{else}}Continue only if you started sign-in on this computer.{{end}}</p>{{end}}
<form action="/authorize" method="post"><input type="hidden" name="request" value="{{.id}}">
<label>{{if .ro}}Cod din aplicația InCentru{{else}}Code from the InCentru app{{end}} <input name="code" autocomplete="off" required maxlength="8"></label>
<button>{{if .ro}}Permite accesul{{else}}Allow access{{end}}</button></form></main>`))

func (s *Server) cookie() string {
	if strings.HasPrefix(s.issuer, "https:") {
		return "__Host-incentru"
	}
	return "incentru"
}
func (s *Server) resourceOK(q url.Values) bool {
	return (q.Get("resource") == s.resource || !q.Has("resource")) && (q.Get("scope") == "" || q.Get("scope") == "incentru")
}
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	for _, v := range q {
		if len(v) != 1 {
			bad(w)
			return
		}
	}
	challenge := q.Get("code_challenge")
	b, e := enc.DecodeString(challenge)
	if err != nil || e != nil || len(b) != 32 || q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" || !s.resourceOK(q) {
		bad(w)
		return
	}
	c, ok := s.client(r.Context(), q.Get("client_id"))
	redirect := q.Get("redirect_uri")
	if !ok || !c.allows(redirect) {
		bad(w)
		return
	}
	dest, _ := url.Parse(redirect)
	id, secret := rand.Text(), rand.Text()
	s.mu.Lock()
	for k, a := range s.requests {
		if time.Now().After(a.until) {
			delete(s.requests, k)
		}
	}
	if len(s.requests) >= 1024 {
		s.mu.Unlock()
		w.WriteHeader(429)
		return
	}
	s.requests[digest(id+secret)] = request{c, redirect, challenge, q.Get("state"), "", time.Now().Add(10 * time.Minute)}
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: s.cookie(), Value: secret, Path: "/", MaxAge: 600, HttpOnly: true, Secure: strings.HasPrefix(s.issuer, "https:"), SameSite: http.SameSiteStrictMode})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	name := c.Name
	if name == "" {
		name = dest.Host
	}
	_ = page.Execute(w, object{"id": id, "name": name, "host": dest.Host, "local": loopback(dest.Hostname()), "ro": strings.HasPrefix(r.Header.Get("Accept-Language"), "ro")})
}
func (s *Server) confirm(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(s.cookie())
	if err != nil || r.Header.Get("Origin") != s.issuer {
		w.WriteHeader(403)
		return
	}
	key := digest(r.PostForm.Get("request") + cookie.Value)
	a, ok := s.requests[key]
	if !ok || time.Now().After(a.until) {
		bad(w)
		return
	}
	if time.Since(s.minute) >= time.Minute {
		s.minute = time.Now()
		s.attempts = 0
	}
	if s.attempts >= 30 {
		w.WriteHeader(429)
		return
	}
	s.attempts++
	k := digest(strings.ToUpper(strings.TrimSpace(r.PostForm.Get("code"))))
	c, ok := s.codes[k]
	if !ok || time.Now().After(c.until) || !s.full(c.app) {
		bad(w)
		return
	}
	delete(s.codes, k)
	delete(s.requests, key)
	ticket := rand.Text()
	a.app = c.app
	a.until = time.Now().Add(time.Minute)
	s.tickets[digest(ticket)] = a
	dest, _ := url.Parse(a.redirect)
	q := dest.Query()
	q.Set("code", ticket)
	q.Set("iss", s.issuer)
	if a.state != "" {
		q.Set("state", a.state)
	}
	dest.RawQuery = q.Encode()
	http.Redirect(w, r, dest.String(), 303)
}

var verifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

func (s *Server) token(w http.ResponseWriter, q url.Values) {
	invalid := func() { send(w, 400, object{"error": "invalid_grant"}) }
	if !s.resourceOK(q) {
		send(w, 400, object{"error": "invalid_target"})
		return
	}
	// A public client must identify itself in the form. Some OAuth clients
	// probe HTTP Basic first, then retry with the advertised method.
	if q.Get("client_id") == "" {
		send(w, 400, object{"error": "invalid_client"})
		return
	}
	var g *grant
	now := time.Now()
	switch q.Get("grant_type") {
	case "authorization_code":
		k := digest(q.Get("code"))
		a, ok := s.tickets[k]
		delete(s.tickets, k)
		v := q.Get("code_verifier")
		if !ok || now.After(a.until) || a.client.ID != q.Get("client_id") || a.redirect != q.Get("redirect_uri") || !verifier.MatchString(v) || digest(v) != a.challenge || !s.full(a.app) {
			invalid()
			return
		}
		g = &grant{Tool: Tool{ID: rand.Text(), Name: a.client.Name}, App: a.app, Client: a.client.ID, Resource: s.resource, Used: map[string]time.Time{}}
		s.state.Grants[g.ID] = g
	case "refresh_token":
		hash := digest(q.Get("refresh_token"))
		for _, x := range s.state.Grants {
			if x.Client != q.Get("client_id") || !s.valid(x) {
				continue
			}
			if t, spent := x.Used[hash]; spent {
				if hash != x.Previous || now.Sub(t) > time.Minute {
					delete(s.state.Grants, x.ID)
					_ = s.save()
				}
				invalid()
				return
			}
			if hash == x.Refresh {
				g = x
				break
			}
		}
		if g == nil {
			invalid()
			return
		}
		g.Used[hash] = now
		g.Previous = hash
	default:
		bad(w)
		return
	}
	access, refresh := rand.Text()+rand.Text(), rand.Text()+rand.Text()
	g.Access = digest(access)
	g.Refresh = digest(refresh)
	g.Last = now
	g.Expires = now.Add(time.Hour)
	g.Until = now.Add(30 * 24 * time.Hour)
	if s.save() != nil {
		delete(s.state.Grants, g.ID)
		w.WriteHeader(500)
		return
	}
	send(w, 200, object{"access_token": access, "token_type": "Bearer", "expires_in": 3600, "refresh_token": refresh, "scope": "incentru"})
}
