// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/localmodel"
	"github.com/InCentru/incentru/internal/masking"
)

func TestLocalModelSetup(t *testing.T) {
	summary, _ := json.Marshal(map[string]any{"intent": "Get a 2FA code", "facts": []string{"No code since Monday"},
		"concerns": []string{"2FA"}, "personal": []string{"Ada Example", "Dan Sample", "0722 123 456"}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[]}`)
		case "/api/pull":
			fmt.Fprintln(w, `{"status":"pulling aaa","digest":"sha256:aaa","total":800,"completed":800}`)
			fmt.Fprintln(w, `{"status":"success"}`)
		case "/v1/chat/completions":
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": string(summary)}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	useHidePeople(t, map[string]string{"INCENTRU_STATE_DIR": dir})
	getenv := func(n string) string { return map[string]string{"INCENTRU_STATE_DIR": dir}[n] }
	ops := &nodeOps{directory: dir, explicitDir: true, getenv: getenv, log: quietLog(),
		modelApps: []localmodel.App{{ID: "ollama", Name: "Ollama", Base: srv.URL}}}
	ctx := context.Background()

	v, err := ops.StartLocalModelSetup(ctx, client.LocalModelSetupEdit{App: "ollama", Choice: "gemma3-1b"})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); v.Job == nil || v.Job.Phase == "download" || v.Job.Phase == "test"; {
		if time.Now().After(deadline) {
			t.Fatalf("the setup did not finish: %+v", v.Job)
		}
		time.Sleep(20 * time.Millisecond)
		if v, err = ops.LocalModelSetup(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if v.Job.Phase != "done" || v.Job.Tried == nil || !v.Summaries {
		t.Fatalf("job = %+v, summaries %v", v.Job, v.Summaries)
	}
	store, _ := local.Open(dir)
	data, _ := store.Load()
	if m := data.Settings.LocalModel; m == nil || m.URL != srv.URL+"/v1" || m.Model != "gemma3:1b" {
		t.Fatalf("local model = %+v", m)
	}
	if !summariesOn(data.Settings.Masking) || data.Settings.Masking.Level != masking.Masked {
		t.Errorf("masking = %+v", data.Settings.Masking)
	}
}
