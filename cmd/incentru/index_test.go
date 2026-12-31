// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

// startIndexedDemo starts the demo systems and refreshes the index from them.
func startIndexedDemo(t *testing.T) (map[string]string, string) {
	t.Helper()
	return startIndexedDemoWith(t, nil)
}

// startIndexedDemoWith starts them with install, which installs an integration. The website's
// and the shop's come with incentru, so one that does nothing adds those two systems too.
func startIndexedDemoWith(t *testing.T, install func(context.Context, string) error) (map[string]string, string) {
	t.Helper()
	env := standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if _, err := startDemo(ctx, store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, install, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := invoke(t, env, "index", "refresh"); code != 0 {
		t.Fatalf("index refresh: %d %s%s", code, out, errOut)
	}
	return env, directory
}

func TestIndexListsTheDemoSystems(t *testing.T) {
	env, directory := startIndexedDemo(t)
	code, out, errOut := invoke(t, env, "index", "status")
	if code != 0 || !strings.Contains(out, "staff-directory") || !strings.Contains(out, "up to date") {
		t.Fatalf("status: %d %s%s", code, out, errOut)
	}
	st, err := openIndex(directory)
	if err != nil {
		t.Fatal(err)
	}
	snaps := []*index.Snapshot{}
	for id := range st.Stamps() {
		s, err := st.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		snaps = append(snaps, s)
	}
	s := index.NewSearcher(snaps, nil)
	g := s.Search("mei chen", index.Options{})
	if len(g) == 0 || g[0].Kind != index.KindPerson {
		t.Fatalf("mei chen: %+v", g)
	}
	mei := g[0].Hits[0].Person
	if len(mei.Accounts) != 5 || mei.Email != "mei.chen@example.org" {
		t.Fatalf("mei: %+v", mei)
	}
	if g := s.Search("laptop", index.Options{Kinds: []string{"ticket"}}); len(g) != 1 || g[0].Label != "Tickets" {
		t.Fatalf("laptop: %+v", g)
	}
}

func TestClientFindsAPersonWithTheirTickets(t *testing.T) {
	env, directory := startIndexedDemo(t)
	getenv := func(name string) string { return env[name] }
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	ctx := context.Background()
	res, err := ops.Find(ctx, "mei", nil, nil, 0, client.FindFor{})
	if err != nil || len(res.Groups) == 0 || res.Groups[0].Kind != "person" || res.Groups[0].Label != "People" {
		t.Fatalf("find: %v %+v", err, res)
	}
	mei := res.Groups[0].Items[0]
	if mei.Title != "Mei Chen" || mei.Detail != "mei.chen@example.org" {
		t.Fatalf("mei: %+v", mei)
	}
	p, err := ops.Person(ctx, mei.ID, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	systems := []string{}
	for _, a := range p.Accounts {
		systems = append(systems, a.System)
	}
	slices.Sort(systems)
	if !slices.Equal(systems, []string{"chat", "devices", "helpdesk", "office-suite", "staff-directory"}) {
		t.Fatalf("person: %+v", p)
	}
	n := slices.IndexFunc(p.Things, func(th client.PersonThings) bool { return th.System == "helpdesk" && th.Link == "Requester" })
	if n < 0 || !slices.ContainsFunc(p.Things, func(th client.PersonThings) bool { return th.System == "devices" && th.Count == 2 }) {
		t.Fatalf("things: %+v", p.Things)
	}
	p.Things = p.Things[n:]
	if th := p.Things[0]; th.System != "helpdesk" || th.Label != "Tickets" || th.Link != "Requester" || th.Count == 0 ||
		th.Items[0].Title == "" {
		t.Fatalf("tickets: %+v", th)
	}
	ticket, err := ops.Thing(ctx, p.Things[0].Items[0].Ref, 0, false)
	if err != nil || ticket.Label != "Tickets" || ticket.System != "helpdesk" || ticket.Title != p.Things[0].Items[0].Title {
		t.Fatalf("ticket: %v %+v", err, ticket)
	}
	if len(ticket.Links) == 0 || ticket.Links[0].Label != "Requester" || len(ticket.Links[0].Items) != 1 || ticket.Links[0].Items[0].ID != mei.ID {
		t.Fatalf("the ticket's requester: %+v", ticket.Links)
	}
	v, err := ops.IndexStatus(ctx)
	if err != nil || len(v.Systems) < 2 || v.EveryMinutes != 15 {
		t.Fatalf("status: %v %+v", err, v)
	}
	for _, s := range v.Systems {
		if s.System == "helpdesk" && (s.Things == 0 || s.Words != "Up to date.") {
			t.Fatalf("helpdesk: %+v", s)
		}
		if s.System == "helpdesk" && !slices.ContainsFunc(s.Kinds, func(k client.KindCount) bool {
			return k.Kind == "ticket" && k.Label == "Tickets" && k.Count > 0
		}) {
			t.Fatalf("helpdesk kinds: %+v", s.Kinds)
		}
	}
	tickets, err := ops.Find(ctx, "", []string{"ticket"}, []string{"helpdesk"}, 0, client.FindFor{})
	if err != nil || len(tickets.Groups) != 1 || tickets.Groups[0].Items[0].System != "helpdesk" {
		t.Fatalf("the tickets in helpdesk: %v %+v", err, tickets)
	}
}

func TestClientOpensAGroupWithItsMembers(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog()}
	ctx := context.Background()
	s, _, err := ops.searcher(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, snap := range s.Snaps {
		for _, g := range snap.Groups {
			if len(g.Members) == 0 {
				continue
			}
			v, err := ops.Thing(ctx, index.ThingRef(snap.Conn, index.KindGroup, g.ID), 0, false)
			if err != nil || v.Title != g.Name || len(v.Links) != 1 || v.Links[0].Label != "Members" ||
				len(v.Links[0].Items) == 0 || v.Links[0].Items[0].Kind != index.KindPerson {
				t.Fatalf("group: %v %+v", err, v)
			}
			return
		}
	}
	t.Fatal("the demo has no group with members")
}

func TestClientSplitsPeopleJoinedByMistake(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog()}
	ctx := context.Background()
	s, _, err := ops.searcher(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a, b := s.People.List[0], s.People.List[1]
	joined, err := ops.SamePerson(ctx, a.ID, b.ID, true)
	if err != nil || !joined.Joined || len(joined.Accounts) != len(a.Accounts)+len(b.Accounts) {
		t.Fatalf("same: %v %+v", err, joined)
	}
	split, err := ops.SplitPerson(ctx, joined.ID)
	if err != nil || split.Joined || len(split.Accounts) >= len(joined.Accounts) {
		t.Fatalf("split: %v %+v", err, split)
	}
	for _, id := range []string{a.ID, b.ID} {
		if _, err := ops.Person(ctx, id, 0, false); err != nil {
			t.Fatalf("after the split: %v", err)
		}
	}
}

func TestWebURLTakesOnlyWebAddresses(t *testing.T) {
	for raw, want := range map[string]string{
		"https://desk.example.org/tickets/7": "https://desk.example.org/tickets/7",
		"http://intranet/pages/2":            "http://intranet/pages/2",
		"javascript:alert(1)":                "",
		" JavaScript:alert(1)":               "",
		"data:text/html,x":                   "",
		"//desk.example.org":                 "",
		"/tickets/7":                         "",
		"":                                   "",
	} {
		if got := webURL(raw); got != want {
			t.Errorf("webURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestFindToolAnswersWithPlaceholders(t *testing.T) {
	env, _ := startIndexedDemo(t)
	useHidePeople(t, env)
	withStdin(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`+"\n"+
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"find","arguments":{"query":"mei chen"}}}`+"\n"+
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"find","arguments":{"query":"laptop","kinds":["ticket"]}}}`+"\n")
	code, out, errOut := invoke(t, env, "mcp")
	if code != 0 {
		t.Fatalf("mcp: %d %s", code, errOut)
	}
	for _, raw := range []string{"Mei Chen", "mei.chen@example.org", "Chen"} {
		if strings.Contains(out, raw) {
			t.Fatalf("find sent %q: %s", raw, out)
		}
	}
	if !strings.Contains(out, `staff-directory`) || !strings.Contains(out, `[email `) || !strings.Contains(out, `\"kind\":\"ticket\"`) {
		t.Fatalf("find: %s", out)
	}
}

func TestAListSaysWhenItWasReadAndHowOftenItIs(t *testing.T) {
	calls := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls[r.URL.Path]++
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[{"id":"1","name":"One"}]`)
	}))
	t.Cleanup(srv.Close)
	env := standaloneEnv(t)
	if code, out, errOut := invoke(t, env, "connection", "add", "http", "--name", "base", "--set", "base_url="+srv.URL); code != 0 {
		t.Fatalf("add: %s%s", out, errOut)
	}
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	data, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	list := func(kind, label, path, every string) contract.IndexKind {
		return contract.IndexKind{Kind: kind, Label: label, Action: "request", Input: map[string]string{"method": "'GET'", "path": "'" + path + "'"}, Every: every,
			Rows: "out.json", Fields: map[string]string{"id": "row.id", "title": "row.name"}}
	}
	data.Connections[data.Find("base")].Index = &local.IndexSettings{Spec: &contract.Index{Kinds: []contract.IndexKind{
		list("other", "Tables", "/tables", "24h"), list("order", "Orders", "/orders", "")}}}
	if err := store.Save(data); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := invoke(t, env, "index", "status"); !strings.Contains(out, "Tables: not read yet, at most every 24 hours") {
		t.Errorf("before a refresh: %s", out)
	}
	r, err := newRefresher(directory, "", getenv, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	id := data.Connections[data.Find("base")].ID
	now := time.Now().UTC()
	r.Now = func() time.Time { return now }
	for range 3 {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { r.Run(ctx); close(done) }()
		for end := time.Now().Add(5 * time.Second); !r.Store.Statuses()[id].Last.Equal(now); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("not refreshed: %+v", r.Store.Statuses())
			}
		}
		cancel()
		<-done
		now = now.Add(time.Hour)
	}
	if calls["/tables"] != 1 || calls["/orders"] != 3 {
		t.Errorf("calls: %v", calls)
	}
	if _, out, _ := invoke(t, env, "index", "status"); !strings.Contains(out, "Tables: last read ") || strings.Contains(out, "Orders:") {
		t.Errorf("after: %s", out)
	}
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	v, err := ops.IndexStatus(context.Background())
	if err != nil || len(v.Systems) != 1 || len(v.Systems[0].Lists) != 2 {
		t.Fatalf("%v %+v", err, v)
	}
	if l := v.Systems[0].Lists; l[0].EveryMinutes != 1440 || l[1].EveryMinutes != 0 || l[1].Last.Sub(l[0].Last) != 2*time.Hour {
		t.Errorf("lists: %+v", l)
	}
}

func TestAListTheSystemCutsIsSaidToBeAPart(t *testing.T) {
	env := standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	if _, err := ops.SaveConnection(t.Context(), client.ConnectionEdit{New: true, Name: "staff", Connector: "ldap",
		Set: map[string]any{"uri": "ldap://ldap.example.org", "bind_dn": "cn=reader,dc=example,dc=org"}, Secrets: map[string]string{"bind_password": "a-secret-password"}}); err != nil {
		t.Fatal(err)
	}
	_, data, err := ops.open()
	if err != nil {
		t.Fatal(err)
	}
	st, err := openIndex(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetStatus(index.Status{Conn: data.Connections[0].ID, Name: "staff", State: index.StateIdle, People: 500, Last: time.Now(),
		Lists: []index.ListStatus{{Kind: "person", Label: "People", Short: true, Given: 500}}}); err != nil {
		t.Fatal(err)
	}
	look := func() (client.IndexSystem, string) {
		t.Helper()
		v, err := ops.IndexStatus(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		_, out, _ := invoke(t, env, "index", "status")
		return v.Systems[0], out
	}
	sys, out := look()
	if !sys.Short || sys.Words != "Up to date, but the system gave only a part of its list." || len(sys.Notes) != 1 ||
		!strings.Contains(sys.Notes[0], "staff gave only 500 under People") || !strings.Contains(sys.Notes[0], "olcSizeLimit") {
		t.Errorf("%+v", sys)
	}
	if !strings.Contains(out, "up to date, only a part given") || !strings.Contains(out, "People: the system gave only 500 and has more") {
		t.Error(out)
	}
	limit := 100_000
	if _, err := ops.SetIndex(t.Context(), "staff", client.IndexEdit{Limit: &limit}); err != nil {
		t.Fatal(err)
	}
	if sys, out = look(); !strings.HasPrefix(sys.Words, "The limit was changed") || !strings.Contains(out, "not refreshed since the limit was changed") {
		t.Errorf("after the limit changed: %q, %s", sys.Words, out)
	}
}

// Until the first lists are there, a search says that they are still being read.
func TestFindSaysTheFirstListsAreStillRead(t *testing.T) {
	env := standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	filling := func() bool {
		t.Helper()
		res, err := ops.Find(t.Context(), "priya", []string{"person"}, nil, 0, client.FindFor{})
		if err != nil {
			t.Fatal(err)
		}
		return res.Filling
	}
	if filling() {
		t.Error("with no system, a search says there are lists to wait for")
	}
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := startPlainDemo(t.Context(), store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, nil, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if !filling() {
		t.Error("right after the systems were added, a search does not say that their lists are still read")
	}
	if code, out, errOut := invoke(t, env, "index", "refresh"); code != 0 {
		t.Fatalf("index refresh: %d %s%s", code, out, errOut)
	}
	if filling() {
		t.Error("with the lists there, a search still says to wait")
	}
}
