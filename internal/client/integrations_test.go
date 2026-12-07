// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/InCentru/incentru/internal/integrations"
)

func (fakeOps) InstallIntegration(_ context.Context, key, version string) (IntegrationResult, error) {
	return IntegrationResult{Result: integrations.Result{Key: key, Version: version}, Message: "Installed."}, nil
}

func (fakeOps) RemoveIntegration(_ context.Context, key string) (IntegrationResult, error) {
	return IntegrationResult{Result: integrations.Result{Key: key}, Message: "Removed."}, nil
}

func (fakeOps) Integrations(_ context.Context, refresh bool) (IntegrationsView, error) {
	return IntegrationsView{Cached: !refresh, Entries: []IntegrationEntry{{Key: "example"}}}, nil
}

func TestIntegrationRoutes(t *testing.T) {
	h := newHarness(t)
	auth := map[string]string{"Authorization": "Bearer " + h.session()}
	if w := h.do("POST", "/api/integrations/install", `{"key":"example","version":"1.2.0"}`, nil); w.Code < 400 {
		t.Fatalf("install without a session: %d", w.Code)
	}
	w := h.do("POST", "/api/integrations/install", `{"key":"example","version":"1.2.0"}`, auth)
	var res IntegrationResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Key != "example" || res.Version != "1.2.0" {
		t.Fatalf("install: %d %s", w.Code, w.Body.String())
	}
	w = h.do("GET", "/api/integrations?refresh=1", "", auth)
	var v IntegrationsView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Cached || len(v.Entries) != 1 {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	if w := h.do("DELETE", "/api/integrations/example", "{}", auth); w.Code != 200 {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
}
