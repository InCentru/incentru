// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestForEachKeepsTheOrderAndTheConcurrencyCap(t *testing.T) {
	var now, peak atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := now.Add(1)
		defer now.Add(-1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(time.Duration(rand.IntN(5)) * time.Millisecond)
		if r.URL.Path == "/api/users" {
			writeJSON(w, numbers(0, 30))
			return
		}
		id := strings.Split(r.URL.Path, "/")[3]
		writeJSON(w, []any{map[string]any{"name": "g" + id}})
	}))
	defer srv.Close()
	d := lang2(t, srv, ``, `{"name":"users","method":"GET","path":"'/users'"},
		{"name":"groups","for_each":"r.users.body","when":"int(item.id) % 2 == 0","concurrency":3,"max_items":20,"method":"GET","path":"'/users/' + seg(item.id) + '/groups'"}`,
		"{'rows': r.groups.map(g, {'id': g.item.id, 'group': g.body[0].name})}")
	out := mustGo(t, d, srv, nil)
	rows := out["rows"].([]any)
	if len(rows) != 10 || peak.Load() > 3 {
		t.Fatalf("rows %d, peak %d", len(rows), peak.Load())
	}
	for i, row := range rows {
		if m := row.(map[string]any); m["id"] != float64(2*i) || m["group"] != "g"+scalarText(float64(2*i)) {
			t.Fatalf("row %d: %v", i, m)
		}
	}
}

func TestForEachStopsAtTheFirstFailureUnlessOptional(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.HasSuffix(r.URL.Path, "/3") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		time.Sleep(2 * time.Millisecond)
		writeJSON(w, map[string]any{"ok": true})
	}))
	defer srv.Close()
	req := `{"name":"each","for_each":"input.ids","concurrency":1,"method":"GET","path":"'/x/' + string(item)"%s}`
	ids := map[string]any{"ids": []any{1.0, 2.0, 3.0, 4.0, 5.0, 6.0}}
	_, err := goAction(lang2(t, srv, ``, strings.Replace(req, "%s", "", 1), "{'n': size(r.each)}"), srv, ids)
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_NOT_FOUND || calls.Load() > 4 {
		t.Fatalf("err %v after %d calls", err, calls.Load())
	}
	out := mustGo(t, lang2(t, srv, ``, strings.Replace(req, "%s", `,"optional":true`, 1), "{'n': size(r.each), 'idx': r.each.map(e, e.item)}"), srv, ids)
	if out["n"] != 5.0 {
		t.Fatalf("optional: %v", out)
	}
}

func TestForEachWithPaginate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := atoi(r.URL.Query().Get("p"), 1)
		if p > 2 {
			writeJSON(w, []any{})
			return
		}
		writeJSON(w, []any{r.URL.Path + "#" + r.URL.Query().Get("p")})
	}))
	defer srv.Close()
	d := lang2(t, srv, ``, `{"name":"each","for_each":"['a', 'b']","method":"GET","path":"'/' + item","query":{"p":"page.number"},
		"paginate":{"type":"page","items":"resp.body"}}`, "{'all': r.each.map(e, e.items)}")
	out := mustGo(t, d, srv, nil)
	if got := asJSON(out["all"]); got != `[["/api/a#1","/api/a#2"],["/api/b#1","/api/b#2"]]` {
		t.Fatalf("all: %s", got)
	}
}

func TestRetryWaitsAsTheTargetAsks(t *testing.T) {
	var calls atomic.Int64
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch {
		case mode == "seconds" && n < 3:
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
		case mode == "date" && n < 2:
			w.Header().Set("Retry-After", time.Now().Add(20*time.Second).UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusTooManyRequests)
		case mode == "busy" && n < 3:
			w.WriteHeader(http.StatusServiceUnavailable)
		case mode == "reset" && n < 2:
			w.Header().Set("X-RateLimit-Reset", "4")
			w.WriteHeader(http.StatusTooManyRequests)
		case mode == "always":
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
		case mode == "long":
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			writeJSON(w, map[string]any{"ok": true})
		}
	}))
	defer srv.Close()
	run := func(m, retry string) ([]time.Duration, error) {
		mode = m
		calls.Store(0)
		d := lang2(t, srv, `"retry":`+retry+`,`, `{"name":"x","method":"GET","path":"'/x'"}`, "{'ok': r.x.body.ok}")
		var waits []time.Duration
		d.sleep = func(_ context.Context, w time.Duration) error { waits = append(waits, w); return nil }
		_, err := goAction(d, srv, nil)
		return waits, err
	}
	if waits, err := run("seconds", `{}`); err != nil || len(waits) != 2 || waits[0] != 7*time.Second {
		t.Fatalf("seconds: %v %v", waits, err)
	}
	if waits, err := run("date", `{}`); err != nil || len(waits) != 1 || waits[0] < 18*time.Second || waits[0] > 21*time.Second {
		t.Fatalf("date: %v %v", waits, err)
	}
	if waits, err := run("busy", `{"backoff_s":0.5}`); err != nil || len(waits) != 2 || waits[0] < 500*time.Millisecond || waits[1] < time.Second || waits[1] > 1250*time.Millisecond {
		t.Fatalf("busy: %v %v", waits, err)
	}
	if waits, err := run("reset", `{"wait_s":"double(resp.headers['x-ratelimit-reset'])"}`); err != nil || len(waits) != 1 || waits[0] != 4*time.Second {
		t.Fatalf("wait_s: %v %v", waits, err)
	}
	waits, err := run("always", `{"max_retries":2}`)
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED || len(waits) != 2 || calls.Load() != 3 {
		t.Fatalf("gives up: %v %v", waits, err)
	}
	waits, err = run("long", `{}`)
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED || e.RetryAfter != time.Hour || len(waits) != 0 {
		t.Fatalf("too long: %v %v", waits, err)
	}
	// Without retry, a 429 fails at once, and Retry-After as a date is read too.
	mode = "date"
	calls.Store(0)
	_, err = goAction(lang2(t, srv, ``, `{"name":"x","method":"GET","path":"'/x'"}`, "{}"), srv, nil)
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED || e.RetryAfter < 18*time.Second {
		t.Fatalf("no retry: %v", err)
	}
}
