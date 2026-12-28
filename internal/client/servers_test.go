// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/discovery"
	"github.com/InCentru/incentru/internal/pairing"
)

// serverAndApp starts a Client as a server, listening for apps on loopback, and a Client as the
// app, not yet paired with it.
func serverAndApp(t *testing.T) (server *Server, app *harness) {
	t.Helper()
	return serverAndAppWith(t, fakeOps{})
}

// serverAndAppWith is serverAndApp with the server's node.
func serverAndAppWith(t *testing.T, ops Ops) (server *Server, app *harness) {
	t.Helper()
	server = startPairServer(t, "Office server", ops)
	servers, err := pairing.OpenServers(t.TempDir(), "laptop")
	if err != nil {
		t.Fatal(err)
	}
	app = &harness{t: t, now: time.Now()}
	s, err := Start(Config{Ops: fakeOps{}, Servers: servers, AppName: "Alex's laptop", Now: func() time.Time { return app.now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ln.Close() })
	app.s, app.host = s, fmt.Sprintf("127.0.0.1:%d", s.port)
	return server, app
}

// startPairServer starts a Client as a server with that name, listening for apps on loopback.
func startPairServer(t *testing.T, name string, ops Ops) *Server {
	t.Helper()
	ps, err := pairing.OpenServer(t.TempDir(), strings.ReplaceAll(strings.ToLower(name), " ", "-"))
	if err != nil {
		t.Fatal(err)
	}
	server, err := Start(Config{Ops: ops, Pair: ps, PairListen: "127.0.0.1:0", ServerName: name})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go server.Serve(ctx)
	t.Cleanup(cancel)
	return server
}

func pairCode(t *testing.T, server *Server) PairCode {
	t.Helper()
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/server/pair-code", server.Port()), strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+server.Key())
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out PairCode
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != 200 {
		t.Fatalf("pair code: %d %v", resp.StatusCode, err)
	}
	return out
}

// pair pairs app with server through the app's API, with the session full.
func pair(t *testing.T, server *Server, app *harness, full map[string]string) ServerView {
	t.Helper()
	code := pairCode(t, server)
	if code.Port != server.PairAddress().(*net.TCPAddr).Port || code.Name != server.serverName {
		t.Fatalf("code = %+v", code)
	}
	body := fmt.Sprintf(`{"address":"127.0.0.1:%d","code":%q,"key":%q}`, code.Port, pairing.ShowCode(code.Code), code.Fingerprint)
	w := app.do("POST", "/api/servers/pair", body, full)
	var paired ServerView
	if json.Unmarshal(w.Body.Bytes(), &paired); w.Code != 200 || paired.Name != server.serverName || !paired.Reachable {
		t.Fatalf("pair: %d %s", w.Code, w.Body)
	}
	if apps := server.pair.Apps(); len(apps) != 1 || apps[0].Name != "Alex's laptop" {
		t.Fatalf("server apps = %+v", apps)
	}
	return paired
}

func TestTheAppPairsWithAServerAndSeesItsData(t *testing.T) {
	server, app := serverAndApp(t)
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	paired := pair(t, server, app, full)

	w := app.do("GET", "/api/servers/"+paired.ID+"/api/overview", "", full)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"version":"test"`) {
		t.Fatalf("overview through the app: %d %s", w.Code, w.Body)
	}
	// The server's own machine stays its own: no stopping it, no setting up AI tools on it.
	if w = app.do("POST", "/api/servers/"+paired.ID+"/api/mcp/setup", "{}", full); w.Code != http.StatusForbidden {
		t.Fatalf("mcp setup on the server: %d %s", w.Code, w.Body)
	}
	if w = app.do("POST", "/api/servers/"+paired.ID+"/api/health/fix", `{"action":"set-up-ai","subject":"cursor"}`, full); w.Code != http.StatusForbidden {
		t.Fatalf("AI tool setup on the server through a health fix: %d %s", w.Code, w.Body)
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox") {
		t.Fatalf("a server's answer may run in the app: %q", csp)
	}
	if w = app.do("GET", "/api/servers", "", full); w.Code != 200 || !strings.Contains(w.Body.String(), `"reachable":true`) {
		t.Fatalf("servers: %d %s", w.Code, w.Body)
	}

	// A device that may only approve changes does not reach the servers.
	t2, err := app.s.newLinkFor(ScopeApprovals, false)
	if err != nil {
		t.Fatal(err)
	}
	phoneSession, _ := app.exchange("#t=" + t2)
	phone := map[string]string{"Authorization": "Bearer " + phoneSession}
	for _, p := range []string{"/api/servers", "/api/servers/" + paired.ID + "/api/approvals"} {
		if w := app.do("GET", p, "", phone); w.Code != http.StatusForbidden {
			t.Fatalf("approvals-only %s: %d", p, w.Code)
		}
	}

	if w := app.do("DELETE", "/api/servers/"+paired.ID, "{}", full); w.Code != 200 {
		t.Fatalf("disconnect: %d %s", w.Code, w.Body)
	}
	if w := app.do("GET", "/api/servers/"+paired.ID+"/api/overview", "", full); w.Code != http.StatusNotFound {
		t.Fatalf("a removed server: %d", w.Code)
	}
}

func TestAWrongCodeSaysSoInWords(t *testing.T) {
	server, app := serverAndApp(t)
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	code := pairCode(t, server)
	wrong, _ := pairing.NewCode()
	w := app.do("POST", "/api/servers/pair", fmt.Sprintf(`{"address":"127.0.0.1:%d","code":%q}`, code.Port, wrong), full)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "That code didn't work") {
		t.Fatalf("wrong code: %d %s", w.Code, w.Body)
	}
}

// scheduledOps has two routines on, one of them on a schedule, and one off.
type scheduledOps struct{ fakeOps }

func (scheduledOps) Routines(context.Context) ([]RoutineSummary, error) {
	return []RoutineSummary{
		{ID: "leaving", Name: "Someone leaves", On: true},
		{ID: "morning-check", Name: "Morning check", On: true, Next: time.Now().Add(time.Hour), NextWords: "today at 08:00"},
		{ID: "off", Name: "Off", Next: time.Now(), NextWords: "now"},
	}, nil
}

// The launch key reads how many routines are on and when the next one runs, not the routines.
func TestLaunchKeyReadsOnlyTheCountOfRoutines(t *testing.T) {
	server := startPairServer(t, "Office server", scheduledOps{})
	link, err := server.newLinkFor("", false)
	if err != nil {
		t.Fatal(err)
	}
	session, ok := server.exchange(link)
	if !ok {
		t.Fatal("no session")
	}
	get := func(path, key string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d%s", server.Port(), path), nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, strings.TrimSpace(string(raw))
	}
	if code, body := get("/api/server/routines", server.Key()); code != 200 || body != `{"on":2,"next":"today at 08:00"}` {
		t.Fatalf("with the launch key: %d %s", code, body)
	}
	if code, _ := get("/api/server/routines", session); code != http.StatusUnauthorized {
		t.Fatalf("with a session: %d", code)
	}
	if code, _ := get("/api/routines", server.Key()); code != http.StatusUnauthorized {
		t.Fatalf("the launch key read the routines: %d", code)
	}
	if allows(ScopeDevice, "GET", "/api/server/routines") {
		t.Error("a paired app may ask as the server's own command does")
	}
}

// Every deny-list entry names a route the Client has, so none is out of date.
func TestEveryRouteADeviceMayNotUseExists(t *testing.T) {
	src := routePatterns(t)
	for _, d := range deviceDenied {
		if !slices.Contains(src, strings.Replace(d, "{id}", "{state}", 1)) && !slices.Contains(src, d) {
			t.Errorf("deviceDenied lists %q, which is no route", d)
		}
	}
	for _, p := range []string{"/api/recognise", "/api/email/find", "/api/email/add"} {
		if !allows(ScopeDevice, "POST", p) || allows(ScopeDeviceApprovals, "POST", p) {
			t.Errorf("a paired app may use %s, and one that only approves may not", p)
		}
	}
	if allows(ScopeDevice, "GET", "/api/servers/abc/api/overview") || allows(ScopeDevice, "POST", "/api/server/pair-code") {
		t.Error("a paired app may reach this server's own servers")
	}
	if !allows(ScopeDevice, "GET", "/api/overview") || !allows(ScopeDevice, "POST", "/api/approvals/decide") {
		t.Error("a paired app may not see the overview or decide changes")
	}
}

// routePatterns are the "METHOD /path" patterns registered in the Client's source.
func routePatterns(t *testing.T) []string {
	t.Helper()
	re := regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+ /api[^"]*)"`)
	files, _ := filepath.Glob("*.go")
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			out = append(out, m[1])
		}
	}
	return out
}

func TestTheAppListsServersOnTheLocalNetwork(t *testing.T) {
	server, app := serverAndApp(t)
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	code := pairCode(t, server)
	body := fmt.Sprintf(`{"address":"127.0.0.1:%d","code":%q}`, code.Port, pairing.ShowCode(code.Code))
	if w := app.do("POST", "/api/servers/pair", body, full); w.Code != 200 {
		t.Fatalf("pair: %d %s", w.Code, w.Body)
	}
	app.s.browse = func(context.Context, time.Duration) ([]discovery.Found, error) {
		return []discovery.Found{
			{Name: "Office server", Key: strings.ToLower(code.Fingerprint), Address: "192.168.1.20"},
			{Name: "Lab server", Key: "MFRGGZDFMZTWQ2LKNNWG23TPOBYXE43UOV3HO6DZPI", Address: "192.168.1.21:9000"},
		}, nil
	}
	w := app.do("GET", "/api/servers/nearby", "", full)
	want := `{"servers":[{"name":"Office server","address":"192.168.1.20","paired":true},{"name":"Lab server","address":"192.168.1.21:9000","paired":false}]}`
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != want {
		t.Fatalf("nearby: %d %s", w.Code, w.Body)
	}

	app.s.browse = func(context.Context, time.Duration) ([]discovery.Found, error) { return nil, errors.New("no network") }
	if w := app.do("GET", "/api/servers/nearby", "", full); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"servers":[]}` {
		t.Fatalf("nearby when the search fails: %d %s", w.Code, w.Body)
	}

	t2, err := app.s.newLinkFor(ScopeApprovals, false)
	if err != nil {
		t.Fatal(err)
	}
	phoneSession, _ := app.exchange("#t=" + t2)
	if w := app.do("GET", "/api/servers/nearby", "", map[string]string{"Authorization": "Bearer " + phoneSession}); w.Code != http.StatusForbidden {
		t.Fatalf("approvals-only nearby: %d", w.Code)
	}

	// A server does not look for other servers.
	if got := server.nearbyServers(context.Background()); len(got) != 0 {
		t.Fatalf("a server found %+v", got)
	}
}

func TestSignInThroughAServerKeepsTheTokenOnTheServer(t *testing.T) {
	var challenge string
	auth := fakeAuthorization(t, &challenge)
	saved, tested := &ConnectionEdit{}, &ConnectionEdit{}
	server, app := serverAndAppWith(t, signInOps{server: auth.URL, saved: saved, tested: tested})
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	on := "/api/servers/" + pair(t, server, app, full).ID

	start := func() SignInStarted {
		t.Helper()
		w := app.do("POST", on+"/api/sign-in/start", `{"connector":"example"}`, full)
		var st SignInStarted
		if json.Unmarshal(w.Body.Bytes(), &st); w.Code != 200 || st.State == "" {
			t.Fatalf("start: %d %s", w.Code, w.Body)
		}
		u, err := url.Parse(st.URL)
		if err != nil {
			t.Fatal(err)
		}
		// The browser comes back to the app's computer, not to the server.
		if got := u.Query().Get("redirect_uri"); got != "http://"+app.host+"/signed-in" {
			t.Fatalf("comes back to %q", got)
		}
		challenge = u.Query().Get("code_challenge")
		return st
	}

	st := start()
	if w := app.do("GET", "/signed-in?state="+st.State+"&code=good-code", "", nil); w.Code != 200 {
		t.Fatalf("signed-in page: %d", w.Code)
	}
	w := app.do("GET", "/api/sign-in/"+st.State, "", full)
	var back SignInBack
	if json.Unmarshal(w.Body.Bytes(), &back); back.Code != "good-code" {
		t.Fatalf("what came back, asked of the app: %d %s", w.Code, w.Body)
	}
	w = app.do("POST", on+"/api/sign-in/finish", `{"state":"`+st.State+`","code":"good-code"}`, full)
	var done SignedIn
	if json.Unmarshal(w.Body.Bytes(), &done); w.Code != 200 || done.Handle == "" ||
		strings.Contains(w.Body.String(), "rt-secret") || strings.Contains(w.Body.String(), "at-1") {
		t.Fatalf("finish: %d %s", w.Code, w.Body)
	}
	body := `{"name":"example","connector":"example","sign_in":"` + done.Handle + `"}`
	if w := app.do("POST", on+"/api/connections", body, full); w.Code != 200 || saved.Secrets["token"] != "rt-secret" {
		t.Fatalf("save on the server: %d %s %+v", w.Code, w.Body, saved)
	}
	app.s.mu.Lock()
	onApp := len(app.s.signedIn) + len(app.s.signIns)
	app.s.mu.Unlock()
	if onApp != 0 {
		t.Fatal("the app keeps a sign-in of the server's")
	}

	// What the paired app signed in to serves only it, not a session on the server.
	st = start()
	w = app.do("POST", on+"/api/sign-in/finish", `{"state":"`+st.State+`","code":"good-code"}`, full)
	json.Unmarshal(w.Body.Bytes(), &done)
	if err := server.applySignIn(&ConnectionEdit{SignIn: done.Handle}, ""); err == nil {
		t.Fatal("a session on the server used the app's sign-in")
	}
	st = start()
	if _, err := server.finishSignIn(context.Background(), SignInFinish{State: st.State, Code: "good-code"}, ""); err == nil {
		t.Fatal("a session on the server finished the app's sign-in")
	}

	for _, host := range []string{"127.0.0.1:80/x?y", "127.0.0.1:0", "127.0.0.1:+80", "192.0.2.7:1", "127.0.0.1"} {
		if loopback(host) {
			t.Fatalf("%q counts as this computer", host)
		}
	}
	if !loopback("127.0.0.1:8080") || !loopback("[::1]:1") || !loopback("localhost:65535") {
		t.Fatal("this computer's address is refused")
	}
}

// serverPost makes a launch-key request to server's own API, as the incentru CLI on it does.
func serverPost(t *testing.T, server *Server, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d%s", server.Port(), path), strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+server.Key())
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestAnAppPairedToApproveOnlyReachesTheApprovals(t *testing.T) {
	server, app := serverAndAppWith(t, approvalsOps{})
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	if status, _ := serverPost(t, server, "/api/server/pair-code", `{"rights":"admin"}`); status != http.StatusBadRequest {
		t.Fatalf("a code with unknown rights: %d", status)
	}
	status, body := serverPost(t, server, "/api/server/pair-code", `{"rights":"approve"}`)
	var code PairCode
	if json.Unmarshal([]byte(body), &code); status != 200 {
		t.Fatalf("pair code: %d %s", status, body)
	}
	w := app.do("POST", "/api/servers/pair", fmt.Sprintf(`{"address":"127.0.0.1:%d","code":%q,"key":%q}`,
		code.Port, pairing.ShowCode(code.Code), code.Fingerprint), full)
	var paired ServerView
	if json.Unmarshal(w.Body.Bytes(), &paired); w.Code != 200 {
		t.Fatalf("pair: %d %s", w.Code, w.Body)
	}
	base := "/api/servers/" + paired.ID

	if w := app.do("GET", base+"/api/approvals", "", full); w.Code != 200 {
		t.Fatalf("approvals: %d %s", w.Code, w.Body)
	}
	for _, r := range [][2]string{{"GET", "/api/overview"}, {"POST", "/api/tasks/run"}, {"GET", "/api/activity"}, {"POST", "/api/activity/new"}, {"GET", "/api/connections"}} {
		w := app.do(r[0], base+r[1], "{}", full)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "only approve changes") {
			t.Fatalf("an approve-only app made %s %s: %d %s", r[0], r[1], w.Code, w.Body)
		}
	}
	if w := app.do("GET", "/api/servers", "", full); !strings.Contains(w.Body.String(), `"rights":"approve"`) {
		t.Fatalf("the app does not show its rights: %s", w.Body)
	}

	// New rights take effect on the app's next request.
	if status, body := serverPost(t, server, "/api/server/rights", `{"name":"Alex's laptop","rights":"full"}`); status != 200 || !strings.Contains(body, `"changed":true`) {
		t.Fatalf("rights: %d %s", status, body)
	}
	if status, body := serverPost(t, server, "/api/server/rights", `{"name":"Nobody","rights":"full"}`); status != 200 || !strings.Contains(body, `"changed":false`) {
		t.Fatalf("rights for an app that isn't paired: %d %s", status, body)
	}
	if w := app.do("GET", base+"/api/overview", "", full); w.Code != 200 {
		t.Fatalf("overview with full rights: %d %s", w.Code, w.Body)
	}
	if w := app.do("GET", "/api/servers", "", full); strings.Contains(w.Body.String(), `"rights"`) {
		t.Fatalf("the app still shows approve only: %s", w.Body)
	}
}

// laterChanges has no change waiting at first, then two, one with an id no address can hold.
type laterChanges struct {
	fakeOps
	asked atomic.Int32
}

func (o *laterChanges) Approvals(context.Context) (ApprovalsView, error) {
	if o.asked.Add(1) == 1 {
		return ApprovalsView{}, nil
	}
	return ApprovalsView{Changes: []ApprovalSummary{
		{ID: "abcd2345", State: "pending", Summary: "Lock an account"}, {ID: "../x", State: "pending", Summary: "Odd"}}}, nil
}
func (o *laterChanges) ApprovalsNamed(ctx context.Context) (ApprovalsView, error) {
	return o.Approvals(ctx)
}

func TestANoticeOfAChangeOnAServerOpensItThere(t *testing.T) {
	server, app := serverAndAppWith(t, &laterChanges{})
	paired := pair(t, server, app, map[string]string{"Authorization": "Bearer " + app.session()})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	notices := make(chan Notice, 2)
	go app.s.WatchServers(ctx, 20*time.Millisecond, func(n Notice) error { notices <- n; return nil })
	for _, want := range []string{"on/" + paired.ID + "/approvals/abcd2345", "server"} {
		select {
		case n := <-notices:
			if n.Route != want {
				t.Errorf("the notice opens %q, want %q", n.Route, want)
			}
		case <-ctx.Done():
			t.Fatal("no notice came")
		}
	}
}
