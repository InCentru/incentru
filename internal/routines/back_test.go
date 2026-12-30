// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

const siteModule = `{"contract":1,"key":"site","name":"Example site","kind":"builtin","version":"1","language":7,
"actions":{"watch_down":{"read_only":true},"restart":{}},
"tasks":[{"key":"restart","title":"Restart","steps":[{"key":"restart","title":"Restart","action":"restart"}]}],
"watches":[{"key":"down","title":"Website down","topic":"site_down","read":{"action":"watch_down","when":"out.found"},
  "says":"Websites on {system} that don't answer: {count}"}]}`

// sites is a world with a website system whose sites go down and come back.
type sites struct {
	*world
	down   []string
	fails  bool
	conns  []tasks.Conn
	shown  int
	checks int
}

func newSites(t *testing.T) *sites {
	t.Helper()
	w := newWorldWith(t, time.Date(2026, 12, 14, 7, 0, 0, 0, time.Local), siteModule)
	s := &sites{world: w}
	m, err := contract.Parse([]byte(siteModule))
	if err != nil {
		t.Fatal(err)
	}
	s.conns = []tasks.Conn{{Connection: local.Connection{ID: "c1", Name: "Website", Connector: "site",
		Config: map[string]any{"addresses": "example.org example.com"}}, C: fakeConn{m}}}
	w.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return s.conns, nil }, Now: w.clock,
		Store: tasks.NewStore(w.dir, w.e.cfg.Env),
		Run: func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
			if task.GetInvoke().GetAction() != "watch_down" {
				w.mu.Lock()
				if !task.GetDryRun() {
					w.calls = append(w.calls, task.GetInvoke().GetAction())
				}
				w.mu.Unlock()
				return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(`{}`)}}}, ""
			}
			s.checks++
			if s.fails {
				return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, Message: "offline"}}}}, "offline"
			}
			items := []any{}
			for _, d := range s.down {
				items = append(items, map[string]any{"address": d})
			}
			raw, _ := json.Marshal(map[string]any{"found": len(items) > 0, "items": items})
			return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
		}})
	w.e.cfg.Tasks = w.tasks
	if _, err := w.e.FromReady(t.Context(), "site_down", nil); err != nil {
		t.Fatal(err)
	}
	return s
}

// after moves the clock on by d, with only the sites given down, and gives what was told.
func (s *sites) after(d time.Duration, down ...string) string {
	s.t.Helper()
	s.set(s.clock().Add(d))
	s.down = down
	s.tick()
	return s.told()
}

// told is what the person was told since it was last asked.
func (s *sites) told() string {
	var out []string
	for _, n := range s.notes[s.shown:] {
		out = append(out, n.Body)
	}
	s.shown = len(s.notes)
	return strings.Join(out, " | ")
}

func (s *sites) want(what, got, want string) {
	s.t.Helper()
	if got != want {
		s.t.Fatalf("%s: told %q, want %q", what, got, want)
	}
}

const quarter = 15 * time.Minute

func TestAWebsiteDownIsToldOnceAndBackOnce(t *testing.T) {
	s := newSites(t)
	s.want("up", s.after(0), "")
	s.want("down", s.after(quarter, "example.org"), "example.org is down")
	s.want("still down", s.after(quarter, "example.org")+s.after(quarter, "example.org"), "")
	if u, _ := s.e.Unseen(); len(u) != 1 || s.e.Headline(t.Context(), i18n.English, u[0]) != "example.org is down" {
		t.Fatalf("the app shows %+v", u)
	}
	s.want("back", s.after(quarter), "example.org is back. It was down for about 45 minutes.")
	if u, _ := s.e.Unseen(); len(u) != 0 {
		t.Fatalf("the app still shows %+v", u)
	}
	s.want("still up", s.after(quarter), "")
	s.want("down again", s.after(quarter, "example.org"), "example.org is down")
	s.want("back again", s.after(3*time.Hour), "example.org is back. It was down for about 3 hours.")
	if n := len(s.e.Runs("site-down")); n != 4 {
		t.Fatalf("%d runs are kept", n)
	}
}

func TestAWebsiteIsCheckedEveryQuarterHour(t *testing.T) {
	s := newSites(t)
	for range 30 {
		s.after(time.Minute)
	}
	if s.checks != 2 {
		t.Fatalf("%d checks in half an hour", s.checks)
	}
	it, _ := s.e.Get("site-down")
	if it.Checked.IsZero() || CheckedWords(i18n.English, it.Checked, s.clock()) != "Last checked today at 07:16: all fine" {
		t.Fatalf("checked: %v", it.Checked)
	}
}

func TestTwoWebsitesDownAreToldApart(t *testing.T) {
	s := newSites(t)
	s.want("one", s.after(quarter, "example.org"), "example.org is down")
	s.want("the other", s.after(quarter, "example.org", "example.com"), "example.com is down")
	s.want("the other back", s.after(quarter, "example.org"), "example.com is back. It was down for about 15 minutes.")
	u, _ := s.e.Unseen()
	if len(u) != 1 || len(u[0].Found) != 1 || s.e.Says(t.Context(), i18n.English, u[0].Found[0]) != "example.org is down" {
		t.Fatalf("the app shows %+v", u)
	}
	s.want("back", s.after(quarter), "example.org is back. It was down for about 45 minutes.")
	s.want("both", s.after(quarter, "example.org", "example.com"), "example.org is down\nexample.com is down")
}

func TestACheckThatCannotRunSaysNothing(t *testing.T) {
	s := newSites(t)
	s.fails = true
	s.want("offline from the start", s.after(quarter), "")
	if it, _ := s.e.Get("site-down"); !it.Checked.IsZero() {
		t.Fatal("a check that could not run is shown as fine")
	}
	s.fails = false
	s.want("down", s.after(quarter, "example.org"), "example.org is down")
	s.fails = true
	s.want("offline", s.after(quarter), "")
	if _, err := s.e.RunNow(context.Background(), "site-down"); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.e.Unseen(); len(u) != 1 {
		t.Fatal("the app forgot the website that is down")
	}
	s.fails = false
	s.want("back", s.after(quarter), "example.org is back. It was down for about 30 minutes.")
}

func TestRunNowTellsOnce(t *testing.T) {
	s := newSites(t)
	s.after(0)
	s.down = []string{"example.org"}
	r, err := s.e.RunNow(context.Background(), "site-down")
	if err != nil || s.e.Headline(t.Context(), i18n.English, r) != "example.org is down" {
		t.Fatalf("run now: %+v %v", r, err)
	}
	s.want("run now", s.told(), "example.org is down")
	s.want("the next check", s.after(quarter, "example.org"), "")
	s.down = nil
	r, err = s.e.RunNow(context.Background(), "site-down")
	if err != nil || s.e.Headline(t.Context(), i18n.English, r) != "example.org is back. It was down for about 15 minutes." {
		t.Fatalf("run now: %+v %v", r, err)
	}
	s.told()
	s.want("the next check", s.after(quarter), "")
}

func TestWhatThePersonTookOutIsNotBack(t *testing.T) {
	s := newSites(t)
	s.want("down", s.after(quarter, "example.org"), "example.org is down")
	s.conns[0].Config = map[string]any{"addresses": "example.com"}
	s.want("address taken out", s.after(quarter), "")
	s.want("down", s.after(quarter, "example.com"), "example.com is down")
	s.conns = nil
	s.want("system removed", s.after(quarter), "")
	if st, _ := s.e.st.state(); len(st.of("site-down").Open) != 0 {
		t.Fatalf("open: %+v", st.of("site-down").Open)
	}
}

func TestTurnedOffForgetsWhatWasDown(t *testing.T) {
	s := newSites(t)
	s.want("down", s.after(quarter, "example.org"), "example.org is down")
	for _, on := range []bool{false, true} {
		if err := s.e.SetOn(t.Context(), "site-down", on); err != nil {
			t.Fatal(err)
		}
	}
	s.want("up since", s.after(quarter), "")
}

func TestBeingBackRunsNoTask(t *testing.T) {
	s := newSites(t)
	no := false
	if _, err := s.e.Save(t.Context(), contract.Routine{ID: "restart", Name: "Restart", AskFirst: &no,
		When: contract.When{Found: &contract.WhenFound{Watches: []string{"site_down"}, Every: "15m", Back: true}},
		If:   "size(found) > 0",
		Do:   []contract.Do{{Task: &contract.DoTask{ID: "task:Website:restart"}}, {Tell: &contract.DoTell{Here: true}}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.e.SetOn(t.Context(), "site-down", false); err != nil {
		t.Fatal(err)
	}
	s.want("down", s.after(quarter, "example.org"), "example.org is down")
	s.want("back", s.after(quarter), "example.org is back. It was down for about 15 minutes.")
	for _, r := range s.e.Runs("restart") {
		if r.TaskRun != "" {
			if _, err := s.tasks.Wait(context.Background(), r.TaskRun); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := s.changes(); !slices.Equal(got, []string{"restart"}) {
		t.Fatalf("ran %v", got)
	}
}

func TestTheStateFileHoldsStandIns(t *testing.T) {
	s := newSites(t)
	s.after(quarter, "Mei Chen")
	b, err := os.ReadFile(filepath.Join(s.dir, Dir, "state.json"))
	if err != nil || strings.Contains(string(b), "Mei Chen") || !strings.Contains(string(b), "[Person 1]") {
		t.Fatalf("state: %s %v", b, err)
	}
}

// Every ready-made routine can be turned on with a system there is: a built-in one, or one from
// the marketplace.
func TestReadyRoutinesHaveSomethingToUse(t *testing.T) {
	have := map[string]bool{
		newAdmins.Topic:  true,
		leftAccess.Topic: true,
		"person_leaving": true, // BambooHR, from the marketplace
		"person_joining": true, // an HR system, from the marketplace
	}
	sections := map[string]bool{}
	builtin := connector.Builtin()
	for _, key := range builtin.Keys() {
		m := builtin.Module(key)
		for _, w := range m.Watches {
			have[w.Topic] = true
		}
		for _, k := range m.Tasks {
			have[k.Recipe] = true
			if contract.IsReport(k.Recipe) {
				sections[k.Family] = true
			}
		}
	}
	for _, r := range contract.ReadyRoutines() {
		if !slices.ContainsFunc(r.Needs, func(n string) bool {
			rec := contract.Recipe(n)
			return n == "accounts" || n == "systems" || have[n] || rec != nil && slices.ContainsFunc(rec.Sections, func(s string) bool { return sections[s] })
		}) {
			t.Errorf("no system offers what the ready-made routine %s needs", r.Key)
		}
	}
}

func TestTheRoutineSpeaksForTheWebsitesItWatches(t *testing.T) {
	s := newSites(t)
	speaks := func(what string, wantDown, wantLooked bool) {
		t.Helper()
		down, looked, err := s.e.SitesWatched(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, up := looked["c1"]; down["c1"] != wantDown || up != wantLooked {
			t.Fatalf("%s: down %v, looked %v", what, down, looked)
		}
	}
	speaks("before the first check", false, false)
	s.after(quarter)
	speaks("up", false, true)
	s.after(quarter, "example.org")
	speaks("down", true, false)
	if u, _ := s.e.Unseen(); len(u) != 1 {
		t.Fatalf("the app shows %d cards", len(u))
	}
	s.after(quarter)
	speaks("back", false, true)
	if _, looked, _ := s.e.SitesWatched(t.Context()); !looked["c1"].Equal(s.clock()) {
		t.Fatalf("looked at %v, not %v", looked["c1"], s.clock())
	}
	s.after(quarter, "example.org")
	if err := s.e.SetOn(t.Context(), "site-down", false); err != nil {
		t.Fatal(err)
	}
	speaks("off", false, false)
	if u, _ := s.e.Unseen(); len(u) != 0 {
		t.Fatal("the card of a routine that is off stays")
	}
	if err := s.e.SetOn(t.Context(), "site-down", true); err != nil {
		t.Fatal(err)
	}
	speaks("on again, before a check", false, false)
}

func TestQuietChecksDescribeOnlyWhatRan(t *testing.T) {
	s := newSites(t)
	check := func() string {
		t.Helper()
		r, err := s.e.RunNow(t.Context(), "site-down")
		if err != nil {
			t.Fatal(err)
		}
		return s.e.Headline(t.Context(), i18n.English, r)
	}
	s.want("interval", Cadence(contract.ReadyRoutineByKey("site_down").Routine).English(), "every 15 minutes")
	s.want("several", check(), "2 websites answer. Nothing needs you right now.")
	s.conns[0].Config["addresses"] = "example.org"
	s.want("quiet", check(), "It answers. You hear from incentru only when it does not.")
	s.fails = true
	if got := check(); strings.Contains(got, "It answers") {
		t.Fatal(got)
	}
}

func TestAdminChecksNeedPeople(t *testing.T) {
	offers := func(w *world) bool {
		return len(w.e.EnabledChecks(t.Context(), i18n.English)["new_admin"]) > 0
	}
	shop := newWorld(t, time.Now())
	w, _ := systemWorld(t, time.Now())
	if offers(shop) || !offers(w) {
		t.Fatal("only the system that lists people can check for new admins")
	}
	r := &Run{State: StateNothing, Checked: []Checked{{Key: NewAdmins, Count: 1}}}
	if got := w.e.Headline(t.Context(), i18n.English, r); got != "1 check: New admins. Nothing needs you right now." {
		t.Fatal(got)
	}
}
