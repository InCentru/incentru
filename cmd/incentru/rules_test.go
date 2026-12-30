// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// signRules puts rules for the connections in directory in force there, signed by a key of their own.
// The people are priya, and tomas in the group leads.
func signRules(t *testing.T, directory string, number int64, rs ...contract.Rule) {
	t.Helper()
	signRulesFor(t, directory, number, []contract.RulePerson{{ID: "priya", Name: "Priya Nair"}, {ID: "tomas", Name: "Tomas Berg", Groups: []string{"leads"}}}, rs...)
}

// signRulesFor is signRules for other people.
func signRulesFor(t *testing.T, directory string, number int64, people []contract.RulePerson, rs ...contract.Rule) {
	t.Helper()
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	conns, err := taskConns(store, directory, "", func(string) string { return "" }, nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := contract.RulesDocument{V: 1, Org: "org-example", Number: number, CreatedAt: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC),
		Groups: []contract.RuleGroup{{ID: "leads", Name: "Leads"}},
		People: people, Rules: rs}
	for _, c := range conns {
		sys := contract.RuleSystem{ID: c.ID, Name: c.Name, Integration: c.Connector, Version: "1.0.0", Actions: map[string]contract.ActionDoes{}}
		for _, a := range c.C.Manifest().Actions {
			sys.Actions[a.Key] = contract.DoesChange
			if a.ReadOnly {
				sys.Actions[a.Key] = contract.DoesLook
			}
		}
		doc.Systems = append(doc.Systems, sys)
	}
	for i := range doc.Rules {
		doc.Rules[i].ID = string(rune('a' + i))
		j := slices.IndexFunc(doc.Systems, func(s contract.RuleSystem) bool { return s.Name == doc.Rules[i].System })
		if j < 0 {
			t.Fatalf("no system %s", doc.Rules[i].System)
		}
		doc.Rules[i].System = doc.Systems[j].ID
	}
	st, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(append([]byte(roster.RulesContext+"\n"), st...))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	pub, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := roster.RulesSignedBy(pub, st, sig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rules.Take(directory, parsed, rules.Signed{Statement: st, Signature: sig, Key: pub}); err != nil {
		t.Fatal(err)
	}
}

func TestATaskInTheAppWaitsForSomebodyElsesOK(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog()}
	leads := []contract.RuleWho{{Group: "leads"}}
	signRules(t, directory, 1,
		contract.Rule{Who: contract.RuleWho{Person: "priya"}, System: "staff-directory", Level: contract.LevelLook},
		contract.Rule{Who: contract.RuleWho{Person: "priya"}, System: "staff-directory", Level: contract.LevelAsk, Actions: []string{"unlock", "disable"}, OK: leads})
	priya, tomas := rules.As(t.Context(), "priya"), rules.As(t.Context(), "tomas")

	// The lists hold what she may see, and nothing for nobody.
	e, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	for who, want := range map[string]int{"priya": 1, "tomas": 0, "": 0} {
		if cs, err := e.Conns(rules.As(t.Context(), who)); err != nil || len(cs) != want {
			t.Errorf("%q sees %d systems: %v", who, len(cs), err)
		}
	}
	cache, err := ops.index()
	if err != nil {
		t.Fatal(err)
	}
	all := func() ([]tasks.Conn, error) { return e.Conns(rules.Itself(t.Context())) }
	s, err := seenIndex(priya, cache, rules.NewSource(directory), all)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Snaps) != 1 || s.Snaps[0].ConnName != "staff-directory" || len(s.Snaps[0].Accounts) == 0 {
		t.Errorf("her index has %d systems", len(s.Snaps))
	}
	if s, err = seenIndex(tomas, cache, rules.NewSource(directory), all); err != nil || len(s.Snaps) != 0 {
		t.Errorf("his has %d: %v", len(s.Snaps), err)
	}

	unlock := func() client.TaskRun {
		t.Helper()
		plan, err := ops.PreviewTask(priya, "task:staff-directory:unlock", client.TaskRequest{Inputs: map[string]any{"person": personIn(t, s0(t, priya, cache, directory, all), "priya.nair@example.org")}})
		if err != nil {
			t.Fatal(err)
		}
		run, err := ops.RunTask(priya, plan.ID, time.Time{}, false)
		if err != nil || run.State != tasks.RunAsked {
			t.Fatalf("run: %+v %v", run, err)
		}
		return run
	}
	pending := func() approval.Change {
		t.Helper()
		st, _, err := ops.approvals()
		if err != nil {
			t.Fatal(err)
		}
		cs, _ := st.List()
		for _, c := range cs {
			if c.State == approval.Pending {
				return c
			}
		}
		t.Fatal("no change waits")
		return approval.Change{}
	}
	run := unlock()
	c := pending()
	if c.Run != run.ID || c.Asker != "priya" || len(c.Steps) == 0 {
		t.Errorf("asked with %+v", c)
	}
	for ctx, notYours := range map[context.Context]bool{priya: true, tomas: false} {
		v, err := ops.Approvals(ctx)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(v.Changes, func(s client.ApprovalSummary) bool { return s.ID == c.ID })
		if i < 0 {
			t.Fatal("the change is not in the list")
		}
		if s := v.Changes[i]; s.NotYours != notYours || s.MayRefuse != notYours || s.For == "" || len(s.NeedsOK) == 0 || len(s.OKBy) != 0 {
			t.Errorf("whose OK: %+v", s)
		}
		n := 1
		if notYours {
			n = 0
		}
		if o, err := ops.Overview(ctx); err != nil || o.ApprovalsPending != n {
			t.Errorf("%d changes counted, want %d: %v", o.ApprovalsPending, n, err)
		}
	}
	if _, err := ops.DecideApproval(priya, c.ID, true, ""); err == nil || !strings.Contains(err.Error(), "Somebody else decides") {
		t.Errorf("her own OK: %v", err)
	}
	if _, err := ops.DecideApproval(tomas, c.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	done, err := e.Wait(t.Context(), run.ID)
	if err != nil || done.State != tasks.RunDone {
		t.Fatalf("after his OK: %+v %v", done, err)
	}
	if d, err := ops.Approval(priya, c.ID); err != nil || d.Result == nil || d.Result.Run != run.ID || d.Result.OK == nil || !*d.Result.OK || len(d.OKBy) != 1 || len(d.NeedsOK) != 0 {
		t.Errorf("what came of it: %+v %+v %v", d.Result, d.ApprovalSummary, err)
	}

	// Cancelled, and refused: nothing is left to decide, and nothing changes.
	run = unlock()
	if _, err := ops.CancelTaskRun(priya, run.ID); err != nil {
		t.Fatal(err)
	}
	run = unlock()
	c = pending()
	if c.Run != run.ID {
		t.Errorf("the change of a cancelled task still waits")
	}
	if _, err := ops.DecideApproval(tomas, c.ID, false, "not today"); err != nil {
		t.Fatal(err)
	}
	if r, err := e.Get(run.ID); err != nil || r.State != tasks.RunCancelled || r.Why == nil {
		t.Errorf("rejected: %+v %v", r, err)
	}

	// A command typed here isn't narrowed, and the app's calls without a person get nothing.
	if code, out, errOut := invoke(t, env, "tasks", "list"); code != 0 || !strings.Contains(out, "task:staff-directory:unlock") {
		t.Errorf("list: %d %s%s", code, out, errOut)
	}
	if _, err := ops.PreviewTask(context.Background(), "task:staff-directory:unlock", client.TaskRequest{}); err == nil {
		t.Error("nobody planned a task")
	}
	entries, err := activity.Read(directory, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(entries, func(e activity.Entry) bool { return e.RefusedBy == activity.RefusedByRules && e.Person == "" }) {
		t.Error("nobody's call is not in the activity log")
	}
}

func s0(t *testing.T, ctx context.Context, cache *index.Cache, directory string, all func() ([]tasks.Conn, error)) *index.Searcher {
	t.Helper()
	s, err := seenIndex(ctx, cache, rules.NewSource(directory), all)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// personIn is the task input for the person with the email address.
func personIn(t *testing.T, s *index.Searcher, email string) map[string]any {
	t.Helper()
	for _, p := range s.People.List {
		if p.Email == email {
			return map[string]any{"person": p.ID}
		}
	}
	t.Fatalf("no %s", email)
	return nil
}
