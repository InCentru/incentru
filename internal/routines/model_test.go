// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

// askStaff turns off each account a model says to.
const askStaff = `{"version":2,"name":"Accounts a model picks","systems":{"dir":{"integration":"shop"}},"steps":[
 {"key":"all","system":"dir","action":"accounts"},
 {"key":"each","each":{"step":"all","list":"people","steps":[
  {"key":"ask","system":"dir","ask_model":{"question":"Keep it?","look_at":[{"name":"Login","value":{"item":"login"}}],"choose":[{"value":"keep"},{"value":"off"}]}},
  {"key":"off","system":"dir","action":"disable_user","input":{"login":{"item":"login"}},"if":[{"from":{"step":"ask","value":"answer"},"is":"is","value":"off"}]}]}}]`

// picker is an office with a model that says which accounts to turn off.
type picker struct {
	*office
	mu     sync.Mutex
	answer string
	asked  int
}

func (p *picker) say(answer string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.answer = answer
}

func (p *picker) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked
}

func newPicker(t *testing.T, more string) (*picker, string) {
	t.Helper()
	module := strings.Replace(staffModule, `"actions":{`, `"actions":{"chat":{"title":"Ask","read_only":true,"input_schema":{"type":"object","properties":{"messages":{"type":"array"}}}},`, 1)
	p := &picker{office: &office{world: newWorldWith(t, time.Now().Truncate(time.Second), module)}, answer: "off"}
	own := tasks.NewOwnStore(p.dir, nil)
	task, err := contract.ParseOwnTask([]byte(askStaff + more + "}"))
	if err != nil {
		t.Fatal(err)
	}
	if task, err = own.Save(task); err != nil {
		t.Fatal(err)
	}
	conns, _ := p.tasks.Conns(t.Context())
	p.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return conns, nil }, Run: p.invoke, Now: p.clock, Own: own,
		Store: tasks.NewStore(p.dir, p.e.cfg.Env), ModelHere: func(tasks.Conn) bool { return true }})
	p.tasks.OnEnded(func() { p.e.Kick() })
	p.e.cfg.Tasks = p.tasks
	return p, tasks.PrefixOwn + task.ID
}

func (p *picker) invoke(ctx context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	if t.GetInvoke().GetAction() != "chat" {
		return p.office.invoke(ctx, t)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked++
	content, _ := json.Marshal(map[string]any{"sure": true, "answer": p.answer})
	raw, _ := json.Marshal(map[string]any{"content": string(content)})
	return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
}

func TestWhatAModelAnswersWaitsForThePerson(t *testing.T) {
	p, id := newPicker(t, "")
	r := nightly(id, false, atMost(10)) // it says not to ask, which is not about a model's answers
	if _, err := p.e.Save(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	p.set1(0, 3)
	p.tick()
	p.night()
	run := p.last()
	if run.State != StateWaiting || p.on() != 3 || !strings.Contains(said(run), "so it asks first") || !strings.Contains(said(run), "3 questions") {
		t.Fatalf("%s, %d accounts: %s", run.State, p.on(), said(run))
	}
	p.say("keep") // the yes is for what was shown, whatever the model would say now
	if _, err := p.ap.Decide(run.ApprovalID, true, ""); err != nil {
		t.Fatal(err)
	}
	p.settle()
	if p.on() != 0 || p.count() != 3 {
		t.Errorf("after the yes: %d accounts, asked %d: %s", p.on(), p.count(), said(p.last()))
	}
}

func TestAModelsAnswersAreTrustedOnlyWithALimit(t *testing.T) {
	p, id := newPicker(t, "")
	ctx := t.Context()
	trusting := func(stops ...contract.OwnStop) contract.Routine {
		r := nightly(id, false, stops...)
		r.Do[0].Task.TrustAnswers = true
		return r
	}
	if _, err := p.e.Save(ctx, trusting()); err == nil || !strings.Contains(err.Error(), "stop_if") {
		t.Fatalf("without a rule: %v", err)
	}
	if _, err := p.e.Save(ctx, trusting(atMost(3))); err == nil || !strings.Contains(err.Error(), "trust_answers") {
		t.Fatalf("with a rule about one kind: %v", err)
	}
	any := atMost(3)
	any.Of = ""
	if _, err := p.e.Save(ctx, trusting(any)); err != nil {
		t.Fatal(err)
	}
	p.set1(0, 2)
	p.tick()
	p.night()
	if r := p.last(); r.State != StateDone || p.on() != 0 {
		t.Fatalf("%s, %d accounts: %s", r.State, p.on(), said(r))
	}
	p.set1(0, 5)
	p.night()
	if r := p.last(); r.State != StateWaiting || p.on() != 5 || !strings.Contains(said(r), "At most 3 are allowed.") {
		t.Fatalf("over the limit: %s, %d accounts: %s", r.State, p.on(), said(r))
	}

	recipe := trusting(any)
	recipe.Do[0].Task.ID = "recipe:joiner"
	if _, err := p.e.Save(ctx, recipe); err == nil || !strings.Contains(err.Error(), "trust_answers") {
		t.Errorf("for another task: %v", err)
	}
}
