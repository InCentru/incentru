// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const everyModule = `{"contract":1,"key":"site","name":"Example Site","kind":"builtin","version":"1","language":9,"category":"website",
"actions":{"look":{"read_only":true},"clean":{"undo":"dirty"},"dirty":{},"refund":{"undo":false}},
"tasks":[
  {"key":"up","title":"Is it up?","steps":[{"key":"look","title":"Look","action":"look",
    "show":{"label":"Answer","rows":"[out]","columns":[{"label":"Up","value":"out.up"}]}}]},
  {"key":"clean","title":"Clean up","steps":[{"key":"clean","title":"Clean up","action":"clean"}]},
  {"key":"refund","title":"Refund","inputs":[{"key":"order","label":"Order","type":"order","required":true}],
   "steps":[{"key":"refund","title":"Refund","action":"refund","input":{"id":"input.order.id"}}]},
  {"key":"visits","title":"Visits","recipe":"report","steps":[{"key":"look","title":"Look","action":"look",
    "show":{"label":"Visits","rows":"[out]","columns":[{"label":"Up","value":"out.up"}]}}]}
]}`

// sites are connections of one module that can grow, and what was called on each.
type sites struct {
	mu     sync.Mutex
	conns  []Conn
	called map[string][]string
	broken string
}

func newSites(t *testing.T, n int, cfg Config) (*Engine, *sites) {
	t.Helper()
	m, err := contract.Parse([]byte(everyModule))
	if err != nil {
		t.Fatal(err)
	}
	s := &sites{called: map[string][]string{}}
	for i := range n {
		s.conns = append(s.conns, Conn{Connection: local.Connection{ID: fmt.Sprintf("c%d", i+1), Name: fmt.Sprintf("site-%d", i+1), Connector: "site"}, C: fakeConn{m}})
	}
	cfg.Conns = func() ([]Conn, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return slices.Clone(s.conns), nil
	}
	cfg.Run = func(_ context.Context, t *agentv2.Task) (*agentv2.Result, string) {
		inv, on := t.GetInvoke(), ""
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, c := range s.conns {
			if c.ID == inv.GetConnection().GetId() {
				on = c.Name
			}
		}
		if !t.GetDryRun() {
			s.called[inv.GetAction()] = append(s.called[inv.GetAction()], on)
		}
		if on == s.broken && inv.GetAction() == "clean" && !t.GetDryRun() {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Message: "no room left"}}}}, ""
		}
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(`{"up":"yes"}`)}}}, ""
	}
	return New(cfg), s
}

func (s *sites) on(action string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.called[action])
	slices.Sort(out)
	return out
}

func listed(t *testing.T, e *Engine) []string {
	t.Helper()
	defs, err := e.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range defs {
		ids = append(ids, d.ID)
	}
	return ids
}

func TestATaskIsOfferedOnSeveralSystemsOfAKind(t *testing.T) {
	one, _ := newSites(t, 1, Config{})
	if ids := listed(t, one); slices.ContainsFunc(ids, func(id string) bool { return strings.HasPrefix(id, PrefixEvery) }) {
		t.Errorf("one system has a task for several: %v", ids)
	}
	e, _ := newSites(t, 3, Config{})
	ids := listed(t, e)
	for id, want := range map[string]bool{"every:site:up": true, "every:site:clean": true, "every:site:refund": false,
		"every:site:visits": false, "task:site-2:up": true, "task:site-2:refund": true} {
		if slices.Contains(ids, id) != want {
			t.Errorf("%s listed: %v, want %v", id, !want, want)
		}
	}
	d, err := e.Def(context.Background(), "every:site:up")
	if err != nil || len(d.Parts) != 3 || !d.Alone() || d.Module() == nil {
		t.Fatalf("def: %v %+v", err, d)
	}
	if _, err := e.Def(context.Background(), "every:site:refund"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a task about one order is there for several systems: %v", err)
	}
	defs, _ := e.List(context.Background())
	if c := Covered(defs); c["task:site-3:up"] != "every:site:up" || c["task:site-3:refund"] != "" {
		t.Errorf("covered: %v", c)
	}
}

func TestATaskRunsOnlyOnTheSystemsChosen(t *testing.T) {
	e, s := newSites(t, 5, Config{})
	ctx := context.Background()
	only := []string{"c2", "c4"}
	// A system added after the person chose is not one they chose.
	s.mu.Lock()
	more := s.conns[0]
	more.ID, more.Name = "c9", "site-9"
	s.conns = append(s.conns, more)
	s.mu.Unlock()
	p, err := e.Plan(ctx, "every:site:clean", Request{Only: only, Systems: map[string]bool{"site-1": true, "site-9": true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Systems) != 2 || p.Systems[0].Conn != "site-2" || p.Systems[1].Conn != "site-4" {
		t.Fatalf("systems: %+v", p.Systems)
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, e, r.ID)
	if got := s.on("clean"); !slices.Equal(got, []string{"site-2", "site-4"}) {
		t.Errorf("it ran on %v", got)
	}
	for _, none := range [][]string{{}, {"gone"}} {
		var in *InputError
		if _, err := e.Plan(ctx, "every:site:clean", Request{Only: none}, nil); !errors.As(err, &in) {
			t.Errorf("only %v: %v", none, err)
		}
	}
	if p, err := e.Plan(ctx, "task:site-1:clean", Request{Only: only}, nil); err == nil {
		t.Errorf("a task of another system ran: %+v", p.Systems)
	}
}

func TestOneSystemThatFailsLeavesTheOthersDone(t *testing.T) {
	e, s := newSites(t, 4, Config{})
	s.broken = "site-3"
	ctx := context.Background()
	p, err := e.Plan(ctx, "every:site:clean", Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	r = wait(t, e, r.ID)
	if !r.Failed() {
		t.Error("the run does not say something failed")
	}
	for _, sys := range r.Plan.Systems {
		want := StateDone
		if sys.Conn == "site-3" {
			want = StateFailed
		}
		if got := sys.Steps[0].Items[0].State; got != want {
			t.Errorf("%s: %s, want %s", sys.Conn, got, want)
		}
	}
	if _, _, err := e.Undo(ctx, r.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	if got := s.on("dirty"); !slices.Equal(got, []string{"site-1", "site-2", "site-4"}) {
		t.Errorf("undone on %v", got)
	}
}

func TestAnswersOfSeveralSystemsAreOneTable(t *testing.T) {
	e, _ := newSites(t, 12, Config{})
	p, err := e.Plan(context.Background(), "every:site:up", Request{}, nil)
	if err != nil || !p.Report || !p.OnEach() {
		t.Fatalf("plan: %v %+v", err, p)
	}
	got := p.Together()
	if len(got) != 1 || !slices.Equal(got[0].Columns, []string{"System", "Up"}) || len(got[0].Rows) != 12 {
		t.Fatalf("together: %+v", got)
	}
	for i, row := range got[0].Rows {
		if row[0] != p.Systems[i].Conn || row[1] != "yes" {
			t.Errorf("row %d: %v, for %s", i, row, p.Systems[i].Conn)
		}
	}
}

func TestSentencesOfSeveralSystemsStayAboveTheirTable(t *testing.T) {
	step := func(sh *Shown) []*Step { return []*Step{{Key: "look", Items: []*Item{{Shown: sh}}}} }
	table := func(says string) *Shown {
		return &Shown{Label: "Orders", Says: []string{says}, Columns: []string{"Orders"}, Rows: [][]string{{"3"}}}
	}
	p := &Plan{Systems: []*System{
		{Conn: "shop-1", Steps: step(table("Shop-1 has three orders."))},
		{Conn: "shop-2", Steps: step(table("All orders shipped."))},
	}}
	says := []string{"Shop-1 has three orders.", "shop-2: All orders shipped."}
	if got := p.Together(); len(got) != 1 || !slices.Equal(got[0].Says, says) || len(got[0].Rows) != 2 {
		t.Fatalf("together: %+v", got)
	}
	for _, s := range p.Systems {
		s.Steps[0].Items[0].Shown.Columns, s.Steps[0].Items[0].Shown.Rows = nil, nil
	}
	if got := p.Together(); len(got) != 1 || !slices.Equal(got[0].Says, says) || got[0].Columns != nil || got[0].Rows != nil {
		t.Fatalf("only sentences: %+v", got)
	}
	if got := sections(p); len(got) != 2 || len(got[0].Says) != 1 || got[0].Figures != nil {
		t.Fatalf("report: %+v", got[0])
	}
}

func TestAReportOfSomeSystemsLeavesOutThePeopleOfTheOthers(t *testing.T) {
	at := time.Date(2026, 2, 3, 10, 0, 0, 0, time.Local)
	added := func(conn, name string, at time.Time) index.Event {
		return index.Event{Time: at, Conn: conn, ConnName: conn, Kind: index.Added, Item: index.EventItem{Kind: index.KindPerson, Title: name}}
	}
	events := []index.Event{added("c1", "Ana Pop", at), added("c3", "Dan Ionescu", at), added("c3", "Mei Chen", at.AddDate(0, -1, 0))}
	person := []index.Account{{ID: "1", Name: "Somebody"}}
	e, _ := newSites(t, 3, Config{
		Now: func() time.Time { return time.Date(2026, 3, 2, 9, 0, 0, 0, time.Local) },
		Events: func(from, to time.Time) []index.Event {
			return slices.DeleteFunc(slices.Clone(events), func(ev index.Event) bool { return ev.Time.Before(from) || !ev.Time.Before(to) })
		},
		Index: func(context.Context) (*index.Searcher, error) {
			return index.NewSearcher([]*index.Snapshot{{Conn: "c1", ConnName: "site-1", Accounts: person}, {Conn: "c3", ConnName: "site-3", Accounts: person}}, nil), nil
		},
	})
	ctx := context.Background()
	p, err := e.Plan(ctx, "recipe:report", Request{Only: []string{"c1", "c2"}, Inputs: map[string]any{"period": "last_month"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := e.Report(ctx, p)
	text := r.Text("en", nil)
	if !strings.Contains(text, "Ana Pop") || !strings.Contains(text, "site-2") {
		t.Errorf("the report lacks its own systems:\n%s", text)
	}
	for _, other := range []string{"site-3", "c3", "Dan Ionescu", "Mei Chen"} {
		if strings.Contains(text, other) {
			t.Errorf("the report has %q of another system:\n%s", other, text)
		}
	}
	people := r.Sections[len(r.Sections)-1]
	if f := people.Figures[0]; f.Value != "1" || f.Was != "0" {
		t.Errorf("joined: %+v", f)
	}
	if p, err = e.Plan(ctx, "recipe:report", Request{Only: []string{"c2"}, Inputs: map[string]any{"period": "last_month"}}, nil); err != nil {
		t.Fatal(err)
	}
	if text := e.Report(ctx, p).Text("en", nil); strings.Contains(text, "People") {
		t.Errorf("a system without people has a section about them:\n%s", text)
	}
}

func TestWhoIsAnAdministrator(t *testing.T) {
	yes, last := true, time.Date(2026, 2, 1, 12, 0, 0, 0, time.Local)
	e, s := newSites(t, 3, Config{Index: func(context.Context) (*index.Searcher, error) {
		return index.NewSearcher([]*index.Snapshot{
			{Conn: "c1", ConnName: "site-1", Accounts: []index.Account{
				{ID: "2", Name: "Mei Chen", Login: "mei", Roles: []string{"administrator"}},
				{ID: "1", Name: "Ana Pop", Email: "ana@example.org", Admin: true, TwoStep: &yes, LastSignIn: last},
				{ID: "3", Name: "Dan Ionescu"},
				{ID: "4", Name: "Old Admin", Admin: true, Off: true}}},
			{Conn: "c2", ConnName: "site-2", Accounts: []index.Account{{ID: "1", Name: "Jonas Weber", NotKnown: []string{"admin"}}}},
		}, nil), nil
	}})
	ctx := context.Background()
	if !slices.Contains(listed(t, e), "recipe:administrators") {
		t.Fatal("the question is not offered")
	}
	p, err := e.Plan(ctx, "recipe:administrators", Request{}, nil)
	if err != nil || !p.Report || len(p.Systems) != 2 {
		t.Fatalf("plan: %v %+v", err, p)
	}
	rows := p.Together()[0].Rows
	want := [][]string{{"site-1", "Ana Pop", "ana@example.org", "", "", "✓", "2026-02-01"}, {"site-1", "Mei Chen", "", "mei", "administrator", "–", "–"}}
	if len(rows) != 2 || !slices.Equal(rows[0], want[0]) || !slices.Equal(rows[1], want[1]) {
		t.Errorf("rows: %v", rows)
	}
	if out := p.Systems[1].LeftOut; out == nil || !strings.Contains(out.English(), "site-2 does not say") {
		t.Errorf("a system that does not say who is one: %+v", p.Systems[1])
	}
	if len(s.on("look")) != 0 {
		t.Error("it asked the systems")
	}
	none, _ := newSites(t, 3, Config{})
	if slices.Contains(listed(t, none), "recipe:administrators") {
		t.Error("the question is offered without a list of people")
	}
}
