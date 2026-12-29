// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// leavingModule is a system that hands over a person's files before it turns their account off.
// The step that turns it off does not say that it runs after a failure.
const leavingModule = `{"contract":1,"key":"KEY","name":"Example KEY","kind":"builtin","version":"1","language":11,
"actions":{"share":{"input_schema":{"type":"object","properties":{"id":{"type":"string"}}}},"disable":{"undo":"enable"},"enable":{},"delete":{"undo":false}},
"tasks":[{"key":"leaving","title":"Turn off their account","recipe":"someone_leaving","steps":[
  {"key":"files","title":"Hand over their files","action":"share","input":{"id":"input.person.id"}},
  {"key":"off","title":"Turn off the account","action":"disable","input":{"id":"input.person.id"}}LAST]}]}`

// leavingEngine has the task "Someone is leaving" over the systems drive and chat, where Ana
// and Omar have accounts. When waits is set, chat deletes the account 30 days later.
func leavingEngine(t *testing.T, waits bool) (*Engine, *fake) {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	e, f := newEngine(t, NewStore(t.TempDir(), env))
	var conns []Conn
	var snaps []*index.Snapshot
	for _, c := range [][2]string{{"c1", "drive"}, {"c2", "chat"}} {
		last := ""
		if waits && c[1] == "chat" {
			last = `,{"key":"gone","title":"Delete the account","action":"delete","input":{"id":"input.person.id"},"wait_days":30}`
		}
		m, err := contract.Parse([]byte(strings.NewReplacer("KEY", c[1], "LAST", last).Replace(leavingModule)))
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, Conn{Connection: local.Connection{ID: c[0], Name: c[1], Connector: c[1]}, C: fakeConn{m}})
		snaps = append(snaps, &index.Snapshot{Conn: c[0], ConnName: c[1], Connector: c[1], Accounts: []index.Account{
			{ID: c[1] + "-ana", Name: "Ana Popescu", Login: "ana.popescu", Email: "ana.popescu@example.org"},
			{ID: c[1] + "-omar", Name: "Omar Haddad", Login: "omar.haddad", Email: "omar.haddad@example.org"}}})
	}
	s := index.NewSearcher(snaps, nil)
	e.cfg.Conns = func() ([]Conn, error) { return conns, nil }
	e.cfg.Index = func(context.Context) (*index.Searcher, error) { return s, nil }
	return e, f
}

// failing makes the action fail in one connection, or for the input that holds a text.
func failing(e *Engine, f *fake, conn, action, holds string) {
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		inv := task.GetInvoke()
		if !task.GetDryRun() && inv.GetConnector() == conn && inv.GetAction() == action && strings.Contains(string(inv.GetInputJson()), holds) {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{}}}, "refused"
		}
		return f.run(ctx, task)
	}
}

func planOf(t *testing.T, e *Engine, id string, req Request) *Plan {
	t.Helper()
	p, err := e.Plan(context.Background(), id, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAnUnreadListOfPeopleBlocksItsSystem(t *testing.T) {
	entry := func(unread string) []index.SnapshotEntry {
		return []index.SnapshotEntry{{Kind: index.KindPerson, Unread: unread}}
	}
	for name, c := range map[string]struct {
		change func(*index.Searcher)
		why    string
	}{
		"never read":        {func(s *index.Searcher) { s.Snaps = s.Snaps[:1] }, "has not been read"},
		"another list only": {func(s *index.Searcher) { s.Snaps[1].Entries = entry("not_read") }, "has not been read"},
		"refused":           {func(s *index.Searcher) { s.Snaps[1].Entries = entry("permission_denied") }, "does not let incentru read"},
		"read":              {func(s *index.Searcher) { s.Snaps[1].Entries = entry("") }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			e, f := leavingEngine(t, false)
			conns, _ := e.cfg.Conns()
			for _, c := range conns {
				c.Module().Index = &contract.Index{Kinds: []contract.IndexKind{{Kind: index.KindPerson}}}
			}
			snaps := e.searcher(t.Context()).Snaps
			snaps[1].Accounts = nil
			s := index.NewSearcher(snaps, nil)
			c.change(s)
			e.cfg.Index = func(context.Context) (*index.Searcher, error) { return s, nil }

			for _, req := range []Request{{Inputs: map[string]any{"person": "ana.popescu@example.org"}},
				{Each: []Each{{Person: "ana.popescu@example.org"}}}} {
				p := planOf(t, e, "recipe:someone_leaving", req)
				b := p.Blocked()
				if c.why == "" {
					if len(b) != 0 {
						t.Fatalf("blocked: %v", b)
					}
					continue
				}
				if len(b) != 1 || !IsUnread(b[0]) || !strings.Contains(b[0].English(), c.why) || !strings.Contains(b[0].English(), "chat") {
					t.Fatalf("blocked: %v", b)
				}
				if _, err := e.Start(context.Background(), p.ID, By{}, p.At); err != ErrBlocked || len(f.changes()) != 0 {
					t.Fatalf("start: %v %v", err, f.changes())
				}
				req.Systems = map[string]bool{"chat": false}
				if b := planOf(t, e, "recipe:someone_leaving", req).Blocked(); len(b) != 0 {
					t.Fatalf("without chat: %v", b)
				}
			}
		})
	}
}

func TestATaskThatNeedsOnlyTheLoginRunsWithoutTheList(t *testing.T) {
	e, _ := leavingEngine(t, false)
	conns, _ := e.cfg.Conns()
	conns[0].Module().Index = &contract.Index{Kinds: []contract.IndexKind{{Kind: index.KindPerson}}}
	e.cfg.Index = func(context.Context) (*index.Searcher, error) { return index.NewSearcher(nil, nil), nil }
	req := Request{Inputs: map[string]any{"person": "ana.popescu"}, Systems: map[string]bool{"chat": false}}
	if b := planOf(t, e, "recipe:someone_leaving", req).Blocked(); len(b) != 0 {
		t.Fatalf("with a login: %v", b)
	}
	req.Inputs["person"] = "ana.popescu@example.org"
	if b := planOf(t, e, "recipe:someone_leaving", req).Blocked(); len(b) != 1 || !IsUnread(b[0]) {
		t.Fatalf("with an email address: %v", b)
	}
}

func TestDryRunProblemStopsAllSystems(t *testing.T) {
	e, f := leavingEngine(t, false)
	f.outs["disable"] = map[string]any{"problems": []string{"Account cannot be disabled."}}
	p := planOf(t, e, "recipe:someone_leaving", Request{Inputs: map[string]any{"person": "ana.popescu@example.org"}})
	if b := p.Blocked(); len(b) != 1 || b[0].English() != "The check found a problem in chat, drive. Fix it before you run the task." {
		t.Fatalf("blocked: %v", b)
	}
	if _, err := e.Start(context.Background(), p.ID, By{}, p.At); err != ErrBlocked {
		t.Fatalf("start: %v", err)
	}
	if changes := f.changes(); len(changes) != 0 {
		t.Fatalf("changed: %v", changes)
	}
}

func TestAFailureInOneSystemLeavesNoAccountOnInTheNext(t *testing.T) {
	e, f := leavingEngine(t, false)
	failing(e, f, "drive", "share", "")
	r := startPlan(t, e, planOf(t, e, "recipe:someone_leaving", Request{Inputs: map[string]any{"person": "ana.popescu@example.org"}}))
	want := []string{`share {"id":"chat-ana"}`, `disable {"id":"chat-ana"}`}
	if got := f.changes(); r.State != RunFailed || !r.Failed() || !slices.Equal(got, want) {
		t.Fatalf("%s: %v", r.State, got)
	}
	// In its own system, the failure still stops what comes after it.
	if a, b := stepOf(t, r.Plan, "drive/files"), stepOf(t, r.Plan, "drive/off"); a.State != StateFailed || b.State != StateSkipped {
		t.Fatalf("drive: %s, %s", a.State, b.State)
	}
}

func TestAFailureForOnePersonStopsOneSystemOfTheirs(t *testing.T) {
	e, f := leavingEngine(t, false)
	failing(e, f, "drive", "share", "ana")
	r := startPlan(t, e, planOf(t, e, "recipe:someone_leaving", Request{Each: people("ana.popescu@example.org", "omar.haddad@example.org")}))
	got := f.changes()
	for _, off := range []string{"chat-ana", "drive-omar", "chat-omar"} {
		if !slices.Contains(got, `disable {"id":"`+off+`"}`) {
			t.Errorf("%s was left on: %v", off, got)
		}
	}
	if r.State != RunFailed || len(got) != 6 {
		t.Fatalf("%s: %v", r.State, got)
	}
}

func TestAFailureDoesNotCancelWhatAnotherSystemWaitsFor(t *testing.T) {
	e, f := leavingEngine(t, true)
	told := make(chan bool, 2)
	e.cfg.Finished = func(r *Run) { told <- r.Failed() }
	failing(e, f, "drive", "share", "")
	r := startPlan(t, e, planOf(t, e, "recipe:someone_leaving", Request{Inputs: map[string]any{"person": "ana.popescu@example.org"}}))
	if r.State != RunWaiting || !r.Failed() || stepOf(t, r.Plan, "chat/off").State != StateDone {
		t.Fatalf("%s, failed %v: %v", r.State, r.Failed(), f.changes())
	}
	if !<-told {
		t.Fatal("the failure was not told while the run waits")
	}
	f.mu.Lock()
	f.now = f.now.AddDate(0, 0, 31)
	f.mu.Unlock()
	if err := e.Due(context.Background()); err != nil {
		t.Fatal(err)
	}
	r = wait(t, e, r.ID)
	want := []string{`share {"id":"chat-ana"}`, `disable {"id":"chat-ana"}`, `delete {"id":"chat-ana"}`}
	if got := f.changes(); r.State != RunFailed || !slices.Equal(got, want) {
		t.Fatalf("after the wait: %s, %v", r.State, got)
	}
}

func TestAnAccountIsMadeWhenAnotherSystemFails(t *testing.T) {
	e, f := joiningEngine(t, nil, NewMadePasswords())
	failing(e, f, "directory", "create", "")
	r := startPlan(t, e, planOf(t, e, joiningID, newHire("colleague", "omar.haddad@example.org")))
	if r.State != RunFailed || stepOf(t, r.Plan, "directory/create").State != StateFailed ||
		stepOf(t, r.Plan, "directory/groups").State != StateSkipped {
		t.Fatalf("%s: %v", r.State, f.changes())
	}
	if a, b := stepOf(t, r.Plan, "site/create"), stepOf(t, r.Plan, "site/groups"); a.State != StateDone || b.State != StateDone {
		t.Fatalf("site: %s, %s", a.State, b.State)
	}
}

func TestAStepOfAnOwnTaskGoesThroughAllItsSystems(t *testing.T) {
	e, f := leavingEngine(t, false)
	e.cfg.Own = NewOwnStore(t.TempDir(), nil)
	saveOwn(t, e, "bye", `{"name":"Goodbye","systems":{"drive":{"integration":"drive"},"chat":{"integration":"chat"}},
"inputs":[{"key":"who","label":"Who","type":"person","required":true}],"steps":[
{"key":"leave","recipe":"someone_leaving","systems":["drive","chat"],"input":{"person":{"ask":"who"}}},
{"key":"tell","system":"chat","action":"share","input":{"id":{"always":"x"}}}]}`)
	failing(e, f, "drive", "share", "")
	r := startPlan(t, e, planOwnTask(t, e, "bye", Request{Inputs: map[string]any{"who": "ana.popescu@example.org"}}))
	want := []string{`share {"id":"chat-ana"}`, `disable {"id":"chat-ana"}`}
	if got := f.changes(); r.State != RunFailed || !slices.Equal(got, want) {
		t.Fatalf("%s: %v", r.State, got)
	}
}
