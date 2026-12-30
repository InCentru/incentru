// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

const testModule = `{"contract":1,"key":"dir","name":"Example Directory","kind":"builtin","version":"1","language":27,
"actions":{
  "find":{"read_only":true},
  "status":{"read_only":true},
  "list":{"read_only":true},
  "disable":{"undo":"enable"},
  "enable":{},
  "remove_member":{"undo":"add_member"},
  "add_member":{},
  "backup":{},
  "update":{},
  "restore":{},
  "set_password":{"undo":false},
  "delete":{"undo":false},
  "create_user":{"undo":{"action":"delete_user","input":{"id":"out.id"}}},
  "delete_user":{"undo":false,"input_schema":{"type":"object","properties":{"id":{"type":"string"}}}},
  "invite":{"undo":"uninvite"},
  "uninvite":{"input_schema":{"type":"object","properties":{"email":{"type":"string"}}}},
  "grant":{"undo":"revoke"},
  "revoke":{}
},
"tasks":[
  {"key":"leaving","title":"Turn off the account","family":"people","inputs":[
     {"key":"who","label":"Who","type":"text","required":true},{"key":"groups","label":"Groups","type":"list"}],
   "steps":[
     {"key":"find","title":"Find the account","action":"find","input":{"q":"input.who"}},
     {"key":"off","title":"Turn off the account","action":"disable","input":{"id":"steps.find.out.id"},"when":"steps.find.ok"},
     {"key":"leave","title":"Remove from groups","action":"remove_member","each":"input.groups","optional":true,
      "input":{"group":"item","member":"steps.find.out.id"}},
     {"key":"gone","title":"Delete the account","action":"delete","input":{"id":"steps.find.out.id"},"wait_days":30}]},
  {"key":"site","title":"Update the site","recipe":"update_website","steps":[
     {"key":"backup","title":"Back up","action":"backup"},
     {"key":"update","title":"Update","action":"update"},
     {"key":"check","title":"Check the site opens","action":"status","expect":"out.ok"},
     {"key":"rollback","title":"Roll back","action":"restore","after_failure":true,"when":"!steps.check.ok"}]},
  {"key":"reset","title":"Reset a password","inputs":[{"key":"who","label":"Who","type":"text","required":true},
     {"key":"password","label":"New password","type":"password","required":true}],
   "steps":[{"key":"set","title":"Set the password","action":"set_password","input":{"id":"input.who","password":"input.password"}}]},
  {"key":"follow","title":"Turn off and note it","inputs":[{"key":"who","label":"Who","type":"text","required":true}],
   "steps":[
     {"key":"find","title":"Find the account","action":"find","input":{"q":"input.who"}},
     {"key":"off","title":"Turn off the account","action":"disable","input":{"id":"steps.find.out.id"}},
     {"key":"note","title":"Note it","action":"update","when":"steps.off.ok","input":{"id":"steps.find.out.id"}}]},
  {"key":"join","title":"Add an account","inputs":[{"key":"who","label":"Who","type":"text","required":true},
     {"key":"password","label":"Password","type":"password","required":true}],
   "steps":[
     {"key":"create","title":"Create the account","action":"create_user","input":{"name":"input.who","password":"input.password"}},
     {"key":"invite","title":"Invite","action":"invite","input":{"email":"input.who","password":"input.password"}},
     {"key":"staff","title":"Add to staff","action":"grant","input":{"group":"'staff'","member":"input.who"}},
     {"key":"admins","title":"Add to admins","action":"grant","input":{"group":"'admins'","member":"input.who"}}]},
  {"key":"out","title":"Turn someone off","family":"people","inputs":[
     {"key":"person","label":"Who","type":"person","required":true},{"key":"groups","label":"Groups","type":"list"}],
   "steps":[
     {"key":"off","title":"Turn off the account","action":"disable","input":{"id":"input.person.id"}},
     {"key":"leave","title":"Remove from groups","action":"remove_member","each":"input.groups","optional":true,
      "input":{"group":"item","member":"input.person.id"}},
     {"key":"gone","title":"Delete the account","action":"delete","input":{"id":"input.person.id"},"wait_days":30}]},
  {"key":"count","title":"Count accounts","recipe":"report","steps":[
     {"key":"list","title":"List accounts","action":"list","show":{"label":"Accounts","rows":"out.items","columns":[{"label":"Name","value":"row.name"},
     {"label":"Signs","value":"signs(text(get(row, 'login'))).join(', ')"},
     {"label":"Sign-up signs","value":"signs(text(get(row, 'login')), text(get(row, 'display_name'))).join(', ')"}]}}]}
]}`

type fakeConn struct{ m *contract.Module }

func (f fakeConn) Manifest() connector.Manifest {
	var as []connector.Action
	for k, a := range f.m.Actions {
		as = append(as, connector.Action{Key: k, ReadOnly: a.ReadOnly})
	}
	return connector.Manifest{Key: f.m.Key, Actions: as}
}
func (f fakeConn) Invoke(context.Context, connector.Call) (map[string]any, error) { return nil, nil }
func (f fakeConn) Module() *contract.Module                                       { return f.m }

type call struct {
	action string
	input  map[string]any
	dry    bool
}

type fake struct {
	mu      sync.Mutex
	calls   []call
	outs    map[string]any
	entries []activity.Entry
	now     time.Time
	// outFor, when set, gives the output of a call that is not a dry run.
	outFor func(action string) any
}

func (f *fake) run(_ context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	inv := t.GetInvoke()
	var in map[string]any
	_ = json.Unmarshal(inv.GetInputJson(), &in)
	f.mu.Lock()
	f.calls = append(f.calls, call{inv.GetAction(), in, t.GetDryRun()})
	out := f.outs[inv.GetAction()]
	if f.outFor != nil && !t.GetDryRun() {
		if o := f.outFor(inv.GetAction()); o != nil {
			out = o
		}
	}
	f.mu.Unlock()
	if out == nil {
		out = map[string]any{}
	}
	raw, _ := json.Marshal(out)
	return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
}

func (f *fake) changes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if !c.dry && !slices.Contains([]string{"find", "status", "list"}, c.action) {
			b, _ := json.Marshal(c.input)
			out = append(out, c.action+" "+string(b))
		}
	}
	return out
}

func newEngine(t *testing.T, store *Store) (*Engine, *fake) {
	t.Helper()
	m, err := contract.Parse([]byte(testModule))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{outs: map[string]any{"find": map[string]any{"id": "u1"}}, now: time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)}
	conn := Conn{Connection: local.Connection{ID: "c1", Name: "directory", Connector: "dir"}, C: fakeConn{m}}
	e := New(Config{
		Conns: func() ([]Conn, error) { return []Conn{conn}, nil },
		Run:   f.run,
		Activity: func(en activity.Entry) {
			f.mu.Lock()
			f.entries = append(f.entries, en)
			f.mu.Unlock()
		},
		Store: store,
		Now: func() time.Time {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.now
		},
	})
	return e, f
}

func wait(t *testing.T, e *Engine, id string) *Run {
	t.Helper()
	// Long lists take a while on a busy machine; Wait returns as soon as the run ends.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	r, err := e.Wait(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatalf("the run is still %s after a minute", r.State)
	}
	return r
}

func TestPlanShowsChangesAndTheRunDoesExactlyThem(t *testing.T) {
	e, f := newEngine(t, nil)
	ctx := context.Background()
	defs, err := e.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range defs {
		ids = append(ids, d.ID)
	}
	for _, want := range []string{"recipe:update_website", "recipe:report", "task:directory:leaving"} {
		if !slices.Contains(ids, want) {
			t.Fatalf("list: %v", ids)
		}
	}
	p, err := e.Plan(ctx, "task:directory:leaving", Request{Inputs: map[string]any{"who": "jonas", "groups": "finance, sales"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Summary(); got != "4 changes in 1 system" {
		t.Fatalf("summary: %s", got)
	}
	steps := p.Systems[0].Steps
	if steps[0].State != StateRead || steps[1].Items[0].Input["id"] != "u1" || len(steps[2].Items) != 2 || !steps[3].Later {
		b, _ := json.MarshalIndent(p, "", " ")
		t.Fatalf("plan: %s", b)
	}
	if len(f.changes()) != 0 {
		t.Fatalf("the plan changed something: %v", f.changes())
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	r = wait(t, e, r.ID)
	if r.State != RunWaiting {
		t.Fatalf("state: %s", r.State)
	}
	want := []string{`disable {"id":"u1"}`, `remove_member {"group":"finance","member":"u1"}`, `remove_member {"group":"sales","member":"u1"}`}
	if got := f.changes(); !slices.Equal(got, want) {
		t.Fatalf("changes: %v", got)
	}
	n := 0
	for _, en := range f.entries {
		if en.Run == r.ID && en.Change && en.Tool == activity.ClientTool && en.Task == "task:directory:leaving" {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("activity: %+v", f.entries)
	}
	if _, err := e.Cancel(t.Context(), r.ID); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	if _, _, err := e.Undo(ctx, r.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	want = []string{`add_member {"group":"sales","member":"u1"}`, `add_member {"group":"finance","member":"u1"}`, `enable {"id":"u1"}`}
	if got := f.changes(); !slices.Equal(got, want) {
		t.Fatalf("undo: %v", got)
	}
	r, _ = e.Get(r.ID)
	if r.State != RunUndone {
		t.Fatalf("after undo: %s", r.State)
	}
}

func TestALaterStepSeesAReadFromThePlan(t *testing.T) {
	e, f := newEngine(t, nil)
	ctx := context.Background()
	p, err := e.Plan(ctx, "task:directory:follow", Request{Inputs: map[string]any{"who": "jonas"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	r = wait(t, e, r.ID)
	want := []string{`disable {"id":"u1"}`, `update {"id":"u1"}`}
	if got := f.changes(); r.State != RunDone || !slices.Equal(got, want) {
		b, _ := json.MarshalIndent(r, "", " ")
		t.Fatalf("%s: %v\n%s", r.State, got, b)
	}
}

func TestAFailedCheckRollsBack(t *testing.T) {
	e, f := newEngine(t, nil)
	f.outs["status"] = map[string]any{"ok": false}
	ctx := context.Background()
	p, err := e.Plan(ctx, "recipe:update_website", Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	r = wait(t, e, r.ID)
	if got := f.changes(); r.State != RunFailed || !slices.Equal(got, []string{"backup {}", "update {}", "restore {}"}) {
		t.Fatalf("%s: %v", r.State, got)
	}
}

func TestAReportShowsItsResultsAtOnce(t *testing.T) {
	e, f := newEngine(t, nil)
	f.outs["list"] = map[string]any{"items": []any{map[string]any{"name": "Mei Chen"}, map[string]any{"name": "Jonas Berg"}}}
	p, err := e.Plan(context.Background(), "recipe:report", Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	res := p.Results()
	if !p.Report || len(res) != 1 || len(res[0].Rows) != 2 || res[0].Rows[1][0] != "Jonas Berg" {
		t.Fatalf("report: %v %+v", p.Report, res)
	}
}

func TestReportColumnsShowOnlySignUpSigns(t *testing.T) {
	e, f := newEngine(t, nil)
	f.outs["list"] = map[string]any{"items": []any{
		map[string]any{"name": "First", "login": "promo2207", "display_name": " promo2207 "},
		map[string]any{"name": "Second", "login": "jane@casino.example", "display_name": "Jane"},
		map[string]any{"name": "Third", "login": "lee"},
	}}
	p, err := e.Plan(context.Background(), "recipe:report", Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"First", "promotional word", "promotional word, display name is the login"},
		{"Second", "", ""},
		{"Third", "", "no display name"},
	}
	if got := p.Results(); len(got) != 1 || !reflect.DeepEqual(got[0].Rows, want) {
		t.Fatalf("report: %+v", got)
	}
}

func TestStoredRunsWaitScheduleAndKeepNoPassword(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	e, f := newEngine(t, NewStore(dir, env))
	ctx := context.Background()

	// A password is used and never written down.
	p, err := e.Plan(ctx, "task:directory:reset", Request{Inputs: map[string]any{"who": "u1", "password": "Tr1cky-Secret"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Start(ctx, p.ID, By{}, f.now.Add(time.Hour)); err != ErrPassword {
		t.Fatalf("scheduled with a password: %v", err)
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); r.State != RunDone {
		t.Fatalf("reset: %s", r.State)
	}
	files, _ := filepath.Glob(filepath.Join(dir, Dir, "runs", "*"))
	for _, name := range files {
		if strings.HasSuffix(name, ".lock") {
			continue
		}
		b, _ := os.ReadFile(name)
		_, plain, err := env.Get(strings.TrimSpace(string(b)))
		if err != nil || strings.Contains(plain, "Tr1cky-Secret") {
			t.Fatalf("stored run: %v %s", err, plain)
		}
	}

	// A scheduled run starts once, when its time comes.
	p, err = e.Plan(ctx, "recipe:update_website", Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err = e.Start(ctx, p.ID, By{}, f.now.Add(2*time.Hour))
	if err != nil || r.State != RunScheduled {
		t.Fatalf("schedule: %v %+v", err, r)
	}
	f.calls = nil
	if err := e.Due(ctx); err != nil || len(f.changes()) != 0 {
		t.Fatalf("early: %v %v", err, f.changes())
	}
	f.now = f.now.Add(3 * time.Hour)
	f.outs["status"] = map[string]any{"ok": true}
	for range 2 {
		if err := e.Due(ctx); err != nil {
			t.Fatal(err)
		}
		r = wait(t, e, r.ID)
	}
	if got := f.changes(); r.State != RunDone || !slices.Equal(got, []string{"backup {}", "update {}"}) {
		t.Fatalf("scheduled run: %s %v", r.State, got)
	}

	// A step that waits runs through Due once its days have passed.
	p, err = e.Plan(ctx, "task:directory:leaving", Request{Inputs: map[string]any{"who": "jonas"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err = e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); r.State != RunWaiting {
		t.Fatalf("leaving: %s", r.State)
	}
	f.calls = nil
	f.now = f.now.AddDate(0, 0, 31)
	if err := e.Due(ctx); err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); r.State != RunDone || !slices.Equal(f.changes(), []string{`delete {"id":"u1"}`}) {
		t.Fatalf("after the wait: %s %v", r.State, f.changes())
	}
}

func TestUndoUsesTheCreatedIDAndLeavesWhatWasAlreadySo(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	e, f := newEngine(t, NewStore(dir, env))
	ctx := context.Background()
	f.outs["create_user"] = map[string]any{"id": "new-7"}
	// The person is already in staff: the system says it changed nothing.
	grants := 0
	p, err := e.Plan(ctx, "task:directory:join", Request{Inputs: map[string]any{"who": "ana", "password": "Tr1cky-Secret"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.outFor = func(action string) any {
		if action == "grant" {
			grants++
			if grants == 1 {
				return map[string]any{"changed": false}
			}
			return map[string]any{"changed": true}
		}
		return nil
	}
	f.mu.Unlock()
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); r.State != RunDone {
		t.Fatalf("join: %s", r.State)
	}

	// Undo from a fresh start, where the stored run no longer holds the password.
	e2, f2 := newEngine(t, NewStore(dir, env))
	steps, _, err := e2.Undo(ctx, r.ID, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`revoke {"group":"admins","member":"ana"}`, `uninvite {"email":"ana"}`, `delete_user {"id":"new-7"}`}
	if got := f2.changes(); !slices.Equal(got, want) {
		t.Fatalf("undo: %v %+v", got, steps)
	}
	r, _ = e2.Get(r.ID)
	if r.State != RunUndone {
		t.Fatalf("after undo: %s", r.State)
	}
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			if st.Title == "Add to staff" && (!st.Items[0].Unchanged || st.Items[0].CanUndo() || st.State != StateDone) {
				t.Fatalf("unchanged step: %+v %+v", st, st.Items[0])
			}
			if st.Title == "Create the account" && st.State != StateUndone {
				t.Fatalf("created step: %+v", st)
			}
		}
	}
}

func TestStepsReadTheTime(t *testing.T) {
	m, err := contract.Parse([]byte(`{"contract":1,"key":"crm","name":"Example CRM","kind":"builtin","version":"1","language":14,
"actions":{"list":{"read_only":true},"note":{},"remind":{}},
"tasks":[{"key":"quiet","title":"Note the quiet deals","steps":[
  {"key":"find","title":"Find them","action":"list","input":{"before":"day(now, -30)"}},
  {"key":"note","title":"Note them","action":"note","each":"steps.find.out.items.filter(x, x.changed < day(now, -30))",
   "input":{"id":"item.id","at":"now"}},
  {"key":"remind","title":"Remind","action":"remind","when":"steps.note.ok","input":{"on":"day(now, 7)"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	e, f := newEngine(t, nil)
	conn := Conn{Connection: local.Connection{ID: "c1", Name: "crm", Connector: "crm"}, C: fakeConn{m}}
	e.cfg.Conns = func() ([]Conn, error) { return []Conn{conn}, nil }
	f.outs["list"] = map[string]any{"items": []any{map[string]any{"id": "d1", "changed": "2026-01-05"},
		map[string]any{"id": "d2", "changed": "2026-02-20"}}}
	ctx := context.Background()
	plan := func() *Plan {
		p, err := e.Plan(ctx, "task:crm:quiet", Request{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := plan()
	if got := f.calls[0].input["before"]; got != "2026-01-31" {
		t.Fatalf("the read asked for deals before %v", got)
	}
	later := func(d time.Duration) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.now = f.now.Add(d)
	}
	later(time.Minute)
	if !reflect.DeepEqual(first.Binding(), plan().Binding()) {
		t.Fatal("a plan made a minute later needs another approval")
	}
	r, err := e.Start(ctx, first.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	r = wait(t, e, r.ID)
	want := []string{`note {"at":"2026-03-02T09:00:00Z","id":"d1"}`, `remind {"on":"2026-03-09"}`}
	if got := f.changes(); r.State != RunDone || !slices.Equal(got, want) {
		t.Fatalf("%s: %v", r.State, got)
	}
	later(24 * time.Hour)
	if reflect.DeepEqual(first.Binding(), plan().Binding()) {
		t.Fatal("a plan made the next day has the same binding")
	}
}

func TestLDAPUndoNeedsTheEntryAfterTheWrite(t *testing.T) {
	e, _ := newEngine(t, nil)
	s := &System{Connector: "ldap", conn: Conn{C: connector.NewLDAP()}}
	cs := contract.Step{Key: "set", Action: "modify", Input: map[string]string{
		"dn": "'cn=Ann,dc=example,dc=org'", "changes": "{'userPassword': {'op': 'replace', 'values': ['example-password']}}",
	}}
	p := &Plan{Systems: []*System{s}}
	e.planSystem(t.Context(), p, s, contract.Task{Steps: []contract.Step{cs}}, Request{}, &previews{})
	if p.UndoWord() != "no" {
		t.Fatalf("password-only plan: %s", p.UndoWord())
	}
	// A write can succeed even when the directory refuses the read afterwards.
	for _, action := range []string{"add", "modify"} {
		out := map[string]any{"dn": "cn=Ann,dc=example,dc=org", "before": map[string]any{"title": []any{"Manager"}}}
		got, in := undoFor(s, contract.Step{Action: action}, &Item{Out: out})
		if got != "" {
			t.Errorf("%s without a readable entry would run %s with %v", action, got, in)
		}
	}
}
