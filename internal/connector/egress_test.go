// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// allowOnly sets the egress allowlist for one test; tests touching it must not run in parallel.
func allowOnly(t *testing.T, entries ...string) *[]string {
	t.Helper()
	if err := SetEgressAllow(entries); err != nil {
		t.Fatal(err)
	}
	var refused []string
	SetRefusalHook(func(_ context.Context, lock, what string) { refused = append(refused, lock+": "+what) })
	t.Cleanup(func() {
		_ = SetEgressAllow(nil)
		SetRefusalHook(nil)
	})
	return &refused
}

func TestTheEgressAllowlistKeepsActionsToListedHosts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":"):]
	get := func(base string) error {
		_, err := NewHTTP().Invoke(context.Background(), Call{Action: "request",
			Input: map[string]any{"path": "/"}, Connection: map[string]any{"base_url": base}})
		return err
	}

	for _, entry := range []string{"127.0.0.1/32", "127.0.0.1", "localhost"} {
		allowOnly(t, entry)
		base := srv.URL
		if entry == "localhost" {
			base = "http://localhost" + port
		}
		if err := get(base); err != nil {
			t.Errorf("allow %s: %v", entry, err)
		}
	}
	// A CIDR entry also lets a name through when it resolves inside it.
	allowOnly(t, "127.0.0.0/8")
	if err := get("http://localhost" + port); err != nil {
		t.Errorf("localhost under 127.0.0.0/8: %v", err)
	}

	refused := allowOnly(t, "10.0.0.0/8", "*.example.org")
	// The HTTP connector reports the refusal as its message; the agent learns of it by the hook.
	if err := get(srv.URL); err == nil || !strings.Contains(err.Error(), "listed hosts only") {
		t.Fatalf("err = %v", err)
	}
	_, err := GuardedDial(context.Background(), "tcp", srv.Listener.Addr().String())
	var egress *EgressRefused
	if !errors.As(err, &egress) || egress.Host != "127.0.0.1" {
		t.Fatalf("dial err = %v", err)
	}
	if len(*refused) != 2 || !strings.HasPrefix((*refused)[0], "egress_allow: ") {
		t.Errorf("hook told %v", *refused)
	}
}

func TestOnlyKeepsTheNamedConnectors(t *testing.T) {
	r := Builtin().Only([]string{"http", "ldap", "nonesuch"})
	if got := len(r.Declared()); got != 2 {
		t.Errorf("%d connectors declared", got)
	}
	if _, ok := r.Get("sql"); ok {
		t.Error("sql kept")
	}
}

func TestHTTPReadsOnlyWithGetAndHead(t *testing.T) {
	h := NewHTTP()
	action := Action{Key: "request"}
	for method, want := range map[string]bool{"": true, "get": true, "HEAD": true, "POST": false, "delete": false} {
		if got := IsReadOnly(h, action, map[string]any{"method": method}); got != want {
			t.Errorf("%q: %v", method, got)
		}
	}
	override := map[string]any{"method": "GET", "headers": map[string]any{"X-HTTP-Method-Override": "DELETE"}}
	if IsReadOnly(h, action, override) {
		t.Error("a GET that overrides its method counts as a read")
	}
	if !IsReadOnly(Echo{}, Action{Key: "echo", ReadOnly: true}, nil) || IsReadOnly(NewLDAP(), Action{Key: "add"}, nil) {
		t.Error("the manifest's read_only is not followed")
	}
}

func TestHTTPInputSchemaSplitsReadsFromChanges(t *testing.T) {
	h := NewHTTP()
	for _, reads := range []bool{true, false} {
		s := h.InputSchema("request", reads)
		if !slices.Contains(s["required"].([]string), "path") {
			t.Errorf("reads=%v: path is not required", reads)
		}
		props := s["properties"].(map[string]any)
		enum := props["method"].(map[string]any)["enum"].([]string)
		if reads && !slices.Equal(enum, []string{"GET", "HEAD"}) || !reads && !slices.Equal(enum, []string{"POST", "PUT", "PATCH", "DELETE"}) {
			t.Errorf("reads=%v: methods %v", reads, enum)
		}
		if _, body := props["json"]; body == reads {
			t.Errorf("reads=%v: json body offered %v", reads, body)
		}
	}
	if h.InputSchema("other", true) != nil {
		t.Error("a schema for an unknown action")
	}
}
