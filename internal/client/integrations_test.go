// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/integrations"
)

func (fakeOps) InstallIntegration(_ context.Context, key, version string) (IntegrationResult, error) {
	if key == "unreachable" {
		return IntegrationResult{}, &Problem{Status: 409, Message: "The marketplace can't be reached.", Detail: "connection refused"}
	}
	return IntegrationResult{Result: integrations.Result{Key: key, Version: version}, Message: "Installed."}, nil
}

func (fakeOps) RemoveIntegration(_ context.Context, key string) (IntegrationResult, error) {
	return IntegrationResult{Result: integrations.Result{Key: key}, Message: "Removed."}, nil
}

func (fakeOps) IntegrationLogo(_ context.Context, key string) ([]byte, error) {
	if key != "example" {
		return nil, Problemf(404, "no such logo")
	}
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`), nil
}

func (fakeOps) Integrations(_ context.Context, refresh bool) (IntegrationsView, error) {
	return IntegrationsView{Cached: !refresh, Entries: []IntegrationEntry{{Key: "example"}}}, nil
}

func (fakeOps) IntegrationUpdates(_ context.Context, refresh bool) (UpdatesView, error) {
	v := UpdatesView{Offers: []UpdateOffer{{Key: "example", Name: "Example", From: "1.0.0", To: "1.1.0"}}}
	if refresh {
		v.Problem = "The marketplace can't be reached."
	}
	return v, nil
}

func (fakeOps) UpdateIntegrations(_ context.Context, key string) (UpdateRun, error) {
	return UpdateRun{State: UpdateRunning, Name: key}, nil
}

func (fakeOps) UpdateRun(context.Context) (UpdateRun, error) {
	return UpdateRun{State: UpdateDone}, nil
}

func (fakeOps) ForgetUpdateRun(context.Context) error { return nil }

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
	w = h.do("POST", "/api/integrations/install", `{"key":"unreachable"}`, auth)
	var fail struct{ Error, Detail string }
	if w.Code != 409 || json.Unmarshal(w.Body.Bytes(), &fail) != nil || fail.Detail != "connection refused" {
		t.Fatalf("failed install: %d %s", w.Code, w.Body.String())
	}
	w = h.do("GET", "/api/integrations/example/logo", "", auth)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" ||
		w.Header().Get("Content-Security-Policy") != "default-src 'none'; style-src 'unsafe-inline'" {
		t.Fatalf("logo: %d %v", w.Code, w.Header())
	}
	for _, c := range [][4]string{
		{"GET", "/api/integrations/updates", "", `"to":"1.1.0"`}, {"GET", "/api/integrations/updates?refresh=1", "", "can't be reached"},
		{"POST", "/api/integrations/updates", `{"key":"example"}`, `"name":"example"`}, {"GET", "/api/integrations/updates/run", "", `"state":"done"`},
		{"DELETE", "/api/integrations/updates/run", "{}", ""},
	} {
		if w := h.do(c[0], c[1], c[2], auth); w.Code != 200 || !strings.Contains(w.Body.String(), c[3]) {
			t.Fatalf("%s %s: %d %s", c[0], c[1], w.Code, w.Body)
		}
	}
	if w := h.do("DELETE", "/api/integrations/example", "{}", auth); w.Code != 200 {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
}
