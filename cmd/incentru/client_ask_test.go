// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/rules"
)

func TestFindAsksTheSystemsThemselves(t *testing.T) {
	d := demo.NewDirectory("right")
	d.Add(staffDN, "objectClass", "organizationalUnit", "ou", "staff")
	add := func(uid, name string) {
		d.Add("uid="+uid+","+staffDN, "objectClass", "inetOrgPerson", "cn", name, "sn", "Example", "uid", uid, "mail", uid+"@example.org")
	}
	add("mei", "Mei Chen")
	address, err := d.ListenAndServe(t.Context(), "127.0.0.1:0", make(chan error, 1))
	if err != nil {
		t.Fatal(err)
	}
	ops := directoryAt(t, address, "right")
	ops.askTime = 3 * time.Second

	// A system that takes the question and never answers, and one that can't be asked.
	asked, release := make(chan string, 4), make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Query().Get("filter")
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer silent.Close()
	defer close(release)
	for _, c := range []client.ConnectionEdit{
		{New: true, Name: "silent", Connector: "scim", Set: map[string]any{"base_url": silent.URL}, Secrets: map[string]string{"token": "example"}},
		{New: true, Name: "folder", Connector: "files", Set: map[string]any{"address": t.TempDir()}},
	} {
		if _, err := ops.SaveConnection(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	r, err := newRefresher(ops.directory, "", ops.getenv, ops.log)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"staff", "folder"} {
		if err := r.Refresh(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	add("ana", "Ana (New) Popescu")

	call := appFor(t, &asSomebody{nodeOps: ops, manages: true})
	get := func(method, path string, body, v any) {
		t.Helper()
		code, out := call(method, path, body)
		if code != http.StatusOK || json.Unmarshal([]byte(out), v) != nil {
			t.Fatalf("%s %s: %d %s", method, path, code, out)
		}
	}
	find := func(q string) (res client.FindResult) {
		t.Helper()
		get("GET", "/api/find?q="+q, nil, &res)
		return res
	}
	if res := find("popescu"); res.Total != 0 {
		t.Fatalf("found before it was asked for: %+v", res)
	}
	if code, out := call("POST", "/api/find/ask", map[string]any{"q": "a"}); code != http.StatusBadRequest {
		t.Fatalf("one letter: %d %s", code, out)
	}

	var a client.FindAsk
	get("POST", "/api/find/ask", map[string]any{"q": "who is ana (new"}, &a)
	state := func(system string) client.FindAsked {
		t.Helper()
		for _, s := range a.Systems {
			if s.System == system {
				return s
			}
		}
		t.Fatalf("%s is not named: %+v", system, a)
		return client.FindAsked{}
	}
	if s := state("folder"); s.State != client.AskCannot || s.Read.IsZero() || s.Says == "" {
		t.Fatalf("the one that can't be asked: %+v", s)
	}
	select {
	case f := <-asked:
		if !strings.Contains(f, `displayName co "ana (new"`) {
			t.Fatalf("asked: %s", f)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the silent system was not asked")
	}
	var v doing.View
	get("GET", "/api/doing", nil, &v)
	waiting := false
	for _, e := range v.Now {
		waiting = waiting || e.What == "Asking silent for “ana (new”" && e.Stoppable
	}
	if !waiting {
		t.Fatalf("under way: %+v", v.Now)
	}

	// The directory's answer is there while the silent one is still waited for.
	for state("staff").State == client.AskAsking {
		get("GET", "/api/find/ask/"+a.ID+"?after="+a.Revision, nil, &a)
	}
	if s := state("staff"); s.State != client.AskFound || s.New != 1 || s.TookMS == nil || s.What != "Asking staff for “ana (new”" || a.Done {
		t.Fatalf("the directory: %+v, done %v", s, a.Done)
	}
	res := find("ana%20popescu")
	if res.Total != 1 || len(res.Rows[0].New) != 1 || res.Rows[0].New[0].System != "staff" {
		t.Fatalf("in the list: %+v", res.Rows)
	}
	for !a.Done {
		get("GET", "/api/find/ask/"+a.ID+"?after="+a.Revision, nil, &a)
	}
	if s := state("silent"); s.State != client.AskFailed || s.Problem != "silent did not answer in time. Try again in a minute." {
		t.Fatalf("the silent one: %+v", s)
	}

	get("POST", "/api/find/ask", map[string]any{"q": "somebody", "systems": []string{"silent"}}, &a)
	get("POST", "/api/find/ask/"+a.ID+"/stop", map[string]any{}, &a)
	if s := state("silent"); !a.Done || len(a.Systems) != 1 || s.State != client.AskFailed || !strings.Contains(s.Problem, "you stopped it") {
		t.Fatalf("stopped: %+v", a)
	}
	if _, err := ops.SystemsAsked(rules.As(t.Context(), "somebody.else"), a.ID, ""); err == nil {
		t.Fatal("somebody else sees what was asked")
	}
}

func TestFindAsksOnlyWhatThePersonMaySee(t *testing.T) {
	// Its users are there at once, and its groups never.
	var mu sync.Mutex
	asked := map[string]int{}
	release := make(chan struct{})
	system := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		mu.Unlock()
		if r.URL.Path != "/Users" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		w.Header().Set("Content-Type", "application/scim+json")
		_, _ = w.Write([]byte(`{"totalResults":1,"Resources":[{"id":"7","userName":"ana","displayName":"Ana Popescu"}]}`))
	}))
	defer system.Close()
	defer close(release)
	ops := testOps(t, nil)
	ops.askTime = time.Second
	for _, name := range []string{"accounts", "payroll"} {
		if _, err := ops.SaveConnection(t.Context(), client.ConnectionEdit{New: true, Name: name, Connector: "scim",
			Set: map[string]any{"base_url": system.URL}, Secrets: map[string]string{"token": "example"}}); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(ctx context.Context, systems ...string) client.FindAsk {
		t.Helper()
		a, err := ops.AskSystems(ctx, "ana", systems)
		for err == nil && !a.Done {
			a, err = ops.SystemsAsked(ctx, a.ID, a.Revision)
		}
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	// What one list gave counts when the time ran out on the other.
	a := ask(t.Context(), "accounts")
	if len(a.Systems) != 1 || a.Systems[0].State != client.AskFound || a.New != 1 || !strings.Contains(a.Systems[0].Problem, "did not answer in time") {
		t.Fatalf("half an answer: %+v", a)
	}
	mu.Lock()
	if asked["/Users"] != 1 || asked["/Groups"] != 1 || len(asked) != 2 {
		t.Fatalf("asked: %v", asked)
	}
	mu.Unlock()

	signRules(t, ops.directory, 1, contract.Rule{Who: contract.RuleWho{Person: "priya"}, System: "accounts",
		Level: contract.LevelLook, Actions: []string{"list_users"}})
	mu.Lock()
	clear(asked)
	mu.Unlock()
	a = ask(rules.As(t.Context(), "priya"))
	if len(a.Systems) != 1 || a.Systems[0].System != "accounts" || a.Systems[0].Problem != "" || a.Found != 1 {
		t.Fatalf("for somebody who may see the users of one system: %+v", a)
	}
	mu.Lock()
	if asked["/Users"] != 1 || len(asked) != 1 {
		t.Fatalf("asked: %v", asked)
	}
	mu.Unlock()
	if a = ask(rules.As(t.Context(), "tomas")); len(a.Systems) != 0 {
		t.Fatalf("for somebody who may see nothing: %+v", a)
	}
}
