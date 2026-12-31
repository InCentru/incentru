// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package ready_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/ready"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/tasks"
)

// Two invented integrations that book rooms. Their word, kind of work and watch topic are known to
// no code: the test shows that files are enough to bring them.
const (
	calendar = `{"contract":1,"key":"calendar","name":"Example Calendar","kind":"builtin","version":"1","language":28,
"actions":{"book":{"title":"Book","undo":"free"},"free":{"title":"Free"},"visits":{"title":"List visits","read_only":true}},
"watches":[{"key":"visits","title":"Visitors without a room","topic":"visitor_waiting","read":{"action":"visits","items":"out.visits"},"says":"{count} visitors have no room"}],
"tasks":[{"key":"book","title":"Book a meeting room","family":"rooms","for":["book_room"],
"inputs":[{"key":"room","label":"Which room","type":"text","required":true},{"key":"note","label":"Note","type":"text"}],
"steps":[{"key":"book","title":"Book the room","action":"book","input":{"name":"input.room"}}]}]}`
	doors = `{"contract":1,"key":"doors","name":"Example Doors","kind":"builtin","version":"1","language":28,
"actions":{"open":{"title":"Unlock","undo":"close"},"close":{"title":"Lock"}},
"tasks":[{"key":"let_in","title":"Unlock a room","family":"rooms","for":["book_room"],
"inputs":[{"key":"room","label":"Room","type":"text"},{"key":"minutes","label":"Minutes","type":"number","default":30}],
"steps":[{"key":"open","title":"Unlock the door","action":"open","input":{"door":"input.room","minutes":"input.minutes"}}]}]}`

	bookRoom = `{"version":2,"name":"Book a room","description":"Book a room and unlock its door.",
"inputs":[{"key":"room","label":"Room","help":"As it is on the door.","type":"text","required":true}],
"steps":[{"key":"book","every":"book_room","work":["rooms"],"input":{"room":{"ask":"room"}}}],
"when":[{"key":"room_for_visitor","name":"A room for every visitor","description":"When a visitor has no room, books one.",
"on":{"found":{"watches":["visitor_waiting"],"every":"1h"}},"asks":[{"key":"room","label":"Room","type":"text","required":true}],"input":{"room":"input.room"}}]}`
	roomWords = `{"tasks":[{"key":"book_room","title":"Book a room","family":"rooms","inputs":[{"key":"room","label":"Room","type":"text","required":true}]}],
"work":[{"key":"rooms","title":"Rooms"}],"watches":[{"key":"visitor_waiting","title":"When a visitor has no room"}]}`
)

type conn struct{ m *contract.Module }

func (c conn) Manifest() connector.Manifest {
	var as []connector.Action
	for k, a := range c.m.Actions {
		as = append(as, connector.Action{Key: k, ReadOnly: a.ReadOnly})
	}
	return connector.Manifest{Key: c.m.Key, Actions: as}
}
func (c conn) Invoke(context.Context, connector.Call) (map[string]any, error) { return nil, nil }
func (c conn) Module() *contract.Module                                       { return c.m }

func TestATaskBroughtByFilesAlone(t *testing.T) {
	for name, words := range map[string]string{"with its word described": roomWords, "without": ""} {
		t.Run(name, func(t *testing.T) {
			fsys := fstest.MapFS{"tasks/book_room/task.json": {Data: []byte(bookRoom)},
				"tasks/book_room/about.json": {Data: []byte(`{"version":"1.0.0","family":"rooms"}`)}}
			if words != "" {
				fsys["words.json"] = &fstest.MapFile{Data: []byte(words)}
			}
			set, err := ready.Load(fsys)
			if err != nil {
				t.Fatal(err)
			}
			broughtByFiles(t, set)
		})
	}
}

func broughtByFiles(t *testing.T, set *ready.Set) {
	var conns []tasks.Conn
	for _, raw := range []string{calendar, doors} {
		m, err := contract.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, tasks.Conn{Connection: local.Connection{ID: "c-" + m.Key, Name: m.Key, Connector: m.Key}, C: conn{m}})
	}
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var calls []string
	run := func(_ context.Context, x *agentv2.Task) (*agentv2.Result, string) {
		inv, out := x.GetInvoke(), map[string]any{}
		mu.Lock()
		defer mu.Unlock()
		if inv.GetAction() == "visits" {
			out["visits"] = []any{map[string]any{"id": "v1", "name": "A visit"}}
		} else if !x.GetDryRun() {
			calls = append(calls, inv.GetAction()+" "+string(inv.GetInputJson()))
		}
		raw, _ := json.Marshal(out)
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
	}
	// made waits for n changes and gives them.
	made := func(n int) []string {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			mu.Lock()
			got := slices.Sorted(slices.Values(calls))
			mu.Unlock()
			if len(got) >= n || time.Now().After(end) {
				return got
			}
		}
	}
	dir := t.TempDir()
	e := tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return conns, nil }, Run: run, Store: tasks.NewStore(dir, env),
		Ready: func() *ready.Set { return set }})

	defs, err := e.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(defs, func(d tasks.Def) bool { return d.ID == "recipe:book_room" })
	if i < 0 || strings.Join(defs[i].Systems(), " ") != "calendar doors" || defs[i].Title != "Book a room" || defs[i].Inputs[0].Help != "As it is on the door." {
		t.Fatalf("listed: %d %+v", i, defs)
	}
	if slices.ContainsFunc(defs, func(d tasks.Def) bool { return d.ID == "job:book_room" }) {
		t.Fatal("the word is there twice")
	}
	p, err := e.Plan(t.Context(), "recipe:book_room", tasks.Request{Inputs: map[string]any{"room": "Blue"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(t.Context(), p.ID, tasks.By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(made(2), "; "); got != `book {"name":"Blue"}; open {"door":"Blue","minutes":30}` {
		t.Fatalf("ran: %s", got)
	}
	// A run is over a moment after its last call.
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, _, err = e.Undo(t.Context(), r.ID, nil, false); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal(err)
		}
	}
	if got := strings.Join(made(4), "; "); !strings.Contains(got, "close ") || !strings.Contains(got, "free ") {
		t.Fatalf("undone: %s", got)
	}

	re := routines.New(routines.Config{State: dir, Env: env, Tasks: e, Index: func() *index.Store { return nil }})
	if !slices.ContainsFunc(re.Watches(t.Context()), func(w routines.WatchInfo) bool { return w.Topic == "visitor_waiting" }) {
		t.Fatal("the watch is not offered")
	}
	on, err := re.FromReady(t.Context(), "room_for_visitor", map[string]any{"room": "Green"})
	if err != nil {
		t.Fatal(err)
	}
	it, err := re.Get(on.ID)
	if err != nil || !it.On || it.Do[0].Task.ID != "recipe:book_room" || it.Inputs["room"] != "Green" {
		t.Fatalf("its routine: %+v %v", it, err)
	}
	if len(re.EnabledChecks(t.Context(), "en", nil)["visitor_waiting"]) != 1 {
		t.Fatal("the new topic is not among the checks")
	}
}
