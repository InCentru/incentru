// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

const (
	staffModule = `{"contract":1,"key":"staff","name":"Staff","kind":"builtin","version":"1","language":14,
"actions":{"set":{"undo":false},"off":{"undo":"on"},"on":{},"groups":{}},
"tasks":[
  {"key":"reset","title":"Reset it","job":"set_password","inputs":[{"key":"person","label":"Who","type":"person","required":true},
    {"key":"password","label":"New password","type":"password","required":true}],
   "steps":[{"key":"set","title":"Set it","action":"set","input":{"id":"input.person.id","password":"input.password"}}]},
  {"key":"change_groups","title":"Groups","inputs":[{"key":"person","label":"Who","type":"person","required":true},
    {"key":"add","label":"Add","type":"group"}],
   "steps":[{"key":"add","title":"Add","action":"groups","input":{"id":"input.person.id","group":"input.add.id"}}]},
  {"key":"leaving","title":"Turn off the account","recipe":"someone_leaving",
   "steps":[{"key":"off","title":"Turn off","action":"off","input":{"id":"input.person.id"}}]}]}`
	blogModule = `{"contract":1,"key":"blog","name":"Blog","kind":"builtin","version":"1","language":7,
"actions":{"set":{"undo":false},"groups":{}},
"tasks":[
  {"key":"new_password","title":"A new password","inputs":[{"key":"person","label":"Who","type":"person","required":true},
    {"key":"password","label":"New password","type":"password","required":true}],
   "steps":[{"key":"set","title":"Set it","action":"set","input":{"id":"input.person.id","password":"input.password"}}]},
  {"key":"change_groups","title":"Groups","inputs":[{"key":"person","label":"Who","type":"person","required":true},
    {"key":"add_to","label":"Add","type":"group"},{"key":"remove_from","label":"Remove","type":"group"}],
   "steps":[{"key":"add","title":"Add","action":"groups","input":{"id":"input.person.id","group":"input.add_to.id"}}]}]}`
)

type jobCall struct{ conn, action, input string }

func newJobs(t *testing.T, store *Store) (*Engine, func() []jobCall) {
	t.Helper()
	var mu sync.Mutex
	var calls []jobCall
	var conns []Conn
	var snaps []*index.Snapshot
	for i, m := range []string{staffModule, blogModule, blogModule} {
		mod, err := contract.Parse([]byte(m))
		if err != nil {
			t.Fatal(err)
		}
		id, name := []string{"c1", "c2", "c3"}[i], []string{"staff", "blog", "news"}[i]
		conns = append(conns, Conn{Connection: local.Connection{ID: id, Name: name, Connector: mod.Key}, C: fakeConn{mod}})
		snaps = append(snaps, &index.Snapshot{Conn: id, ConnName: name,
			Accounts: []index.Account{{ID: "mei-" + id, Name: "Mei Chen", Email: "mei@example.org"}},
			Groups:   []index.Group{{ID: "editors-" + id, Name: "Editors"}}})
	}
	e := New(Config{Store: store, Conns: func() ([]Conn, error) { return slices.Clone(conns), nil },
		Index: func(context.Context) (*index.Searcher, error) { return index.NewSearcher(snaps, nil), nil },
		Run: func(_ context.Context, x *agentv2.Task) (*agentv2.Result, string) {
			if inv := x.GetInvoke(); !x.GetDryRun() {
				mu.Lock()
				calls = append(calls, jobCall{inv.GetConnection().GetId(), inv.GetAction(), string(inv.GetInputJson())})
				mu.Unlock()
			}
			return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(`{}`)}}}, ""
		}})
	return e, func() []jobCall {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(calls)
		slices.SortFunc(out, func(a, b jobCall) int { return strings.Compare(a.conn, b.conn) })
		return out
	}
}

func TestTheSameJobInSeveralSystemsIsOneTask(t *testing.T) {
	e, _ := newJobs(t, nil)
	ctx := context.Background()
	defs, err := e.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var once []string
	for _, d := range Once(defs) {
		once = append(once, d.ID)
	}
	for id, want := range map[string]bool{"job:set_password": true, "job:change_groups": true, "recipe:someone_leaving": true,
		"task:staff:reset": false, "task:blog:new_password": false, "every:blog:change_groups": false, "task:staff:leaving": false} {
		if slices.Contains(once, id) != want {
			t.Errorf("%s listed: %v, want %v: %v", id, !want, want, once)
		}
	}
	// Ids kept in a routine or a file go on working.
	for _, id := range []string{"task:staff:reset", "every:blog:change_groups", "task:staff:leaving"} {
		if _, err := e.Def(ctx, id); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	d, err := e.Def(ctx, "job:set_password")
	if err != nil || d.Module() != nil || !slices.Equal(d.Systems(), []string{"blog", "news", "staff"}) {
		t.Fatalf("job: %+v %v", d.Systems(), err)
	}
}

func TestAJobRunsOnlyWhereItWasChosen(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	e, calls := newJobs(t, NewStore(dir, env))
	ctx := context.Background()
	in := map[string]any{"person": "mei@example.org", "password": "Tr1cky-Secret"}
	var bad *InputError
	if _, err := e.Plan(ctx, "job:set_password", Request{Inputs: in}, nil); !errors.As(err, &bad) || !strings.Contains(bad.Error(), "blog, news, staff") {
		t.Fatalf("nobody chose the systems: %v", err)
	}
	p, err := e.Plan(ctx, "job:set_password", Request{Inputs: in, Only: []string{"c1", "c2"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); r.State != RunDone {
		t.Fatalf("run: %s", r.State)
	}
	got := calls()
	if len(got) != 2 || got[0].conn != "c1" || got[1].conn != "c2" || !strings.Contains(got[0].input, "mei-c1") ||
		!strings.Contains(got[1].input, "mei-c2") || !strings.Contains(got[1].input, "Tr1cky-Secret") {
		t.Fatalf("calls: %+v", got)
	}
	files, _ := filepath.Glob(filepath.Join(dir, Dir, "runs", "*"))
	kept := 0
	for _, name := range files {
		if strings.HasSuffix(name, ".lock") {
			continue
		}
		b, _ := os.ReadFile(name)
		_, plain, err := env.Get(strings.TrimSpace(string(b)))
		if err != nil || strings.Contains(plain, "Tr1cky-Secret") {
			t.Fatalf("the run keeps the password: %v", err)
		}
		kept++
	}
	if raw, _ := json.Marshal(r); kept == 0 || strings.Contains(string(raw), "Tr1cky-Secret") {
		t.Fatalf("the finished run has the password, or was not kept (%d)", kept)
	}
}

func TestAJobFillsInWhatEachSystemCallsIt(t *testing.T) {
	e, calls := newJobs(t, nil)
	ctx := context.Background()
	in := map[string]any{"person": "mei@example.org", "add_to": "Editors"}
	p, err := e.Plan(ctx, "job:change_groups", Request{Inputs: in, Only: []string{"c1", "c2"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Systems {
		if s.LeftOut != nil {
			t.Fatalf("%s left out: %s", s.Conn, s.LeftOut.English())
		}
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, e, r.ID)
	if got := calls(); len(got) != 2 || !strings.Contains(got[0].input, "editors-c1") || !strings.Contains(got[1].input, "editors-c2") {
		t.Fatalf("calls: %+v", got)
	}
	// One system has no way to take somebody out of a group here, and says so.
	in["remove_from"] = "Editors"
	if p, err = e.Plan(ctx, "job:change_groups", Request{Inputs: in, Only: []string{"c1", "c2"}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Systems {
		if (s.LeftOut != nil) != (s.Conn == "staff") {
			t.Errorf("%s left out: %+v", s.Conn, s.LeftOut)
		}
	}
}

// The integrations that come with incentru, as somebody with a directory, a website, a shop and a
// helpdesk has them.
func TestNoJobIsListedTwice(t *testing.T) {
	var conns []Conn
	for i, key := range []string{"ldap", "website", "wordpress", "woocommerce", "freshdesk"} {
		b, err := os.ReadFile(filepath.Join("..", "connector", "modules", key, "connector.json"))
		if err != nil {
			t.Fatal(err)
		}
		m, err := contract.Parse(b)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, Conn{Connection: local.Connection{ID: "c" + string(rune('1'+i)), Name: key, Connector: key}, C: fakeConn{m}})
	}
	defs, err := New(Config{Conns: func() ([]Conn, error) { return conns, nil }}).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	jobs, titles := map[string]string{}, map[string]string{}
	for _, d := range Once(defs) {
		job := ""
		if d.Job != nil {
			job = d.Job.Key
		} else if len(d.Parts) == 1 && !d.Recipe {
			job = contract.JobOf(d.Parts[0].Task)
		}
		if job != "" && jobs[job] != "" {
			t.Errorf("%s and %s are the same job", jobs[job], d.ID)
		}
		if titles[d.Title] != "" {
			t.Errorf("%s and %s have the same title", titles[d.Title], d.ID)
		}
		if d.Joins != "" {
			t.Errorf("%s is a part of %s", d.ID, d.Joins)
		}
		jobs[job], titles[d.Title] = d.ID, d.ID
	}
	if jobs[contract.JobSetPassword] != "job:set_password" {
		t.Errorf("setting a password is %q", jobs[contract.JobSetPassword])
	}
}
