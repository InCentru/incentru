// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// A refresh token the target rotates during a stream task goes back with the task's result,
// sealed under the org key for the same connection and field, so the control plane can keep it.
func TestAStreamTaskReportsARotatedRefreshToken(t *testing.T) {
	var grants []string
	var access atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_ = r.ParseForm()
			grants = append(grants, r.Form.Get("refresh_token"))
			n := strconv.FormatInt(access.Add(1), 10)
			_, _ = w.Write([]byte(`{"access_token":"at` + n + `","refresh_token":"rt` + n + `","expires_in":3600}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer at"+strconv.FormatInt(access.Load(), 10) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	d, err := connector.NewDeclarative([]byte(`{"key":"rotating","name":"Rotating","kind":"declarative","language":2,
		"base_url":"conn.base","auth":[{"type":"oauth2_refresh_token","token_url":"conn.base + '/token'",
		"client_id":"'example-client'","refresh_token":"conn.refresh_token"}],
		"actions":{"go":{"requests":[{"name":"x","method":"GET","path":"'/x'"}],"output":"{'ok': r.x.body.ok}"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, out := keyHolder(t, "agt_1", Config{Registry: connector.NewRegistry(d)})
	a.onCreateOrgKey()
	wrapped(t, out)
	name := ConnectionSecretName("c1", "refresh_token")
	ref0, err := a.orgKey().Put(name, "rt0")
	if err != nil {
		t.Fatal(err)
	}
	conn := &agentv2.Connection{Id: "c1",
		ConfigJson: []byte(`{"base":"` + srv.URL + `","refresh_token":{"secret_ref":"` + ref0 + `"}}`)}
	run := func(id string) []*agentv2.RotatedSecret {
		t.Helper()
		a.onAssign(assign(id, &agentv2.Invoke{Connector: "rotating", Action: "go", InputJson: []byte(`{}`),
			Connection: conn}))
		r := result(t, a, id)
		if r.GetSucceeded() == nil {
			t.Fatalf("%s: %v", id, r)
		}
		return r.GetRotatedSecrets()
	}
	reported := func(rs []*agentv2.RotatedSecret, replaced []string, want string) string {
		t.Helper()
		if len(rs) != 1 || rs[0].GetConnectionId() != "c1" || rs[0].GetField() != "refresh_token" ||
			!slices.Equal(rs[0].GetReplacedRefs(), replaced) {
			t.Fatalf("reported %v", rs)
		}
		n, v, err := a.orgKey().Get(rs[0].GetRef())
		if err != nil || n != name || v != want {
			t.Fatalf("the reported ref opens as %q=%q (%v)", n, v, err)
		}
		return rs[0].GetRef()
	}
	ref1 := reported(run("t1"), []string{ref0}, "rt1")

	if rs := run("t2"); len(rs) != 0 { // the access token is still valid: nothing rotates
		t.Fatalf("reported %v without a refresh", rs)
	}

	// The target revokes the access token. The next task still carries ref0, so the connector
	// refreshes with the token it holds in memory, and both references are reported as replaced.
	access.Add(1)
	reported(run("t3"), []string{ref0, ref1}, "rt3")
	if strings.Join(grants, ",") != "rt0,rt1" {
		t.Fatalf("refreshed with %v", grants)
	}
}

func TestTaskFileReportsRotatedCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			if r.FormValue("refresh_token") != "first" {
				t.Error("wrong credential")
			}
			_, _ = w.Write([]byte(`{"access_token":"access","refresh_token":"next","expires_in":3600}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	d, err := connector.NewDeclarative([]byte(`{"key":"rotating","name":"Rotating","kind":"declarative","language":2,
 "base_url":"conn.base","auth":[{"type":"oauth2_refresh_token","token_url":"conn.base + '/token'",
 "client_id":"'example-client'","refresh_token":"conn.refresh_token"}],
 "actions":{"read":{"title":"Read","read_only":true,"requests":[{"name":"x","method":"GET","path":"'/x'"}],"output":"{'ok': r.x.body.ok}"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, out := keyHolder(t, "agt_1", Config{Registry: connector.NewRegistry(d), StateDir: t.TempDir()})
	a.onCreateOrgKey()
	wrapped(t, out)
	name := ConnectionSecretName("c1", "refresh_token")
	ref, err := a.orgKey().Put(name, "first")
	if err != nil {
		t.Fatal(err)
	}
	conn := &agentv2.Connection{Id: "c1", ConfigJson: []byte(`{"base":"` + srv.URL + `","refresh_token":{"secret_ref":"` + ref + `"}}`)}
	s := &fileStream{Agent: a, out: out, f: &agentv2.TaskFile{RunKey: "r", File: []byte(`{"name":"Read","systems":{"one":{"integration":"rotating"}},"steps":[{"key":"read","system":"one","action":"read"}]}`), Systems: []*agentv2.TaskSystem{{System: "one", Connector: "rotating", Connection: conn}}}}
	s.sendFile(t, agentv2.TaskFile_OP_CHECK, false)
	r := s.receive(t)
	if r.GetSucceeded() == nil || len(r.RotatedSecrets) != 1 || !slices.Contains(r.RotatedSecrets[0].ReplacedRefs, ref) {
		t.Fatal(r)
	}
	n, v, err := a.orgKey().Get(r.RotatedSecrets[0].Ref)
	if err != nil || n != name || v != "next" {
		t.Fatal("missing replacement", err)
	}
	conn.ConfigJson = bytes.ReplaceAll(conn.ConfigJson, []byte(ref), []byte(r.RotatedSecrets[0].Ref))
	s.sendFile(t, agentv2.TaskFile_OP_START, false)
	if r := s.receive(t); r.GetSucceeded() == nil || len(r.RotatedSecrets) != 0 {
		t.Fatal(r)
	}
}
