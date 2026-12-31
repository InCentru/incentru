// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/rules"
)

// asSomebody is the app for one person, whichever session asks.
type asSomebody struct {
	*nodeOps
	person        string
	manages, here bool
}

func (a *asSomebody) Who(ctx context.Context) (context.Context, client.Rights) {
	return rules.As(ctx, a.person), client.Rights{Rules: true, Person: a.person, Name: a.person, Manages: a.manages, Here: a.here}
}

// appFor starts the app for somebody and returns what asks it.
func appFor(t *testing.T, a *asSomebody) func(method, path string, body any) (int, string) {
	t.Helper()
	s, err := client.Start(client.Config{Ops: a, Log: quietLog(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	base, token, _ := strings.Cut(s.URL(), "/#t=")
	session := ""
	ask := func(method, path string, body any) (int, string) {
		t.Helper()
		var b io.Reader
		if body != nil {
			j, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			b = bytes.NewReader(j)
		}
		req, err := http.NewRequest(method, base+path, b)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if session != "" {
			req.Header.Set("Authorization", "Bearer "+session)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out)
	}
	_, got := ask("POST", "/api/session", map[string]string{"token": token})
	var in struct{ Session string }
	if json.Unmarshal([]byte(got), &in); in.Session == "" {
		t.Fatalf("no session: %s", got)
	}
	session = in.Session
	return ask
}

func TestTheAppGivesNobodyWhatIsSomebodyElses(t *testing.T) {
	env, directory := startIndexedDemo(t)
	getenv := func(name string) string { return env[name] }
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	before, err := ops.Connections(t.Context())
	if err != nil || len(before) < 2 {
		t.Fatalf("%d systems: %v", len(before), err)
	}
	other := ""
	for _, c := range before {
		if c.Name != "staff-directory" {
			other = c.Name
		}
	}
	signRules(t, directory, 1,
		contract.Rule{Who: contract.RuleWho{Person: "priya"}, System: "staff-directory", Level: contract.LevelAsk},
		contract.Rule{Who: contract.RuleWho{Person: "tomas"}, System: other, Level: contract.LevelLook})

	priya := appFor(t, &asSomebody{nodeOps: ops, person: "priya"})
	tomas := appFor(t, &asSomebody{nodeOps: ops, person: "tomas"})
	nobody := appFor(t, &asSomebody{nodeOps: ops})

	// Priya looks somebody up, runs a task and turns a routine on; her AI tool asks for a change.
	ctx := rules.As(t.Context(), "priya")
	s, _, err := ops.searcher(ctx)
	if err != nil {
		t.Fatal(err)
	}
	code, got := priya("POST", "/api/tasks/"+url.PathEscape("task:staff-directory:unlock")+"/preview",
		map[string]any{"inputs": map[string]any{"person": personIn(t, s, "priya.nair@example.org")}})
	var plan struct{ ID string }
	if json.Unmarshal([]byte(got), &plan); code != 200 || plan.ID == "" {
		t.Fatalf("preview: %d %s", code, got)
	}
	code, got = priya("POST", "/api/tasks/run", map[string]any{"plan": plan.ID})
	var run struct{ ID string }
	if json.Unmarshal([]byte(got), &run); code != 200 || run.ID == "" {
		t.Fatalf("run: %d %s", code, got)
	}
	if e, err := ops.taskEngine(); err != nil {
		t.Fatal(err)
	} else if _, err := e.Wait(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	code, got = priya("POST", "/api/routines", map[string]any{"routine": map[string]any{"name": "Planted routine",
		"when": map[string]any{"schedule": map[string]any{"every": "day", "at": "09:00"}}, "do": []any{map[string]any{"tell": map[string]any{"text": "Planted text"}}}}})
	var routine struct{ ID string }
	defer func() {
		if t.Failed() {
			return
		}
		_, mine := priya("GET", "/api/task-list", nil)
		_, theirs := tomas("GET", "/api/task-list", nil)
		if !strings.Contains(mine, "Planted routine") || !strings.Contains(mine, run.ID) {
			t.Errorf("Priya's list: %s", mine)
		}
		if strings.Contains(theirs, "Planted") || strings.Contains(theirs, run.ID) {
			t.Errorf("the list shows Tomas what is Priya's: %s", theirs)
		}
		if code, got := tomas("POST", "/api/routines/"+routine.ID+"/check", nil); code == 200 || strings.Contains(got, "Planted") {
			t.Errorf("Tomas checks Priya's routine: %d %s", code, got)
		}
	}()
	if json.Unmarshal([]byte(got), &routine); code != 200 || routine.ID == "" {
		t.Fatalf("routine: %d %s", code, got)
	}
	st, _, err := ops.approvals()
	if err != nil || st == nil {
		t.Fatalf("approvals: %v", err)
	}
	change, err := st.Add(approval.Change{Session: "abcdefgh", Tool: "staff-directory_unlock", Connection: "staff-directory", Action: "unlock", Asker: "priya",
		Input: `{"dn":"uid=planted"}`, Preview: &approval.Preview{Summary: "Unlock planted"}})
	if err != nil {
		t.Fatal(err)
	}
	ops.recordActivity(activity.Entry{Time: time.Now(), Tool: activity.ClientTool, Connection: "staff-directory", Action: "unlock", OK: true, Person: "priya"})

	paths := []string{"/api/overview", "/api/connections", "/api/connections/staff-directory", "/api/connections/staff-directory/watches",
		"/api/find?q=priya", "/api/find?systems=staff-directory", "/api/index", "/api/noticed", "/api/clients", "/api/tasks", "/api/actions",
		"/api/tasks/" + url.PathEscape("task:staff-directory:unlock"), "/api/runs", "/api/runs/" + run.ID, "/api/approvals", "/api/approvals/" + change.ID,
		"/api/routines", "/api/routines/" + routine.ID, "/api/routines/" + routine.ID + "/runs", "/api/routines/ready", "/api/routine-runs",
		"/api/routine-findings", "/api/watches", "/api/activity?days=7", "/api/sessions"}
	for _, g := range s.Search("priya", index.Options{}) {
		for _, h := range g.Hits {
			if it := findItem(ctx, nil, s, h); it.Kind == index.KindPerson {
				paths = append(paths, "/api/people/"+url.PathEscape(it.ID))
			} else if it.Ref != "" {
				paths = append(paths, "/api/things/"+url.PathEscape(it.Ref))
			}
		}
	}
	planted := []string{"staff-directory", "Planted", "planted", run.ID, change.ID}
	hers := map[string]bool{}
	for _, p := range paths {
		if code, got := priya("GET", p, nil); code == 200 {
			for _, w := range planted {
				hers[w] = hers[w] || strings.Contains(got, w)
			}
		} else {
			t.Errorf("GET %s as Priya: %d %s", p, code, got)
		}
		code, got := tomas("GET", p, nil)
		for _, w := range planted {
			// The answer to a name that he typed repeats it.
			if strings.Contains(got, w) && !(code == 404 && strings.Contains(p, w)) {
				t.Errorf("GET %s as Tomas has %q: %d %.300s", p, w, code, got)
			}
		}
		if code, got := nobody("GET", p, nil); code != 403 || !strings.Contains(got, "not given you access") {
			t.Errorf("GET %s as nobody: %d %s", p, code, got)
		}
	}
	for _, w := range planted {
		if !hers[w] {
			t.Errorf("Priya herself never gets %q", w)
		}
	}
	if code, got := tomas("POST", "/api/access", map[string]any{}); code != 200 || strings.Contains(got, "staff-directory") {
		t.Errorf("who has access, as Tomas: %d %.300s", code, got)
	}

	// Nor can he do anything with what is hers.
	for _, r := range [][2]string{{"DELETE", "/api/runs/" + run.ID}, {"POST", "/api/runs/" + run.ID + "/undo"}, {"POST", "/api/runs/" + run.ID + "/stop"},
		{"POST", "/api/runs/" + run.ID + "/go-on"}, {"POST", "/api/runs/" + run.ID + "/passwords"}, {"PUT", "/api/routines/" + routine.ID + "/on"},
		{"POST", "/api/routines/" + routine.ID + "/run"}, {"DELETE", "/api/routines/" + routine.ID}, {"POST", "/api/approvals/" + change.ID},
		{"POST", "/api/connections/staff-directory/test"}, {"POST", "/api/connections/staff-directory/sample"}} {
		if code, got := tomas(r[0], r[1], map[string]any{}); code < 400 {
			t.Errorf("%s %s as Tomas: %d %s", r[0], r[1], code, got)
		}
	}
	for _, r := range [][2]string{{"DELETE", "/api/connections/staff-directory"}, {"GET", "/api/masking"}, {"GET", "/api/locks"}, {"GET", "/api/sessions/abcd2345/chat"},
		{"GET", "/api/copies"}, {"GET", "/api/data"}, {"PUT", "/api/index/staff-directory"}} {
		if code, got := priya(r[0], r[1], nil); code != 403 {
			t.Errorf("%s %s as Priya: %d %s", r[0], r[1], code, got)
		}
	}

	// What somebody saves keeps the systems that are hidden from them.
	manager := appFor(t, &asSomebody{nodeOps: ops, person: "tomas", manages: true})
	if code, got := manager("PUT", "/api/first-run", map[string]any{"closed": true}); code != 200 {
		t.Errorf("first run: %d %s", code, got)
	}
	if code, got := tomas("PUT", "/api/first-run", map[string]any{"closed": true}); code != 200 {
		t.Errorf("first run as Tomas: %d %s", code, got)
	}
	if _, data, err := ops.open(); err != nil || len(data.Connections) != len(before) {
		t.Errorf("%d of %d systems are left: %v", len(data.Connections), len(before), err)
	}
}

func TestWhoTheAppIsFor(t *testing.T) {
	doc := &contract.RulesDocument{V: 1, Org: "org-example", Number: 1, People: []contract.RulePerson{
		{ID: "priya", Name: "Priya Nair", Apps: []string{"priyas-app"}}, {ID: "tomas", Name: "Tomas Berg", Nodes: []string{"node-1"}}}}
	theirs := func(fingerprint string) context.Context {
		return pairing.WithApp(t.Context(), pairing.App{Name: "Front desk", Fingerprint: fingerprint})
	}
	for _, c := range []struct {
		name, node string
		ctx        context.Context
		want       client.Rights
	}{
		{"her app on a server", "", theirs("priyas-app"), client.Rights{Rules: true, Person: "priya", Name: "Priya Nair"}},
		{"her app on somebody's computer", "node-1", theirs("priyas-app"), client.Rights{Rules: true, Person: "priya", Name: "Priya Nair"}},
		{"an app nobody knows on somebody's computer", "node-1", theirs("another"), client.Rights{Rules: true}},
		{"his own computer", "node-1", t.Context(), client.Rights{Rules: true, Person: "tomas", Name: "Tomas Berg", Here: true}},
		{"a browser on a server", "", t.Context(), client.Rights{Rules: true}},
	} {
		ops := &nodeOps{directory: t.TempDir(), explicitDir: true, log: quietLog()}
		ops.rulesOnce.Do(func() { ops.rules = rules.Fixed(doc, c.node) })
		ctx, got := ops.Who(c.ctx)
		if got != c.want || rules.From(ctx).Person != c.want.Person {
			t.Errorf("%s: %+v, and asks as %q", c.name, got, rules.From(ctx).Person)
		}
	}
	ops := &nodeOps{directory: t.TempDir(), explicitDir: true, log: quietLog()}
	if _, got := ops.Who(theirs("another")); got != (client.Rights{}) {
		t.Errorf("without rules: %+v", got)
	}
}

func TestTwoPairedAppsEachGetTheirOwn(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog()}
	conns, err := ops.Connections(t.Context())
	if err != nil || len(conns) < 2 {
		t.Fatalf("%d systems: %v", len(conns), err)
	}
	side, err := pairing.OpenServer(t.TempDir(), "office")
	if err != nil {
		t.Fatal(err)
	}
	s, err := client.Start(client.Config{Ops: ops, Log: quietLog(), StateDir: t.TempDir(), Pair: side, PairListen: "127.0.0.1:0", ServerName: "Office"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	address := s.PairAddress().(*net.TCPAddr).String()

	// app pairs an app and returns its key's fingerprint and what asks the server for the systems.
	app := func(name string) (string, func() (int, string)) {
		t.Helper()
		id, err := pairing.LoadIdentity(filepath.Join(t.TempDir(), "app.pem"), name)
		if err != nil {
			t.Fatal(err)
		}
		code, _, err := side.NewCode("")
		if err != nil {
			t.Fatal(err)
		}
		server, err := pairing.Pair(t.Context(), id, name, address, code, "")
		if err != nil {
			t.Fatal(err)
		}
		c := &http.Client{Transport: pairing.Transport(id, server.Fingerprint, nil), Timeout: 10 * time.Second}
		t.Cleanup(c.CloseIdleConnections)
		return id.Fingerprint, func() (int, string) {
			t.Helper()
			res, err := c.Get("https://" + address + "/api/connections")
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res.StatusCode, string(b)
		}
	}
	priyas, priya := app("Priya's laptop")
	tomass, tomas := app("Tomas's laptop")
	_, another := app("Another laptop")
	for name, ask := range map[string]func() (int, string){"priya": priya, "another": another} {
		if code, got := ask(); code != 200 || !strings.Contains(got, conns[0].Name) || !strings.Contains(got, conns[1].Name) {
			t.Errorf("%s without rules: %d %s", name, code, got)
		}
	}

	signRulesFor(t, directory, 1, []contract.RulePerson{{ID: "priya", Name: "Priya Nair", Apps: []string{priyas}}, {ID: "tomas", Name: "Tomas Berg", Apps: []string{tomass}}},
		contract.Rule{Who: contract.RuleWho{Person: "priya"}, System: conns[0].Name, Level: contract.LevelLook},
		contract.Rule{Who: contract.RuleWho{Person: "tomas"}, System: conns[1].Name, Level: contract.LevelLook})
	if code, got := priya(); code != 200 || !strings.Contains(got, conns[0].Name) || strings.Contains(got, conns[1].Name) {
		t.Errorf("priya: %d %s", code, got)
	}
	if code, got := tomas(); code != 200 || !strings.Contains(got, conns[1].Name) || strings.Contains(got, conns[0].Name) {
		t.Errorf("tomas: %d %s", code, got)
	}
	if code, got := another(); code != http.StatusForbidden || strings.Contains(got, conns[0].Name) || strings.Contains(got, conns[1].Name) {
		t.Errorf("an app the rules don't name: %d %s", code, got)
	}
}
