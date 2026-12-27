// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/relay"
)

// startRelay runs a relay with a static key on loopback.
func startRelay(t *testing.T) (string, relay.Key) {
	t.Helper()
	rl := &relay.Relay{AcceptTimeout: 2 * time.Second}
	hs := httptest.NewServer(rl)
	t.Cleanup(hs.Close)
	st, err := relay.LoadStatic(t.TempDir(), ".", hs.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	rl.Authority = st
	return hs.URL, st.Key()
}

// serverRelay asks the server's /api/server/relay as `incentru server relay` does.
func serverRelay(t *testing.T, server *Server, method, body string, launchKey bool) (int, RelayView) {
	t.Helper()
	req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d/api/server/relay", server.Port()), strings.NewReader(body))
	if launchKey {
		req.Header.Set("Authorization", "Bearer "+server.Key())
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var v RelayView
	_ = json.NewDecoder(resp.Body).Decode(&v)
	return resp.StatusCode, v
}

func TestAnAppReachesItsServerThroughTheRelay(t *testing.T) {
	relayURL, key := startRelay(t)
	server, app := serverAndApp(t)
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	paired := pair(t, server, app, full)
	body := fmt.Sprintf(`{"key":%q}`, key.String())

	if code, _ := serverRelay(t, server, "POST", body, false); code != http.StatusUnauthorized {
		t.Fatalf("without the launch key: %d", code)
	}
	if code, v := serverRelay(t, server, "POST", body, true); code != 200 || !v.On {
		t.Fatalf("turn on: %d %+v", code, v)
	}
	code, v := serverRelay(t, server, "GET", "", true)
	if code != 200 || !v.On || v.Host != key.Host() {
		t.Fatalf("status: %d %+v", code, v)
	}
	waitUntil(t, "the server to connect", func() bool { return server.relayView().Connected })

	// The server names its relay on every answer to the app.
	if w := app.do("GET", "/api/servers", "", full); w.Code != 200 {
		t.Fatalf("servers: %d", w.Code)
	}
	if p, _ := app.s.servers.Get(paired.ID); p.Relay != relayURL {
		t.Fatalf("the app's relay for the server = %q", p.Relay)
	}

	// Away from the office: the server's address answers no more.
	p, _ := app.s.servers.Get(paired.ID)
	direct := p.Address
	moved := pairing.Paired{Name: p.Name, Fingerprint: p.Fingerprint, Relay: p.Relay}
	if _, err := app.s.servers.Add(moved, "127.0.0.1:1", app.now); err != nil {
		t.Fatal(err)
	}
	if w := app.do("GET", "/api/servers/"+paired.ID+"/api/overview", "", full); w.Code != 200 || !strings.Contains(w.Body.String(), `"version":"test"`) {
		t.Fatalf("overview through the relay: %d %s", w.Code, w.Body)
	}
	w := app.do("GET", "/api/servers", "", full)
	var view ServersView
	if json.Unmarshal(w.Body.Bytes(), &view); len(view.Servers) != 1 || view.Servers[0].Via != "relay" || view.Servers[0].Relay != key.Host() {
		t.Fatalf("servers: %s", w.Body)
	}

	// Pairing needs the same network.
	id := app.s.servers.Identity()
	dial := func(ctx context.Context) (net.Conn, error) { return relay.Dial(ctx, relayURL, id, p.Fingerprint, nil) }
	c := &http.Client{Transport: pairing.Transport(id, p.Fingerprint, dial), Timeout: 10 * time.Second}
	resp, err := c.Post("https://server/pair", "application/json", strings.NewReader(`{"name":"x","proof":""}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("pairing over the relay: %d", resp.StatusCode)
	}

	// Turned off, the server tells the app so.
	if code, v := serverRelay(t, server, "DELETE", "", true); code != 200 || v.On {
		t.Fatalf("turn off: %d %+v", code, v)
	}
	back := pairing.Paired{Name: p.Name, Fingerprint: p.Fingerprint, Relay: p.Relay}
	if _, err := app.s.servers.Add(back, direct, app.now); err != nil {
		t.Fatal(err)
	}
	if w := app.do("GET", "/api/servers", "", full); w.Code != 200 {
		t.Fatalf("servers: %d", w.Code)
	}
	if p, _ := app.s.servers.Get(paired.ID); p.Relay != "" {
		t.Fatalf("the relay stayed: %q", p.Relay)
	}

	// On again with the same key, after being off.
	if code, v := serverRelay(t, server, "POST", body, true); code != 200 || !v.On {
		t.Fatalf("turn on again: %d %+v", code, v)
	}
	waitUntil(t, "the server to connect again", func() bool { return server.relayView().Connected })
}

// moveAway makes the paired server's address answer no more, and forgets its relay, as for an
// app paired before the relay was turned on.
func moveAway(t *testing.T, app *harness, id string) {
	t.Helper()
	p, _ := app.s.servers.Get(id)
	if _, err := app.s.servers.Add(pairing.Paired{Name: p.Name, Fingerprint: p.Fingerprint}, "127.0.0.1:1", app.now); err != nil {
		t.Fatal(err)
	}
}

func TestAnAppFindsAServersRelayThroughAnotherServer(t *testing.T) {
	relayURL, key := startRelay(t)
	server, app := serverAndApp(t)
	second := startPairServer(t, "Lab server", fakeOps{})
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	pair(t, server, app, full)
	lab := pair(t, second, app, full)
	body := fmt.Sprintf(`{"key":%q}`, key.String())
	for _, s := range []*Server{server, second} {
		if code, v := serverRelay(t, s, "POST", body, true); code != 200 || !v.On {
			t.Fatalf("turn on: %d %+v", code, v)
		}
		waitUntil(t, "the server to connect", func() bool { return s.relayView().Connected })
	}
	if w := app.do("GET", "/api/servers", "", full); w.Code != 200 {
		t.Fatalf("servers: %d", w.Code)
	}

	moveAway(t, app, lab.ID)
	if w := app.do("GET", "/api/servers/"+lab.ID+"/api/overview", "", full); w.Code != 200 {
		t.Fatalf("overview through the other server's relay: %d %s", w.Code, w.Body)
	}
	if p, _ := app.s.servers.Get(lab.ID); p.Relay != relayURL {
		t.Fatalf("the app's relay for the server = %q", p.Relay)
	}
	w := app.do("GET", "/api/servers", "", full)
	var view ServersView
	_ = json.Unmarshal(w.Body.Bytes(), &view)
	for _, v := range view.Servers {
		if v.ID == lab.ID && v.Via != "relay" {
			t.Fatalf("servers: %s", w.Body)
		}
	}
}

func TestAnAppThatKnowsNoRelaySaysHowToLearnIt(t *testing.T) {
	_, key := startRelay(t)
	server, app := serverAndApp(t)
	full := map[string]string{"Authorization": "Bearer " + app.session()}
	paired := pair(t, server, app, full)
	if code, _ := serverRelay(t, server, "POST", fmt.Sprintf(`{"key":%q}`, key.String()), true); code != 200 {
		t.Fatalf("turn on: %d", code)
	}
	moveAway(t, app, paired.ID)
	w := app.do("GET", "/api/servers/"+paired.ID+"/api/overview", "", full)
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "open this app once on that network") {
		t.Fatalf("overview: %d %s", w.Code, w.Body)
	}
}

func TestARelayKeyTheRelayRefusesIsNotSaved(t *testing.T) {
	_, key := startRelay(t)
	server, _ := serverAndApp(t)
	key.Token = "wrong"
	code, _ := serverRelay(t, server, "POST", fmt.Sprintf(`{"key":%q}`, key.String()), true)
	if code != http.StatusForbidden || server.relayView().On {
		t.Fatalf("refused key: %d %+v", code, server.relayView())
	}
	if code, _ := serverRelay(t, server, "POST", `{"key":"inc_abc"}`, true); code != http.StatusBadRequest {
		t.Fatalf("a setup key: %d", code)
	}
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}
