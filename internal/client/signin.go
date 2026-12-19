// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/pairing"
)

// Signing in to a system through its own page, instead of pasting a token: OAuth 2.0
// authorization code with PKCE, for an app registered as a public client.
//
//  1. The form asks POST /api/sign-in/start for the system's sign-in page. The Client makes a
//     single-use state and a PKCE verifier, keeps them, and answers the page's address.
//  2. The person signs in there, in a new tab. The system sends the browser back to
//     /signed-in on this computer, a static page that hands the code and state to the form's tab
//     and closes.
//  3. The form posts them to POST /api/sign-in/finish. The Client checks the state, exchanges
//     the code with the verifier, and keeps the tokens in memory under a random handle, which
//     is all the browser gets.
//  4. Testing or saving the connection with that handle puts the tokens into the connection's
//     fields, secrets sealed like typed ones. A successful save uses the handle up.
//
// While the app shows a paired server, the server does steps 1, 3 and 4 and the app's
// computer does step 2. The app passes the start on with its own address in the
// Incentru-Sign-In-Host header; the server keeps the state and the verifier and makes the
// system send the browser back to /signed-in on the app's computer, which must be a loopback
// address. The app notes the state it passed on, so its /signed-in keeps what comes back for
// it. The form then posts the code to the server, which exchanges it and keeps the tokens.
// Only the code passes through the app's computer: it works once, and only with the verifier,
// which stays on the server. The tokens never reach the app. Only the paired app that started
// a sign-in can finish it and use its handle.

const (
	// signInWait is how long a started sign-in may take to finish.
	signInWait = 10 * time.Minute
	// signInKeep is how long the tokens of a finished sign-in wait for the connection to be
	// saved.
	signInKeep = 30 * time.Minute
	// maxSignIns bounds the sign-ins started and not yet finished.
	maxSignIns = 8
	// tokenTimeout bounds the code exchange.
	tokenTimeout = 15 * time.Second
	// maxTokenBody is the largest token response read.
	maxTokenBody = 1 << 16
	// signedInPath is the page the system's sign-in sends the browser back to.
	signedInPath = "/signed-in"
	// signInHostHeader carries, from the app to a paired server, the app's own address, which
	// the system's sign-in sends the browser back to.
	signInHostHeader = "Incentru-Sign-In-Host"
)

// SignInSetup is a connector's sign-in, with its placeholders filled from the connection's
// settings.
type SignInSetup struct {
	AuthorizeURL string
	TokenURL     string
	ClientID     string
	ClientSecret string
	Scopes       []string
	Params       map[string]string
	// Store maps keys of the token response to the fields that keep them, and Secret says
	// which of those fields are secrets.
	Store  map[string]string
	Secret map[string]bool
}

// SignInStart asks for a connector's sign-in page. Set holds the form's settings so far, which
// the sign-in's addresses may take; Connection names the connection being edited, if any.
type SignInStart struct {
	Connector  string         `json:"connector"`
	Connection string         `json:"connection,omitempty"`
	Set        map[string]any `json:"set,omitempty"`
}

// SignInStarted is the sign-in page to open, and the state that comes back from it.
type SignInStarted struct {
	URL   string `json:"url"`
	State string `json:"state"`
}

// SignInFinish is what the sign-in page sent back.
type SignInFinish struct {
	State string `json:"state"`
	Code  string `json:"code"`
}

// SignedIn is a finished sign-in: a reference to tokens the Client keeps.
type SignedIn struct {
	Handle string `json:"handle"`
}

// SignInBack is what the system's sign-in sent back to /signed-in: the code, or why there is
// none. It is the message the sign-in tab passes to the Client's own tab.
type SignInBack struct {
	State       string `json:"state"`
	Code        string `json:"code"`
	Error       string `json:"error"`
	Description string `json:"description"`
}

// noteSignInBack keeps what the system's sign-in sent back for a sign-in this Client started,
// so the page that started it can ask for it when it cannot hear the sign-in tab.
func (s *Server) noteSignInBack(q url.Values) {
	b := SignInBack{State: q.Get("state"), Code: q.Get("code"), Error: q.Get("error"), Description: q.Get("error_description")}
	if b.State == "" || len(b.State) > 256 || len(b.Code) > 4096 || len(b.Error) > 256 || len(b.Description) > 1024 {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.knownSignIn(b.State, now) {
		return
	}
	if s.signInBack == nil {
		s.signInBack = map[string]SignInBack{}
	}
	s.signInBack[b.State] = b
}

// signInBackFor is what the system's sign-in sent back for state, once it has.
func (s *Server) signInBackFor(state string) (SignInBack, bool) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.signInBack {
		if !s.knownSignIn(k, now) {
			delete(s.signInBack, k)
		}
	}
	b, ok := s.signInBack[state]
	return b, ok
}

// knownSignIn says whether state names a sign-in, started here or on a paired server through
// this app, that has not run out of time. s.mu must be held.
func (s *Server) knownSignIn(state string, now time.Time) bool {
	if p, ok := s.signIns[state]; ok && !now.After(p.expires) {
		return true
	}
	if until, ok := s.signInsAway[state]; ok && !now.After(until) {
		return true
	}
	return false
}

// noteSignInAway records a sign-in this app started on a paired server, so /signed-in keeps
// what comes back for it.
func (s *Server) noteSignInAway(state string) {
	if state == "" || len(state) > 256 {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signInsAway == nil {
		s.signInsAway = map[string]time.Time{}
	}
	s.signInsAway[state] = now.Add(signInWait)
}

// signInsAwayFull drops the sign-ins started on paired servers that ran out of time, and says
// whether as many as allowed are still open.
func (s *Server) signInsAwayFull() bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, until := range s.signInsAway {
		if now.After(until) {
			delete(s.signInsAway, k)
		}
	}
	return len(s.signInsAway) >= maxSignIns
}

// signInBy names who started a sign-in made by r: "" for a session on this machine, or the
// paired app that asked. A sign-in and its tokens serve only who started it.
func signInBy(r *http.Request) string {
	if requestScope(r) != ScopeDevice {
		return ""
	}
	if a, ok := pairing.AppOf(r); ok && a.Fingerprint != "" {
		return "app " + a.Fingerprint
	}
	return "app ?"
}

type pendingSignIn struct {
	setup    SignInSetup
	verifier string
	redirect string
	by       string
	expires  time.Time
}

type signedInTokens struct {
	set     map[string]any
	secrets map[string]string
	by      string
	expires time.Time
}

// randomToken is n random bytes, base64url without padding.
func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// loopback says whether host, with its port, is this computer.
func loopback(host string) bool {
	h, port, err := net.SplitHostPort(host)
	if err != nil || port == "" || strings.Trim(port, "0123456789") != "" {
		return false
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return false
	}
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// startSignIn makes the sign-in page's address for setup, with the browser coming back to
// host. by names who starts it, as signInBy does.
func (s *Server) startSignIn(setup SignInSetup, host, by string) (SignInStarted, error) {
	if !loopback(host) {
		return SignInStarted{}, Problemf(http.StatusBadRequest, "Signing in works when the Client is opened on this computer. Paste a key or password instead.")
	}
	u, err := url.Parse(setup.AuthorizeURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return SignInStarted{}, Problemf(http.StatusBadRequest, "The sign-in page's address is not complete. Check the system's address.")
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, p := range s.signIns {
		if now.After(p.expires) {
			delete(s.signIns, k)
		}
	}
	if len(s.signIns) >= maxSignIns {
		return SignInStarted{}, Problemf(http.StatusTooManyRequests, "Too many sign-ins are open. Finish one or wait a few minutes.")
	}
	state, verifier := randomToken(32), randomToken(32)
	redirect := "http://" + host + signedInPath
	sum := sha256.Sum256([]byte(verifier))
	q := u.Query()
	for k, v := range setup.Params {
		q.Set(k, v)
	}
	q.Set("response_type", "code")
	q.Set("client_id", setup.ClientID)
	q.Set("redirect_uri", redirect)
	if len(setup.Scopes) > 0 {
		q.Set("scope", strings.Join(setup.Scopes, " "))
	}
	q.Set("state", state)
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	if s.signIns == nil {
		s.signIns = map[string]pendingSignIn{}
	}
	s.signIns[state] = pendingSignIn{setup: setup, verifier: verifier, redirect: redirect, by: by, expires: now.Add(signInWait)}
	return SignInStarted{URL: u.String(), State: state}, nil
}

// finishSignIn exchanges the code of the sign-in with state f.State, which by started, and
// keeps the tokens for by.
func (s *Server) finishSignIn(ctx context.Context, f SignInFinish, by string) (SignedIn, error) {
	now := s.now()
	s.mu.Lock()
	p, ok := s.signIns[f.State]
	if ok && p.by == by {
		delete(s.signIns, f.State)
	}
	s.mu.Unlock()
	if !ok || f.State == "" || p.by != by || now.After(p.expires) {
		return SignedIn{}, Problemf(http.StatusBadRequest, "This sign-in is not known or took too long. Sign in again.")
	}
	if f.Code == "" {
		return SignedIn{}, Problemf(http.StatusBadRequest, "The sign-in page sent no code. Sign in again.")
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {f.Code},
		"redirect_uri":  {p.redirect},
		"client_id":     {p.setup.ClientID},
		"code_verifier": {p.verifier},
	}
	if p.setup.ClientSecret != "" {
		form.Set("client_secret", p.setup.ClientSecret)
	}
	ctx, cancel := context.WithTimeout(ctx, tokenTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.setup.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return SignedIn{}, Problemf(http.StatusBadGateway, "The sign-in did not finish: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := s.signInHTTP().Do(req)
	if err != nil {
		return SignedIn{}, Problemf(http.StatusBadGateway, "The sign-in did not finish: %v", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxTokenBody))
	if err != nil {
		return SignedIn{}, Problemf(http.StatusBadGateway, "The sign-in did not finish: %v", err)
	}
	values, err := tokenResponse(res.Header.Get("Content-Type"), body)
	if err != nil || res.StatusCode != http.StatusOK || values["error"] != "" {
		why := values["error"]
		if d := values["error_description"]; d != "" {
			why += ": " + d
		}
		if why == "" {
			why = fmt.Sprintf("the system answered %d", res.StatusCode)
		}
		return SignedIn{}, Problemf(http.StatusBadGateway, "The sign-in did not finish: %s", why)
	}
	if values["access_token"] == "" && values["refresh_token"] == "" {
		return SignedIn{}, Problemf(http.StatusBadGateway, "The sign-in did not finish: the system gave no key.")
	}
	t := signedInTokens{set: map[string]any{}, secrets: map[string]string{}, by: by, expires: now.Add(signInKeep)}
	for from, field := range p.setup.Store {
		v := values[from]
		if v == "" {
			continue
		}
		if p.setup.Secret[field] {
			t.secrets[field] = v
		} else {
			t.set[field] = v
		}
	}
	if len(t.secrets) == 0 {
		return SignedIn{}, Problemf(http.StatusBadGateway, "The sign-in did not finish: the system gave no key that this system keeps.")
	}
	handle := randomToken(32)
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, x := range s.signedIn {
		if now.After(x.expires) {
			delete(s.signedIn, k)
		}
	}
	if s.signedIn == nil {
		s.signedIn = map[string]signedInTokens{}
	}
	s.signedIn[handle] = t
	return SignedIn{Handle: handle}, nil
}

// tokenResponse reads a token response, JSON or form-encoded, as strings.
func tokenResponse(contentType string, body []byte) (map[string]string, error) {
	out := map[string]string{}
	if mt, _, _ := mime.ParseMediaType(contentType); mt == "application/x-www-form-urlencoded" || mt == "text/plain" {
		q, err := url.ParseQuery(string(body))
		if err != nil {
			return out, err
		}
		for k := range q {
			out[k] = q.Get(k)
		}
		return out, nil
	}
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		return out, err
	}
	for k, x := range v {
		switch x := x.(type) {
		case string:
			out[k] = x
		case float64, bool:
			out[k] = fmt.Sprint(x)
		}
	}
	return out, nil
}

// applySignIn puts the tokens of the finished sign-in edit names into edit, when by finished
// it.
func (s *Server) applySignIn(edit *ConnectionEdit, by string) error {
	if edit.SignIn == "" {
		return nil
	}
	s.mu.Lock()
	t, ok := s.signedIn[edit.SignIn]
	s.mu.Unlock()
	edit.SignIn = ""
	if !ok || t.by != by || s.now().After(t.expires) {
		return Problemf(http.StatusBadRequest, "The sign-in is no longer valid. Sign in again.")
	}
	if edit.Secrets == nil {
		edit.Secrets = map[string]string{}
	}
	maps.Copy(edit.Secrets, t.secrets)
	if len(t.set) > 0 {
		if edit.Set == nil {
			edit.Set = map[string]any{}
		}
		maps.Copy(edit.Set, t.set)
	}
	return nil
}

// forgetSignIn drops the tokens of a finished sign-in once a connection keeps them.
func (s *Server) forgetSignIn(handle string) {
	if handle == "" {
		return
	}
	s.mu.Lock()
	delete(s.signedIn, handle)
	s.mu.Unlock()
}

// signInHTTP is the client that exchanges sign-in codes.
func (s *Server) signInHTTP() *http.Client {
	if s.tokenClient != nil {
		return s.tokenClient
	}
	return &http.Client{Timeout: tokenTimeout}
}
