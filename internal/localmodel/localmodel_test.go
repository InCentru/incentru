// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package localmodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/InCentru/incentru/internal/masking"
)

// server answers like an OpenAI-compatible server with content, counting requests. When
// noFormat is set it refuses response_format with a 400, as some servers do.
func server(t *testing.T, content string, noFormat bool) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, "wrong request", http.StatusNotFound)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, ok := body["response_format"]; ok && noFormat {
			http.Error(w, "response_format is not supported", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}},
		})
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func client(t *testing.T, url string) *Client {
	t.Helper()
	c, err := New(Config{URL: url + "/v1", Model: "small", Key: "k", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSummarize(t *testing.T) {
	srv, n := server(t, `{"intent":"Get a 2FA code","facts":["No alternative email"],"concerns":"2FA","personal":[]}`, false)
	c := client(t, srv.URL)
	d, err := c.Summarize("I can't get my 2FA code")
	if err != nil {
		t.Fatal(err)
	}
	want := masking.Draft{Intent: "Get a 2FA code", Facts: []string{"No alternative email"}, Concerns: []string{"2FA"}}
	if d.Intent != want.Intent || len(d.Facts) != 1 || len(d.Concerns) != 1 || d.Concerns[0] != "2FA" {
		t.Errorf("draft = %#v, want %#v", d, want)
	}
	if _, err := c.Summarize("I can't get my 2FA code"); err != nil || n.Load() != 1 {
		t.Errorf("the same text was asked again (%d requests, %v)", n.Load(), err)
	}
}

func TestSummarizeFencedAnswerAndNoJSONMode(t *testing.T) {
	srv, n := server(t, "Here it is:\n```json\n{\"intent\": \"Reset a password\", \"facts\": []}\n```", true)
	d, err := client(t, srv.URL).Summarize("reset please")
	if err != nil || d.Intent != "Reset a password" {
		t.Fatalf("draft = %#v, %v", d, err)
	}
	if n.Load() != 2 {
		t.Errorf("%d requests, want 2: one refused, one without response_format", n.Load())
	}
}

func TestSummarizeWithoutUnsupportedOptions(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		template, _ := body["chat_template_kwargs"].(map[string]any)
		if body["response_format"] == nil || (n == 1 && template["enable_thinking"] != false) ||
			(n <= 2 && body["reasoning_effort"] != "none") {
			t.Errorf("request %d missing options: %v", n, body)
		}
		for _, field := range []string{"chat_template_kwargs", "reasoning_effort"} {
			if _, ok := body[field]; ok {
				http.Error(w, strings.Repeat(" ", 210)+"unknown field "+field, http.StatusBadRequest)
				return
			}
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"intent\":\"Reset a password\"}"}}]}`)
	}))
	defer srv.Close()
	d, err := client(t, srv.URL).Summarize("reset please")
	if err != nil || d.Intent != "Reset a password" || calls.Load() != 3 {
		t.Fatalf("draft = %#v, %v after %d requests", d, err, calls.Load())
	}
}

func TestSummarizeKeepsJSONModeWhenNoOptionIsNamed(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusUnprocessableEntity} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["chat_template_kwargs"] != nil || body["reasoning_effort"] != nil {
				http.Error(w, "extra inputs are not permitted", code)
				return
			}
			if body["response_format"] == nil {
				t.Error("JSON mode was dropped with the thinking options")
			}
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"intent\":\"Reset a password\"}"}}]}`)
		}))
		d, err := client(t, srv.URL).Summarize("reset please")
		srv.Close()
		if err != nil || d.Intent != "Reset a password" || calls.Load() != 2 {
			t.Errorf("%d: draft = %#v, %v after %d requests", code, d, err, calls.Load())
		}
	}
}

func TestSummarizeStopsAskingAServerThatRefusesEverything(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "no such model", http.StatusBadRequest)
	}))
	defer srv.Close()
	_, err := client(t, srv.URL).Summarize("reset please")
	if err == nil || !strings.Contains(err.Error(), "no such model") || calls.Load() != 3 {
		t.Fatalf("%v after %d requests", err, calls.Load())
	}
}

func TestJSONObjectSkipsThinking(t *testing.T) {
	for _, tt := range []struct{ name, content, want string }{
		{"no thinking", `{"a":1}`, `{"a":1}`},
		{"thinking", `<think>{"b":2}</think>{"a":1}`, `{"a":1}`},
		{"unfinished thinking", `<think>{"b":2}`, ""},
		{"only the end of the thinking", "Maybe {\"b\":2}\n</think>\n\n{\"a\":1}", `{"a":1}`},
		{"thinking without an opening tag or an answer", `Maybe {"b":2}</think>`, ""},
		{"the tag inside the answer", `{"a":"</think> {"}`, `{"a":"</think> {"}`},
		{"the tag inside the answer, after thinking", `<think>hm</think>{"a":"</think>"}`, `{"a":"</think>"}`},
	} {
		if got := string(JSONObject(tt.content)); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestSummarizeRetriesOnlyTruncatedAnswers(t *testing.T) {
	const answer = `{"intent":"Reset a password"}`
	for _, tt := range []struct {
		name, content, finish string
		wantCalls             int32
		wantError             bool
	}{
		{"empty", "", "length", 2, false},
		{"partial JSON", `{"intent":"Reset`, "length", 2, false},
		{"complete JSON", "```json\n" + answer + "\n```", "length", 1, false},
		{"reasoning only", "", "stop", 1, true},
		{"unfinished thinking", `<think>{"intent":"draft"}`, "length", 2, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					MaxTokens int `json:"max_tokens"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				content := tt.content
				if calls.Add(1) == 1 {
					if body.MaxTokens != 400 {
						t.Errorf("first limit = %d, want 400", body.MaxTokens)
					}
				} else {
					if body.MaxTokens < 4000 {
						t.Errorf("retry limit = %d, want at least 4000", body.MaxTokens)
					}
					if !tt.wantError {
						content = answer
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
					"finish_reason": tt.finish,
					"message":       map[string]string{"content": content, "reasoning_content": `{"intent":"draft"}`},
				}}})
			}))
			defer srv.Close()
			d, err := client(t, srv.URL).Summarize("reset please")
			if (err != nil) != tt.wantError || err == nil && d.Intent != "Reset a password" || calls.Load() != tt.wantCalls {
				t.Fatalf("draft = %#v, %v after %d requests, want %d", d, err, calls.Load(), tt.wantCalls)
			}
		})
	}
}

func TestNoLocalAddressIsRefused(t *testing.T) {
	if _, err := New(Config{URL: "http://8.8.8.8/v1", Model: "m"}); err == nil {
		t.Error("a public address was accepted")
	}
	if err := allowDial("tcp", "8.8.8.8:80", nil); err == nil {
		t.Error("a connection to a public address was allowed")
	}
	if err := allowDial("tcp", "[2001:4860:4860::8888]:443", nil); err == nil {
		t.Error("a connection to a public IPv6 address was allowed")
	}
	for _, ok := range []string{"127.0.0.1:11434", "10.1.2.3:80", "192.168.0.10:8080", "100.100.1.1:80", "[::1]:80", "[fd00::1]:80"} {
		if err := allowDial("tcp", ok, nil); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
}

type counting struct{ n int }

func (c *counting) Summarize(string) (masking.Draft, error) {
	c.n++
	return masking.Draft{Intent: "x"}, nil
}

func TestLimit(t *testing.T) {
	inner := &counting{}
	l := Limit(inner, 2, time.Minute)
	for range 2 {
		if _, err := l.Summarize("a"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.Summarize("b"); !errors.Is(err, ErrLimit) || inner.n != 2 {
		t.Errorf("third summary: %v after %d, want ErrLimit after 2", err, inner.n)
	}
	if Limit(nil, 1, time.Second) != nil {
		t.Error("a limit on no model is not nil")
	}
}

type stuck struct{ release chan struct{} }

func (s stuck) Summarize(string) (masking.Draft, error) {
	<-s.release
	return masking.Draft{Intent: "late"}, nil
}

func TestLimitBoundsTheTimeOfOneSummary(t *testing.T) {
	inner := stuck{release: make(chan struct{})}
	defer close(inner.release)
	l := Limit(inner, 5, 50*time.Millisecond)
	started := time.Now()
	if _, err := l.Summarize("a"); !errors.Is(err, ErrLimit) {
		t.Fatalf("a summary past the time: %v, want ErrLimit", err)
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("the answer waited %s", took)
	}
}

func TestParse(t *testing.T) {
	if _, err := Parse("no JSON here"); err == nil {
		t.Error("an answer with no JSON was read")
	}
	if _, err := Parse(`{"concerns":["x"]}`); err == nil {
		t.Error("an answer with no intent and no facts was read")
	}
}

type slowReply struct{ attempts int }

func (s *slowReply) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	s.attempts++
	if s.attempts == 1 {
		time.Sleep(15 * time.Second)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
			`{"choices":[{"finish_reason":"length","message":{"content":""}}]}`))}, nil
	}
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestFieldClassificationSharesTimeoutAcrossAttempts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := client(t, "http://127.0.0.1")
		c.cfg.Timeout = 25 * time.Second
		reply := &slowReply{}
		c.http.Transport = reply
		start := time.Now()
		_, err := c.ClassifyFields(t.Context(), map[string]string{"badge_code": ""})
		if !errors.Is(err, context.DeadlineExceeded) || reply.attempts != 2 || time.Since(start) != c.cfg.Timeout {
			t.Fatalf("after %v and %d attempts: %v", time.Since(start), reply.attempts, err)
		}
	})
}

func TestClassifyFieldsRejectsOversizedQuestions(t *testing.T) {
	srv, requests := server(t, "{}", false)
	fields := map[string]string{}
	for i := range MaxFieldsAsked + 1 {
		fields[fmt.Sprintf("field_%d", i)] = ""
	}
	if _, err := client(t, srv.URL).ClassifyFields(t.Context(), fields); err == nil {
		t.Fatal("accepted an oversized question")
	}
	if requests.Load() != 0 {
		t.Fatal("sent a partial question")
	}
}

func TestClassifyFieldsSendsNamesOnly(t *testing.T) {
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		sent = string(raw)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"content": " \n<think>Maybe {\"badge_code\":\"personal\"}</think>\n" +
				"```json\n{\"badge_code\":\"identifier\",\"state\":\"credential\",\"other\":\"personal\",\"site\":\"maybe\"}\n```"}}}})
	}))
	defer srv.Close()
	got, err := client(t, srv.URL).ClassifyFields(context.Background(),
		map[string]string{"badge_code": "Printed on the access card", "state": "", "site": ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["badge_code"] != "identifier" || got["state"] != "credential" {
		t.Fatalf("%v", got)
	}
	if !strings.Contains(sent, "badge_code: Printed on the access card") || strings.Contains(sent, "example.org") {
		t.Fatalf("sent %s", sent)
	}
}
