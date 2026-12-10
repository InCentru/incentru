// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package localmodel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeOllama answers like Ollama: it lists the models it has and pulls one in two layers.
func fakeOllama(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"llama3.2:latest"}]}`)
		case "/api/pull":
			var body struct{ Model string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "gemma3:1b" {
				http.Error(w, `{"error":"unknown model"}`, http.StatusBadRequest)
				return
			}
			for _, line := range []string{
				`{"status":"pulling manifest"}`,
				`{"status":"pulling aaa","digest":"sha256:aaa","total":700,"completed":350}`,
				`{"status":"pulling aaa","digest":"sha256:aaa","total":700,"completed":700}`,
				`{"status":"pulling bbb","digest":"sha256:bbb","total":300,"completed":300}`,
				`{"status":"verifying sha256 digest"}`,
				`{"status":"success"}`,
			} {
				fmt.Fprintln(w, line)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fakeLMStudio answers like LM Studio's REST API: one download job, done on its first status.
func fakeLMStudio(t *testing.T) *httptest.Server {
	downloaded := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/models":
			models := `{"type":"embedding","key":"text-embedding-nomic"}`
			if downloaded {
				models += `,{"type":"llm","key":"google/gemma-3-1b"}`
			}
			fmt.Fprintf(w, `{"models":[%s]}`, models)
		case "/api/v1/models/download":
			fmt.Fprint(w, `{"job_id":"job_1","status":"downloading","total_size_bytes":1000}`)
		case "/api/v1/models/download/status/job_1":
			downloaded = true
			fmt.Fprint(w, `{"job_id":"job_1","status":"completed","total_size_bytes":1000,"downloaded_bytes":1000}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDetectAndDownloadOllama(t *testing.T) {
	srv := fakeOllama(t)
	apps := []App{{ID: "ollama", Name: "Ollama", Base: srv.URL}, {ID: "lmstudio", Name: "LM Studio", Base: "http://127.0.0.1:1"}}
	found := Detect(context.Background(), apps)
	if !found[0].Running || len(found[0].Models) != 1 || found[1].Running {
		t.Fatalf("found = %+v", found)
	}
	var done, total int64
	model, err := Download(context.Background(), apps[0], Choices[0], func(d, t int64) { done, total = d, t })
	if err != nil || model != "gemma3:1b" {
		t.Fatalf("Download = %q, %v", model, err)
	}
	if done != 1000 || total != 1000 {
		t.Errorf("progress ended at %d of %d, want 1000 of 1000", done, total)
	}
}

func TestDetectAndDownloadLMStudio(t *testing.T) {
	srv := fakeLMStudio(t)
	app := App{ID: "lmstudio", Name: "LM Studio", Base: srv.URL}
	found := Detect(context.Background(), []App{app})
	if !found[0].Running || len(found[0].Models) != 0 {
		t.Fatalf("found = %+v", found)
	}
	var total int64
	model, err := Download(context.Background(), app, Choices[0], func(_, t int64) { total = t })
	if err != nil || model != "google/gemma-3-1b" || total != 1000 {
		t.Fatalf("Download = %q, %v (total %d)", model, err, total)
	}
}

func TestRecommend(t *testing.T) {
	for _, c := range []struct {
		gb   uint64
		want string
	}{{0, "gemma3-1b"}, {8, "gemma3-1b"}, {16, "gemma3-4b"}} {
		if got := Recommend(c.gb << 30).ID; got != c.want {
			t.Errorf("Recommend(%d GB) = %s, want %s", c.gb, got, c.want)
		}
	}
}
