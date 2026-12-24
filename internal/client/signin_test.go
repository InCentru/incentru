// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// signInOps is a node whose connector signs in at a fake authorization server.
type signInOps struct {
	fakeOps
	server string
	saved  *ConnectionEdit
	tested *ConnectionEdit
}

func (o signInOps) SignInSetup(_ context.Context, start SignInStart) (SignInSetup, error) {
	return SignInSetup{AuthorizeURL: o.server + "/authorize", TokenURL: o.server + "/token", ClientID: "incentru-app",
		Scopes: []string{"read", "offline"}, Fills: map[string]SignInFill{"example": {
			Store: map[string]string{"refresh_token": "token", "instance_url": "site"}, Secret: map[string]bool{"token": true}}}}, nil
}

func (o signInOps) SaveConnection(_ context.Context, e ConnectionEdit) (ConnectionView, error) {
	*o.saved = e
	return ConnectionView{Name: e.Name, Connector: e.Connector}, nil
}

func (o signInOps) TestDraft(_ context.Context, e ConnectionEdit) (TestResult, error) {
	*o.tested = e
	return TestResult{Works: true}, nil
}

// fakeAuthorization is an authorization server that gives a refresh token for code "good-code"
// presented with the verifier whose challenge it was last shown.
func fakeAuthorization(t *testing.T, challenge *string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/token" || r.ParseForm() != nil {
			http.NotFound(w, r)
			return
		}
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if r.PostForm.Get("code") != "good-code" || r.PostForm.Get("grant_type") != "authorization_code" ||
			r.PostForm.Get("client_id") != "incentru-app" || base64.RawURLEncoding.EncodeToString(sum[:]) != *challenge ||
			!strings.HasSuffix(r.PostForm.Get("redirect_uri"), "/signed-in") {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"invalid_grant"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"at-1","refresh_token":"rt-secret","instance_url":"https://example.org","expires_in":3600}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSignInKeepsTheTokenOnThisMachine(t *testing.T) {
	var challenge string
	auth := fakeAuthorization(t, &challenge)
	saved, tested := &ConnectionEdit{}, &ConnectionEdit{}
	h := &harness{t: t, now: time.Now()}
	s, err := Start(Config{Ops: signInOps{server: auth.URL, saved: saved, tested: tested}, Now: func() time.Time { return h.now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ln.Close() })
	h.s, h.host = s, fmt.Sprintf("127.0.0.1:%d", s.port)
	auth2 := map[string]string{"Authorization": "Bearer " + h.session()}

	start := func() SignInStarted {
		w := h.do("POST", "/api/sign-in/start", `{"connector":"example"}`, auth2)
		if w.Code != 200 {
			t.Fatalf("start: %d %s", w.Code, w.Body)
		}
		var st SignInStarted
		json.Unmarshal(w.Body.Bytes(), &st)
		u, err := url.Parse(st.URL)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if !strings.HasPrefix(st.URL, auth.URL+"/authorize?") || q.Get("state") != st.State || len(st.State) < 40 ||
			q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" || q.Get("client_id") != "incentru-app" ||
			q.Get("redirect_uri") != "http://"+h.host+"/signed-in" || q.Get("scope") != "read offline" {
			t.Fatalf("sign-in page: %s", st.URL)
		}
		challenge = q.Get("code_challenge")
		return st
	}
	finish := func(state, code string) *httptest.ResponseRecorder {
		return h.do("POST", "/api/sign-in/finish", `{"state":"`+state+`","code":"`+code+`"}`, auth2)
	}

	st := start()
	if w := finish("not-a-state", "good-code"); w.Code != 400 {
		t.Fatalf("unknown state: %d", w.Code)
	}
	w := finish(st.State, "good-code")
	if w.Code != 200 || strings.Contains(w.Body.String(), "rt-secret") || strings.Contains(w.Body.String(), "at-1") {
		t.Fatalf("finish: %d %s", w.Code, w.Body)
	}
	var done SignedIn
	json.Unmarshal(w.Body.Bytes(), &done)
	if done.Handle == "" {
		t.Fatal("no handle")
	}
	if w := finish(st.State, "good-code"); w.Code != 400 {
		t.Fatalf("state used twice: %d", w.Code)
	}

	// A sign-in that took too long is refused.
	late := start()
	h.now = h.now.Add(signInWait + time.Minute)
	if w := finish(late.State, "good-code"); w.Code != 400 {
		t.Fatalf("late: %d", w.Code)
	}
	h.now = time.Now()

	body := `{"name":"example","connector":"example","sign_in":"` + done.Handle + `"}`
	if w := h.do("POST", "/api/connections/test", body, auth2); w.Code != 200 || tested.Secrets["token"] != "rt-secret" {
		t.Fatalf("test with the sign-in: %d %+v", w.Code, tested)
	}
	if w := h.do("POST", "/api/connections", body, auth2); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if saved.Secrets["token"] != "rt-secret" || saved.Set["site"] != "https://example.org" || saved.SignIn != "" {
		t.Fatalf("saved: %+v", saved)
	}
	if w := h.do("POST", "/api/connections", body, auth2); w.Code != 400 {
		t.Fatalf("a sign-in saved twice: %d", w.Code)
	}

	// The sign-in is offered only on this computer's address.
	other := map[string]string{"Authorization": auth2["Authorization"], "Host": "192.0.2.7:1"}
	if _, err := h.s.startSignIn(context.Background(), SignInSetup{AuthorizeURL: auth.URL + "/authorize"}, other["Host"], ""); err == nil {
		t.Fatal("started a sign-in coming back to another address")
	}
}

func TestSignedInPageIsTheOneCrossSiteGet(t *testing.T) {
	h := newHarness(t)
	w := h.do("GET", "/signed-in?code=c&state=s", "", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "signed-in.js") {
		t.Fatalf("signed-in page: %d", w.Code)
	}
	if w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("headers: %v", w.Header())
	}
	bearer := map[string]string{"Authorization": "Bearer " + h.session(), "Sec-Fetch-Site": "cross-site"}
	for _, path := range []string{"/api/overview", "/signed-in.js", "/"} {
		if w := h.do("GET", path, "", bearer); w.Code != 403 {
			t.Errorf("cross-site GET %s: %d", path, w.Code)
		}
	}
	if w := h.do("POST", "/signed-in", "", map[string]string{"Sec-Fetch-Site": "cross-site"}); w.Code != 403 {
		t.Fatalf("cross-site POST /signed-in: %d", w.Code)
	}
}
