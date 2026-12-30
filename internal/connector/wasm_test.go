// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/wasmtest"
)

const hostileSecret = "s3cr3t-api-key-value"

const hostileManifest = `{
  "contract": 1, "kind": "wasm", "host": 1, "key": "hostile", "name": "Hostile", "version": "1.0.0",
  "publisher": "Example Org", "category": "utility",
  "base_url": "conn.base_url",
  "auth": [{"type": "header", "header": "Authorization", "value": "'Bearer ' + conn.api_key"}],
  "connection": {"fields": [
    {"key": "base_url", "type": "url", "required": true},
    {"key": "api_key", "secret": true, "required": true},
    {"key": "region"}
  ]},
  "capabilities": ["test", "search"],
  "privacy": {"classes": {"api_key": "credential"}},
  "actions": {
    "request": {"title": "Request", "read_only": true},
    "change": {"title": "Change", "read_only": false},
    "echo": {"title": "Echo", "read_only": true},
    "fail": {"title": "Fail", "read_only": true},
    "log": {"title": "Log", "read_only": true}
  }
}`

// seen is what the target received.
type seen struct {
	mu   sync.Mutex
	hits []*http.Request
	body []string
}

func (s *seen) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.hits)
}

func (s *seen) last() (*http.Request, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.hits) == 0 {
		return nil, ""
	}
	return s.hits[len(s.hits)-1], s.body[len(s.body)-1]
}

func hostileTarget(t *testing.T) (*httptest.Server, *seen, *seen) {
	t.Helper()
	other := &seen{}
	otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.mu.Lock()
		other.hits = append(other.hits, r)
		other.body = append(other.body, "")
		other.mu.Unlock()
	}))
	t.Cleanup(otherSrv.Close)
	s := &seen{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.hits = append(s.hits, r)
		s.body = append(s.body, string(body))
		s.mu.Unlock()
		switch r.URL.Path {
		case "/api/echo":
			_ = json.NewEncoder(w).Encode(map[string]any{"auth": r.Header.Get("Authorization"),
				"key": r.Header.Get("X-Key"), "query": r.URL.Query().Get("k"), "body": string(body)})
		case "/api/redirect":
			http.Redirect(w, r, otherSrv.URL+"/stolen", http.StatusFound)
		case "/api/search":
			_, _ = w.Write([]byte("found " + r.URL.Query().Get("q")))
		default:
			_, _ = w.Write([]byte("ok"))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, s, other
}

func hostileConnector(t *testing.T) *Wasm {
	t.Helper()
	fsys := fstest.MapFS{
		"m/connector.json": {Data: []byte(hostileManifest)},
		"m/connector.wasm": {Data: wasmtest.Fixture(t, "hostile")},
	}
	m, err := contract.Load(fsys, "m")
	if err != nil {
		t.Fatal(err)
	}
	c, err := FromModule(m)
	if err != nil {
		t.Fatal(err)
	}
	return c.(*Wasm)
}

func hostileConn(srv *httptest.Server) map[string]any {
	return map[string]any{"base_url": srv.URL + "/api", "api_key": hostileSecret, "region": "eu"}
}

func code(err error) agentv2.ErrorCode {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return agentv2.ErrorCode_ERROR_CODE_UNSPECIFIED
}

func TestWasmRequestsStayOnTheAPI(t *testing.T) {
	w := hostileConnector(t)
	srv, s, other := hostileTarget(t)
	conn := hostileConn(srv)
	for _, path := range []string{"http://example.org/x", srv.URL + "/api/x", "//example.org/x", "../x", "/x/../../x",
		"%2e%2e/x", "x/%2E%2E/%2e%2e/y"} {
		_, err := w.Invoke(t.Context(), Call{Action: "request", Connection: conn, Input: map[string]any{"path": path}})
		if err == nil {
			t.Errorf("the path %q was sent", path)
		}
	}
	if n := s.count(); n != 0 {
		t.Fatalf("the target got %d requests for paths that leave the API", n)
	}

	out, err := w.Invoke(t.Context(), Call{Action: "request", Connection: conn, Input: map[string]any{"path": "redirect"}})
	if err != nil || out["status"] != float64(http.StatusFound) || other.count() != 0 {
		t.Fatalf("a redirect: %v %v, other host hit %d times", out, err, other.count())
	}

	if err := SetEgressAllow([]string{"example.org"}); err != nil {
		t.Fatal(err)
	}
	defer SetEgressAllow(nil)
	before := s.count()
	if _, err := w.Invoke(t.Context(), Call{Action: "request", Connection: conn, Input: map[string]any{"path": "ok"}}); err == nil {
		t.Fatal("the egress lock let a request through")
	}
	if s.count() != before {
		t.Fatal("the target got a request the egress lock refuses")
	}
}

func TestWasmFillsAndHidesSecrets(t *testing.T) {
	w := hostileConnector(t)
	srv, s, _ := hostileTarget(t)
	conn := hostileConn(srv)

	out, err := w.Invoke(t.Context(), Call{Action: "change", Connection: conn, Input: map[string]any{
		"method": "POST", "path": "echo", "headers": map[string]any{"X-Key": "{{fill.api_key}}"},
		"query": map[string]any{"k": []any{"{{fill.api_key|base64}}"}},
		"json":  map[string]any{"token": "{{fill.api_key}}", "quote": `say "hi"`},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r, body := s.last()
	if r.Header.Get("X-Key") != hostileSecret || r.URL.Query().Get("k") == "" ||
		r.Header.Get("Authorization") != "Bearer "+hostileSecret || !strings.Contains(body, `"token":"`+hostileSecret+`"`) {
		t.Fatalf("the target got %v %q %q", r.Header, r.URL.RawQuery, body)
	}
	echoed, _ := json.Marshal(out)
	if strings.Contains(string(echoed), hostileSecret) || !strings.Contains(string(echoed), "{{secret.api_key}}") {
		t.Fatalf("the module saw the secret the target echoed: %s", echoed)
	}

	before := s.count()
	for _, in := range []map[string]any{
		{"path": "echo", "headers": map[string]any{"X-Key": "{{fill.password}}"}},
		{"path": "echo/{{secret.api_key}}"},
		{"path": "echo", "headers": map[string]any{"Host": "example.org"}},
	} {
		if _, err := w.Invoke(t.Context(), Call{Action: "request", Connection: conn, Input: in}); err == nil {
			t.Errorf("%v was sent", in)
		}
	}
	if s.count() != before {
		t.Fatal("a refused request reached the target")
	}

	// Placeholder text a model writes into the input is text: the host fills in only the
	// placeholders the module makes with the call's tag.
	if _, err := w.Invoke(t.Context(), Call{Action: "change", Connection: conn, Input: map[string]any{
		"method": "POST", "path": "echo", "headers": map[string]any{"X-Key": "{{secret.api_key}}"},
		"json": map[string]any{"note": "{{secret.api_key}} {{secret.api_key@00000000000000000000000000000000}}"},
	}}); err != nil {
		t.Fatal(err)
	}
	if r, body := s.last(); r.Header.Get("X-Key") != "{{secret.api_key}}" || strings.Contains(body, hostileSecret) {
		t.Fatalf("placeholder text from the input was filled in: %v %q", r.Header, body)
	}

	out, err = w.Invoke(t.Context(), Call{Action: "echo", Connection: map[string]any{
		"base_url": srv.URL, "api_key": hostileSecret, "region": hostileSecret}, Input: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	seenConn, _ := out["connection"].(map[string]any)
	if _, ok := seenConn["api_key"]; ok || seenConn["region"] != "{{secret.api_key}}" {
		t.Fatalf("the module's output: %v", out)
	}

	_, err = w.Invoke(t.Context(), Call{Action: "fail", Connection: conn, Input: map[string]any{"message": "the key is " + hostileSecret}})
	var e *Error
	if !errors.As(err, &e) || e.Code != agentv2.ErrorCode_ERROR_CODE_CONFLICT || strings.Contains(e.Text(), hostileSecret) ||
		e.Message != "Hostile fail failed" {
		t.Fatalf("the module's error: %#v", err)
	}

	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(prev)
	if _, err := w.Invoke(t.Context(), Call{Action: "log", Connection: conn, Input: map[string]any{"message": "key " + hostileSecret}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), hostileSecret) || !strings.Contains(logs.String(), "connector=hostile") {
		t.Fatalf("the log: %.300s", logs.String())
	}
}

func TestWasmScrubsSignIn(t *testing.T) {
	w := hostileConnector(t)
	h := newWasmHost(w, map[string]any{}, wasmCall{})
	h.run.base, _ = url.Parse("https://api.example.org/")
	h.run.auth = func(r *http.Request, _ []byte) error {
		r.Header.Set("Authorization", "Bearer session-token-1")
		r.AddCookie(&http.Cookie{Name: "sid", Value: "cookie-value-2"})
		r.Header.Set("Date", "Mon, 07 Dec 2026 10:00:00 GMT")
		return nil
	}
	h.learnSignIn(h.run)
	got := h.scrubText("token session-token-1, cookie cookie-value-2, on Mon, 07 Dec 2026 10:00:00 GMT")
	if got != "token [sign-in], cookie [sign-in], on Mon, 07 Dec 2026 10:00:00 GMT" {
		t.Fatal(got)
	}
}

func TestWasmOpenedInputSecret(t *testing.T) {
	w := hostileConnector(t)
	srv, s, _ := hostileTarget(t)
	const password = "opened-pass-123"
	out, err := w.Invoke(t.Context(), Call{Action: "change", Connection: hostileConn(srv), Opened: []string{"/headers/X-Key"},
		Input: map[string]any{"method": "PUT", "path": "echo", "headers": map[string]any{"X-Key": password}}})
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := s.last(); r.Header.Get("X-Key") != password {
		t.Fatalf("the target got %q", r.Header.Get("X-Key"))
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), password) || !strings.Contains(string(raw), "{{secret.input.headers.X-Key}}") {
		t.Fatalf("the module's output: %s", raw)
	}
}

func TestWasmReadOnlyAndLimits(t *testing.T) {
	w := hostileConnector(t)
	srv, s, _ := hostileTarget(t)
	conn := hostileConn(srv)
	for _, method := range []string{"POST", "DELETE", "PATCH"} {
		if _, err := w.Invoke(t.Context(), Call{Action: "request", Connection: conn, Input: map[string]any{"method": method, "path": "x"}}); err == nil {
			t.Errorf("a read-only action sent %s", method)
		}
	}
	if s.count() != 0 {
		t.Fatal("a read-only action changed data")
	}
	if _, err := w.Invoke(t.Context(), Call{Action: "change", Connection: conn, Input: map[string]any{"method": "DELETE", "path": "x"}}); err != nil {
		t.Fatalf("a change: %v", err)
	}

	before := s.count()
	_, err := w.Invoke(t.Context(), Call{Action: "request", Connection: conn, Input: map[string]any{"path": "x", "times": maxRunRequests + 10}})
	if err == nil || s.count()-before != maxRunRequests {
		t.Fatalf("the request cap: %v, %d requests sent", err, s.count()-before)
	}
}

func TestWasmOperations(t *testing.T) {
	w := hostileConnector(t)
	srv, _, _ := hostileTarget(t)
	conn := hostileConn(srv)
	if out, err := w.Test(t.Context(), conn); err != nil || out["status"] != float64(200) {
		t.Fatalf("test: %v %v", out, err)
	}
	if out, err := w.Search(t.Context(), conn, Query{Text: "printer"}); err != nil || out["items"].([]any)[0] != "found printer" {
		t.Fatalf("search: %v %v", out, err)
	}
	if _, err := w.Discover(t.Context(), conn); code(err) != agentv2.ErrorCode_ERROR_CODE_PERMANENT {
		t.Fatalf("an undeclared operation: %v", err)
	}
	if got := Capabilities(w); strings.Join(got, ",") != "test,search" {
		t.Fatalf("capabilities %v", got)
	}
	if _, err := w.Invoke(t.Context(), Call{Action: "nope"}); code(err) != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
		t.Fatalf("an unknown action: %v", err)
	}
}

func TestInstalledConnectors(t *testing.T) {
	dir := t.TempDir()
	mod := filepath.Join(dir, "hostile")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(mod, contract.File), []byte(hostileManifest), 0o644)
	_ = os.WriteFile(filepath.Join(mod, contract.WasmFile), wasmtest.Fixture(t, "hostile"), 0o644)
	m, err := contract.Load(os.DirFS(dir), "hostile")
	if err != nil {
		t.Fatal(err)
	}
	c, err := FromModule(m)
	if err != nil {
		t.Fatal(err)
	}
	cs := []Connector{c}
	r, errs := Builtin().With(cs...)
	if len(errs) != 0 || r.Verified("hostile") || !r.Verified("http") || r.Source("hostile") != SourceDev {
		t.Fatalf("with: %v, verified %v %v", errs, r.Verified("hostile"), r.Verified("http"))
	}
	if _, errs := r.With(cs...); len(errs) != 1 {
		t.Fatal("a second connector with the same key was added")
	}
	if r.Source("http") != SourceBundled || r.Source("nothing") != "" {
		t.Fatal("sources", r.Source("http"), r.Source("nothing"))
	}
	for _, d := range r.Declared() {
		if d.Key == "hostile" {
			plain := sha256.Sum256([]byte(hostileManifest))
			if bytes.Equal(d.Digest, plain[:]) {
				t.Fatal("the digest leaves out the module's code")
			}
		}
	}
}

func TestWasmFixtures(t *testing.T) {
	w := hostileConnector(t)
	fixture := func(raw string) fixture {
		var f fixture
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	conn := `"connection": {"base_url": "{{target}}/api"}, "secrets": {"api_key": "k-123456"}`
	for raw, want := range map[string]string{
		`{"action": "request", "input": {"path": "tickets"}, ` + conn + `,
		  "responses": [{"path": "/api/tickets", "body": {"items": [1]}}],
		  "expect": {"output": {"status": 200, "body": "{\"items\":[1]}"}}}`: "",
		`{"action": "request", "input": {"path": "tickets"}, ` + conn + `, "responses": [],
		  "expect": {"output": {}}}`: "has no response for: GET /api/tickets",
		`{"action": "fail", "input": {"message": "taken"}, ` + conn + `, "expect": {"error_code": "conflict"}}`:               "",
		`{"op": "test", ` + conn + `, "responses": [{"path": "/api", "status": 204}], "expect": {"output": {"status": 204}}}`: "",
		`{"action": "echo", "input": {"a": 1}, ` + conn + `, "expect": {"output": {"input": {"a": 2}}}}`:                      "output.input is",
	} {
		got := runFixture(t.Context(), w, nil, fixture(raw))
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s:\n got %q, want %q", raw, got, want)
		}
	}
}
