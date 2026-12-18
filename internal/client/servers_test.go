// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/discovery"
	"github.com/InCentru/incentru/internal/pairing"
)

// serverAndApp starts a Client as a server, listening for apps on loopback, and a Client as the
// app, not yet paired with it.
func serverAndApp(t *testing.T) (server *Server, app *harness) {
	t.Helper()
	ps, err := pairing.OpenServer(t.TempDir(), "office-server")
	if err != nil {
		t.Fatal(err)
	}
	server, err = Start(Config{Ops: fakeOps{}, Pair: ps, PairListen: "127.0.0.1:0", ServerName: "Office server"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go server.Serve(ctx)
	t.Cleanup(cancel)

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

func TestTheAppPairsWithAServerAndSeesItsData(t *testing.T) {
	server, app := serverAndApp(t)
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	code := pairCode(t, server)
	if code.Port != server.PairAddress().(*net.TCPAddr).Port || code.Name != "Office server" {
		t.Fatalf("code = %+v", code)
	}
	body := fmt.Sprintf(`{"address":"127.0.0.1:%d","code":%q,"key":%q}`, code.Port, pairing.ShowCode(code.Code), code.Fingerprint)
	w := app.do("POST", "/api/servers/pair", body, full)
	var paired ServerView
	if json.Unmarshal(w.Body.Bytes(), &paired); w.Code != 200 || paired.Name != "Office server" || !paired.Reachable {
		t.Fatalf("pair: %d %s", w.Code, w.Body)
	}
	if apps := server.pair.Apps(); len(apps) != 1 || apps[0].Name != "Alex's laptop" {
		t.Fatalf("server apps = %+v", apps)
	}

	w = app.do("GET", "/api/servers/"+paired.ID+"/api/overview", "", full)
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

// Every deny-list entry names a route the Client has, so none is out of date.
func TestEveryRouteADeviceMayNotUseExists(t *testing.T) {
	src := routePatterns(t)
	for _, d := range deviceDenied {
		if !slices.Contains(src, strings.Replace(d, "{id}", "{state}", 1)) && !slices.Contains(src, d) {
			t.Errorf("deviceDenied lists %q, which is no route", d)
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
