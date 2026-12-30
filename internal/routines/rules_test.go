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
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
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

func TestARoutineLearnsOnlyWhatItsOwnerMaySee(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	w := newWorld(t, now)
	source := rules.Fixed(nil, "")
	set := func(rs ...contract.Rule) {
		source.Set(&contract.RulesDocument{People: []contract.RulePerson{{ID: "priya", Name: "Priya Nair"}},
			Systems: []contract.RuleSystem{{ID: "c1", Name: "Example Shop", Integration: "shop", Version: "1", Actions: map[string]contract.ActionDoes{
				"orders": contract.DoesLook, "list_orders": contract.DoesLook, "ship": contract.DoesChange}}}, Rules: rs}, "")
	}
	look := func(actions ...string) contract.Rule {
		return contract.Rule{Who: contract.RuleWho{Person: "priya"}, System: "c1", Level: contract.LevelLook, Actions: actions}
	}
	w.e.cfg.Tasks, w.e.cfg.Rules = w.tasks.WithRules(source), source
	priya := rules.As(t.Context(), "priya")
	list := contract.Do{List: &contract.DoList{From: "index", Name: "orders"}}
	r, err := w.e.Save(priya, contract.Routine{Name: "Anything new", When: contract.When{Change: &contract.WhenChange{Kinds: []string{"order"}}}, Do: []contract.Do{list}})
	if err != nil {
		t.Fatal(err)
	}
	notice := func(id string, after time.Duration) {
		t.Helper()
		at := now.Add(after)
		if err := w.idx.Save(&index.Snapshot{Conn: "c1", ConnName: "Example Shop", Connector: "shop", At: at, Labels: map[string]string{"order": "Orders"},
			Records: []index.Record{{Kind: "order", ID: id, Title: "Order " + id}}}); err != nil {
			t.Fatal(err)
		}
		if err := w.idx.Record([]index.Event{{ID: "e" + id, Time: at, Conn: "c1", ConnName: "Example Shop", Kind: index.Added,
			Item: index.EventItem{Kind: "order", ID: id, Title: "Order " + id}}}); err != nil {
			t.Fatal(err)
		}
		w.set(at.Add(time.Second))
		w.tick()
	}

	set() // no rule about the shop
	notice("1", 10*time.Second)
	set(look("orders")) // the shop, but not its list of orders
	notice("2", 20*time.Second)
	if runs := w.e.Runs(r.ID); len(runs) != 0 {
		t.Fatalf("it ran for what she may not see: %+v", runs[0])
	}
	if v := w.e.view(priya, now); len(v.events) != 0 || v.snap("c1") == nil || len(v.snap("c1").Records) != 0 {
		t.Errorf("she sees %v", v.events)
	}
	set(look()) // everything, from now on
	w.tick()
	if runs := w.e.Runs(r.ID); len(runs) != 0 {
		t.Errorf("it ran for what was noticed before: %+v", runs[0])
	}
	notice("3", 30*time.Second)
	if runs := w.e.Runs(r.ID); len(runs) != 1 {
		t.Errorf("%d runs for a new order", len(runs))
	}
}

func TestARoutineEmailsOnlyWhereItsOwnerMay(t *testing.T) {
	w := newWorld(t, time.Now())
	source := rules.Fixed(nil, "")
	w.e.cfg.Rules = source
	w.e.cfg.Clients = func() []local.Customer {
		return []local.Customer{{ID: "k1", Name: "Example Org", Emails: []string{"office@example.com"}}}
	}
	mail := tasks.Conn{Connection: local.Connection{ID: "m1", Name: "Hidden mail"}}
	may := func(who string, to ...string) bool {
		err := w.e.mayWrite(rules.As(t.Context(), who), mail, to)
		if err != nil && strings.Contains(err.Error(), mail.Name) {
			t.Errorf("it names the system: %v", err)
		}
		return err == nil
	}
	if !may("priya", "anybody@example.net") {
		t.Error("refused without rules")
	}
	source.Set(&contract.RulesDocument{People: []contract.RulePerson{{ID: "priya", Name: "Priya Nair"}, {ID: "tomas", Name: "Tomas Berg"}},
		Systems: []contract.RuleSystem{{ID: "m1", Name: "Hidden mail", Integration: "mail", Version: "1", Actions: map[string]contract.ActionDoes{"send": contract.DoesChange}}},
		Rules:   []contract.Rule{{Who: contract.RuleWho{Person: "tomas"}, System: "m1", Level: contract.LevelChange}}}, "")
	if !may("priya", "Owner@example.org", "office@example.com") {
		t.Error("refused for the addresses in Settings and of a client")
	}
	if may("priya", "owner@example.org", "anybody@example.net") {
		t.Error("she sends to an address of her own choosing")
	}
	if !may("tomas", "anybody@example.net") {
		t.Error("refused for somebody who may send email")
	}
}
