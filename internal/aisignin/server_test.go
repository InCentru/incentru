// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package aisignin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestOneUseCodesAndRotatingRefreshTokens(t *testing.T) {
	dir := t.TempDir()
	const origin = "https://office.example.org"
	const resource = origin + "/mcp"
	const callback = "http://127.0.0.1:8000/callback"
	full := true
	check := func(app string) bool { return full && app == "laptop" }
	s, err := Open(dir, resource, check)
	if err != nil {
		t.Fatal(err)
	}
	cid := s.clientID(client{Name: "Example", Redirects: []string{callback}})
	verifier := strings.Repeat("x", 50)
	auth := url.Values{"client_id": {cid}, "response_type": {"code"}, "resource": {resource}, "redirect_uri": {callback}, "state": {"unique"}, "code_challenge": {digest(verifier)}, "code_challenge_method": {"S256"}}
	send := func(method, path string, q url.Values, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		var body string
		if method == "POST" {
			body = q.Encode()
		} else {
			path += "?" + q.Encode()
		}
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d want %d", method, path, w.Code, status)
		}
		return w
	}
	auth.Set("redirect_uri", "https://other.example.org")
	send("GET", "/authorize", auth, nil, 400)
	auth.Set("redirect_uri", callback)
	approval := func(code string, status int) string {
		page := send("GET", "/authorize", auth, nil, 200)
		cookie := page.Result().Cookies()[0]
		if !cookie.Secure || !cookie.HttpOnly || !strings.HasPrefix(cookie.Name, "__Host-") {
			t.Fatal("unprotected cookie")
		}
		id := regexp.MustCompile(`name="request" value="([^"]+)"`).FindStringSubmatch(page.Body.String())[1]
		q := url.Values{"request": {id}, "code": {code}}
		send("POST", "/authorize", q, nil, 403)
		w := send("POST", "/authorize", q, cookie, status)
		if status != 303 {
			return ""
		}
		dest, e := w.Result().Location()
		if e != nil || dest.Query().Get("iss") != origin || dest.Query().Get("state") != "unique" {
			t.Fatal("wrong callback", e)
		}
		return dest.Query().Get("code")
	}
	if s.Code("unknown") != "" {
		t.Fatal("unpaired app got a code")
	}
	approval("bad", 400)
	old := s.Code("laptop")
	s.codes[digest(old)] = code{"laptop", time.Now().Add(-time.Minute)}
	approval(old, 400)
	code := s.Code("laptop")
	token := approval(code, 303)
	approval(code, 400)
	exchange := url.Values{"grant_type": {"authorization_code"}, "client_id": {cid}, "redirect_uri": {callback}, "code": {token}, "code_verifier": {strings.Repeat("w", 50)}}
	send("POST", "/token", exchange, nil, 400)
	exchange.Set("code_verifier", verifier)
	send("POST", "/token", exchange, nil, 400)
	exchange.Set("code", approval(s.Code("laptop"), 303))
	issue := func(q url.Values) (string, string) {
		w := send("POST", "/token", q, nil, 200)
		var pair struct {
			Access  string `json:"access_token"`
			Refresh string `json:"refresh_token"`
		}
		if json.Unmarshal(w.Body.Bytes(), &pair) != nil || pair.Refresh == "" {
			t.Fatal("missing refresh token")
		}
		return pair.Access, pair.Refresh
	}
	access, refresh := issue(exchange)
	send("POST", "/token", exchange, nil, 400)
	raw, e := os.ReadFile(filepath.Join(dir, "server", file))
	if e != nil || strings.Contains(string(raw), access) || strings.Contains(string(raw), refresh) {
		t.Fatal("token storage", e)
	}
	s, e = Open(dir, resource, check)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, ok := s.Verify(access); !ok {
		t.Fatal("lost access after restart")
	}
	q := url.Values{"grant_type": {"refresh_token"}, "client_id": {cid}, "refresh_token": {refresh}}
	next, newRefresh := issue(q)
	send("POST", "/token", q, nil, 400)
	if _, _, ok := s.Verify(next); !ok {
		t.Fatal("lost sign-in during grace")
	}
	q.Set("refresh_token", newRefresh)
	last, _ := issue(q)
	q.Set("refresh_token", refresh)
	send("POST", "/token", q, nil, 400)
	if _, _, ok := s.Verify(last); ok {
		t.Fatal("replay did not end sign-in")
	}
	exchange.Set("code", approval(s.Code("laptop"), 303))
	access, _ = issue(exchange)
	full = false
	s.Prune()
	full = true
	if _, _, ok := s.Verify(access); ok {
		t.Fatal("sign-in survived loss of rights")
	}
}

func TestMetadataDialRejectsPrivateNetworks(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "::1", "fc00::1", "169.254.169.254", "10.0.0.1", "192.168.1.1", "100.64.1.1", "::ffff:127.0.0.1", "64:ff9b::1"} {
		if public(netip.MustParseAddr(addr).Unmap()) {
			t.Errorf("allowed %s", addr)
		}
	}
}

// A mistyped code leaves the person on the page, where the right one still works. The page lets a
// browser name its own origin with the form, which the server asks for.
func TestSignInPageTakesASecondTry(t *testing.T) {
	const origin = "https://office.example.org"
	s, err := Open(t.TempDir(), origin+"/mcp", func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	const callback = "https://tool.example.org/callback"
	q := url.Values{"client_id": {s.clientID(client{Name: "<b>Example</b>", Redirects: []string{callback}})}, "response_type": {"code"},
		"redirect_uri": {callback}, "code_challenge": {digest(strings.Repeat("x", 50))}, "code_challenge_method": {"S256"}}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", origin+"/authorize?"+q.Encode(), nil))
	if w.Header().Get("Referrer-Policy") != "same-origin" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("headers: %v", w.Header())
	}
	page := w.Body.String()
	if strings.Contains(page, "<b>Example") || !strings.Contains(page, "tool.example.org") {
		t.Fatalf("the page: %s", page)
	}
	id := regexp.MustCompile(`name="request" value="([^"]+)"`).FindStringSubmatch(page)[1]
	cookie := w.Result().Cookies()[0]
	try := func(code string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", origin+"/authorize", strings.NewReader(url.Values{"request": {id}, "code": {code}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := try("WRONG234"); w.Code != 400 || !strings.Contains(w.Body.String(), "That code is wrong") || !strings.Contains(w.Body.String(), id) {
		t.Fatalf("a wrong code: %d %s", w.Code, w.Body)
	}
	if w := try(strings.ToLower(s.Code("laptop"))); w.Code != 303 {
		t.Fatalf("the right code after it: %d", w.Code)
	}
	if w := try("WRONG234"); w.Code != 400 || strings.Contains(w.Body.String(), "<form") {
		t.Fatalf("a request that is over: %d %s", w.Code, w.Body)
	}
}

// Whoever finds the address can't make the server write to its disk by revoking made-up tokens.
func TestRevokingAnUnknownTokenWritesNothing(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, "https://office.example.org/mcp", func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "server", file)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "https://office.example.org/revoke", strings.NewReader("token=made-up"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if _, err := os.Stat(path); w.Code != 200 || err == nil {
		t.Fatalf("status %d, the file was written: %v", w.Code, err == nil)
	}
}
