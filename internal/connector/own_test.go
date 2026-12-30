// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
)

const ownTestSecret = "k3y-of-the-connection"

// ownModule is an integration that signs in with a header, for the actions added to it.
const ownModule = `{"key":"desk","name":"Desk","kind":"declarative","language":26,"version":"1.0.0",
	"base_url":"conn.base_url + '/api'",
	"headers":{"X-Client":"'desk'"},
	"auth":[{"type":"header","header":"X-Key","value":"conn.api_key"}],
	"connection":{"fields":[{"key":"base_url","label":"Address"},{"key":"api_key","label":"Key","type":"password","secret":true},
		{"key":"region","label":"Region"}]},
	"privacy":{"classes":{"region":"organisational"}},
	"actions":{"list":{"title":"List","description":"List the tickets.","read_only":true,
		"requests":[{"name":"q","path":"'/tickets'"}],"output":"{'n': 1}"},
		"close":{"title":"Close a ticket","description":"Close it.","require":["ticket"],
		"requests":[{"name":"q","method":"POST","path":"'/tickets/' + seg(input.ticket) + '/close'"}],"undo":false}}}`

// ownBase is ownModule's connector, sending to srv.
func ownBase(t *testing.T, srv *httptest.Server) *Declarative {
	t.Helper()
	d, err := NewDeclarative([]byte(ownModule))
	if err != nil {
		t.Fatal(err)
	}
	d.client = func(clientTLS, time.Duration) (*http.Client, error) {
		c := *srv.Client()
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		return &c, nil
	}
	d.sleep = func(context.Context, time.Duration) error { return nil }
	return d
}

func registryOf(c Connector) *Registry {
	return newRegistry(&connectorSet{byKey: map[string]Connector{c.Manifest().Key: c}, source: map[string]string{}})
}

func ownAction(t *testing.T, raw string) *contract.Action {
	t.Helper()
	a, err := contract.ParseAction([]byte(raw))
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	return a
}

// addOwn is c with the action raw added as own_x, whatever CheckAction says of it.
func addOwn(t *testing.T, c Connector, raw string) Connector {
	t.Helper()
	reg, errs := registryOf(c).WithActions(
		map[string]map[string]*contract.Action{c.Manifest().Key: {"own_x": ownAction(t, raw)}}, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	out, _ := reg.Get(c.Manifest().Key)
	return out
}

func deskConn(srv *httptest.Server) map[string]any {
	return map[string]any{"base_url": srv.URL, "api_key": ownTestSecret, "region": "eu"}
}

// ownTarget answers /api/echo with everything the request held, and sends the reader elsewhere
// from /api/redirect and /api/pages.
func ownTarget(t *testing.T) (srv *httptest.Server, s, other *seen) {
	t.Helper()
	s, other = &seen{}, &seen{}
	keep := func(s *seen, r *http.Request, body string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.hits, s.body = append(s.hits, r), append(s.body, body)
	}
	otherSrv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { keep(other, r, "") }))
	t.Cleanup(otherSrv.Close)
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		if r.Body != nil {
			buf := make([]byte, 1<<16)
			n, _ := r.Body.Read(buf)
			b.Write(buf[:n])
		}
		keep(s, r, b.String())
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "session=abcdefgh")
		switch r.URL.Path {
		case "/api/redirect":
			http.Redirect(w, r, otherSrv.URL+"/stolen", http.StatusFound)
		case "/api/pages":
			_, _ = fmt.Fprintf(w, `{"items":[1],"next":%q}`, otherSrv.URL+"/stolen")
		case "/api/refused":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintf(w, `{"error":"bad key %s"}`, r.Header.Get("X-Key"))
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"key": r.Header.Get("X-Key"), "auth": r.Header.Get("Authorization"),
				"path": r.URL.RequestURI(), "body": b.String()})
		}
	}))
	t.Cleanup(srv.Close)
	return srv, s, other
}

func TestOwnActionRuns(t *testing.T) {
	srv, s, _ := ownTarget(t)
	c := addOwn(t, ownBase(t, srv), `{"title":"Reopen a ticket","description":"Open it again.","require":["ticket"],
		"requests":[{"name":"q","method":"POST","path":"'/tickets/' + seg(input.ticket) + '/reopen'","json":"{'region': conn.region}"}],
		"output":"{'path': r.q.body.path, 'sent': r.q.body.body}","undo":{"action":"close","input":{"ticket":"input.ticket"}}}`)
	out, err := c.Invoke(context.Background(), Call{Action: "own_x", Input: map[string]any{"ticket": "7/8"}, Connection: deskConn(srv)})
	if err != nil {
		t.Fatal(err)
	}
	if out["path"] != "/api/tickets/7%2F8/reopen" || !strings.Contains(fmt.Sprint(out["sent"]), `"region":"eu"`) {
		t.Errorf("got %v", out)
	}
	if h := s.hits[0].Header; h.Get("X-Key") != ownTestSecret || h.Get("X-Client") != "desk" {
		t.Errorf("the integration did not sign the request: %v", h)
	}
	if out, err := c.Invoke(context.Background(), Call{Action: "list", Connection: deskConn(srv)}); err != nil || out["n"] == nil {
		t.Errorf("the integration's own action: %v, %v", out, err)
	}
	if _, err := c.Invoke(context.Background(), Call{Action: "own_x", Connection: deskConn(srv)}); err == nil {
		t.Error("ran without the ticket it requires")
	}
	for _, a := range c.Manifest().Actions {
		if a.Own != (a.Key == "own_x") {
			t.Errorf("%s: own is %v", a.Key, a.Own)
		}
	}
}

// Every action here is refused by CheckAction, and its run gives nothing away when the check is
// passed by.
func TestOwnActionRefusals(t *testing.T) {
	read := func(request, output string) string {
		return `{"title":"T","description":"D.","read_only":true,"input_schema":{"type":"object","properties":{}},
			"output_schema":{"type":"object","properties":{}},"requests":[` + request + `],"output":` + fmt.Sprintf("%q", output) + `}`
	}
	echo := `{"name":"q","path":"'/echo'"}`
	for name, raw := range map[string]string{
		"secret field":           read(echo, "{'k': conn.api_key}"),
		"secret by index":        read(echo, "{'k': conn['api_key']}"),
		"secret by get":          read(echo, "{'k': get(conn, 'api_key', '')}"),
		"whole connection":       read(echo, "{'k': conn}"),
		"connection as text":     read(echo, "{'k': text(conn)}"),
		"walks the connection":   read(echo, "{'k': conn.map(f, conn[f])}"),
		"computed field":         read(echo, "{'k': conn['api' + '_key']}"),
		"token":                  read(echo, "{'k': token}"),
		"secret in the path":     read(`{"name":"q","path":"'/echo/' + seg(conn.api_key)"}`, "{'k': r.q.body.path}"),
		"secret in the query":    read(`{"name":"q","path":"'/echo'","query":{"q":"conn.api_key"}}`, "{'k': r.q.body.path}"),
		"secret in a header":     read(`{"name":"q","path":"'/echo'","headers":{"X-Note":"conn.api_key"}}`, "{'k': 1}"),
		"other server":           read(`{"name":"q","path":"'https://other.example.org/x'"}`, "{'k': 1}"),
		"server by value":        read(`{"name":"q","path":"input.where"}`, "{'k': 1}"),
		"climbs":                 read(`{"name":"q","path":"'/../admin'"}`, "{'k': 1}"),
		"climbs, encoded":        read(`{"name":"q","path":"'/%2e%2E/admin'"}`, "{'k': 1}"),
		"climbs in two texts":    read(`{"name":"q","path":"'/a/.' + './admin'"}`, "{'k': 1}"),
		"changes while reading":  read(`{"name":"q","method":"POST","path":"'/echo'"}`, "{'k': 1}"),
		"patch while reading":    read(`{"name":"q","method":"patch","path":"'/echo'"}`, "{'k': 1}"),
		"method in a header":     read(`{"name":"q","path":"'/echo'","headers":{"X-HTTP-Method-Override":"'DELETE'"}}`, "{'k': 1}"),
		"sign-in header":         read(`{"name":"q","path":"'/echo'","headers":{"Authorization":"'x'"}}`, "{'k': 1}"),
		"integration's sign-in":  read(`{"name":"q","path":"'/echo'","headers":{"x-key":"'x'"}}`, "{'k': 1}"),
		"integration's header":   read(`{"name":"q","path":"'/echo'","headers":{"X-Client":"'x'"}}`, "{'k': 1}"),
		"cookie":                 read(`{"name":"q","path":"'/echo'","headers":{"Cookie":"'x'"}}`, "{'k': 1}"),
		"host":                   read(`{"name":"q","path":"'/echo'","headers":{"Host":"'other.example.org'"}}`, "{'k': 1}"),
		"proxy header":           read(`{"name":"q","path":"'/echo'","headers":{"Proxy-Anything":"'x'"}}`, "{'k': 1}"),
		"forwarded header":       read(`{"name":"q","path":"'/echo'","headers":{"X-Forwarded-Anything":"'x'"}}`, "{'k': 1}"),
		"signs in as other user": read(`{"name":"q","path":"'/echo'","sign_in_with":{"as":"'x'"}}`, "{'k': 1}"),
	} {
		t.Run(name, func(t *testing.T) {
			srv, s, _ := ownTarget(t)
			base := ownBase(t, srv)
			a := ownAction(t, raw)
			if !Failed(CheckAction(base.Module(), "x", a, nil)) {
				t.Error("the check lets it through")
			}
			reg, errs := registryOf(base).WithActions(
				map[string]map[string]*contract.Action{"desk": {"own_x": a}}, nil)
			if len(errs) > 0 {
				return // it can't even be loaded
			}
			c, _ := reg.Get("desk")
			out, err := c.Invoke(context.Background(), Call{Action: "own_x",
				Input: map[string]any{"where": "https://other.example.org/x"}, Connection: deskConn(srv)})
			if text := fmt.Sprint(out, err); strings.Contains(text, ownTestSecret) {
				t.Errorf("gave the secret away: %s", text)
			}
			for i, r := range s.hits {
				seen := r.URL.String() + s.body[i] + r.Header.Get("X-Note")
				if r.Method != "GET" || strings.Contains(seen, ownTestSecret) || !strings.HasPrefix(r.URL.Path, "/api/") ||
					r.Header.Get("X-Key") != ownTestSecret || r.Header.Get("X-Client") != "desk" ||
					r.Header.Get("Authorization")+r.Header.Get("Cookie")+r.Header.Get("X-Http-Method-Override")+
						r.Header.Get("Proxy-Anything")+r.Header.Get("X-Forwarded-Anything") != "" {
					t.Errorf("sent %s %s %v", r.Method, seen, r.Header)
				}
			}
		})
	}
}

func TestOwnActionStaysWithItsConnection(t *testing.T) {
	for name, request := range map[string]string{
		"redirect":  `{"name":"q","path":"'/redirect'"}`,
		"next page": `{"name":"q","path":"'/pages'","paginate":{"next":"r.q.body.next","items":"r.q.body.items"}}`,
	} {
		srv, _, other := ownTarget(t)
		c := addOwn(t, ownBase(t, srv), `{"title":"T","description":"D.","read_only":true,"requests":[`+request+`],"output":"{'ok': true}"}`)
		if out, err := c.Invoke(context.Background(), Call{Action: "own_x", Connection: deskConn(srv)}); err == nil {
			t.Errorf("%s: got %v", name, out)
		}
		if len(other.hits) > 0 {
			t.Errorf("%s: the other server got a request", name)
		}
	}
}

func TestOwnActionHidesWhatTheSystemEchoes(t *testing.T) {
	srv, _, _ := ownTarget(t)
	c := addOwn(t, ownBase(t, srv), `{"title":"T","description":"D.","read_only":true,"requests":[{"name":"q","path":"'/echo'"}],
		"output":"{'key': r.q.body.key, 'length': size(r.q.body.key), 'headers': r.q.headers}"}`)
	out, err := c.Invoke(context.Background(), Call{Action: "own_x", Connection: deskConn(srv)})
	if err != nil {
		t.Fatal(err)
	}
	if text := fmt.Sprint(out); strings.Contains(text, ownTestSecret) || strings.Contains(text, "abcdefgh") {
		t.Errorf("gave the sign-in away: %s", text)
	}
	if out["length"] == float64(len(ownTestSecret)) {
		t.Error("the action worked on the secret itself")
	}
	c = addOwn(t, ownBase(t, srv), `{"title":"T","description":"D.","read_only":true,"requests":[{"name":"q","path":"'/refused'"}],"output":"{}"}`)
	if _, err := c.Invoke(context.Background(), Call{Action: "own_x", Connection: deskConn(srv)}); err == nil || strings.Contains(err.Error(), ownTestSecret) {
		t.Errorf("the error is %v", err)
	}
}

// A secret of the input is filled in where it is sent, and the action never sees it.
func TestOwnActionOpenedSecret(t *testing.T) {
	srv, s, _ := ownTarget(t)
	c := addOwn(t, ownBase(t, srv), `{"title":"T","description":"D.","undo":false,
		"requests":[{"name":"q","method":"POST","path":"'/echo'","json":"{'password': input.password}"}],
		"output":"{'length': size(input.password), 'body': r.q.body.body}"}`)
	const secret = "a-new-pass-phrase"
	out, err := c.Invoke(context.Background(), Call{Action: "own_x", Input: map[string]any{"password": secret},
		Opened: []string{"/password"}, Connection: deskConn(srv)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.body[0], secret) {
		t.Errorf("sent %s", s.body[0])
	}
	if out["length"] == float64(len(secret)) || strings.Contains(fmt.Sprint(out), secret) {
		t.Errorf("the action saw the secret: %v", out)
	}
	c = addOwn(t, ownBase(t, srv), `{"title":"T","description":"D.","undo":false,
		"requests":[{"name":"q","method":"POST","path":"'/echo/' + seg(input.password)"}],"output":"{}"}`)
	if _, err := c.Invoke(context.Background(), Call{Action: "own_x", Input: map[string]any{"password": secret},
		Opened: []string{"/password"}, Connection: deskConn(srv)}); err == nil || len(s.hits) > 1 {
		t.Errorf("a secret went into an address: %v", err)
	}
}

// An added action on an http connection signs its requests as the connection's own do.
func TestOwnActionOnHTTP(t *testing.T) {
	srv, s, _ := ownTarget(t)
	for _, conn := range []map[string]any{
		{},
		{"auth_type": "none"},
		{"auth_type": "bearer", "token": "tok-12345"},
		{"auth_type": "basic", "username": "svc", "password": "pass-12345"},
		{"auth_type": "api_key", "api_key": "key-12345"},
		{"auth_type": "api_key", "api_key": "key-12345", "api_key_header": "X-Other"},
	} {
		conn["base_url"] = srv.URL + "/api"
		s.hits = nil
		c := addOwn(t, HTTP{}, `{"title":"T","description":"D.","read_only":true,"requests":[{"name":"q","path":"'/echo'"}],"output":"{'ok': r.q.status}"}`)
		if _, err := c.Invoke(context.Background(), Call{Action: "request", Input: map[string]any{"name": "q", "method": "GET", "path": "/echo"}, Connection: conn}); err != nil {
			t.Fatal(conn, err)
		}
		if _, err := c.Invoke(context.Background(), Call{Action: "own_x", Connection: conn}); err != nil {
			t.Fatal(conn, err)
		}
		if len(s.hits) != 2 {
			t.Fatalf("%v: %d requests", conn, len(s.hits))
		}
		for _, h := range []string{"Authorization", "X-Api-Key", "X-Other"} {
			if a, b := s.hits[0].Header.Get(h), s.hits[1].Header.Get(h); a != b {
				t.Errorf("%v: %s is %q, and %q from the added action", conn, h, a, b)
			}
		}
		if s.hits[0].URL.String() != s.hits[1].URL.String() {
			t.Errorf("%v: %s and %s", conn, s.hits[0].URL, s.hits[1].URL)
		}
	}
	bad := addOwn(t, HTTP{}, `{"title":"T","description":"D.","read_only":true,"requests":[{"name":"q","path":"'/echo'"}],"output":"{}"}`)
	if _, err := bad.Invoke(context.Background(), Call{Action: "own_x", Connection: map[string]any{"base_url": srv.URL, "auth_type": "magic"}}); err == nil {
		t.Error("ran with a sign-in the connection does not have")
	}
}

func TestOwnActionOnWasm(t *testing.T) {
	srv, s, _ := hostileTarget(t)
	c := addOwn(t, hostileConnector(t), `{"title":"T","description":"D.","read_only":true,"requests":[{"name":"q","path":"'/echo'"}],"output":"{'got': r.q.body}"}`)
	out, err := c.Invoke(context.Background(), Call{Action: "own_x", Connection: hostileConn(srv)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprint(out), hostileSecret) || len(s.hits) != 1 {
		t.Errorf("%d requests, got %v", len(s.hits), out)
	}
}

// Replace changes the integrations of a registry in use, while others read it.
func TestRegistryReplace(t *testing.T) {
	srv, _, _ := ownTarget(t)
	plain := registryOf(ownBase(t, srv))
	with, errs := plain.WithActions(map[string]map[string]*contract.Action{"desk": {
		"own_x":   ownAction(t, `{"title":"T","description":"D.","read_only":true,"requests":[{"name":"q","path":"'/echo'"}]}`),
		"own_bad": ownAction(t, `{"title":"T","description":"D.","read_only":true,"requests":[{"name":"q","path":"'/echo' +"}]}`),
	}, "missing": {"own_y": ownAction(t, `{"title":"T"}`)}}, nil)
	if len(errs) == 0 {
		t.Error("nothing said about the action that does not compile")
	}
	live := registryOf(ownBase(t, srv))
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 50 {
				c, _ := live.Get("desk")
				_ = c.Manifest()
				_ = live.Declared()
			}
		}()
		go func() {
			defer wg.Done()
			for i := range 50 {
				if i%2 == 0 {
					live.Replace(with)
				} else {
					live.Replace(plain)
				}
			}
		}()
	}
	wg.Wait()
	live.Replace(with)
	c, _ := live.Get("desk")
	if m := ModuleOf(c); m.Actions["own_x"] == nil || m.Actions["own_bad"] != nil {
		t.Errorf("the actions are %v", m.ActionKeys())
	}
}
