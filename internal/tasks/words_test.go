// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/ready"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
)

const moveCopy = `{"version":2,"name":"Move someone",
"inputs":[{"key":"who","label":"Who?","type":"text","required":true},{"key":"like","label":"Like whom?","type":"text","required":true}],
"steps":[{"key":"m","every":"changing_team","input":{"person":{"ask":"who"},"colleague":{"ask":"like"}}}]}`

func move(who, like string) Request {
	return Request{Inputs: map[string]any{"who": who, "like": like}}
}

func TestACopyOfChangingTeamIsAsCareful(t *testing.T) {
	e, _ := changingEngine(t, func(snaps []*index.Snapshot) { snaps[1].LastFull = time.Time{} })
	e.cfg.Own = NewOwnStore(t.TempDir(), nil)
	saveOwn(t, e, "move", moveCopy)
	p := planOwnTask(t, e, "move", move("amara.okafor", "omar.haddad"))
	if len(p.Systems) != 2 {
		t.Fatalf("%d systems", len(p.Systems))
	}
	// The colleague's administrator groups are named, and are not given without the tick.
	if got := groupsOf(p.Systems[0]); got != "leave:sales leave_admin:crm join:eng join_admin:Administrators" {
		t.Fatalf("groups: %s", got)
	}
	if i := slices.IndexFunc(p.Systems[0].Steps, func(s *Step) bool { return s.Key == "join_admin" }); p.Systems[0].Steps[i].On {
		t.Fatal("the step that gives administrator rights is on")
	}
	if p.Systems[1].LeftOut == nil || !strings.Contains(p.Systems[1].LeftOut.English(), "does not have the whole list") {
		t.Fatalf("the system incentru cannot be sure of: %v", p.Systems[1].LeftOut)
	}
	var in *InputError
	if _, err := e.Plan(t.Context(), PrefixOwn+"move", move("amara.okafor", "amara.okafor"), nil); !errors.As(err, &in) || !strings.Contains(err.Error(), "not the person who changes team") {
		t.Fatalf("the person as their own colleague: %v", err)
	}
	if _, err := e.Plan(t.Context(), PrefixOwn+"move", move("amara.okafor", "nobody.known"), nil); err == nil {
		t.Fatal("a colleague nobody matches")
	}
}

const everyPassword = `{"version":2,"name":"New password","systems":{"staff":{"integration":"staff"}},
"inputs":[{"key":"p","label":"Who","type":"text","required":true},{"key":"w","label":"Password","type":"password","required":true}],
"steps":[{"key":"s","every":"set_password","systems":["staff"],"input":{"person":{"ask":"p"},"password":{"ask":"w"}}}]}`

func TestAPasswordGoesOnlyToSystemsThatAreNamed(t *testing.T) {
	e, _ := newJobs(t, nil)
	file, err := contract.ParseOwnTask([]byte(everyPassword))
	if err != nil {
		t.Fatal(err)
	}
	if d, err := e.OwnDef(t.Context(), file); err != nil || d.Problem != nil || !slices.Equal(d.Systems(), []string{"staff"}) {
		t.Fatalf("named: %v %v %v", d.Systems(), d.Problem, err)
	}
	file.Steps[0].Systems = nil
	if d, _ := e.OwnDef(t.Context(), file); d.Problem == nil || !strings.Contains(d.Problem.English(), "password") {
		t.Fatalf("not named: %v", d.Problem)
	}
	// The word is a step's, and never a task that runs by itself on every system.
	id := WordID("set_password", nil)
	if _, err := e.Def(t.Context(), id); err != nil {
		t.Fatalf("its form: %v", err)
	}
	if _, err := e.Plan(t.Context(), id, Request{Inputs: map[string]any{"person": "mei@example.org", "password": "Example-pass-1"}}, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("run by itself: %v", err)
	}
}

func TestAnUnavailableWordIsNamedByItsTitle(t *testing.T) {
	e, _ := changingEngine(t, nil)
	d, err := e.OwnDef(t.Context(), ready.Bundled().Task("announcement").File)
	if err != nil || d.Problem == nil || !strings.Contains(d.Problem.In("en", nil), "Send an announcement") {
		t.Fatalf("missing word: %v %v", err, d.Problem)
	}
	if ro := d.Problem.In("ro", nil); strings.Contains(ro, "Send an announcement") {
		t.Fatalf("the title stays English: %s", ro)
	}
}

func TestAStepForEverySystemGrowsWithTheSystems(t *testing.T) {
	e, _ := changingEngine(t, nil)
	all, _ := e.cfg.Conns()
	now := all[:1]
	e.cfg.Conns = func() ([]Conn, error) { return slices.Clone(now), nil }
	e.cfg.Own = NewOwnStore(t.TempDir(), nil)
	saveOwn(t, e, "move", moveCopy)
	words, err := e.WordSteps(t.Context())
	if err != nil || !slices.ContainsFunc(words, func(d Def) bool { return d.ID == "word:changing_team" }) {
		t.Fatalf("cannot choose the word on one system: %v", err)
	}
	systems := func() string {
		t.Helper()
		d, err := e.Def(t.Context(), PrefixOwn+"move")
		if err != nil || d.Problem != nil {
			t.Fatalf("%v %v", err, d.Problem)
		}
		return strings.Join(d.Systems(), " ")
	}
	if got := systems(); got != "directory" {
		t.Fatalf("one system: %s", got)
	}
	now = all
	if got := systems(); got != "directory site" {
		t.Fatalf("a second one: %s", got)
	}
}

func TestAStepForEverySystemNamesNoHiddenOne(t *testing.T) {
	e, _ := changingEngine(t, nil)
	e.cfg.Own = NewOwnStore(t.TempDir(), nil)
	saveOwn(t, e, "move", moveCopy)
	set := rulesOn(e)
	set(rule(contract.LevelChange))
	ctx := rules.For(t.Context(), rules.Caller{Person: "priya"})
	d, err := e.Def(ctx, PrefixOwn+"move")
	if err != nil || strings.Contains(strings.Join(d.Systems(), " ")+d.Title, "site") {
		t.Fatalf("%v %v", d.Systems(), err)
	}
	p, err := e.Plan(ctx, PrefixOwn+"move", move("amara.okafor", "omar.haddad"), nil)
	if err == nil && slices.ContainsFunc(p.Systems, func(s *System) bool { return s.Conn == "site" }) || err != nil && strings.Contains(err.Error(), "site") {
		t.Fatalf("the plan names the hidden system: %v", err)
	}
	set() // nothing is allowed any more
	if d, err := e.Def(ctx, PrefixOwn+"move"); err == nil && (len(d.Systems()) > 0 || d.Problem != nil && strings.Contains(d.Problem.English(), "directory")) {
		t.Fatalf("no system is theirs to see: %v %v", d.Systems(), d.Problem)
	}
}

func TestAReportHasEverySectionOfASystem(t *testing.T) {
	e := reportEngine(t, nil)
	all, _ := e.cfg.Conns()
	m := *all[0].Module()
	second := m.Tasks[slices.IndexFunc(m.Tasks, func(t contract.Task) bool { return t.Recipe == contract.RecipeReport })]
	second.Key, second.Title, second.Family = "site_section", "The site", "website"
	m.Tasks = append(slices.Clone(m.Tasks), second)
	all[0].C = fakeConn{&m}
	e.cfg.Conns = func() ([]Conn, error) { return all, nil }
	for id, want := range map[string]int{"recipe:report": 3, "recipe:helpdesk_report": 1, "recipe:website_report": 1} {
		if d, err := e.Def(t.Context(), id); err != nil || len(d.Parts) != want {
			t.Errorf("%s: %d sections, %v", id, len(d.Parts), err)
		}
	}
}

func TestAReadyMadeFileWithTwoSteps(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	e, f := ownEngine(t, NewStore(t.TempDir(), env), nil)
	set, err := ready.Load(fstest.MapFS{
		"tasks/follow_up/task.json": {Data: []byte(`{"version":2,"name":"Follow up","systems":{"shop":{"integration":"shop"},"desk":{"integration":"desk"}},
"inputs":[{"key":"text","label":"What to write?","type":"long_text"}],
"steps":[{"key":"note","system":"shop","action":"note","input":{"id":{"always":"7"},"text":{"ask":"text"}}},
{"key":"tell","system":"desk","action":"send","input":{"text":{"from":{"step":"note","value":"text"}}}}]}`)},
		"tasks/follow_up/about.json": {Data: []byte(`{"version":"1.0.0","family":"helpdesk"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	e.cfg.Ready = func() *ready.Set { return set }
	const id = PrefixRecipe + "follow_up"
	listed := func() bool {
		defs, err := e.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(defs, func(d Def) bool { return d.ID == id && d.Family == "helpdesk" })
	}
	if !listed() {
		t.Fatal("it is not in the list")
	}
	p, err := e.Plan(t.Context(), id, Request{Inputs: map[string]any{"text": "Hello"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := startPlan(t, e, p)
	if r.State != RunDone || r.Plan.Task != id || len(f.changes()) != 2 {
		t.Fatalf("run %s of %s: %v", r.State, r.Plan.Task, f.changes())
	}
	if _, r, err = e.Undo(context.Background(), r.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); len(f.changes()) != 4 {
		t.Fatalf("undone: %s %v", r.State, f.changes())
	}
	all, _ := e.cfg.Conns()
	e.cfg.Conns = func() ([]Conn, error) { return all[:1], nil }
	if listed() {
		t.Fatal("it is in the list without a system it needs")
	}
}

func TestASharedTaskKeepsOnlyStartsThatNameNobody(t *testing.T) {
	task, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Tell everyone","inputs":[{"key":"message","label":"Message","type":"text"}],
"steps":[{"key":"a","every":"announcement","input":{"message":{"ask":"message"}}}],"when":[
{"key":"plain","name":"Each Friday","on":{"schedule":{"every":"week","days":["fri"],"at":"15:00"}},"then":[{"tell":{"here":true}}]},
{"key":"address","name":"With an address","on":{"schedule":{"every":"week","days":["fri"],"at":"15:00"}},"then":[{"tell":{"email":true,"to":["mei@example.org"]}}]},
{"key":"value","name":"With a value","on":{"schedule":{"every":"week","days":["fri"],"at":"15:00"}},"input":{"message":"'For Mei Chen'"}},
{"key":"system","name":"On one system","on":{"schedule":{"every":"week","days":["fri"],"at":"15:00"}},"systems":["office"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := sharedWhens(task.When, func(s string, _ int) string { return s })
	if len(got) != 1 || got[0].Name != "Each Friday" || got[0].Key != "start1" {
		t.Fatalf("shared: %+v", got)
	}
}
