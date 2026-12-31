// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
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

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/signin"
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
//
// Two kinds of system need no registered app, and make a password for incentru instead of a
// token (package signin). Steps 1, 3 and 4 are the same:
//
//   - A WordPress site puts the password in the address it sends the browser back to. /signed-in
//     answers that with no content, so the browser keeps the address nowhere, and the Client
//     holds the password itself: the page only learns that an answer came. With a paired server
//     the app's computer adds the password to the finish it passes on, only to the server that
//     started the sign-in, and forgets it.
//   - A Nextcloud keeps the password until incentru asks for it, with a token that only the
//     Client that started the sign-in has. Nothing comes back through the browser, so the page
//     repeats the finish until the person approved.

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
	// Type is one of contract.SignInTypes; empty means oauth.
	Type string
	// Address is the site's address, for the types other than oauth.
	Address      string
	AuthorizeURL string
	TokenURL     string
	ClientID     string
	ClientSecret string
	Scopes       []string
	Params       map[string]string
	// Fills says, for each connector the sign-in serves, which fields keep what it gives.
	Fills map[string]SignInFill
	// HTTP asks the system, within the owner's egress locks and with the connection's
	// certificate settings.
	HTTP *http.Client
}

// SignInFill is how a connector's fields keep what a sign-in gives.
type SignInFill struct {
	// Store maps what the sign-in gives to the fields that keep it, and Secret says which of
	// those fields are secrets.
	Store  map[string]string
	Secret map[string]bool
	// AddressField takes the address the site answers at, when it is set.
	AddressField string
}

// SignInStart asks for a connector's sign-in page. Set holds the form's settings so far, which
// the sign-in's addresses may take; Connection names the connection being edited, if any.
type SignInStart struct {
	Connector  string         `json:"connector"`
	Connection string         `json:"connection,omitempty"`
	Set        map[string]any `json:"set,omitempty"`
	// With names more connectors the same approval serves, such as the shop of a WordPress
	// site.
	With []string `json:"with,omitempty"`
}

// SignInStarted is the sign-in page to open, and the state that comes back from it.
type SignInStarted struct {
	URL   string `json:"url"`
	State string `json:"state"`
	// Ask says nothing comes back through the browser: the page repeats the finish until it
	// gives a handle.
	Ask bool `json:"ask,omitempty"`
}

// SignInFinish is what the sign-in page sent back.
type SignInFinish struct {
	State string `json:"state"`
	Code  string `json:"code,omitempty"`
	SiteAnswer
}

// SiteAnswer is what a WordPress site puts in the address it sends the browser back to. The
// Client reads it there and, for a sign-in on a paired server, passes it on; the page never
// sees it.
type SiteAnswer struct {
	SiteURL   string `json:"site_url,omitempty"`
	UserLogin string `json:"user_login,omitempty"`
	Password  string `json:"password,omitempty"`
}

// SignedIn is a finished sign-in: a reference to tokens the Client keeps. Waiting says the
// person has not approved yet, and there is no handle.
type SignedIn struct {
	Handle  string `json:"handle,omitempty"`
	Waiting bool   `json:"waiting,omitempty"`
}

// SignInBack is what the system's sign-in sent back to /signed-in: the code, or why there is
// none. It is the message the sign-in tab passes to the Client's own tab.
type SignInBack struct {
	State       string `json:"state"`
	Code        string `json:"code"`
	Error       string `json:"error"`
	Description string `json:"description"`
	// Site is what a WordPress site sent, which never goes to a page.
	Site SiteAnswer `json:"-"`
}

// noteSignInBack keeps what the system's sign-in sent back for a sign-in this Client started,
// so the page that started it can ask for it when it cannot hear the sign-in tab. A password is
// kept only as the first answer to a WordPress sign-in that waits for one.
func (s *Server) noteSignInBack(q url.Values) {
	b := SignInBack{State: q.Get("state"), Code: q.Get("code"), Error: q.Get("error"), Description: q.Get("error_description")}
	if b.State == "" || len(b.State) > 256 || len(b.Code) > 4096 || len(b.Error) > 256 || len(b.Description) > 1024 {
		return
	}
	password := q.Has("password")
	if password {
		b.Site = SiteAnswer{SiteURL: q.Get("site_url"), UserLogin: q.Get("user_login"), Password: q.Get("password")}
		if b.Site.Password == "" || len(b.Site.Password) > 256 || b.Site.UserLogin == "" || len(b.Site.UserLogin) > 256 || len(b.Site.SiteURL) > 2048 {
			return
		}
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.knownSignIn(b.State, now) {
		return
	}
	if _, answered := s.signInBack[b.State]; answered && (password || s.signInBack[b.State].Site.Password != "") {
		return
	}
	if password && !s.wantsPassword(b.State) {
		return
	}
	if s.signInBack == nil {
		s.signInBack = map[string]SignInBack{}
	}
	s.signInBack[b.State] = b
	if password {
		// A password nobody asks for does not stay in memory.
		time.AfterFunc(signInWait, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			delete(s.signInBack, b.State)
		})
	}
}

// wantsPassword says whether the sign-in state is one of a WordPress site. s.mu must be held.
func (s *Server) wantsPassword(state string) bool {
	if p, ok := s.signIns[state]; ok {
		return p.setup.Type == contract.SignInWordPress
	}
	return s.signInsAway[state].password
}

// takeSiteAnswer is what a WordPress site sent back for the sign-in state, which was started
// here, or on the paired server on when it is not "". It is given once.
func (s *Server) takeSiteAnswer(state, on string) SiteAnswer {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.signInBack[state]
	if !ok || b.Site.Password == "" || !s.knownSignIn(state, now) {
		return SiteAnswer{}
	}
	if on == "" {
		if _, here := s.signIns[state]; !here {
			return SiteAnswer{}
		}
	} else {
		if s.signInsAway[state].server != on {
			return SiteAnswer{}
		}
		delete(s.signInsAway, state)
	}
	delete(s.signInBack, state)
	return b.Site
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
	if a, ok := s.signInsAway[state]; ok && !now.After(a.until) {
		return true
	}
	return false
}

// signInAway is a sign-in this app started on a paired server.
type signInAway struct {
	server   string // the paired server's id
	password bool   // whether a password may come back for it
	until    time.Time
}

// noteSignInAway records a sign-in this app started on the paired server, so /signed-in keeps
// what comes back for it. Nothing comes back for one the server asks for itself.
func (s *Server) noteSignInAway(server string, started SignInStarted) {
	state := started.State
	if started.Ask || state == "" || len(state) > 256 {
		return
	}
	// Only a WordPress site is asked to put a password in the address; its page is told so with
	// success_url.
	u, err := url.Parse(started.URL)
	password := err == nil && u.Query().Has("success_url")
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signInsAway == nil {
		s.signInsAway = map[string]signInAway{}
	}
	s.signInsAway[state] = signInAway{server: server, password: password, until: now.Add(signInWait)}
}

// signInsAwayFull drops the sign-ins started on paired servers that ran out of time, and says
// whether as many as allowed are still open.
func (s *Server) signInsAwayFull() bool {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, a := range s.signInsAway {
		if now.After(a.until) {
			delete(s.signInsAway, k)
		}
	}
	return len(s.signInsAway) >= maxSignIns
}

// signInBy names who started a sign-in made by r: "" for a session on this machine, or the
// paired app that asked. A sign-in and its tokens serve only who started it.
func signInBy(r *http.Request) string {
	if !fromApp(r) {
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
	started  signin.Started // for the types other than oauth
	handle   string         // what a Nextcloud's sign-in gave, once it did
	by       string
	expires  time.Time
}

// signedInTokens is what a finished sign-in gave, for each connector it serves.
type signedInTokens struct {
	fills   map[string]signInFields
	by      string
	expires time.Time
}

// signInFields are the values a sign-in puts in a connection's fields.
type signInFields struct {
	set     map[string]any
	secrets map[string]string
}

// fieldsFrom is what each connector's fields keep of values, which a sign-in gave at address.
// ok is false when a connector would keep no secret.
func fieldsFrom(fills map[string]SignInFill, values map[string]string, address string) (out map[string]signInFields, ok bool) {
	out = map[string]signInFields{}
	for connector, f := range fills {
		x := signInFields{set: map[string]any{}, secrets: map[string]string{}}
		for from, field := range f.Store {
			v := values[from]
			switch {
			case v == "":
			case f.Secret[field]:
				x.secrets[field] = v
			default:
				x.set[field] = v
			}
		}
		if f.AddressField != "" && address != "" {
			x.set[f.AddressField] = address
		}
		if len(x.secrets) == 0 {
			return nil, false
		}
		out[connector] = x
	}
	return out, len(out) > 0
}

// keepSignIn keeps what a finished sign-in gave and returns its handle. s.mu must be held.
func (s *Server) keepSignIn(t signedInTokens) string {
	now := s.now()
	for k, x := range s.signedIn {
		if now.After(x.expires) {
			delete(s.signedIn, k)
		}
	}
	if s.signedIn == nil {
		s.signedIn = map[string]signedInTokens{}
	}
	handle := randomToken(32)
	s.signedIn[handle] = t
	return handle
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
func (s *Server) startSignIn(ctx context.Context, setup SignInSetup, host, by string) (SignInStarted, error) {
	if setup.Type != contract.SignInNextcloud && !loopback(host) {
		return SignInStarted{}, Problemf(http.StatusBadRequest, "Signing in works when the Client is opened on this computer. Paste a key or password instead.")
	}
	if setup.Type != "" && setup.Type != contract.SignInOAuth {
		return s.startSiteSignIn(ctx, setup, host, by)
	}
	u, err := url.Parse(setup.AuthorizeURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return SignInStarted{}, Problemf(http.StatusBadRequest, "The sign-in page's address is not complete. Check the system's address.")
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
	if err := s.noteSignIn(state, pendingSignIn{setup: setup, verifier: verifier, redirect: redirect, by: by}); err != nil {
		return SignInStarted{}, err
	}
	return SignInStarted{URL: u.String(), State: state}, nil
}

// noteSignIn keeps a started sign-in until it is finished or runs out of time.
func (s *Server) noteSignIn(state string, p pendingSignIn) error {
	now := s.now()
	p.expires = now.Add(signInWait)
	s.mu.Lock()
	defer s.mu.Unlock()
	open := 0
	for k, p := range s.signIns {
		switch {
		case now.After(p.expires):
			delete(s.signIns, k)
		case p.handle == "":
			open++
		}
	}
	if open >= maxSignIns {
		return Problemf(http.StatusTooManyRequests, "Too many sign-ins are open. Finish one or wait a few minutes.")
	}
	if s.signIns == nil {
		s.signIns = map[string]pendingSignIn{}
	}
	s.signIns[state] = p
	return nil
}

// startSiteSignIn starts a sign-in in which the site itself makes a password for incentru.
func (s *Server) startSiteSignIn(ctx context.Context, setup SignInSetup, host, by string) (SignInStarted, error) {
	back := ""
	if h, port, err := net.SplitHostPort(host); err == nil {
		// WordPress sends a password without encryption to this computer's number, and not to
		// its name.
		if strings.EqualFold(h, "localhost") {
			h = "127.0.0.1"
		}
		back = "http://" + net.JoinHostPort(h, port) + signedInPath
	}
	state := randomToken(32)
	started, err := signin.Start(ctx, s.signInHTTP(setup), setup.Type, setup.Address, back, state)
	if err != nil {
		return SignInStarted{}, signInProblem(err)
	}
	if err := s.noteSignIn(state, pendingSignIn{setup: setup, started: started, by: by}); err != nil {
		return SignInStarted{}, err
	}
	return SignInStarted{URL: started.URL, State: state, Ask: setup.Type == contract.SignInNextcloud}, nil
}

// signInProblem is why a site's sign-in failed, as the person sees it.
func signInProblem(err error) error {
	var e *signin.Error
	if !errors.As(err, &e) {
		return err
	}
	p := Problemf(http.StatusBadGateway, e.Format, e.Args...)
	if e.ByHand {
		p.Status, p.ByHand = http.StatusBadRequest, true
	}
	return p
}

// finishSignIn exchanges the code of the sign-in with state f.State, which by started, and
// keeps the tokens for by.
func (s *Server) finishSignIn(ctx context.Context, f SignInFinish, by string) (SignedIn, error) {
	now := s.now()
	s.mu.Lock()
	p, ok := s.signIns[f.State]
	asks := p.setup.Type == contract.SignInNextcloud
	if ok && p.by == by && (!asks || now.After(p.expires)) {
		delete(s.signIns, f.State)
	}
	s.mu.Unlock()
	if !ok || f.State == "" || p.by != by || now.After(p.expires) {
		return SignedIn{}, Problemf(http.StatusBadRequest, "This sign-in is not known or took too long. Sign in again.")
	}
	switch p.setup.Type {
	case contract.SignInWordPress:
		return s.finishWordPress(p, f.SiteAnswer)
	case contract.SignInNextcloud:
		return s.askNextcloud(ctx, f.State, p)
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
		return SignedIn{}, signInFailed(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := s.signInHTTP(p.setup).Do(req)
	if err != nil {
		return SignedIn{}, signInFailed(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxTokenBody))
	if err != nil {
		return SignedIn{}, signInFailed(err)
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
	fills, ok := fieldsFrom(p.setup.Fills, values, "")
	if !ok {
		return SignedIn{}, Problemf(http.StatusBadGateway, "The sign-in did not finish: the system gave no key that this system keeps.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return SignedIn{Handle: s.keepSignIn(signedInTokens{fills: fills, by: by, expires: now.Add(signInKeep)})}, nil
}

// finishWordPress keeps the password a WordPress site sent back for the sign-in p.
func (s *Server) finishWordPress(p pendingSignIn, a SiteAnswer) (SignedIn, error) {
	if a.Password == "" || a.UserLogin == "" {
		return SignedIn{}, Problemf(http.StatusBadRequest, "The site sent no password. Sign in again.")
	}
	if err := signin.CheckSite(p.started.Site, a.SiteURL); err != nil {
		return SignedIn{}, signInProblem(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keepAnswer(p, signin.Answer{Username: a.UserLogin, Password: a.Password})
}

// askNextcloud asks once whether the person approved the sign-in p, started with state. The
// Nextcloud gives the password once, so its handle is given again when the page asks again.
func (s *Server) askNextcloud(ctx context.Context, state string, p pendingSignIn) (SignedIn, error) {
	kept := func() (SignedIn, bool) {
		h := s.signIns[state].handle
		_, ok := s.signedIn[h]
		return SignedIn{Handle: h}, h != "" && ok
	}
	s.mu.Lock()
	in, ok := kept()
	s.mu.Unlock()
	if ok {
		return in, nil
	}
	if p.handle != "" {
		return SignedIn{}, Problemf(http.StatusBadRequest, "This sign-in is not known or took too long. Sign in again.")
	}
	// A page that goes away while the Nextcloud answers must not lose the password.
	a, waiting, err := signin.Ask(context.WithoutCancel(ctx), s.signInHTTP(p.setup), p.started.Poll)
	s.mu.Lock()
	defer s.mu.Unlock()
	if in, ok := kept(); ok {
		return in, nil
	}
	if err != nil {
		delete(s.signIns, state)
		return SignedIn{}, signInProblem(err)
	}
	if waiting {
		return SignedIn{Waiting: true}, nil
	}
	in, err = s.keepAnswer(p, a)
	if err != nil {
		delete(s.signIns, state)
		return SignedIn{}, err
	}
	p.handle = in.Handle
	s.signIns[state] = p
	return in, nil
}

// keepAnswer keeps the password a site made for incentru. s.mu must be held.
func (s *Server) keepAnswer(p pendingSignIn, a signin.Answer) (SignedIn, error) {
	fills, ok := fieldsFrom(p.setup.Fills, map[string]string{"username": a.Username, "password": a.Password}, p.started.Address)
	if !ok {
		return SignedIn{}, Problemf(http.StatusBadGateway, "The sign-in did not finish: the system gave no key that this system keeps.")
	}
	return SignedIn{Handle: s.keepSignIn(signedInTokens{fills: fills, by: p.by, expires: s.now().Add(signInKeep)})}, nil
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
	x, fits := t.fill(edit.Connector)
	s.mu.Unlock()
	edit.SignIn = ""
	if !ok || !fits || t.by != by || s.now().After(t.expires) {
		return Problemf(http.StatusBadRequest, "The sign-in is no longer valid. Sign in again.")
	}
	if edit.Secrets == nil {
		edit.Secrets = map[string]string{}
	}
	maps.Copy(edit.Secrets, x.secrets)
	if len(x.set) > 0 {
		if edit.Set == nil {
			edit.Set = map[string]any{}
		}
		maps.Copy(edit.Set, x.set)
	}
	return nil
}

// fill is what the sign-in gave for connector, or for the only one it serves when connector is
// "", as when an added system signs in again.
func (t signedInTokens) fill(connector string) (signInFields, bool) {
	if connector == "" && len(t.fills) == 1 {
		for _, x := range t.fills {
			return x, true
		}
	}
	x, ok := t.fills[connector]
	return x, ok
}

// forgetSignIn drops what a finished sign-in gave for connector once a connection keeps it, and
// the handle with the last one.
func (s *Server) forgetSignIn(handle, connector string) {
	if handle == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.signedIn[handle]
	if !ok {
		return
	}
	delete(t.fills, connector)
	if connector == "" || len(t.fills) == 0 {
		delete(s.signedIn, handle)
	}
}

// signInHTTP is the client that asks the system a person signs in to.
func (s *Server) signInHTTP(setup SignInSetup) *http.Client {
	if s.tokenClient != nil {
		return s.tokenClient
	}
	if setup.HTTP != nil {
		return setup.HTTP
	}
	return &http.Client{Timeout: tokenTimeout}
}

// signInFailed is the problem when the system could not be asked for the key of a sign-in.
func signInFailed(err error) *Problem {
	p := Problemf(http.StatusBadGateway, "The sign-in did not finish, because the system did not answer. Try again.")
	p.Detail = err.Error()
	return p
}
