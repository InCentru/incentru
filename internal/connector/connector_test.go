// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestEchoReturnsItsMessageAfterThePrefix(t *testing.T) {
	out, err := Echo{}.Invoke(context.Background(), Call{
		Action: "echo", Input: map[string]any{"message": "hi"}, Connection: map[string]any{"prefix": "> "}})
	if err != nil || out["message"] != "> hi" {
		t.Fatalf("got %v, %v", out, err)
	}
}

func TestHTTPRequestStaysOnTheBaseURLAndAuthenticates(t *testing.T) {
	var got struct {
		path, auth, idem, body string
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got.path, got.auth, got.idem, got.body = r.URL.RequestURI(), r.Header.Get("Authorization"),
			r.Header.Get("Idempotency-Key"), string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"created": true}`))
	}))
	defer srv.Close()

	out, err := NewHTTP().Invoke(context.Background(), Call{
		Action:         "request",
		Input:          map[string]any{"method": "post", "path": "/users", "query": map[string]any{"dry": "1"}, "json": map[string]any{"name": "ana"}},
		Connection:     map[string]any{"base_url": srv.URL + "/api", "auth_type": "bearer", "token": "t0k"},
		IdempotencyKey: "step-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.path != "/api/users?dry=1" || got.auth != "Bearer t0k" || got.idem != "step-1" || got.body != `{"name":"ana"}` {
		t.Fatalf("the request was %+v", got)
	}
	if out["status"] != 200 || out["ok"] != true {
		t.Fatalf("output %v", out)
	}
	if j, _ := json.Marshal(out["json"]); string(j) != `{"created":true}` {
		t.Fatalf("json %s", j)
	}

	_, err = NewHTTP().Invoke(context.Background(), Call{
		Action: "request", Input: map[string]any{"path": "https://elsewhere.example/"},
		Connection: map[string]any{"base_url": srv.URL},
	})
	var ce *Error
	if !errors.As(err, &ce) || ce.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
		t.Fatalf("an absolute path was not refused: %v", err)
	}
}

func TestTheGuardedDialerRefusesMetadataAddresses(t *testing.T) {
	_, err := NewHTTP().Invoke(context.Background(), Call{
		Action: "request", Connection: map[string]any{"base_url": "http://169.254.169.254"},
	})
	var ce *Error
	if !errors.As(err, &ce) || ce.Code != agentv2.ErrorCode_ERROR_CODE_UNREACHABLE {
		t.Fatalf("got %v", err)
	}
}

func TestAPublicOnlyAgentRefusesPrivateAndLoopbackAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	SetPublicEgressOnly(true)
	defer SetPublicEgressOnly(false)
	for _, base := range []string{srv.URL, "http://10.0.0.1", "http://100.64.0.1"} {
		_, err := NewHTTP().Invoke(context.Background(), Call{
			Action: "request", Connection: map[string]any{"base_url": base},
		})
		var ce *Error
		if !errors.As(err, &ce) || ce.Code != agentv2.ErrorCode_ERROR_CODE_UNREACHABLE {
			t.Fatalf("%s: got %v", base, err)
		}
	}
}

// A first poll reports only where to start; later ones report what is newer, oldest first.
func TestHTTPRequestFailsOnAnErrorAnswerOnlyWhenAsked(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte("{\"error\":  \"the user\nexists\"}"))
	}))
	defer srv.Close()
	conn := map[string]any{"base_url": srv.URL}
	call := func(input map[string]any) (map[string]any, error) {
		return NewHTTP().Invoke(context.Background(), Call{Action: "request", Connection: conn, Input: input})
	}

	// Left out, an error answer is the step's output, as it was before the input existed.
	status = http.StatusConflict
	if out, err := call(map[string]any{"method": "POST", "path": "/users"}); err != nil || out["ok"] != false || out["status"] != 409 {
		t.Fatalf("without fail_on_error: %v, %v", out, err)
	}
	if out, err := call(map[string]any{"fail_on_error": false}); err != nil || out["ok"] != false {
		t.Fatalf("fail_on_error false: %v, %v", out, err)
	}

	for _, tc := range []struct {
		status int
		code   agentv2.ErrorCode
	}{
		{http.StatusConflict, agentv2.ErrorCode_ERROR_CODE_PERMANENT},
		{http.StatusNotFound, agentv2.ErrorCode_ERROR_CODE_PERMANENT},
		{http.StatusFound, agentv2.ErrorCode_ERROR_CODE_PERMANENT},
		{http.StatusForbidden, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED},
		{http.StatusInternalServerError, agentv2.ErrorCode_ERROR_CODE_TRANSIENT},
		{http.StatusServiceUnavailable, agentv2.ErrorCode_ERROR_CODE_TRANSIENT},
		{http.StatusTooManyRequests, agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED},
	} {
		status = tc.status
		out, err := call(map[string]any{"method": "POST", "path": "/users", "fail_on_error": true})
		var e *Error
		if !errors.As(err, &e) || e.Code != tc.code {
			t.Fatalf("HTTP %d: got %v, %v", tc.status, out, err)
		}
		if tc.status != http.StatusTooManyRequests {
			want := fmt.Sprintf("POST %s/users answered HTTP %d: {\"error\": \"the user exists\"}", srv.URL, tc.status)
			if e.Text() != want || strings.Contains(e.Message, "the user exists") {
				t.Fatalf("HTTP %d: message %q, detail %q, want %q", tc.status, e.Message, e.Detail, want)
			}
		}
	}

	status = http.StatusCreated
	if out, err := call(map[string]any{"fail_on_error": true}); err != nil || out["ok"] != true {
		t.Fatalf("a 2xx with fail_on_error: %v, %v", out, err)
	}
}

func TestAnErrorAnswerIsQuotedShort(t *testing.T) {
	target, _ := url.Parse("https://api.example/v1/x")
	e := statusError("GET", target, 500, []byte(strings.Repeat("é", 1000)))
	if !strings.HasSuffix(e.Text(), "…") || len([]rune(e.Text())) > 400 || len(e.Detail) < 1000 {
		t.Fatalf("text %q", e.Text())
	}
	if e := statusError("GET", target, 404, nil); e.Message != "GET https://api.example/v1/x answered HTTP 404" {
		t.Fatalf("message %q", e.Message)
	}
}

func TestHTTPTestPassesOnAnyAnswerButRefusedCredentialsAndServerErrors(t *testing.T) {
	status := http.StatusOK
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.WriteHeader(status)
	}))
	defer srv.Close()
	conn := map[string]any{"base_url": srv.URL, "auth_type": "bearer", "token": "t0k"}

	for _, tc := range []struct {
		status int
		code   agentv2.ErrorCode
	}{
		{http.StatusOK, 0}, {http.StatusNotFound, 0}, {http.StatusFound, 0},
		{http.StatusUnauthorized, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED},
		{http.StatusForbidden, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED},
		{http.StatusBadGateway, agentv2.ErrorCode_ERROR_CODE_UNREACHABLE},
	} {
		status = tc.status
		out, err := NewHTTP().Test(context.Background(), conn)
		if tc.code == 0 {
			if err != nil || out["ok"] != true || out["status"] != tc.status {
				t.Fatalf("HTTP %d: got %v, %v", tc.status, out, err)
			}
			continue
		}
		var e *Error
		if !errors.As(err, &e) || e.Code != tc.code {
			t.Fatalf("HTTP %d: got %v, %v", tc.status, out, err)
		}
	}
	if auth != "Bearer t0k" {
		t.Fatalf("the test request was not signed: %q", auth)
	}
}

func TestHTTPTestReportsWhatItReachedAndHowItSignedIn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	host := strings.Split(strings.TrimPrefix(srv.URL, "http://"), ":")[0]
	byKey := func(conn map[string]any) map[string]map[string]any {
		out, err := NewHTTP().Test(context.Background(), conn)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]map[string]any{}
		for _, c := range out["checks"].([]any) {
			m := c.(map[string]any)
			got[m["key"].(string)] = m
		}
		return got
	}
	got := byKey(map[string]any{"base_url": srv.URL, "auth_type": "basic", "username": "ann", "password": "pw"})
	if got["reach"]["title"] != "Reached "+host || got["reach"]["detail"] != "without encryption" ||
		got["sign_in"]["title"] != "Signed in" || got["sign_in"]["detail"] != "with a user name and password as ann" {
		t.Fatalf("checks: %v", got)
	}
	for _, c := range got {
		if strings.Contains(fmt.Sprint(c), "pw") && c["key"] != "sign_in" {
			t.Fatalf("a check leaks: %v", c)
		}
	}
	for _, none := range []string{"", "none"} {
		got = byKey(map[string]any{"base_url": srv.URL, "auth_type": none})
		if _, ok := got["sign_in"]; ok || got["reach"] == nil {
			t.Fatalf("auth %q: %v", none, got)
		}
	}
	if d := httpChecks(&url.URL{Scheme: "https", Host: "api.example.org"}, map[string]any{"auth_type": "api_key"}); d[0].(map[string]any)["detail"] != "over an encrypted connection" ||
		d[1].(map[string]any)["detail"] != "with an API key" {
		t.Fatalf("checks: %v", d)
	}
}

func TestHTTPPollReportsTheItemsAfterTheCursor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/api/tickets?state=open" {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"items":[{"id":"t3","at":"2026-11-03"},{"id":"t1","at":"2026-11-01"},{"id":"t2","at":"2026-11-02"},{"x":1}]}}`))
	}))
	defer srv.Close()
	conn := map[string]any{"base_url": srv.URL + "/api"}
	config := map[string]any{"url": "/tickets", "query": map[string]any{"state": "open"}, "list_path": "data.items", "cursor_field": "at"}
	asJSON := func(v any) string { raw, _ := json.Marshal(v); return string(raw) }

	out, err := NewHTTP().Poll(context.Background(), conn, PollQuery{Trigger: "poll", Config: config})
	if err != nil || asJSON(out) != `{"cursor":"2026-11-03","events":[],"fields":["at","id"],"found":4,"has_more":false,"list_found":true,"matched":3}` {
		t.Fatalf("first poll: %v %v", asJSON(out), err)
	}
	out, err = NewHTTP().Poll(context.Background(), conn, PollQuery{Trigger: "poll", Config: config, Cursor: "2026-11-01", MaxEvents: 1})
	if err != nil || asJSON(out) != `{"cursor":"2026-11-02","events":[{"at":"2026-11-02","id":"t2"}],"has_more":true}` {
		t.Fatalf("a later poll: %v %v", asJSON(out), err)
	}
	// A list path that leads nowhere says so, rather than looking like an empty list.
	config["list_path"] = "data.nothing"
	out, err = NewHTTP().Poll(context.Background(), conn, PollQuery{Trigger: "poll", Config: config})
	if err != nil || out["list_found"] != false || out["found"] != 0 {
		t.Fatalf("a wrong list path: %v %v", asJSON(out), err)
	}
}
