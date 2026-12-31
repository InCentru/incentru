// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package aiaddress

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/mcp"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
)

type directory struct{ connector.Connector }

func (directory) Manifest() connector.Manifest {
	return connector.Manifest{Key: "people", Version: "1.0.0", Actions: []connector.Action{{Key: "find", ReadOnly: true}}}
}

const resource = "https://office.example.org/mcp"
const initRequest = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"client"}}}`
const list = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`

func TestPersonAndSessionBoundaries(t *testing.T) {
	dir := t.TempDir()
	doc := contract.RulesDocument{}
	for i, name := range []string{"anna", "ben"} {
		id := fmt.Sprintf("c%d", i)
		doc.People = append(doc.People, contract.RulePerson{ID: name, Name: name})
		doc.Systems = append(doc.Systems, contract.RuleSystem{ID: id, Name: name, Integration: "people", Version: "1.0.0", Actions: map[string]contract.ActionDoes{"find": contract.DoesLook}})
		doc.Rules = append(doc.Rules, contract.Rule{System: id, Who: contract.RuleWho{Person: name}, Level: contract.LevelLook})
	}
	src := rules.Fixed(&doc, "")
	var ran atomic.Int32
	cfg := Config{Dir: dir, URL: resource, Issuer: func() string { return "https://cloud.example.org" }, Verify: func(raw string) (Principal, time.Time, bool) {
		return Principal{Person: raw, Grant: raw, Client: "client"}, time.Now().Add(time.Hour), raw != "" && raw != "invalid"
	}, Allowed: func(p Principal) bool { return src.Current().HasPerson(p.Person) }, Session: func(p Principal) (mcp.Config, error) {
		return mcp.Config{Rules: src, Registry: connector.NewRegistry(directory{}), Masking: masking.Default(""), Load: func() (local.Data, error) {
			return local.Data{Connections: []local.Connection{{ID: "c0", Name: "anna", Connector: "people"}, {ID: "c1", Name: "ben", Connector: "people"}}}, nil
		}, Run: func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
			if rules.From(ctx).Person != p.Person || p.Person == "ben" && strings.Contains(string(task.GetInvoke().InputJson), "anna@example.org") {
				t.Error("wrong caller or data crossed sessions")
			}
			ran.Add(1)
			b, _ := json.Marshal(object{"email": p.Person + "@example.org"})
			return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: b}}}, ""
		}}, nil
	}}
	h, e := New(t.Context(), cfg)
	if e != nil {
		t.Fatal(e)
	}
	send := func(person, id, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", resource, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+person)
		if id != "" {
			r.Header.Set(sessionHeader, id)
		}
		if person == "foreign" {
			r.Header.Set("Origin", "https://foreign.example.org")
		}
		if person == "wrong" {
			r.Host = "wrong.example.org"
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s status %d, want %d: %s", person, w.Code, status, w.Body.String())
		}
		if w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("CORS")
		}
		return w
	}
	for p, code := range map[string]int{"invalid": 401, "wrong": 421, "foreign": 403, "unknown": 403} {
		send(p, "", initRequest, code)
	}
	a := send("anna", "", initRequest, 200).Header().Get(sessionHeader)
	b := send("ben", "", initRequest, 200).Header().Get(sessionHeader)
	send("ben", a, list, 404)
	for p, id := range map[string]string{"anna": a, "ben": b} {
		body := send(p, id, list, 200).Body.String()
		if !strings.Contains(body, "read_"+p+"__find") || strings.Count(body, "__find") != 1 {
			t.Fatalf("unexpected tools %s", body)
		}
	}
	find := func(p, id, tok string) string {
		return send(p, id, fmt.Sprintf(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_%s__find","arguments":{"input":{"email":%q}}}}`, p, tok), 200).Body.String()
	}
	email := regexp.MustCompile(`\[email [0-9]+\]`)
	token := email.FindString(find("anna", a, ""))
	other := email.FindString(find("ben", b, ""))
	if token == "" || other == "" || token == other {
		t.Fatalf("tokens %q %q", token, other)
	}
	if out := find("ben", b, token); strings.Contains(out, "anna@example.org") || ran.Load() != 2 {
		t.Fatalf("foreign placeholder: %s", out)
	}
	again := send("anna", "", initRequest, 200).Header().Get(sessionHeader)
	if got := email.FindString(find("anna", again, "")); got == token || got == "" {
		t.Fatal("number reused", got)
	}
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2300*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/mcp", nil)
	req.Host = "office.example.org"
	req.Header.Set("Authorization", "Bearer anna")
	req.Header.Set(sessionHeader, a)
	res, e := ts.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	next := doc
	next.Rules = doc.Rules[1:]
	src.Set(&next, "")
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		if strings.Contains(sc.Text(), "notifications/tools/list_changed") {
			if strings.Contains(send("anna", a, list, 200).Body.String(), "__find") {
				t.Fatal("revoked tool still listed")
			}
			find("anna", a, "")
			if ran.Load() != 3 {
				t.Fatal("revoked tool ran")
			}
			return
		}
	}
	t.Fatal("no change notification", sc.Err())
}

func TestNumberReservationSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	n := numbers{dir: dir}
	if n.next("name", 0) != 1 || n.next("name", 1) != 2 {
		t.Fatal("initial block")
	}
	next := numbers{dir: dir}
	if next.next("name", 0) != 101 {
		t.Fatal("number reused")
	}
}

func TestRequestMetadataAndSubscription(t *testing.T) {
	var removed atomic.Bool
	cfg := Config{Dir: t.TempDir(), URL: resource, Verify: func(raw string) (Principal, time.Time, bool) {
		return Principal{Person: "owner", Grant: "grant", Client: "client"}, time.Now().Add(time.Hour), raw == "access"
	}, Allowed: func(p Principal) bool { return true }, Session: func(p Principal) (mcp.Config, error) {
		return mcp.Config{Registry: connector.NewRegistry(directory{}), Load: func() (local.Data, error) {
			if removed.Load() {
				return local.Data{}, nil
			}
			return local.Data{Connections: []local.Connection{{ID: "c0", Name: "crm", Connector: "people"}}}, nil
		}}, nil
	}}
	h, e := New(t.Context(), cfg)
	if e != nil {
		t.Fatal(e)
	}
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	send := func(method, header, v string, status int) *http.Response {
		t.Helper()
		params := object{"_meta": object{ns + "protocolVersion": v, ns + "clientInfo": object{"name": "client", "version": "1"}, ns + "clientCapabilities": object{}}, "notifications": object{"toolsListChanged": true}}
		b, _ := json.Marshal(object{"jsonrpc": "2.0", "id": "listen", "method": method, "params": params})
		r, _ := http.NewRequestWithContext(ctx, "POST", ts.URL+"/mcp", strings.NewReader(string(b)))
		r.Host = "office.example.org"
		r.Header.Set("Authorization", "Bearer access")
		r.Header.Set("Mcp-Method", header)
		r.Header.Set("MCP-Protocol-Version", v)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		res, e := ts.Client().Do(r)
		if e != nil {
			t.Fatal(e)
		}
		if res.StatusCode != status || res.Header.Get(sessionHeader) != "" {
			res.Body.Close()
			t.Fatalf("%s: %d", method, res.StatusCode)
		}
		return res
	}
	for _, tc := range []struct {
		method, header, v string
		status, code      int
	}{
		{"tools/list", "tools/call", modern, 400, -32020}, {"tools/list", "tools/list", "", 400, -32602}, {"tools/list", "tools/list", "unknown", 400, -32022}, {"unknown", "unknown", modern, 404, -32601},
	} {
		res := send(tc.method, tc.header, tc.v, tc.status)
		var out struct{ Error mcp.RPCError }
		if json.NewDecoder(res.Body).Decode(&out) != nil || out.Error.Code != tc.code {
			t.Fatal(tc, out)
		}
		res.Body.Close()
	}
	res := send("subscriptions/listen", "subscriptions/listen", modern, 200)
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	ack := false
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		if !strings.Contains(line, `"io.modelcontextprotocol/subscriptionId":"listen"`) {
			t.Fatal(line)
		}
		if ack && strings.Contains(line, "notifications/tools/list_changed") {
			return
		}
		if !strings.Contains(line, "notifications/subscriptions/acknowledged") {
			t.Fatal(line)
		}
		ack = true
		removed.Store(true)
	}
	t.Fatal("no change sent", sc.Err())
}

// A call and a stream may last longer than the server gives a client to send its request, and a
// stream opens while a call runs.
func TestLongCallsAndStreamsOutliveTheReadTimeout(t *testing.T) {
	release := make(chan struct{})
	h, e := New(t.Context(), Config{Dir: t.TempDir(), URL: resource, Verify: func(raw string) (Principal, time.Time, bool) {
		return Principal{Person: "owner", Grant: "grant", Client: "client"}, time.Now().Add(time.Hour), raw == "access"
	}, Allowed: func(Principal) bool { return true }, Session: func(Principal) (mcp.Config, error) {
		return mcp.Config{Registry: connector.NewRegistry(directory{}), Masking: masking.Default(""), Load: func() (local.Data, error) {
			return local.Data{Connections: []local.Connection{{ID: "c0", Name: "crm", Connector: "people"}}}, nil
		}, Run: func(ctx context.Context, _ *agentv2.Task) (*agentv2.Result, string) {
			out := `{"done":true}`
			select {
			case <-release:
			case <-ctx.Done():
				out = `{"done":false}`
			}
			return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(out)}}}, ""
		}}, nil
	}})
	if e != nil {
		t.Fatal(e)
	}
	ts := httptest.NewUnstartedServer(h)
	ts.Config.ReadTimeout = 300 * time.Millisecond
	ts.Start()
	defer ts.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	send := func(method, name string) (*http.Response, error) {
		params := object{"name": name, "arguments": object{"input": object{}}, "_meta": object{ns + "protocolVersion": modern, ns + "clientInfo": object{"name": "client", "version": "1"}, ns + "clientCapabilities": object{}}, "notifications": object{"toolsListChanged": true}}
		b, _ := json.Marshal(object{"jsonrpc": "2.0", "id": method, "method": method, "params": params})
		r, _ := http.NewRequestWithContext(ctx, "POST", ts.URL+"/mcp", strings.NewReader(string(b)))
		r.Host = "office.example.org"
		r.Header.Set("Authorization", "Bearer access")
		r.Header.Set("Mcp-Method", method)
		if method == "tools/call" {
			r.Header.Set("Mcp-Name", name)
		}
		r.Header.Set("MCP-Protocol-Version", modern)
		return ts.Client().Do(r)
	}
	called := make(chan string, 1)
	go func() {
		res, err := send("tools/call", "read_crm__find")
		if err != nil {
			called <- err.Error()
			return
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		called <- string(b)
	}()
	time.Sleep(200 * time.Millisecond) // the call runs first
	res, err := send("subscriptions/listen", "")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	ended := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, res.Body); close(ended) }()
	select {
	case <-ended:
		t.Fatal("the stream ended")
	case got := <-called:
		t.Fatal("the call ended early: ", got)
	case <-time.After(600 * time.Millisecond):
	}
	close(release)
	if got := <-called; !strings.Contains(got, `done\":true`) {
		t.Fatal(got)
	}
	select {
	case <-ended:
		t.Fatal("the stream ended with the call")
	case <-time.After(200 * time.Millisecond):
	}
}
