// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package aisignin

import (
	"context"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/aiaddress"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/mcp"
)

// Serve the public client's metadata from a fixture so the test needs no public host.
type document struct{}

const clientURL = "https://desktop.example.org/client.json"

func (document) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != clientURL || r.Method != "GET" || r.Header.Get("Authorization") != "" {
		return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{
 "client_id":"https://desktop.example.org/client.json",
 "client_name":"Example Desktop",
 "redirect_uris":["http://127.0.0.1:9881/callback"],
 "token_endpoint_auth_method":"none"
 }`))}, nil
}

func TestMCPClientsMetadataDocument(t *testing.T) {
	if os.Getenv("INCENTRU_MCP_CLIENTS") == "" {
		t.Skip("requires the Go client in tools/mcp-clients")
	}
	dir := t.TempDir()
	mux := http.NewServeMux()
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	address := srv.URL + "/mcp"
	s, e := Open(dir, address, func(app string) bool { return app == "laptop" })
	if e != nil {
		t.Fatal(e)
	}
	s.metadata.Transport = document{}
	h, e := aiaddress.New(t.Context(), aiaddress.Config{
		Dir: dir, URL: address, Issuer: func() string { return srv.URL }, Authorization: s, Verify: s.Verify, Allowed: s.Allowed,
		Session: func(p aiaddress.Principal) (mcp.Config, error) {
			return mcp.Config{Registry: connector.NewRegistry(), Load: func() (local.Data, error) { return local.Data{}, nil }}, nil
		},
	})
	if e != nil {
		t.Fatal(e)
	}
	mux.Handle("/", h)
	cert := filepath.Join(dir, "ca.pem")
	if e := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0600); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "run", ".")
	cmd.Dir = "../../tools/mcp-clients"
	cmd.Env = append(os.Environ(), "SSL_CERT_FILE="+cert, "MCP_CLIENT_DOCUMENT="+clientURL, "MCP_URL="+address, "APP_CODE="+s.Code("laptop"))
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("%v: %s", e, b)
	}
	if list := s.Tools(); len(list) != 1 || list[0].Name != "Example Desktop" {
		t.Fatal("the metadata document was not used")
	}
}
