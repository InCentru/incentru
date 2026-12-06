// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"testing"
)

const testLogo = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64"/></svg>`

func (fakeOps) Connectors(context.Context) ([]ConnectorInfo, error) {
	return []ConnectorInfo{
		{Key: "example", Logo: "/api/connectors/example/logo.svg", LogoSVG: []byte(testLogo)},
		{Key: "plain"},
	}, nil
}

// A connector's logo is served as an image that may run nothing and load nothing.
func TestConnectorLogo(t *testing.T) {
	h := newHarness(t)
	auth := map[string]string{"Authorization": "Bearer " + h.session()}
	w := h.do("GET", "/api/connectors/example/logo.svg", "", auth)
	if w.Code != 200 || w.Body.String() != testLogo {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
	for k, want := range map[string]string{
		"Content-Type":            "image/svg+xml",
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'",
	} {
		if got := w.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	for _, path := range []string{"/api/connectors/plain/logo.svg", "/api/connectors/none/logo.svg"} {
		if w := h.do("GET", path, "", auth); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if w := h.do("GET", "/api/connectors/example/logo.svg", "", nil); w.Code != 401 {
		t.Errorf("without a session: %d", w.Code)
	}
}
