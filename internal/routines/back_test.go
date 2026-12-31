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
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/ready"
	"github.com/InCentru/incentru/internal/tasks"
)

const siteModule = `{"contract":1,"key":"site","name":"Example site","kind":"builtin","version":"1","language":26,
"actions":{"watch_down":{"read_only":true},"restart":{}},
"tasks":[{"key":"restart","title":"Restart","steps":[{"key":"restart","title":"Restart","action":"restart"}]}],
"watches":[{"key":"down","title":"Website down","topic":"site_down","read":{"action":"watch_down","when":"out.found"},
  "says":"Websites on {system} that don't answer: {count}",
  "quiet":{"count":"out.checked","one":"{system} answers.","many":"All {count} on {system} answer."}}],
"translations":{"ro":{"{system} answers.":"{system} răspunde."}}}`

// sites is a world with a website system whose sites go down and come back.
type sites struct {
	*world
	down   []string
	fails  bool
	conns  []tasks.Conn
	shown  int
	checks int
	// checked is how many websites the check says it looked at.
	checked int
}

func newSites(t *testing.T) *sites {
	t.Helper()
	w := newWorldWith(t, time.Date(2026, 12, 14, 7, 0, 0, 0, time.Local), siteModule)
	s := &sites{world: w, checked: 2}
	m, err := contract.Parse([]byte(siteModule))
	if err != nil {
		t.Fatal(err)
	}
	s.conns = []tasks.Conn{{Connection: local.Connection{ID: "c1", Name: "Website", Connector: "site",
		Config: map[string]any{"addresses": "example.org example.com"}}, C: fakeConn{m}}}
	w.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return s.conns, nil }, Now: w.clock,
		Store: tasks.NewStore(w.dir, w.e.cfg.Env), Own: tasks.NewOwnStore(w.dir, nil), Watches: TaskWatches(&index.Cache{Store: w.idx}),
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
			raw, _ := json.Marshal(map[string]any{"found": len(items) > 0, "items": items, "checked": s.checked})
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
			if k.Recipe == contract.RecipeReport {
				sections[k.Family] = true
			}
		}
	}
	set := ready.Bundled()
	for _, r := range set.Routines() {
		if !slices.ContainsFunc(r.Needs, func(n string) bool {
			_, work, _ := set.Task(n).Word()
			return n == "accounts" || n == "systems" || have[n] || slices.ContainsFunc(work, func(s string) bool { return sections[s] })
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

func TestAQuietCheckSaysWhatItLookedAt(t *testing.T) {
	s := newSites(t)
	s.want("interval", Cadence(ready.Bundled().Routine("site_down").Routine).English(), "every 15 minutes")
	check := func(lang string) string {
		t.Helper()
		r, err := s.e.RunNow(t.Context(), "site-down")
		if err != nil {
			t.Fatal(err)
		}
		return s.e.Headline(t.Context(), lang, r)
	}
	s.want("several", check(i18n.English), "All 2 on Website answer.")
	s.checked = 1
	s.want("one", check(i18n.English), "Website answers.")
	s.want("in Romanian", check("ro"), "Website răspunde.")
	s.checked = 0
	s.want("no number", check(i18n.English), "Website down: nothing found on Website. Nothing there needs you.")
	s.fails = true
	if got := check(i18n.English); strings.Contains(got, "answers") || strings.Contains(got, "needs you") {
		t.Fatal(got)
	}
}

func TestQuietChecksCountWhatTheIndexHolds(t *testing.T) {
	w, _ := systemWorld(t, time.Now())
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: %q, want %q", what, got, want)
		}
	}
	says := func(q ...Quiet) (string, []string) {
		r := &Run{State: StateNothing, Quiet: q}
		return w.e.Headline(t.Context(), i18n.English, r), w.e.QuietLines(t.Context(), i18n.English, r)
	}
	people := Quiet{Watch: NewAdmins, Title: "New admins", Conn: "c1", System: "Example Shop", Label: "People", Count: 14}
	unread := Quiet{Watch: NewAdmins, Title: "New admins", Conn: "c2", System: "Example Directory", Count: -1, Unread: true}

	head, lines := says(people)
	want("one", head, "New admins: nothing found. Looked at People on Example Shop: 14. Nothing there needs you.")
	if len(lines) != 0 {
		t.Fatalf("the headline says it already: %v", lines)
	}
	head, lines = says(unread)
	want("not read", head, "New admins: incentru has not read Example Directory yet. Check again in a few minutes.")
	head, lines = says(people, unread)
	want("both", head, "1 check found nothing that needs you.")
	want("lines", strings.Join(lines, "|"), "New admins: nothing found. Looked at People on Example Shop: 14.|"+
		"New admins: incentru has not read Example Directory yet. Check again in a few minutes.")
	site := Quiet{Watch: "c3/down", Title: "Website down", Conn: "c3", System: "Example Site", Count: 1, One: "It answers.", Many: "All {count} answer."}
	if _, lines = says(site, people); lines[0] != "Example Site: It answers." {
		t.Fatalf("a line names its system: %v", lines)
	}
	head, _ = says(unread, unread)
	want("none read", head, "incentru has not read your systems yet. Check again in a few minutes.")

	v := &indexView{st: &index.Store{}, snaps: map[string]*index.Snapshot{"c1": {Labels: map[string]string{"order": "Orders"},
		Accounts: make([]index.Account, 3), Records: []index.Record{{Kind: "order"}, {Kind: "product"}, {Kind: "order"}}}}}
	if a, b := v.lookedAt("c1", "Shop", index.KindPerson)[0], v.lookedAt("c1", "Shop", "order")[0]; a.count != 3 || b.count != 2 || b.label != "Orders" {
		t.Fatalf("counted %+v and %+v", a, b)
	}
	v.sees = func(string) (index.Kinds, bool) { return nil, false }
	if at := v.lookedAt("c1", "Shop", "order"); len(at) != 0 {
		t.Fatalf("a system the person may not see is not named: %+v", at)
	}
}

func TestOnlyChecksThatWorkWithASystemAreOffered(t *testing.T) {
	offers := func(w *world, topic string, without ...string) bool {
		return len(w.e.EnabledChecks(t.Context(), i18n.English, without)[topic]) > 0
	}
	shop := newWorld(t, time.Now())
	w, _ := systemWorld(t, time.Now())
	if offers(shop, "new_admin") || !offers(w, "new_admin") {
		t.Fatal("only the system that lists people can check for new admins")
	}
	conns, _ := w.tasks.Conns(t.Context())
	if name := conns[0].Name; offers(w, "new_admin", name) || offers(w, "orders_not_shipped", name) || !offers(w, "orders_not_shipped") {
		t.Fatal("a system that is left out offers no checks")
	}
}

func TestWatchStepGivesFindingsToListsAndResults(t *testing.T) {
	s := newSites(t)
	ctx := t.Context()
	task, err := contract.ParseOwnTask([]byte(`{"version":2,"name":"Check websites","steps":[
		{"key":"check","watch":["site_down"]},
		{"key":"sites","list":{"step":"check","list":"items.items","do":"keep","fields":["address"]}}],
		"result":{"of":["check"],"columns":[{"name":"System","value":{"item":"system"}},
		{"name":"Down","value":{"item":"items.address"}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	task, err = s.tasks.Own().Save(task)
	if err != nil {
		t.Fatal(err)
	}
	plan := func() *tasks.Plan {
		t.Helper()
		p, err := s.tasks.Plan(ctx, tasks.PrefixOwn+task.ID, tasks.Request{Seen: func(_ string, v any) any { return v }}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	s.down = []string{"example.org", "example.com"}
	p := plan()
	if b := p.Blocked(); len(b) != 0 || !p.Report || !p.HasResult() || s.checks != 1 {
		t.Fatalf("blocked %v, report %v, checks %d", b, p.Report, s.checks)
	}
	addresses := p.Systems[1].Steps[0].Items[0].Out.(map[string]any)["items"].([]any)
	if len(addresses) != 2 || addresses[1].(map[string]any)["address"] != "example.com" {
		t.Fatal(addresses)
	}
	seen, ok := p.SeenList(p.Systems[1])
	raw, _ := json.Marshal(seen)
	if !ok || strings.Contains(string(raw), "example.") {
		t.Fatalf("list shown: %s", raw)
	}
	result, err := s.tasks.Result(ctx, &tasks.Run{Plan: p}, "", i18n.Msg.English, nil)
	if err != nil || len(result.Rows) != 1 || !slices.Equal(result.Rows[0].Cells, []string{"Website", "example.org, example.com"}) || !result.Rows[0].Hidden[1] {
		t.Fatalf("result %+v, %v", result, err)
	}
	s.down = nil
	if p := plan(); len(p.Blocked()) != 0 || p.Systems[0].Steps[0].Items[0].Out.(map[string]any)["count"] != float64(0) {
		t.Fatal("expected an empty list")
	}
	s.fails = true
	if len(plan().Blocked()) == 0 {
		t.Fatal("a failed check cannot count as an empty list")
	}
	s.conns[0].WatchOff = []string{"down"}
	if _, err := s.tasks.Plan(ctx, tasks.PrefixRecipe+"site_down", tasks.Request{}, nil); err == nil || s.checks != 3 {
		t.Fatalf("disabled watch: %v, checks %d", err, s.checks)
	}
}

func TestSavedWebsiteWatchKeepsAnOpenOutage(t *testing.T) {
	s := newSites(t)
	r := contract.Routine{ID: "site-down", Ready: "site_down", Name: "My websites",
		When: contract.When{Found: &contract.WhenFound{Watches: []string{"site_down"}, Every: "15m", Back: true}},
		Do:   []contract.Do{{Tell: &contract.DoTell{Here: true, Summary: true}}}}
	if _, err := s.e.Save(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	s.want("down", s.after(0, "example.org"), "example.org is down")
	s.e = New(s.e.cfg)
	s.want("still down", s.after(quarter, "example.org"), "")
	s.want("back", s.after(quarter), "example.org is back. It was down for about 30 minutes.")
	if it, err := s.e.Get(r.ID); err != nil || !it.On || it.Ready != r.Ready || it.Name != r.Name || s.checks != 3 {
		t.Fatalf("saved routine %+v, %v, checks %d", it, err, s.checks)
	}
}

func TestAWatchStepSaysWhichSystemHasNotBeenRead(t *testing.T) {
	now := time.Now()
	w, _ := systemWorld(t, now)
	_, read := TaskWatches(&index.Cache{Store: w.idx})(t.Context(), w.tasks, w.e.conns(t.Context()), nil, []string{"new_admin"})
	found, warnings, err := read(t.Context(), tasks.By{}, now)
	if err != nil || len(found) != 0 || len(warnings) != 1 ||
		warnings[0].English() != "Example Shop has not been read yet, so not everything could be checked there." {
		t.Fatalf("found %v, warnings %v, %v", found, warnings, err)
	}
}
