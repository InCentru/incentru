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
