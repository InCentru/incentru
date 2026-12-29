// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/index"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
)

// ruled is newEngine under rules, for the connection "directory" with the id c1.
func ruled(t *testing.T, store *Store, rs ...contract.Rule) (*Engine, *fake, func(...contract.Rule)) {
	t.Helper()
	e, f := newEngine(t, store)
	set := rulesOn(e)
	set(rs...)
	return e, f, set
}

// rulesOn puts e under rules for its first system. set changes them.
func rulesOn(e *Engine) (set func(...contract.Rule)) {
	conns, _ := e.cfg.Conns()
	sys := contract.RuleSystem{ID: conns[0].ID, Name: conns[0].Name, Integration: "dir", Version: "1", Actions: map[string]contract.ActionDoes{}}
	for k, a := range conns[0].Module().Actions {
		sys.Actions[k] = contract.DoesChange
		if a.ReadOnly {
			sys.Actions[k] = contract.DoesLook
		}
	}
	source := rules.Fixed(nil, "")
	e.cfg.Rules = source
	return func(rs ...contract.Rule) {
		source.Set(&contract.RulesDocument{Groups: []contract.RuleGroup{{ID: "leads", Name: "Leads"}},
			People:  []contract.RulePerson{{ID: "priya", Name: "Priya Nair"}, {ID: "tomas", Name: "Tomas Berg", Groups: []string{"leads"}}},
			Systems: []contract.RuleSystem{sys}, Rules: rs}, "")
	}
}

func rule(level contract.RuleLevel, actions ...string) contract.Rule {
	return contract.Rule{Who: contract.RuleWho{Person: "priya"}, System: "c1", Level: level, Actions: actions}
}

func refusals(f *fake) (out []activity.Entry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.entries {
		if e.RefusedBy == activity.RefusedByRules {
			out = append(out, e)
		}
	}
	return out
}

const follow = "task:directory:follow" // finds, disables, updates

func TestATaskWithOneForbiddenStepDoesNothingAtAll(t *testing.T) {
	e, f, set := ruled(t, nil, rule(contract.LevelChange, "find", "disable"))
	ctx := rules.As(t.Context(), "priya")
	req := Request{Inputs: map[string]any{"who": "ana"}, By: By{Tool: "x"}}
	if _, err := e.Plan(ctx, follow, req, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("planned with a forbidden step: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("called %v", f.calls)
	}
	if r := refusals(f); len(r) != 1 || r[0].Action != "update" || r[0].Connection != "directory" || r[0].Person != "priya" || !r[0].Refused || r[0].OK {
		t.Errorf("logged %+v", r)
	}
	defs, err := e.List(ctx)
	if err != nil || slices.ContainsFunc(defs, func(d Def) bool { return d.ID == follow }) {
		t.Errorf("the list offers it: %v", err)
	}

	// The rule goes between the check and the start.
	set(rule(contract.LevelChange))
	p, err := e.Plan(ctx, follow, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	set(rule(contract.LevelChange, "find", "disable"))
	var no *RulesError
	if _, err := e.Start(ctx, p.ID, By{}, time.Time{}); !errors.As(err, &no) || !strings.Contains(err.Error(), "directory") {
		t.Errorf("started: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("called %v", f.calls)
	}
	// With the rule back the same plan runs.
	set(rule(contract.LevelChange))
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); r.State != RunDone || r.By.Who.Person != "priya" || len(f.changes()) != 2 {
		t.Errorf("run %s by %+v: %v", r.State, r.By.Who, f.changes())
	}
}

func TestNobodyAndAHiddenSystemGetNoTasks(t *testing.T) {
	e, f, set := ruled(t, nil, rule(contract.LevelChange))
	for who, ctx := range map[string]context.Context{"nobody": t.Context(), "tomas": rules.As(t.Context(), "tomas")} {
		defs, err := e.List(ctx)
		if err != nil || len(defs) != 0 {
			t.Errorf("%s: %d tasks, %v", who, len(defs), err)
		}
		if _, err := e.Plan(ctx, follow, Request{Inputs: map[string]any{"who": "ana"}}, nil); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", who, err)
		}
	}
	set(rule(contract.LevelNothing))
	if cs, _ := e.Conns(rules.As(t.Context(), "priya")); len(cs) != 0 {
		t.Error("a system with the level nothing is there")
	}
	if len(f.calls) != 0 {
		t.Errorf("called %v", f.calls)
	}
}

func TestAStepSwitchedOffNeedsNoRule(t *testing.T) {
	e, _, _ := ruled(t, nil, rule(contract.LevelChange, "disable", "delete"))
	ctx := rules.As(t.Context(), "priya")
	d, err := e.Def(ctx, "task:directory:out")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.mayPlan(ctx, d, Request{}); err == nil {
		t.Error("the optional step is on and allowed")
	}
	if us, _, err := e.mayPlan(ctx, d, Request{Steps: map[string]bool{"directory/leave": false}}); err != nil || len(us) != 2 {
		t.Errorf("with it off: %v %v", us, err)
	}
}

func TestARunWaitsForSomebodyElsesOK(t *testing.T) {
	ask := rule(contract.LevelAsk)
	ask.OK = []contract.RuleWho{{Group: "leads"}}
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	st := NewStore(t.TempDir(), env)
	e, f, set := ruled(t, st, ask)
	ctx := rules.As(t.Context(), "priya")
	plan := func() *Plan {
		t.Helper()
		p, err := e.Plan(ctx, follow, Request{Inputs: map[string]any{"who": "ana"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := plan()
	if len(p.Needs) != 1 || p.Needs[0].Self {
		t.Fatalf("needs %+v", p.Needs)
	}
	var needs *NeedsOKError
	if _, err := e.Start(ctx, p.ID, By{OK: []string{"priya"}}, time.Time{}); !errors.As(err, &needs) {
		t.Fatalf("started with her own OK: %v", err)
	}
	until := e.cfg.Now().Add(24 * time.Hour)
	r, err := e.Ask(ctx, p.ID, By{}, time.Time{}, until)
	if err != nil || r.State != RunAsked {
		t.Fatalf("%+v %v", r, err)
	}
	if err := e.Due(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.Get(r.ID); got.State != RunAsked || len(f.changes()) != 0 {
		t.Fatalf("it is %s before the OK", got.State)
	}
	if err := e.Allow(r.ID, []string{"tomas"}); err != nil {
		t.Fatal(err)
	}
	if err := e.Due(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, e, r.ID); got.State != RunDone || len(f.changes()) != 2 {
		t.Errorf("after the OK it is %s: %v", got.State, f.changes())
	}
	if err := e.Allow(r.ID, []string{"tomas"}); !errors.Is(err, ErrNotAsked) {
		t.Errorf("a second OK: %v", err)
	}

	// The rule ends after the OK, the OK is refused, or it never comes.
	for name, end := range map[string]func(id string){
		"the rule ended": func(id string) {
			if err := e.Allow(id, []string{"tomas"}); err != nil {
				t.Error(err)
			}
			set(rule(contract.LevelLook))
		},
		"somebody who may not gave it": func(id string) { _ = e.Allow(id, []string{"priya"}) },
		"rejected":                     func(id string) { _ = e.Reject(t.Context(), id) },
		"too late": func(string) {
			f.mu.Lock()
			f.now = f.now.Add(25 * time.Hour)
			f.mu.Unlock()
		},
	} {
		set(ask)
		p := plan()
		r, err := e.Ask(ctx, p.ID, By{}, time.Time{}, e.cfg.Now().Add(24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		before := len(f.changes())
		end(r.ID)
		if err := e.Due(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := wait(t, e, r.ID); !got.Over() || got.State == RunDone || got.Why == nil || len(f.changes()) != before {
			t.Errorf("%s: it is %s, why %v", name, got.State, got.Why)
		}
	}
}

func TestARunKeepsToTheRulesOfWhoStartedIt(t *testing.T) {
	e, _, _ := ruled(t, nil, rule(contract.LevelChange))
	var seen []rules.Caller
	run := e.cfg.Run
	e.cfg.Run = func(ctx context.Context, tk *agentv2.Task) (*agentv2.Result, string) {
		seen = append(seen, rules.From(ctx))
		return run(ctx, tk)
	}
	ctx := rules.As(t.Context(), "priya")
	p, err := e.Plan(ctx, follow, Request{Inputs: map[string]any{"who": "ana"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Whatever a request says about who asks doesn't count.
	r, err := e.Start(ctx, p.ID, By{Who: rules.Caller{Machine: true}}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, e, r.ID)
	for _, c := range seen {
		if c != (rules.Caller{Person: "priya"}) {
			t.Errorf("a call by %+v", c)
		}
	}
}

// endsAfter ends the rule once n changes were made.
func endsAfter(e *Engine, n int, end func()) {
	run, made := e.cfg.Run, atomic.Int32{}
	reads := map[string]bool{}
	conns, _ := e.cfg.Conns()
	for k, a := range conns[0].Module().Actions {
		reads[k] = a.ReadOnly
	}
	e.cfg.Run = func(ctx context.Context, tk *agentv2.Task) (*agentv2.Result, string) {
		r, detail := run(ctx, tk)
		if !tk.GetDryRun() && !reads[tk.GetInvoke().GetAction()] && int(made.Add(1)) == n {
			end()
		}
		return r, detail
	}
}

func TestAListStopsWhenTheRuleEnds(t *testing.T) {
	store, _, _ := joiningStore(t)
	e, room := stockEngine(t, 20, store)
	set := rulesOn(e)
	set(rule(contract.LevelChange))
	ctx := rules.As(t.Context(), "priya")
	dr, err := e.ReadList(ctx, stockTask, "list.csv", []byte(stockRows(10)), "")
	if err != nil {
		t.Fatal(err)
	}
	l, err := e.CheckList(ctx, ListRequest{Draft: dr.ID, Match: dr.Match})
	if err != nil {
		t.Fatal(err)
	}
	if l = waitList(t, e, l.ID); l.Count(RowReady) != 10 {
		t.Fatalf("checked: %d ready, %v", l.Count(RowReady), l.Problem)
	}
	var no *RulesError
	if _, err := e.StartList(rules.As(t.Context(), "tomas"), l.ID, nil, By{}); !errors.As(err, &no) || len(room.changes()) != 0 {
		t.Errorf("somebody else started it: %v, %v", err, room.changes())
	}
	endsAfter(e, 3, func() { set(rule(contract.LevelLook)) })
	if _, err := e.StartList(ctx, l.ID, nil, By{}); err != nil {
		t.Fatal(err)
	}
	l = waitList(t, e, l.ID)
	if n := len(room.changes()); n != 3 || l.Count(StateDone) != 3 || l.Problem == nil {
		t.Errorf("after the rule ended: %d changes, %d done, %v", n, l.Count(StateDone), l.Problem)
	}
}

func TestATaskOverThingsPausesWhenTheRuleEnds(t *testing.T) {
	var rows []any
	for i := range 12 {
		rows = append(rows, row(fmt.Sprintf("Group %d", i), "new"))
	}
	w := newTeams(rows...)
	e, _, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+makeTeam))
	set := rulesOn(e)
	set(rule(contract.LevelChange))
	ctx := rules.As(t.Context(), "priya")
	p, err := e.Plan(ctx, PrefixOwn+"x", Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := p.Changes(); n != 12 {
		t.Fatalf("%d changes: %v", n, p.Blocked())
	}
	endsAfter(e, 3, func() { set(rule(contract.LevelLook)) })
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	r = wait(t, e, r.ID)
	// Those already on their way when the rule ended may finish.
	if n := len(w.groups); r.State != RunPaused || n < 3 || n > 8 {
		t.Errorf("after the rule ended: %s with %d groups", r.State, n)
	}
	var no *RulesError
	if _, err := e.GoOn(ctx, r.ID); !errors.As(err, &no) {
		t.Errorf("it went on: %v", err)
	}
}

func TestARunKeepsEveryOKItWasGiven(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	mine, theirs := rule(contract.LevelAsk, "find", "disable"), rule(contract.LevelAsk, "update")
	theirs.OK = []contract.RuleWho{{Group: "leads"}}
	e, f, _ := ruled(t, NewStore(t.TempDir(), env), mine, theirs)
	ctx := rules.As(t.Context(), "priya")
	plan := func() *Plan {
		t.Helper()
		p, err := e.Plan(ctx, follow, Request{Inputs: map[string]any{"who": "ana"}}, nil)
		if err != nil || len(p.Needs) != 2 {
			t.Fatalf("%+v %v", p, err)
		}
		return p
	}

	// She gives her own OK when she starts it, and somebody in Leads gives theirs later.
	r, err := e.Ask(ctx, plan().ID, By{OK: []string{"priya"}}, time.Time{}, e.cfg.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Allow(r.ID, []string{"tomas"}); err != nil {
		t.Fatal(err)
	}
	if err := e.Due(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, e, r.ID); got.State != RunDone || len(f.changes()) != 2 {
		t.Errorf("with both OKs it is %s, why %v: %v", got.State, got.Why, f.changes())
	}

	// A change an AI tool asked for has its OKs in the context, and can start later.
	r, err = e.Start(rules.WithOK(ctx, "priya", "tomas"), plan().ID, By{}, e.cfg.Now().Add(time.Hour))
	if err != nil || r.State != RunScheduled {
		t.Fatalf("%+v %v", r, err)
	}
	f.mu.Lock()
	f.now = f.now.Add(2 * time.Hour)
	f.mu.Unlock()
	if err := e.Due(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, e, r.ID); got.State != RunDone || len(f.changes()) != 4 {
		t.Errorf("later it is %s, why %v: %v", got.State, got.Why, f.changes())
	}
}

func TestNobodyStartsWhatWasPreparedForSomebodyElse(t *testing.T) {
	too := rule(contract.LevelChange)
	too.Who = contract.RuleWho{Person: "tomas"}
	e, f, _ := ruled(t, nil, rule(contract.LevelChange), too)
	p, err := e.Plan(rules.As(t.Context(), "priya"), follow, Request{Inputs: map[string]any{"who": "ana"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Start(rules.As(t.Context(), "tomas"), p.ID, By{}, time.Time{}); !errors.Is(err, ErrNotFound) || len(f.changes()) != 0 {
		t.Errorf("he started hers: %v, %v", err, f.changes())
	}
}

func TestAReportCountsOnlyThePeopleOneMaySee(t *testing.T) {
	at := time.Date(2026, 2, 3, 10, 0, 0, 0, time.Local)
	e := reportEngine(t, []index.Event{
		{Time: at, Conn: "c3", ConnName: "Directory", Kind: index.Added, Item: index.EventItem{Kind: index.KindPerson, Title: "Ana Pop"}},
		{Time: at, Conn: "c4", ConnName: "Hidden payroll", Kind: index.Added, Item: index.EventItem{Kind: index.KindPerson, Title: "Dan Ionescu"}},
	})
	rulesOn(e)(rule(contract.LevelLook))
	month := Period{From: "2026-02-01", To: "2026-02-28"}
	sec := e.peopleSection(rules.As(t.Context(), "priya"), month, PeriodBefore(month), nil)
	if raw := fmt.Sprintf("%+v", *sec.Lists[0]); sec.Figures[0].Value != "1" || strings.Contains(raw, "payroll") || strings.Contains(raw, "Dan") {
		t.Errorf("%s joined: %s", sec.Figures[0].Value, raw)
	}
}
