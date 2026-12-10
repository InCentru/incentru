// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/health"
)

func (fakeOps) Health(_ context.Context, local HealthLocal, force bool) (health.View, error) {
	summary := "cached"
	if force {
		summary = "checked"
	}
	return health.View{Areas: []health.Area{{ID: "client", OK: true, Summary: summary}}}, nil
}

func (fakeOps) FixHealth(_ context.Context, _ HealthLocal, action, subject string) (health.View, error) {
	return health.View{Areas: []health.Area{{ID: "ai", Summary: action + " " + subject}}}, nil
}

func (fakeOps) Diagnostics(context.Context, HealthLocal) ([]byte, error) {
	return []byte("incentru diagnostics\n"), nil
}

func TestHealthRoutes(t *testing.T) {
	h := newHarness(t)
	auth := map[string]string{"Authorization": "Bearer " + h.session()}
	summary := func(method, path, body string) string {
		w := h.do(method, path, body, auth)
		var v health.View
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Areas) == 0 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return v.Areas[0].Summary
	}
	if got := summary("GET", "/api/health", ""); got != "cached" {
		t.Errorf("health: %q", got)
	}
	if got := summary("POST", "/api/health/check", "{}"); got != "checked" {
		t.Errorf("check: %q", got)
	}
	if got := summary("POST", "/api/health/fix", `{"action":"set-up-ai","subject":"cursor"}`); got != "set-up-ai cursor" {
		t.Errorf("fix: %q", got)
	}
	w := h.do("GET", "/api/health/diagnostics", "", auth)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Disposition"), `attachment; filename="incentru-diagnostics-`) ||
		!strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("diagnostics: %d %v", w.Code, w.Header())
	}
}
