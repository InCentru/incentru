// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
)

// leavers deletes every group of the directory that is not in the staff table.
const leavers = `{"version":2,"name":"Groups like the staff table","systems":{"dir":{"integration":"teams"}},
 "tables":[{"key":"staff","label":"Staff","id":"login","columns":[{"key":"login","label":"Login","required":true}]},
  {"key":"now","label":"Accounts","id":"login","columns":[{"key":"login","label":"Login"}],"from":{"system":"dir","action":"by_cursor","list":"people"}}],
 "steps":[{"key":"known","list":{"table":"now","do":"lookup","by":"login","in":{"table":"staff","by":"login"}}},
  {"key":"gone","list":{"step":"known","list":"items","do":"filter","where":[{"field":"match","is":"empty"}]}},
  {"key":"left","each":{"step":"gone","list":"items","steps":[{"key":"find","system":"dir","action":"search","input":{"name":{"text":"{item.login}"}}},
   {"key":"drop","system":"dir","action":"delete","input":{"id":{"from":{"step":"find","value":"found.id"}}}}]}}]STOP}`

func withStop(doc, rules string) string {
	if rules != "" {
		rules = `,"stop_if":[` + rules + `]`
	}
	return strings.Replace(doc, "STOP", rules, 1)
}

// staffed is a directory with n accounts, u0 and on, each with a group of its name.
func staffed(n int) *teams {
	w := newTeams()
	for i := range n {
		name := fmt.Sprintf("u%d", i)
		w.people = append(w.people, staffer(name, name, ""))
		w.groups["x"+name] = &team{name: name}
	}
	return w
}

// firstOf are the rows of the first n accounts.
func firstOf(n int) map[string]TableGiven {
	text := "login\n"
	for i := range n {
		text += fmt.Sprintf("u%d\n", i)
	}
	return map[string]TableGiven{"staff": {Text: text}}
}

func TestATaskStopsWhenItWouldChangeTooMuch(t *testing.T) {
	w := staffed(20)
	e, _ := w.tables(t, withStop(leavers, `{"more_than":100,"of":"made"},{"more_than":3,"of":"removed"},{"more_than_percent":50}`))
	ctx, id := context.Background(), PrefixOwn+"x"

	p := planOwnTask(t, e, "x", Request{Tables: firstOf(18)})
	if p.Brake != nil {
		t.Fatalf("2 of 20 stops it: %+v", p.Brake)
	}
	if r := startPlan(t, e, p); r.State != RunDone || len(w.groups) != 18 {
		t.Fatalf("%s, %d groups", r.State, len(w.groups))
	}
	w.people = w.people[:18]
	p = planOwnTask(t, e, "x", Request{Tables: firstOf(9)})
	if p.Brake == nil || p.Brake.Msg.English() != "9 of 18 in Accounts would be removed. At most 3 are allowed. Last time it was 2." || p.Brake.Short.English() != "9 would be removed." {
		t.Fatalf("the brake: %+v", p.Brake)
	}
	var stop *BrakeError
	if _, err := e.Start(ctx, p.ID, By{}, time.Time{}); !errors.As(err, &stop) {
		t.Fatalf("it starts: %v", err)
	}
	if _, err := e.Ask(ctx, p.ID, By{}, time.Time{}, w.clock().Add(time.Hour)); !errors.As(err, &stop) || len(w.groups) != 18 {
		t.Fatalf("it is asked for: %v", err)
	}
	free := planOwnTask(t, e, "x", Request{Tables: firstOf(9), StopIf: []contract.OwnStop{}})
	if free.Brake != nil || free.Bound() == p.Bound() {
		t.Error("an OK for a plan that does not stop is one for a plan that does")
	}
	// The share is of the list as it was read, not of what a lookup and a filter left of it.
	most := 49
	if q := planOwnTask(t, e, "x", Request{Tables: firstOf(9), StopIf: []contract.OwnStop{{MoreThanPercent: &most}}}); q.Brake == nil || q.Brake.N != 9 || q.Brake.Read != 18 {
		t.Errorf("a share of half: %+v", q.Brake)
	}
	most = 50
	if q := planOwnTask(t, e, "x", Request{Tables: firstOf(9), StopIf: []contract.OwnStop{{MoreThanPercent: &most}}}); q.Brake != nil {
		t.Errorf("exactly half stops it: %+v", q.Brake)
	}
	if q := planOwnTask(t, e, "x", Request{Tables: firstOf(9), Pick: &Choice{First: 1}}); q.Brake != nil {
		t.Errorf("one that was chosen stops it: %+v", q.Brake)
	}
	kept := planOwnTask(t, e, "x", Request{Tables: firstOf(9)})
	if kept, err := e.LeaveOut(ctx, kept.ID, "left", []int{3, 4, 5, 6, 7, 8, 9}, true); err != nil || kept.Brake != nil {
		t.Errorf("two that were kept: %v %+v", err, kept.Brake)
	}
	r, err := e.Start(ctx, p.ID, By{Released: true}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if r, _ = e.Wait(ctx, r.ID); r.State != RunDone || !r.By.Released || r.Plan.Brake == nil || len(w.groups) != 9 {
		t.Errorf("let go: %s, %d groups", r.State, len(w.groups))
	}
	if k := r.Plan.Blocks()[0].Things.Kinds; k.Removed != 9 || k.Any != 9 {
		t.Errorf("it removed %+v", k)
	}
	all := e.counts(id)
	if len(all) != 2 || all[1].Kinds.Removed != 9 || !all[1].Released || all[0].Released {
		t.Errorf("counts: %+v", all)
	}
	// The run that was let go says nothing about what is normal.
	stops, err := e.SuggestStop(ctx, id, nil)
	if err != nil || len(stops) != 1 || *stops[0].MoreThan != 5 || stops[0].Of != contract.KindRemoved {
		t.Errorf("suggested: %+v %v", stops, err)
	}
}

func TestTheNotesOnOldRunsAreStillRead(t *testing.T) {
	w := staffed(20)
	e, _ := w.tables(t, withStop(leavers, `{"more_than":3,"of":"removed"}`))
	id := PrefixOwn + "x"
	var old []map[string]any
	if err := e.cfg.Store.editNote(countsDir, noteName(id), &old, func() {
		for range 3 {
			old = append(old, map[string]any{"at": "2026-01-02T03:04:05Z", "routine": "Nightly", "kinds": map[string]any{"removed": 2}, "read": 20})
		}
	}); err != nil {
		t.Fatal(err)
	}
	if all := e.History(id); len(all) != 3 || all[0].Kinds.Total() != 2 || all[0].Run != "" || all[0].Stopped != nil {
		t.Fatalf("%+v", all)
	}
	// Runs that stopped take no place among the newest runs a suggestion goes by.
	p := planOwnTask(t, e, "x", Request{Tables: firstOf(9)})
	if p.Brake == nil {
		t.Fatal("11 of 20 does not stop it")
	}
	for range suggestFrom {
		e.Stopped(p, By{})
	}
	stops, err := e.SuggestStop(t.Context(), id, nil)
	if err != nil || len(stops) != 1 || *stops[0].MoreThan >= p.Brake.N {
		t.Errorf("suggested: %+v %v", stops, err)
	}
	if last := e.lastCounts(id); last == nil || last.Stopped != nil {
		t.Errorf("last time was a run that stopped: %+v", last)
	}
}

func TestEachKindOfChangeCountsByThing(t *testing.T) {
	w := newTeams(row("a", "new"), row("b", "new", "ana", "bo"), row("c", "new"))
	w.groups["g9"] = &team{name: "b", about: "old"}
	e, _, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+makeTeam+","+editTeam)+
		`,{"key":"tell","system":"dir","action":"say","input":{"text":{"always":"done"}}}`)
	p := planOwnTask(t, e, "x", Request{})
	k := p.AllKinds()
	if k.Made != 2 || k.Changed != 2 || k.Removed != 0 || k.Any != 4 || len(k.Open) != 0 {
		t.Fatalf("the kinds: %+v", k)
	}
	zero, one, two := 0, 1, 2
	for want, r := range map[string]contract.OwnStop{
		"2 would be made, from 3 in Read a file. At most 1 are allowed.":             {MoreThan: &one, Of: contract.KindMade},
		"4 would be made, changed or taken away. At most 0 are allowed.":             {MoreThan: &zero},
		"1 of 3 in Read a file would be changed. At most 2% of the list is allowed.": {MoreThanPercent: &two, Of: contract.KindChanged},
	} {
		if p := planOwnTask(t, e, "x", Request{StopIf: []contract.OwnStop{r}}); p.Brake == nil || p.Brake.Msg.English() != want {
			t.Errorf("%+v, not %q", p.Brake, want)
		}
	}
	d, err := e.Def(context.Background(), PrefixOwn+"x")
	if err != nil || len(d.TakesAway()) != 0 {
		t.Errorf("it takes away %v", d.TakesAway())
	}
}

func TestAnEmptyListOfAStepIsNotTakenForNobody(t *testing.T) {
	w := staffed(4)
	e, _ := w.tables(t, `{"version":2,"name":"Groups like a file","systems":{"dir":{"integration":"teams"}},
	 "steps":[`+rowsStep+`,{"key":"now","system":"dir","action":"cut"},
	  {"key":"known","list":{"step":"now","list":"people","do":"lookup","by":"login","in":{"step":"rows","list":"rows","by":"name"}}},
	  {"key":"left","each":{"step":"known","list":"items","where":[{"field":"match","is":"empty"}],"steps":[{"key":"find","system":"dir","action":"search","input":{"name":{"text":"{item.login}"}}},
	   {"key":"drop","system":"dir","action":"delete","input":{"id":{"from":{"step":"find","value":"found.id"}}}}]}}]}`)
	w.people = w.people[:2]
	p := planOwnTask(t, e, "x", Request{})
	if b := p.Blocked(); len(b) == 0 || !strings.Contains(b[0].English(), "gave nothing to look in") {
		t.Fatalf("it goes on: %v", b)
	}
	if _, err := e.Start(context.Background(), p.ID, By{Released: true}, time.Time{}); !errors.Is(err, ErrBlocked) || len(w.groups) != 4 {
		t.Errorf("started: %v", err)
	}
}

func TestANumberNobodyKnowsStops(t *testing.T) {
	one := 1000
	p := &Plan{Systems: []*System{{Conn: "dir", Each: &EachOf{}, conn: Conn{C: teamsConn{fakeConn{mustModule(t)}}},
		Steps: []*Step{{Key: "run", Action: "delete", Changes: true, On: true, Later: true}}}}}
	if b := p.brake([]contract.OwnStop{{MoreThan: &one, Of: contract.KindMade}}, nil); b != nil {
		t.Errorf("nothing is made, and it stops: %+v", b)
	}
	if b := p.brake([]contract.OwnStop{{MoreThan: &one, Of: contract.KindRemoved}}, nil); b == nil || !b.Unknown || !strings.Contains(b.Msg.English(), "not known") {
		t.Errorf("the brake: %+v", b)
	}
}

func TestAChangeOfAnyKindCountsForEveryRule(t *testing.T) {
	zero := 0
	p := &Plan{Systems: []*System{{Things: &Things{Read: 4, Kinds: Kinds{Changed: 1, Unsure: 1, Any: 1}, Touched: Kinds{Changed: 1, Unsure: 1, Any: 1}}}}}
	for _, kind := range append([]string{""}, contract.ChangeKinds...) {
		if p.brake([]contract.OwnStop{{MoreThan: &zero, Of: kind}}, nil) == nil {
			t.Errorf("a rule about %q lets it go on", kind)
		}
	}
}

func mustModule(t *testing.T) *contract.Module {
	t.Helper()
	m, err := contract.Parse([]byte(strings.ReplaceAll(teamsModule, "PEOPLE", peopleOut)))
	if err != nil {
		t.Fatal(err)
	}
	return m
}
