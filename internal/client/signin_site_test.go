// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

const sitePassword = "abcd efgh ijkl mnop"

// siteOps is a node with a WordPress site, its shop and a Nextcloud, all at address.
type siteOps struct {
	fakeOps
	address string
	saved   *[]ConnectionEdit
}

func (o siteOps) SignInSetup(_ context.Context, start SignInStart) (SignInSetup, error) {
	fill := func(user, password string, secrets ...string) SignInFill {
		f := SignInFill{Store: map[string]string{"username": user, "password": password}, Secret: map[string]bool{}, AddressField: "base_url"}
		for _, s := range secrets {
			f.Secret[s] = true
		}
		return f
	}
	if start.Connector == "nextcloud" {
		return SignInSetup{Type: "nextcloud", Address: o.address, Fills: map[string]SignInFill{"nextcloud": fill("username", "password", "password")}}, nil
	}
	out := SignInSetup{Type: "wordpress", Address: o.address, Fills: map[string]SignInFill{"wordpress": fill("username", "app_password", "app_password")}}
	if slices.Contains(start.With, "woocommerce") {
		out.Fills["woocommerce"] = fill("consumer_key", "consumer_secret", "consumer_key", "consumer_secret")
	}
	return out, nil
}

func (o siteOps) SaveConnection(_ context.Context, e ConnectionEdit) (ConnectionView, error) {
	*o.saved = append(*o.saved, e)
	return ConnectionView{Name: e.Name, Connector: e.Connector}, nil
}

// fakeSites is a WordPress site and a Nextcloud whose person approves once approved is true.
func fakeSites(t *testing.T, approved *bool) *httptest.Server {
	t.Helper()
	given := false
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wp-json/":
			fmt.Fprintf(w, `{"namespaces":["wp/v2"],"authentication":{"application-passwords":{"endpoints":{"authorization":"%s/wp-admin/authorize-application.php"}}}}`, srv.URL)
		case "/index.php/login/v2":
			fmt.Fprintf(w, `{"poll":{"token":"poll-t0ken","endpoint":"%s/poll"},"login":"%s/flow"}`, srv.URL, srv.URL)
		case "/poll":
			if !*approved || given || r.PostFormValue("token") != "poll-t0ken" {
				http.NotFound(w, r)
				return
			}
			given = true
			fmt.Fprintf(w, `{"server":"%s","loginName":"ana","appPassword":"%s"}`, srv.URL, sitePassword)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type siteHarness struct {
	*harness
	auth  map[string]string
	saved *[]ConnectionEdit
	logs  *bytes.Buffer
	site  *httptest.Server
	seen  []string // every answer of the Client's API
}

func newSiteHarness(t *testing.T, approved *bool) *siteHarness {
	t.Helper()
	h := &siteHarness{harness: &harness{t: t, now: time.Now()}, saved: &[]ConnectionEdit{}, logs: &bytes.Buffer{}, site: fakeSites(t, approved)}
	s, err := Start(Config{Ops: siteOps{address: h.site.URL, saved: h.saved}, Now: func() time.Time { return h.now },
		Log: slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ln.Close() })
	h.s, h.host = s, fmt.Sprintf("127.0.0.1:%d", s.port)
	h.auth = map[string]string{"Authorization": "Bearer " + h.session()}
	return h
}

func (h *siteHarness) call(method, path, body string, v any) int {
	h.t.Helper()
	w := h.do(method, path, body, h.auth)
	h.seen = append(h.seen, w.Body.String())
	if v != nil && w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			h.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return w.Code
}

func (h *siteHarness) start(body string) SignInStarted {
	h.t.Helper()
	var st SignInStarted
	if code := h.call("POST", "/api/sign-in/start", body, &st); code != 200 || st.State == "" {
		h.t.Fatalf("start: %d %s", code, h.seen[len(h.seen)-1])
	}
	return st
}

// back is the address a WordPress site sends the browser to once the person approved.
func back(state, site, password string) string {
	return "/signed-in?" + url.Values{"state": {state}, "site_url": {site}, "user_login": {"ana"}, "password": {password}}.Encode()
}

// approve is the browser coming back from the site.
func (h *siteHarness) approve(state, site string) {
	h.t.Helper()
	w := h.do("GET", back(state, site, sitePassword), "", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
		h.t.Fatalf("the browser would keep the password's address: %d %v", w.Code, w.Header())
	}
}

func (h *siteHarness) kept() int {
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	n := 0
	for _, b := range h.s.signInBack {
		if b.Site != (SiteAnswer{}) {
			n++
		}
	}
	return n
}

func TestOneApprovalAddsTheSiteAndItsShop(t *testing.T) {
	h := newSiteHarness(t, new(bool))
	st := h.start(`{"connector":"wordpress","with":["woocommerce"]}`)
	u, _ := url.Parse(st.URL)
	if !strings.HasPrefix(u.Query().Get("success_url"), "http://"+h.host+"/signed-in?state=") || st.Ask {
		t.Fatalf("page: %+v", st)
	}
	h.approve(st.State, h.site.URL)
	var b map[string]any
	if h.call("GET", "/api/sign-in/"+st.State, "", &b); b["state"] != st.State || b["waiting"] != nil {
		t.Fatalf("the page does not learn that the answer came: %v", b)
	}
	var done SignedIn
	if code := h.call("POST", "/api/sign-in/finish", `{"state":"`+st.State+`"}`, &done); code != 200 || done.Handle == "" {
		t.Fatalf("finish: %d %v", code, h.seen)
	}
	if code := h.call("POST", "/api/sign-in/finish", `{"state":"`+st.State+`"}`, nil); code != 400 {
		t.Fatalf("finished twice: %d", code)
	}
	for _, c := range []string{"wordpress", "woocommerce"} {
		body := `{"name":"` + c + `","connector":"` + c + `","sign_in":"` + done.Handle + `"}`
		if code := h.call("POST", "/api/connections", body, nil); code != 200 {
			t.Fatalf("save %s: %d %s", c, code, h.seen[len(h.seen)-1])
		}
		if code := h.call("POST", "/api/connections", body, nil); code != 400 {
			t.Fatalf("%s saved twice with one sign-in: %d", c, code)
		}
	}
	wp, shop := (*h.saved)[0], (*h.saved)[1]
	if wp.Secrets["app_password"] != sitePassword || wp.Set["username"] != "ana" || wp.Set["base_url"] != h.site.URL {
		t.Fatalf("wordpress: %+v", wp)
	}
	if shop.Secrets["consumer_key"] != "ana" || shop.Secrets["consumer_secret"] != sitePassword || shop.Set["base_url"] != h.site.URL {
		t.Fatalf("shop: %+v", shop)
	}
	h.s.mu.Lock()
	left := len(h.s.signedIn) + len(h.s.signIns) + len(h.s.signInBack)
	h.s.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d sign-ins are still kept", left)
	}
	h.noPassword()
}

// noPassword checks that no answer of the Client and no log line held the password.
func (h *siteHarness) noPassword() {
	h.t.Helper()
	for _, text := range append(h.seen, h.logs.String()) {
		for _, p := range []string{sitePassword, url.QueryEscape(sitePassword), "poll-t0ken"} {
			if strings.Contains(text, p) {
				h.t.Fatalf("the password shows in %s", text)
			}
		}
	}
}

func TestASitesPasswordIsKeptOnlyForASignInThatWaits(t *testing.T) {
	h := newSiteHarness(t, new(bool))
	h.approve("not-a-state", h.site.URL)
	h.approve("", h.site.URL)
	cloud := h.start(`{"connector":"nextcloud"}`)
	h.approve(cloud.State, h.site.URL) // a Nextcloud sends nothing through the browser
	if h.kept() != 0 {
		t.Fatal("a password nobody asked for was kept")
	}

	st := h.start(`{"connector":"wordpress"}`)
	for _, long := range []string{
		back(st.State, h.site.URL, strings.Repeat("x", 257)),
		back(st.State, h.site.URL+"/"+strings.Repeat("x", 2048), sitePassword),
		back(st.State, h.site.URL, ""),
	} {
		if w := h.do("GET", long, "", nil); w.Code != http.StatusNoContent || h.kept() != 0 {
			t.Fatalf("kept: %d", w.Code)
		}
	}

	// The first answer stands.
	h.approve(st.State, h.site.URL)
	h.do("GET", back(st.State, "https://example.net", "other"), "", nil)
	h.do("GET", "/signed-in?error=access_denied&state="+st.State, "", nil)
	h.s.mu.Lock()
	got := h.s.signInBack[st.State].Site
	h.s.mu.Unlock()
	if got.Password != sitePassword || got.SiteURL != h.site.URL {
		t.Fatalf("a later answer took its place: %+v", got.SiteURL)
	}

	// What the page itself says came back is not taken.
	late := h.start(`{"connector":"wordpress"}`)
	body := fmt.Sprintf(`{"state":%q,"site_url":%q,"user_login":"ana","password":"typed"}`, late.State, h.site.URL)
	if code := h.call("POST", "/api/sign-in/finish", body, nil); code != 400 {
		t.Fatalf("the page's own password: %d", code)
	}

	// Too late.
	h.now = h.now.Add(signInWait + time.Second)
	if code := h.call("POST", "/api/sign-in/finish", `{"state":"`+st.State+`"}`, nil); code != 400 {
		t.Fatalf("finished too late: %d", code)
	}
	h.now = h.now.Add(-signInWait)
	h.noPassword()
}

func TestAnotherSitesAnswerIsRefused(t *testing.T) {
	h := newSiteHarness(t, new(bool))
	for _, site := range []string{"https://example.net", "http://127.0.0.1:1", ""} {
		st := h.start(`{"connector":"wordpress"}`)
		h.approve(st.State, site)
		if code := h.call("POST", "/api/sign-in/finish", `{"state":"`+st.State+`"}`, nil); code == 200 {
			t.Fatalf("%q was taken for %s", site, h.site.URL)
		}
	}
	if len(h.s.signedIn) != 0 || h.kept() != 0 {
		t.Fatal("something of another site was kept")
	}
	h.noPassword()
}

func TestOnlyWhoStartedASiteSignInCanUseIt(t *testing.T) {
	approved := true
	h := newSiteHarness(t, &approved)
	setup, _ := siteOps{address: h.site.URL}.SignInSetup(t.Context(), SignInStart{Connector: "nextcloud"})
	st, err := h.s.startSignIn(t.Context(), setup, "", "app one")
	if err != nil {
		t.Fatal(err)
	}
	for _, by := range []string{"", "app two"} {
		if in, err := h.s.finishSignIn(t.Context(), SignInFinish{State: st.State}, by); err == nil {
			t.Fatalf("%q finished the sign-in of another: %+v", by, in)
		}
	}
	in, err := h.s.finishSignIn(t.Context(), SignInFinish{State: st.State}, "app one")
	if err != nil || in.Handle == "" {
		t.Fatalf("finish: %+v %v", in, err)
	}
	if err := h.s.applySignIn(&ConnectionEdit{SignIn: in.Handle, Connector: "nextcloud"}, "app two"); err == nil {
		t.Fatal("another used the sign-in")
	}
	if err := h.s.applySignIn(&ConnectionEdit{SignIn: in.Handle, Connector: "wordpress"}, "app one"); err == nil {
		t.Fatal("another connector took the password")
	}
}

func TestWordPressComesBackToThisComputersNumber(t *testing.T) {
	h := newSiteHarness(t, new(bool))
	setup, _ := siteOps{address: h.site.URL}.SignInSetup(t.Context(), SignInStart{Connector: "wordpress"})
	st, err := h.s.startSignIn(t.Context(), setup, "localhost:4100", "")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(st.URL)
	for _, k := range []string{"success_url", "reject_url"} {
		if got := u.Query().Get(k); !strings.HasPrefix(got, "http://127.0.0.1:4100/signed-in?") {
			t.Errorf("%s: %q", k, got)
		}
	}
	if _, err := h.s.startSignIn(t.Context(), setup, "192.0.2.7:4100", ""); err == nil {
		t.Fatal("started a sign-in that sends the password to another computer")
	}
}

func TestNextcloudSignInWaitsForTheApproval(t *testing.T) {
	approved := false
	h := newSiteHarness(t, &approved)
	st := h.start(`{"connector":"nextcloud"}`)
	if !st.Ask {
		t.Fatal("the page is not told to ask")
	}
	finish := func() SignedIn {
		t.Helper()
		var in SignedIn
		if code := h.call("POST", "/api/sign-in/finish", `{"state":"`+st.State+`"}`, &in); code != 200 {
			t.Fatalf("finish: %d %s", code, h.seen[len(h.seen)-1])
		}
		return in
	}
	if in := finish(); !in.Waiting || in.Handle != "" {
		t.Fatalf("before the approval: %+v", in)
	}
	approved = true
	in := finish()
	if in.Handle == "" || in.Waiting {
		t.Fatalf("after the approval: %+v", in)
	}
	// The Nextcloud gives the password once; the page may ask again.
	if again := finish(); again.Handle != in.Handle {
		t.Fatalf("asked again: %+v", again)
	}
	if code := h.call("POST", "/api/connections", `{"name":"files","connector":"nextcloud","sign_in":"`+in.Handle+`"}`, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if got := (*h.saved)[0]; got.Secrets["password"] != sitePassword || got.Set["username"] != "ana" || got.Set["base_url"] != h.site.URL {
		t.Fatalf("saved: %+v", got)
	}
	if code := h.call("POST", "/api/sign-in/finish", `{"state":"`+st.State+`"}`, nil); code != 400 {
		t.Fatalf("a used sign-in answered: %d", code)
	}
	h.noPassword()
}

func TestASiteWithoutTheButtonIsSetUpByHand(t *testing.T) {
	h := newSiteHarness(t, new(bool))
	h.site.Config.Handler = http.NotFoundHandler()
	w := h.do("POST", "/api/sign-in/start", `{"connector":"wordpress"}`, h.auth)
	var got struct {
		Error  string `json:"error"`
		ByHand bool   `json:"by_hand"`
	}
	if json.Unmarshal(w.Body.Bytes(), &got); w.Code != 400 || !got.ByHand || !strings.Contains(got.Error, "No WordPress API") {
		t.Fatalf("answer: %d %s", w.Code, w.Body)
	}
}

func TestSiteSignInThroughAServer(t *testing.T) {
	approved := true
	site := fakeSites(t, &approved)
	saved := &[]ConnectionEdit{}
	server, app := serverAndAppWith(t, siteOps{address: site.URL, saved: saved})
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	on := "/api/servers/" + pair(t, server, app, full).ID
	post := func(path, body string, v any) *httptest.ResponseRecorder {
		t.Helper()
		w := app.do("POST", on+path, body, full)
		if strings.Contains(w.Body.String(), sitePassword) {
			t.Fatalf("the password reaches the page: %s", w.Body)
		}
		if v != nil {
			_ = json.Unmarshal(w.Body.Bytes(), v)
		}
		return w
	}

	// WordPress: the browser brings the password to the app's computer, and the app passes it on.
	var st SignInStarted
	if w := post("/api/sign-in/start", `{"connector":"wordpress"}`, &st); w.Code != 200 || st.Ask {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	if w := app.do("GET", back(st.State, site.URL, sitePassword), "", nil); w.Code != http.StatusNoContent {
		t.Fatalf("signed-in: %d", w.Code)
	}
	if a := app.s.takeSiteAnswer(st.State, "another-server"); a != (SiteAnswer{}) {
		t.Fatal("the answer went to a server that did not start the sign-in")
	}
	if a := app.s.takeSiteAnswer(st.State, ""); a != (SiteAnswer{}) {
		t.Fatal("the app took the answer of a server's sign-in")
	}
	var done SignedIn
	if w := post("/api/sign-in/finish", `{"state":"`+st.State+`","password":"typed","user_login":"eve","site_url":"https://example.net"}`, &done); w.Code != 200 || done.Handle == "" {
		t.Fatalf("finish: %d %s", w.Code, w.Body)
	}
	if w := post("/api/connections", `{"name":"site","connector":"wordpress","sign_in":"`+done.Handle+`"}`, nil); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if got := (*saved)[0]; got.Secrets["app_password"] != sitePassword || got.Set["username"] != "ana" {
		t.Fatalf("saved on the server: %+v", got)
	}
	app.s.mu.Lock()
	left := len(app.s.signInBack) + len(app.s.signInsAway) + len(app.s.signedIn)
	app.s.mu.Unlock()
	if left != 0 {
		t.Fatal("the app keeps something of the sign-in")
	}

	// The page's own password is dropped on the way.
	post("/api/sign-in/start", `{"connector":"wordpress"}`, &st)
	body := fmt.Sprintf(`{"state":%q,"site_url":%q,"user_login":"ana","password":"typed"}`, st.State, site.URL)
	if w := post("/api/sign-in/finish", body, nil); w.Code != 400 {
		t.Fatalf("the page's own password: %d %s", w.Code, w.Body)
	}

	// Nextcloud: only the server asks, and nothing comes back to the app's computer.
	app.s.mu.Lock()
	before := len(app.s.signInsAway)
	app.s.mu.Unlock()
	if w := post("/api/sign-in/start", `{"connector":"nextcloud"}`, &st); w.Code != 200 || !st.Ask {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	app.s.mu.Lock()
	after := len(app.s.signInsAway)
	app.s.mu.Unlock()
	if after != before {
		t.Fatal("the app waits for an answer that never comes to it")
	}
	done = SignedIn{}
	if w := post("/api/sign-in/finish", `{"state":"`+st.State+`"}`, &done); w.Code != 200 || done.Handle == "" {
		t.Fatalf("finish: %d %s", w.Code, w.Body)
	}
}
