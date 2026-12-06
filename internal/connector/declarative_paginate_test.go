// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// lang2 is a language 2 module with one action, go, whose requests and output are given, run
// against srv. top holds more top-level keys, each followed by a comma.
func lang2(t *testing.T, srv *httptest.Server, top, requests, output string) *Declarative {
	t.Helper()
	raw := `{"key":"t","name":"T","kind":"declarative","language":2,"base_url":"conn.base + '/api'",` + top +
		`"actions":{"go":{"requests":[` + requests + `],"output":` + strconv.Quote(output) + `}}}`
	d, err := NewDeclarative([]byte(raw))
	if err != nil {
		t.Fatalf("module: %v\n%s", err, raw)
	}
	d.client = func(clientTLS, time.Duration) (*http.Client, error) { return srv.Client(), nil }
	d.sleep = func(context.Context, time.Duration) error { return nil }
	return d
}

func goAction(d *Declarative, srv *httptest.Server, input map[string]any) (map[string]any, error) {
	return d.Invoke(context.Background(), Call{Action: "go", Input: input, Connection: map[string]any{"base": srv.URL}})
}

func mustGo(t *testing.T, d *Declarative, srv *httptest.Server, input map[string]any) map[string]any {
	t.Helper()
	out, err := goAction(d, srv, input)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// recorder is a fake API that keeps the request URIs it gets.
type recorder struct {
	mu   sync.Mutex
	uris []string
}

func (rc *recorder) add(r *http.Request) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.uris = append(rc.uris, r.URL.RequestURI())
}

func (rc *recorder) all() []string {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return append([]string(nil), rc.uris...)
}

func numbers(from, to int) []any {
	out := []any{}
	for i := from; i < to; i++ {
		out = append(out, map[string]any{"id": i})
	}
	return out
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func atoi(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}

const pageOutput = "{'ids': r.list.items.map(x, x.id), 'pages': r.list.pages, 'more': r.list.more, 'next': r.list.next}"

func TestPaginateByPageNumberStopsOnAShortPage(t *testing.T) {
	rc := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc.add(r)
		p := atoi(r.URL.Query().Get("page"), 1)
		writeJSON(w, map[string]any{"data": numbers((p-1)*10, min(p*10, 25))})
	}))
	defer srv.Close()
	d := lang2(t, srv, ``, `{"name":"list","method":"GET","path":"'/items'","query":{"page":"page.number","per_page":"page.size"},
		"paginate":{"type":"page","items":"resp.body.data","size":"10"}}`, pageOutput)
	out := mustGo(t, d, srv, nil)
	if ids := out["ids"].([]any); len(ids) != 25 || out["pages"] != 3.0 || out["more"] != false || out["next"] != nil {
		t.Fatalf("out: %v", out)
	}
	if got := rc.all(); got[0] != "/api/items?page=1&per_page=10" || got[2] != "/api/items?page=3&per_page=10" {
		t.Fatalf("requests: %v", got)
	}
}

func TestPaginateByOffsetCutsAtTheLimit(t *testing.T) {
	rc := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc.add(r)
		first, max := atoi(r.URL.Query().Get("first"), 0), atoi(r.URL.Query().Get("max"), 0)
		writeJSON(w, numbers(first, min(first+max, 100)))
	}))
	defer srv.Close()
	d := lang2(t, srv, ``, `{"name":"list","method":"GET","path":"'/users'","query":{"first":"page.offset","max":"page.size"},
		"paginate":{"type":"offset","items":"resp.body","size":"20","limit":"input.limit","start":5}}`, pageOutput)
	out := mustGo(t, d, srv, map[string]any{"limit": 45.0})
	ids := out["ids"].([]any)
	if len(ids) != 45 || ids[0] != 5.0 || out["more"] != true || out["next"] != 50.0 {
		t.Fatalf("out: %v", out)
	}
	// The last page asks for what is left.
	if got := rc.all(); len(got) != 3 || got[2] != "/api/users?first=45&max=5" {
		t.Fatalf("requests: %v", got)
	}
}

func TestPaginateByCursorInTheQueryAndInTheBody(t *testing.T) {
	reply := func(cursor string) map[string]any {
		n := atoi(cursor, 0)
		body := map[string]any{"items": numbers(n, n+3)}
		if n < 6 {
			body["next"] = strconv.Itoa(n + 3)
		}
		return body
	}
	rc := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc.add(r)
		if r.Method == http.MethodPost {
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			c, _ := in["cursor"].(string)
			writeJSON(w, reply(c))
			return
		}
		writeJSON(w, reply(r.URL.Query().Get("cursor")))
	}))
	defer srv.Close()
	for _, req := range []string{
		`{"name":"list","method":"GET","path":"'/q'","query":{"cursor":"page.cursor"},"paginate":{"type":"cursor","items":"resp.body.items","next":"get(resp.body, 'next')"}}`,
		`{"name":"list","method":"POST","path":"'/q'","json":"{'cursor': page.cursor}","paginate":{"type":"cursor","items":"resp.body.items","next":"get(resp.body, 'next')"}}`,
	} {
		out := mustGo(t, lang2(t, srv, ``, req, pageOutput), srv, nil)
		if ids := out["ids"].([]any); len(ids) != 9 || out["pages"] != 3.0 || out["more"] != false {
			t.Fatalf("out: %v", out)
		}
	}
	if got := rc.all(); got[0] != "/api/q" || got[1] != "/api/q?cursor=3" {
		t.Fatalf("requests: %v", got)
	}
}

func TestPaginateFollowsNextURLsAndLinkHeaders(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		after := atoi(r.URL.Query().Get("after"), 0)
		if after < 4 {
			switch r.URL.Path {
			case "/api/abs":
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"items":%s,"next":"%s/api/abs?after=%d"}`, asJSON(numbers(after, after+2)), srv.URL, after+2)
				return
			case "/api/rel":
				writeJSON(w, map[string]any{"items": numbers(after, after+2), "next": "rel?after=" + strconv.Itoa(after+2)})
				return
			case "/api/link":
				w.Header().Set("Link", fmt.Sprintf(`<%s/api/link?after=%d>; rel="next", <%s/api/link>; rel="first"`, srv.URL, after+2, srv.URL))
			}
		}
		writeJSON(w, map[string]any{"items": numbers(after, after+2)})
	}))
	defer srv.Close()
	for path, pg := range map[string]string{
		"abs":  `{"type":"next_url","items":"resp.body.items","next":"get(resp.body, 'next')"}`,
		"rel":  `{"type":"next_url","items":"resp.body.items","next":"get(resp.body, 'next')"}`,
		"link": `{"type":"link","items":"resp.body.items"}`,
	} {
		d := lang2(t, srv, ``, `{"name":"list","method":"GET","path":"'/`+path+`'","paginate":`+pg+`}`, pageOutput)
		if out := mustGo(t, d, srv, nil); len(out["ids"].([]any)) != 6 || out["pages"] != 3.0 {
			t.Fatalf("%s: %v", path, out)
		}
	}
}

func TestPaginateRefusesANextPageOffTheAPI(t *testing.T) {
	var next string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"items": []any{1}, "next": next})
	}))
	defer srv.Close()
	d := lang2(t, srv, ``, `{"name":"list","method":"GET","path":"'/x'","paginate":{"type":"next_url","items":"resp.body.items","next":"resp.body.next"}}`, pageOutput)
	for _, next = range []string{"https://elsewhere.example/api/x", srv.URL + "/admin", "../admin", strings.Replace(srv.URL, "http:", "https:", 1) + "/api/x", "//elsewhere.example/api"} {
		_, err := goAction(d, srv, nil)
		if err == nil || !strings.Contains(err.Error(), "leave the T API") {
			t.Errorf("%s: %v", next, err)
		}
	}
}

func TestPaginateStopsAtMaxPagesAndStopIf(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := atoi(r.URL.Query().Get("p"), 1)
		writeJSON(w, map[string]any{"items": numbers(p, p+1), "last": p == 4})
	}))
	defer srv.Close()
	d := lang2(t, srv, ``, `{"name":"list","method":"GET","path":"'/x'","query":{"p":"page.number"},"paginate":{"type":"page","items":"resp.body.items","max_pages":3}}`, pageOutput)
	if out := mustGo(t, d, srv, nil); out["pages"] != 3.0 || out["more"] != true || out["next"] != 4.0 {
		t.Fatalf("max_pages: %v", out)
	}
	d = lang2(t, srv, ``, `{"name":"list","method":"GET","path":"'/x'","query":{"p":"page.number"},"paginate":{"type":"page","items":"resp.body.items","stop_if":"resp.body.last"}}`, pageOutput)
	if out := mustGo(t, d, srv, nil); out["pages"] != 4.0 || out["more"] != false {
		t.Fatalf("stop_if: %v", out)
	}
}

func TestARunSendsAtMostSoManyRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"items": []any{1}})
	}))
	defer srv.Close()
	d := lang2(t, srv, ``, `{"name":"list","method":"GET","path":"'/x'","query":{"p":"page.number"},"paginate":{"type":"page","items":"resp.body.items","max_pages":1000,"limit":"10000"}},
		{"name":"again","for_each":"[0,1,2,3,4,5,6,7,8,9]","max_items":1000,"concurrency":16,"method":"GET","path":"'/x'","query":{"p":"page.number"},"paginate":{"type":"page","items":"resp.body.items","max_pages":1000,"limit":"10000"}}`, "{}")
	_, err := goAction(d, srv, nil)
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_PERMANENT || !strings.Contains(e.Message, "more than 5000 requests") {
		t.Fatalf("err: %v", err)
	}
}
