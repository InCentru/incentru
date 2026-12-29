// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/rules"
)

func TestARoutineKeepsToTheRulesOfWhoseItIs(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	w := newWorld(t, now)
	source := rules.Fixed(nil, "")
	node := ""
	set := func(rs ...contract.Rule) {
		source.Set(&contract.RulesDocument{Groups: []contract.RuleGroup{{ID: "leads", Name: "Leads"}},
			People: []contract.RulePerson{{ID: "priya", Name: "Priya Nair", Nodes: []string{"laptop"}}, {ID: "tomas", Name: "Tomas Berg", Groups: []string{"leads"}}},
			Systems: []contract.RuleSystem{{ID: "c1", Name: "Example Shop", Integration: "shop", Version: "1", Actions: map[string]contract.ActionDoes{
				"orders": contract.DoesLook, "list_orders": contract.DoesLook, "sales": contract.DoesLook, "ship": contract.DoesChange, "post": contract.DoesChange}}},
			Rules: rs}, node)
	}
	rule := func(level contract.RuleLevel) contract.Rule {
		return contract.Rule{Who: contract.RuleWho{Person: "priya"}, System: "c1", Level: level}
	}
	tc := w.tasks.WithRules(source)
	w.e.cfg.Tasks, w.e.cfg.Rules = tc, source
	no := false
	ship := contract.Routine{Name: "Ship the old ones", AskFirst: &no, When: contract.When{Schedule: &contract.Schedule{Every: "hours", Hours: 1}},
		Do: []contract.Do{{Check: &contract.DoCheck{Watches: []string{"orders_not_shipped"}}},
			{Task: &contract.DoTask{ID: "task:Example Shop:ship", Input: map[string]string{"ids": "found[0].items.map(i, i.id)"}}}}}
	r, err := w.e.Save(context.Background(), ship) // before there are rules
	if err != nil {
		t.Fatal(err)
	}

	// Under rules it isn't known whose it is, so it does not run, and says why.
	set(rule(contract.LevelChange))
	if it, _ := w.e.Get(r.ID); it.On || !strings.Contains(it.Problem, "turn it off and on again") {
		t.Errorf("without an owner: %+v", it)
	}
	if _, err := w.e.RunNow(t.Context(), r.ID); err == nil {
		t.Error("it ran without an owner")
	}
	node = "laptop" // the computer of one person
	set(rule(contract.LevelChange))
	if it, _ := w.e.Get(r.ID); !it.On {
		t.Errorf("on Priya's computer: %+v", it)
	}
	node = ""

	// Whoever looks, it runs as the person who turned it on.
	set(rule(contract.LevelChange))
	if err := w.e.SetOn(rules.As(t.Context(), "priya"), r.ID, true); err != nil {
		t.Fatal(err)
	}
	run, err := w.e.RunNow(rules.As(t.Context(), "tomas"), r.ID)
	if err != nil || run.State != StateDone || run.TaskRun == "" {
		t.Fatalf("run: %+v %v", run, err)
	}
	tr, err := tc.Wait(t.Context(), run.TaskRun)
	if err != nil || tr.By.Who.Person != "priya" || len(w.changes()) != 2 {
		t.Fatalf("by %+v: %v %v", tr.By.Who, w.changes(), err)
	}

	// A rule that asks makes it wait, though the routine itself doesn't.
	ask := rule(contract.LevelAsk)
	ask.OK = []contract.RuleWho{{Group: "leads"}}
	set(ask)
	run, err = w.e.RunNow(t.Context(), r.ID)
	if err != nil || run.State != StateWaiting {
		t.Fatalf("with a rule that asks: %+v %v", run, err)
	}
	if _, err := w.e.Decide(rules.As(t.Context(), "priya"), run.ID, true); err != approval.ErrNotYours {
		t.Errorf("her own OK: %v", err)
	}
	if run, err = w.e.Decide(rules.As(t.Context(), "tomas"), run.ID, true); err != nil || run.State != StateDone {
		t.Fatalf("his OK: %+v %v", run, err)
	}
	if _, err := tc.Wait(t.Context(), run.TaskRun); err != nil || len(w.changes()) != 4 {
		t.Errorf("after the OK: %v %v", w.changes(), err)
	}

	// With the right gone the task isn't there, and nothing is changed.
	set(rule(contract.LevelLook))
	if run, err = w.e.RunNow(t.Context(), r.ID); err != nil || run.State != StateFailed || len(w.changes()) != 4 {
		t.Errorf("only looking: %+v %v %v", run, err, w.changes())
	}
}
