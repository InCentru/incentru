// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

const staffModule = `{"contract":1,"key":"shop","name":"Example Directory","kind":"builtin","version":"1","language":22,"actions":{
 "staff":{"title":"Read the staff","read_only":true,"input_schema":{"type":"object","properties":{}},"output_schema":{"type":"object","properties":{"people":{"type":"array","items":{"type":"object","properties":{"login":{"type":"string"},"name":{"type":"string"}}}}}}},
 "accounts":{"title":"Read the accounts","read_only":true,"input_schema":{"type":"object","properties":{}},"output_schema":{"type":"object","properties":{"people":{"type":"array","items":{"type":"object","properties":{"login":{"type":"string"}}}}}}},
 "send":{"title":"Send an email","input_schema":{"type":"object","properties":{"to":{"type":"string"},"subject":{"type":"string"},"body":{"type":"string"},"attachments":{"type":"array"}}}},
 "disable_user":{"title":"Turn off an account","at_once":4,"input_schema":{"type":"object","properties":{"login":{"type":"string"}},"required":["login"]}}}}`

// likeStaff turns off every account that is not in the staff list.
const likeStaff = `{"version":2,"name":"Accounts like the staff list","systems":{"dir":{"integration":"shop"}},
 "tables":[{"key":"staff","label":"Staff","id":"login","columns":[{"key":"login","label":"Login"},{"key":"name","label":"Name"}],"from":{"system":"dir","action":"staff","list":"people"}},
  {"key":"now","label":"Accounts","id":"login","columns":[{"key":"login","label":"Login"}],"from":{"system":"dir","action":"accounts","list":"people"}}],
 "steps":[{"key":"known","list":{"table":"now","do":"lookup","by":"login","in":{"table":"staff","by":"login"}}},
  {"key":"left","each":{"step":"known","list":"items","where":[{"field":"match","is":"empty"}],"steps":[{"key":"off","system":"dir","action":"disable_user","input":{"login":{"item":"login"}}}]}}]`

// office is a staff list and the accounts of a directory.
type office struct {
	*world
	mu       sync.Mutex
	staff    []string
	accounts []string
	// slow, when set, holds up reading the staff list.
	slow chan struct{}
	mail []map[string]any
	// busy, when set, holds up turning off an account, and fail is why none can be.
	busy chan struct{}
	fail string
}

func (o *office) set1(staff, accounts int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.staff, o.accounts = nil, nil
	for i := range max(staff, accounts) {
		if i < staff {
			o.staff = append(o.staff, fmt.Sprintf("u%d", i))
		}
		if i < accounts {
			o.accounts = append(o.accounts, fmt.Sprintf("u%d", i))
		}
	}
}

func (o *office) on() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.accounts)
}

func (o *office) invoke(_ context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	inv := t.GetInvoke()
	o.mu.Lock()
	slow, busy, fail := o.slow, o.busy, o.fail
	o.mu.Unlock()
	if inv.GetAction() == "disable_user" && !t.GetDryRun() {
		if busy != nil {
			<-busy
		}
		if fail != "" {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Message: fail}}}}, ""
		}
	}
	if slow != nil && inv.GetAction() == "staff" {
		<-slow
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	var in map[string]any
	_ = json.Unmarshal(inv.GetInputJson(), &in)
	people := func(names []string, named bool) []any {
		out := []any{}
		for _, n := range names {
			m := map[string]any{"login": n}
			if named {
				m["name"] = "Person " + n
			}
			out = append(out, m)
		}
		return out
	}
	out := map[string]any{}
	switch inv.GetAction() {
	case "staff":
		out["people"] = people(o.staff, true)
	case "accounts":
		out["people"] = people(o.accounts, false)
	case "send":
		if !t.GetDryRun() {
			o.mail = append(o.mail, in)
		}
	case "disable_user":
		if !t.GetDryRun() {
			o.accounts = slices.DeleteFunc(o.accounts, func(x string) bool { return x == in["login"] })
		}
	}
	raw, _ := json.Marshal(out)
	return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
}

// newOffice is the office with the task, whose file goes on with more.
func newOffice(t *testing.T, more string) (*office, string) {
	t.Helper()
	o := &office{world: newWorldWith(t, time.Now().Truncate(time.Second), staffModule)}
	own := tasks.NewOwnStore(o.dir, nil)
	task, err := contract.ParseOwnTask([]byte(likeStaff + more + "}"))
	if err != nil {
		t.Fatal(err)
	}
	if task, err = own.Save(task); err != nil {
		t.Fatal(err)
	}
	conns, _ := o.tasks.Conns(t.Context())
	o.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return conns, nil }, Run: o.invoke, Now: o.clock, Own: own,
		Store: tasks.NewStore(o.dir, o.e.cfg.Env)})
	o.tasks.OnEnded(func() { o.e.Kick() })
	o.e.cfg.Tasks = o.tasks
	return o, tasks.PrefixOwn + task.ID
}

func nightly(task string, ask bool, stops ...contract.OwnStop) contract.Routine {
	return contract.Routine{Name: "Nightly", AskFirst: &ask, When: contract.When{Schedule: &contract.Schedule{Every: "day", At: "02:00"}},
		Do: []contract.Do{{Task: &contract.DoTask{ID: task, StopIf: stops}}}}
}

func atMost(n int) contract.OwnStop {
	return contract.OwnStop{MoreThan: &n, Of: contract.KindTurnedOff}
}

// night lets a day pass and runs what is due.
func (o *office) night() {
	o.t.Helper()
	o.set(o.clock().Add(24 * time.Hour))
	o.settle()
}

// settle ticks until no run is going on.
func (o *office) settle() {
	o.t.Helper()
	for range 20 {
		o.tick()
		o.e.WaitApart()
		o.tasks.WaitAll(o.t.Context())
		if !slices.ContainsFunc(o.e.Runs(""), func(r *Run) bool { return r.State == StateRunning }) {
			return
		}
	}
	o.t.Fatal("a run does not end")
}

func (o *office) last() *Run {
	o.t.Helper()
	runs := o.e.Runs("")
	if len(runs) == 0 {
		o.t.Fatal("no run")
	}
	return runs[0]
}

func said(r *Run) string {
	var out []string
	for _, m := range r.Did {
		out = append(out, m.English())
	}
	return strings.Join(out, "\n")
}

func (o *office) decide(id string, yes bool) {
	o.t.Helper()
	if _, err := o.ap.Decide(id, yes, ""); err != nil {
		o.t.Fatal(err)
	}
	o.settle()
}

func TestANightlyTaskWithHalfItsSourceChangesNothing(t *testing.T) {
	o, id := newOffice(t, "")
	saved, err := o.e.Save(t.Context(), nightly(id, false, atMost(3)))
	if err != nil {
		t.Fatal(err)
	}
	o.set1(18, 20)
	o.tick()
	o.night()
	if r := o.last(); r.State != StateDone || r.TaskRun == "" || o.on() != 18 {
		t.Fatalf("two people left: %s, %d accounts: %s", r.State, o.on(), said(r))
	}

	// The staff list is empty.
	o.set1(0, 18)
	o.night()
	if r := o.last(); r.State != StateFailed || o.on() != 18 || !strings.Contains(said(r), "Staff has no rows, so nothing was done.") {
		t.Fatalf("an empty list: %s, %d accounts: %s", r.State, o.on(), said(r))
	}

	// Half of the staff is missing.
	o.set1(9, 18)
	o.night()
	first := o.last()
	kept := func(run string) []tasks.Counts {
		t.Helper()
		return slices.DeleteFunc(o.tasks.History(id), func(c tasks.Counts) bool { return c.RoutineRun != run })
	}
	if c := kept(first.ID); len(c) != 1 || c[0].Stopped == nil || c[0].Stopped.N != 9 || *c[0].Stopped.MoreThan != 3 || c[0].Run != "" || c[0].RoutineID != saved.ID {
		t.Errorf("the note on the stopped run: %+v", c)
	}
	if stops, err := o.tasks.SuggestStop(t.Context(), id, nil); err != nil || len(stops) != 1 || *stops[0].MoreThan >= 9 {
		t.Errorf("a stopped run counts for what is normal: %+v %v", stops, err)
	}
	if task, req, err := o.e.CheckRequest(t.Context(), saved.ID); err != nil || task != id || len(req.StopIf) != 1 || *req.StopIf[0].MoreThan != 3 {
		t.Errorf("a check does not stop where the routine does: %s %+v %v", task, req.StopIf, err)
	}
	if first.State != StateWaiting || o.on() != 18 ||
		!strings.Contains(said(first), "stopped before it changed anything. 9 would be turned off. At most 3 are allowed. Last time it was 2.") {
		t.Fatalf("half a list: %s, %d accounts: %s", first.State, o.on(), said(first))
	}
	c, err := o.ap.Find(first.ApprovalID)
	if err != nil || c.Stopped == nil || !strings.HasPrefix(c.Steps[0].Summary, "9 of 18 in Accounts would be turned off.") {
		t.Fatalf("the approval: %+v %v", c, err)
	}
	if line := o.e.askLine("en", c); strings.Contains(line, "Accounts") || !strings.Contains(line, "stopped before it changed anything") {
		t.Errorf("the message: %s", line)
	}

	// The next run stops too, and takes its place.
	o.set(o.clock().Add(time.Hour))
	second, err := o.e.RunNow(t.Context(), saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first, _ = o.e.Run(first.ID); first.State != StateExpired || !strings.Contains(said(first), "A newer run took its place.") || second.ID == first.ID || second.State != StateWaiting {
		t.Fatalf("the older run: %s, the newer one: %s", first.State, second.State)
	}
	if _, err := o.ap.Decide(c.ID, true, ""); err == nil {
		t.Error("the older run can still get its yes")
	}
	o.decide(second.ApprovalID, false)
	if r, _ := o.e.Run(second.ID); r.State != StateDeclined || o.on() != 18 {
		t.Fatalf("after a no: %s, %d accounts", r.State, o.on())
	}

	// The list changed again before the yes: it asks anew, and then goes on.
	o.night()
	r := o.last()
	o.set1(8, 18)
	o.decide(r.ApprovalID, true)
	again, _ := o.e.Run(r.ID)
	if again.State != StateWaiting || again.ApprovalID == r.ApprovalID || o.on() != 18 {
		t.Fatalf("another change got the yes: %s, %d accounts", again.State, o.on())
	}
	o.decide(again.ApprovalID, true)
	if r, _ = o.e.Run(r.ID); r.State != StateDone || o.on() != 8 {
		t.Fatalf("after the yes: %s, %d accounts: %s", r.State, o.on(), said(r))
	}
	if tr, err := o.tasks.Get(r.TaskRun); err != nil || !tr.By.Released {
		t.Errorf("the run does not say it was let go: %v", err)
	}
	if c := kept(r.ID); len(c) != 1 || c[0].Stopped != nil || !c[0].Released || c[0].Run != r.TaskRun {
		t.Errorf("the note after the yes: %+v", c)
	}
	if it, err := o.e.Get(saved.ID); err != nil || len(slices.DeleteFunc(slices.Clone(it.Lately), func(x Ran) bool { return x.Run != r.ID })) != 1 {
		t.Errorf("a run is noted more than once: %+v %v", it.Lately, err)
	}
	// Nothing to do is not a failure.
	o.night()
	if r := o.last(); r.State != StateDone || o.on() != 8 || !strings.Contains(said(r), "No changes") {
		t.Errorf("nobody left: %s: %s", r.State, said(r))
	}
}

func TestANewerRunStandsForTheStoppedOne(t *testing.T) {
	o, id := newOffice(t, "")
	saved, err := o.e.Save(t.Context(), nightly(id, false, atMost(3)))
	if err != nil {
		t.Fatal(err)
	}
	o.set1(9, 18)
	o.tick()
	o.night()
	stopped := o.last()
	if stopped.State != StateWaiting {
		t.Fatalf("half a list: %s", stopped.State)
	}
	again := func() *Run {
		t.Helper()
		o.set(o.clock().Add(time.Hour))
		r, err := o.e.RunNow(t.Context(), saved.ID)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// A run that could not read its list says nothing about the one that waits.
	o.set1(0, 18)
	if r := again(); r.State != StateFailed {
		t.Fatalf("an empty list: %s", r.State)
	}
	if r, _ := o.e.Run(stopped.ID); r.State != StateWaiting {
		t.Fatalf("after a run that failed: %s", r.State)
	}
	// One that has the whole list again, with nothing to do, does.
	o.set1(18, 18)
	again()
	o.settle()
	if r, _ := o.e.Run(stopped.ID); r.State != StateExpired || !strings.Contains(said(r), "A newer run took its place.") {
		t.Fatalf("after a run that is fine: %s", r.State)
	}
	if _, err := o.ap.Decide(stopped.ApprovalID, true, ""); err == nil || o.on() != 18 {
		t.Errorf("the old run can still get its yes, %d accounts", o.on())
	}
}

func TestAScheduleOfATaskThatTakesAwayNeedsARule(t *testing.T) {
	o, id := newOffice(t, "")
	ctx := t.Context()
	_, err := o.e.Save(ctx, nightly(id, false))
	if err == nil || !strings.Contains(err.Error(), "turns off things") || !strings.Contains(err.Error(), `"stop_if": [{"more_than":5,"of":"turned_off"}]`) {
		t.Fatalf("saved: %v", err)
	}
	wrong := atMost(3)
	wrong.Of = contract.KindRemoved
	if _, err := o.e.Save(ctx, nightly(id, false, wrong)); err == nil {
		t.Error("a rule about another kind is enough")
	}
	any := atMost(3)
	any.Of = ""
	if err := o.e.CheckBrake(ctx, nightly(id, false, any)); err != nil {
		t.Errorf("a rule about every kind is not enough: %v", err)
	}
	found := nightly(id, false)
	found.When = contract.When{Found: &contract.WhenFound{Watches: []string{"x"}}}
	if err := o.e.CheckBrake(ctx, found); err != nil {
		t.Errorf("without a schedule: %v", err)
	}
	// One from before still loads, and asks although it says it does not.
	old := nightly(id, false)
	old.ID = "nightly"
	if err := o.e.Add(ctx, old, true); err != nil {
		t.Fatal(err)
	}
	o.set1(19, 20)
	o.tick()
	o.night()
	if r := o.last(); r.State != StateWaiting || o.on() != 20 || !strings.Contains(said(r), "Add stop_if to the routine.") {
		t.Fatalf("%s, %d accounts: %s", r.State, o.on(), said(r))
	}

	o, id = newOffice(t, `,"stop_if":[{"more_than":3}]`)
	if _, err := o.e.Save(ctx, nightly(id, false)); err != nil {
		t.Errorf("the task's own rule is not enough: %v", err)
	}
	// An empty list in the routine leaves the task its own rules.
	none := nightly(id, false)
	none.ID, none.Do[0].Task.StopIf = "none", []contract.OwnStop{}
	if err := o.e.Add(ctx, none, true); err != nil {
		t.Fatal(err)
	}
	o.set1(10, 20)
	o.tick()
	o.night()
	if r := o.last(); r.State != StateWaiting || o.on() != 20 || !strings.Contains(said(r), "At most 3 are allowed.") {
		t.Fatalf("with an empty list: %s, %d accounts: %s", r.State, o.on(), said(r))
	}
}

func TestALongCheckHoldsUpNoOtherRoutine(t *testing.T) {
	o, id := newOffice(t, "")
	mine, err := o.e.Save(t.Context(), nightly(id, true, atMost(3)))
	if err != nil {
		t.Fatal(err)
	}
	other := contract.Routine{Name: "Other", When: contract.When{Schedule: &contract.Schedule{Every: "day", At: "02:00"}}, Do: []contract.Do{{Tell: &contract.DoTell{Summary: true}}}}
	if other, err = o.e.Save(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	o.set1(19, 20)
	o.tick()
	hold := make(chan struct{})
	o.mu.Lock()
	o.slow = hold
	o.mu.Unlock()
	o.set(o.clock().Add(24 * time.Hour))
	o.tick() // comes back although the staff list does not
	if runs := o.e.Runs(other.ID); len(runs) != 1 || runs[0].State != StateDone {
		t.Fatalf("the other routine: %+v", runs)
	}
	close(hold)
	o.settle()
	r := o.e.Runs(mine.ID)[0]
	if r.State != StateWaiting {
		t.Fatalf("%s: %s", r.State, said(r))
	}

	// incentru stops after the yes, while it checks again: the next one goes on from there.
	if _, err := o.ap.Decide(r.ApprovalID, true, ""); err != nil {
		t.Fatal(err)
	}
	kept, err := o.e.st.run(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	kept.State = StateRunning
	if err := o.e.st.saveRun(kept); err != nil {
		t.Fatal(err)
	}
	o.e = New(o.e.cfg)
	o.settle()
	if r, _ = o.e.Run(r.ID); r.State != StateDone || o.on() != 19 {
		t.Fatalf("after the restart: %s, %d accounts: %s", r.State, o.on(), said(r))
	}
	if c, _ := o.ap.Find(r.ApprovalID); c.State != approval.Used {
		t.Errorf("the yes is %s", c.State)
	}
}
