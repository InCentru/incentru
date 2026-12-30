// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/tasks"
)

const shopModule = `{"contract":1,"key":"shop","name":"Example Shop","kind":"builtin","version":"1","language":7,
"actions":{"orders":{"read_only":true},"list_orders":{"read_only":true},"ship":{},"post":{},"sales":{"read_only":true},
  "send":{"input_schema":{"type":"object","properties":{"to":{"type":"string"},"subject":{"type":"string"},"body":{"type":"string"},
    "attachments":{"type":"array","items":{"type":"object"}}}}}},
"index":{"kinds":[{"kind":"order","label":"Orders","action":"list_orders","rows":"out.orders","fields":{"id":"row.id","title":"row.number"}}]},
"tasks":[
  {"key":"ship","title":"Mark orders shipped","family":"shop","inputs":[{"key":"ids","label":"Orders","type":"list"}],
   "steps":[{"key":"ship","title":"Mark shipped","action":"ship","each":"input.ids","input":{"id":"item"}}]},
  {"key":"sales","title":"Sales","recipe":"report","steps":[
    {"key":"sales","title":"Count orders","action":"sales","input":{"from":"input.period.from"},"show":{"label":"Orders","value":"out.count"}},
    {"key":"top","title":"Best customers","action":"sales","input":{"from":"input.period.from"},
     "show":{"label":"Best customers","rows":"out.top","columns":[{"label":"Customer","value":"row"}]}}]},
  {"key":"announce","title":"Post it","recipe":"announcement","steps":[{"key":"post","title":"Post","action":"post","input":{"text":"input.message"}}]}],
"watches":[
  {"key":"not_shipped","title":"Paid orders not shipped","topic":"orders_not_shipped",
   "read":{"action":"orders","input":{"since":"day(now, -1)"},"items":"out.orders.filter(o, o.age_days >= 2)"},"says":"{count} paid orders haven't shipped in 2 days","fix":"ship"},
  {"key":"paid","title":"Paid orders","topic":"paid_order","index":{"kind":"order","changes":["added"],"if":"day(now) != ''"},"says":"{count} new paid orders"}]}`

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

type world struct {
	t       *testing.T
	e       *Engine
	tasks   *tasks.Engine
	ap      *approval.Store
	idx     *index.Store
	mu      sync.Mutex
	now     time.Time
	calls   []string
	notes   []Notice
	entries []activity.Entry
	askAll  bool
	reach   local.Reach
	dir     string
}

func (w *world) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

func (w *world) set(t time.Time) {
	w.mu.Lock()
	w.now = t
	w.mu.Unlock()
}

func (w *world) run(_ context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	inv := t.GetInvoke()
	w.mu.Lock()
	if !t.GetDryRun() {
		w.calls = append(w.calls, inv.GetAction()+" "+string(inv.GetInputJson()))
	}
	w.mu.Unlock()
	out := map[string]any{}
	if inv.GetAction() == "sales" {
		var in map[string]any
		_ = json.Unmarshal(inv.GetInputJson(), &in)
		out["count"], out["top"] = 12, []any{"Mei Chen", "Example Org"}
		if in["from"] == "2026-10-01" {
			out["count"] = 9
		}
	}
	if inv.GetAction() == "orders" {
		out["orders"] = []any{map[string]any{"id": "1041", "title": "Order 1041 for Mei Chen", "age_days": 3},
			map[string]any{"id": "1042", "title": "Order 1042", "age_days": 4}, map[string]any{"id": "1043", "title": "Order 1043", "age_days": 0}}
	}
	raw, _ := json.Marshal(out)
	return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
}

func (w *world) changes() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, c := range w.calls {
		if !strings.HasPrefix(c, "orders ") {
			out = append(out, c)
		}
	}
	return out
}

func newWorld(t *testing.T, now time.Time) *world {
	t.Helper()
	return newWorldWith(t, now, shopModule)
}

func newWorldWith(t *testing.T, now time.Time, module string) *world {
	t.Helper()
	return newWorldIn(t, now, module, t.TempDir(), secrets.NewOrgKey())
}

// newWorldIn is a world with its state in dir, sealed with key.
func newWorldIn(t *testing.T, now time.Time, module, dir, key string) *world {
	t.Helper()
	m, err := contract.Parse([]byte(module))
	if err != nil {
		t.Fatal(err)
	}
	env, err := secrets.NewEnvelope(key)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, now: now, dir: dir, reach: local.Reach{Here: local.ReachWhen{Urgent: true, Rest: true}, SummaryAt: "08:30",
		Ways: []local.ReachWay{{ID: "email", Kind: local.ReachEmail, Connection: "c1", To: []string{"owner@example.org"}, ReachWhen: local.ReachWhen{Rest: true}}}}}
	conn := tasks.Conn{Connection: local.Connection{ID: "c1", Name: "Example Shop", Connector: "shop"}, C: fakeConn{m}}
	record := func(en activity.Entry) {
		w.mu.Lock()
		w.entries = append(w.entries, en)
		w.mu.Unlock()
	}
	people := func(context.Context) (*index.Searcher, error) {
		snap, err := w.idx.Load("c1")
		if err != nil || snap == nil {
			return nil, nil
		}
		return index.NewSearcher([]*index.Snapshot{snap}, nil), nil
	}
	w.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return []tasks.Conn{conn}, nil }, Run: w.run,
		Activity: record, Store: tasks.NewStore(w.dir, env), Own: tasks.NewOwnStore(w.dir, nil), Index: people, Now: w.clock})
	if w.ap, err = approval.New(w.dir, env, w.clock); err != nil {
		t.Fatal(err)
	}
	w.idx = index.NewStore(w.dir, env)
	w.e = New(Config{State: w.dir, Files: []string{filepath.Join(w.dir, FilesDir)}, Env: env, Tasks: w.tasks,
		Index: func() *index.Store { return w.idx }, Approvals: w.ap, AskAlways: func() bool { return w.askAll },
		Notify: func(n Notice) {
			w.mu.Lock()
			w.notes = append(w.notes, n)
			w.mu.Unlock()
		},
		Activity: record,
		Mask: func(v any) any {
			raw, _ := json.Marshal(v)
			var out any
			_ = json.Unmarshal([]byte(strings.ReplaceAll(string(raw), "Mei Chen", "[Person 1]")), &out)
			return out
		},
		Reach: func() local.Reach { return w.reach },
		Now:   w.clock})
	return w
}

func (w *world) tick() {
	w.t.Helper()
	if err := w.e.Tick(context.Background()); err != nil {
		w.t.Fatal(err)
	}
}

func TestNextKeepsTheClockAcrossMonthsAndDaylightSaving(t *testing.T) {
	bucharest, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		t.Skip(err)
	}
	// Clocks go forward on 29 March 2026: 08:00 stays 08:00.
	from := time.Date(2026, 3, 28, 9, 0, 0, 0, bucharest)
	if got := Next(contract.Schedule{Every: "day", At: "08:00"}, from); got.Hour() != 8 || got.Day() != 29 {
		t.Fatalf("day: %v", got)
	}
	// The 31st in a 30-day month is its last day.
	if got := Next(contract.Schedule{Every: "month", Day: 31, At: "09:00"}, time.Date(2026, 4, 2, 0, 0, 0, 0, bucharest)); got.Day() != 30 || got.Month() != time.April {
		t.Fatalf("month: %v", got)
	}
	if got := Next(contract.Schedule{Every: "week", Days: []string{"mon"}, At: "06:00"}, time.Date(2026, 12, 18, 7, 0, 0, 0, bucharest)); got.Weekday() != time.Monday || got.Day() != 21 {
		t.Fatalf("week: %v", got)
	}
	if got := Next(contract.Schedule{Every: "weekdays", At: "08:00"}, time.Date(2026, 12, 18, 9, 0, 0, 0, bucharest)); got.Weekday() != time.Monday {
		t.Fatalf("weekdays: %v", got)
	}
	// A quarter starts in January, April, July and October; the 31st of April is its last day.
	quarter := contract.Schedule{Every: "quarter", Day: 31, At: "09:00"}
	at := time.Date(2026, 1, 31, 9, 0, 0, 0, bucharest)
	for _, want := range []string{"2026-04-30", "2026-07-31", "2026-10-31", "2027-01-31"} {
		if at = Next(quarter, at); at.Format("2006-01-02 15:04") != want+" 09:00" {
			t.Fatalf("quarter: %v, want %s", at, want)
		}
	}
	if err := checkSchedule(contract.Schedule{Every: "quarter", At: "09:00"}); err == nil {
		t.Fatal("a quarter with no day")
	}
}

func TestMorningCheckRunsOnceAndOnceLateAfterSleep(t *testing.T) {
	day := time.Date(2026, 12, 14, 7, 0, 0, 0, time.Local)
	w := newWorld(t, day)
	r, err := w.e.FromReady(t.Context(), "morning_check", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.tick()
	if runs := w.e.Runs(r.ID); len(runs) != 0 {
		t.Fatalf("ran early: %+v", runs)
	}
	w.set(day.Add(time.Hour + 30*time.Second))
	w.tick()
	w.tick()
	runs := w.e.Runs(r.ID)
	if len(runs) != 1 || runs[0].Late || len(runs[0].Found) != 1 || runs[0].Found[0].Count != 2 || !runs[0].Worked {
		t.Fatalf("runs: %+v", runs)
	}
	if got := w.e.Headline(t.Context(), i18n.English, runs[0]); got != "2 paid orders haven't shipped in 2 days" {
		t.Fatalf("headline: %q", got)
	}
	if items := runs[0].Found[0].Items; len(items) != 2 || items[0] != "Order 1041 for [Person 1]" {
		t.Fatalf("items: %v", items)
	}
	if len(w.notes) != 1 || !strings.Contains(w.notes[0].Body, "2 paid orders") {
		t.Fatalf("notices: %+v", w.notes)
	}
	// Asleep through two mornings: one run, late, with a note.
	w.set(day.Add(3*24*time.Hour + 3*time.Hour))
	w.tick()
	w.tick()
	runs = w.e.Runs(r.ID)
	if len(runs) != 2 || !runs[0].Late || runs[0].Note == nil || !strings.Contains(runs[0].Note.English(), "instead of 08:00") {
		t.Fatalf("late: %+v", runs[0])
	}
	if it, _ := w.e.Get(r.ID); it.Next.Hour() != 8 || !it.Next.After(w.clock()) {
		t.Fatalf("next: %v", it.Next)
	}
}

// paid notices a paid order in the index, at at.
func (w *world) paid(id, total string, at time.Time) {
	w.t.Helper()
	if err := w.idx.Save(&index.Snapshot{Conn: "c1", ConnName: "Example Shop", Connector: "shop", At: at,
		Records: []index.Record{{Kind: "order", ID: id, Title: "Order " + id, State: "processing",
			Facts: []index.Fact{{Label: "Total", Value: total}}}}}); err != nil {
		w.t.Fatal(err)
	}
	if err := w.idx.Record([]index.Event{{ID: "e" + id, Time: at, Conn: "c1", ConnName: "Example Shop", Kind: index.Added,
		Item: index.EventItem{Kind: "order", ID: id, Title: "Order " + id}}}); err != nil {
		w.t.Fatal(err)
	}
}

func TestABigOrderWaitsForAnOKThenPosts(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	w := newWorld(t, now)
	r, err := w.e.FromReady(t.Context(), "big_orders", map[string]any{"amount": 500, "post_to": "c1"})
	if err != nil {
		t.Fatal(err)
	}
	w.paid("1050", "120.00 EUR", now.Add(time.Second))
	w.paid("1051", "740.00 EUR", now.Add(2*time.Second))
	w.set(now.Add(5 * time.Second))
	w.tick()
	runs := w.e.Runs(r.ID)
	if len(runs) != 1 || runs[0].State != StateWaiting || runs[0].ApprovalID == "" {
		t.Fatalf("runs: %+v", runs)
	}
	if len(w.changes()) != 0 {
		t.Fatalf("changed before the OK: %v", w.changes())
	}
	c, err := w.ap.Find(runs[0].ApprovalID)
	if err != nil || c.Routine != "Post big orders to a channel" || !c.Expires.After(now.Add(23*time.Hour)) {
		t.Fatalf("approval: %+v %v", c, err)
	}
	if p := c.Preview; p == nil || p.SummaryMsg == nil || p.SummaryMsg.In("ro", nil) == p.Summary ||
		!strings.Contains(p.SummaryMsg.In("ro", nil), "1 modificare în 1 sistem") {
		t.Fatalf("the summary has no Romanian form: %+v", p)
	}
	if _, err := w.ap.Decide(c.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	w.tick()
	run, _ := w.e.Run(runs[0].ID)
	if run.State != StateDone || run.TaskRun == "" {
		t.Fatalf("after the OK: %+v", run)
	}
	tr, err := w.tasks.Wait(context.Background(), run.TaskRun)
	if err != nil || tr.State != tasks.RunDone {
		t.Fatalf("task: %+v %v", tr, err)
	}
	if got := w.changes(); len(got) != 1 || !strings.Contains(got[0], "Order 1051, 740.00 EUR") {
		t.Fatalf("posted: %v", got)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	marked := false
	for _, en := range w.entries {
		if en.Action == "post" && en.Routine == "Post big orders to a channel" && en.RoutineRun == run.ID && en.Tool == activity.RoutineTool {
			marked = true
		}
	}
	if !marked {
		t.Fatalf("activity: %+v", w.entries)
	}
}

func TestAskFirstOffRunsAtOnceUnlessALockAsks(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	w := newWorld(t, now)
	no := false
	r, err := w.e.Save(t.Context(), contract.Routine{Name: "Ship the old ones", AskFirst: &no,
		When: contract.When{Schedule: &contract.Schedule{Every: "hours", Hours: 1}},
		Do: []contract.Do{{Check: &contract.DoCheck{Watches: []string{"orders_not_shipped"}}},
			{Task: &contract.DoTask{ID: "task:Example Shop:ship", Input: map[string]string{"ids": "found[0].items.map(i, i.id)"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := w.e.RunNow(context.Background(), r.ID)
	if err != nil || run.State != StateDone || run.TaskRun == "" {
		t.Fatalf("run: %+v %v", run, err)
	}
	if _, err := w.tasks.Wait(context.Background(), run.TaskRun); err != nil {
		t.Fatal(err)
	}
	if got := w.changes(); len(got) != 2 {
		t.Fatalf("shipped: %v", got)
	}
	read := `orders {"since":"` + now.AddDate(0, 0, -1).Format(time.DateOnly) + `"}`
	if w.mu.Lock(); !slices.Contains(w.calls, read) {
		t.Errorf("the watch read with %v, want %s", w.calls, read)
	}
	w.mu.Unlock()
	w.askAll = true
	run, err = w.e.RunNow(context.Background(), r.ID)
	if err != nil || run.State != StateWaiting {
		t.Fatalf("with the lock: %+v %v", run, err)
	}
}

func TestAFoundRoutineTellsOnlyWhatIsNew(t *testing.T) {
	now := time.Date(2026, 12, 14, 7, 0, 0, 0, time.Local)
	w := newWorld(t, now)
	r, err := w.e.Save(t.Context(), contract.Routine{Name: "Late orders", When: contract.When{Found: &contract.WhenFound{Watches: []string{"c1:not_shipped"}}},
		Do: []contract.Do{{Tell: &contract.DoTell{Here: true}}, {List: &contract.DoList{Name: "late-orders", From: "found"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.idx.Save(&index.Snapshot{Conn: "c1", Accounts: []index.Account{{ID: "u1", Name: "Mei Chen"}}}); err != nil {
		t.Fatal(err)
	}
	w.tick()
	w.set(now.Add(2 * time.Hour))
	w.tick()
	runs := w.e.Runs(r.ID)
	if len(runs) != 1 || len(w.notes) != 1 || runs[0].List == "" {
		t.Fatalf("runs: %+v notes: %+v", runs, w.notes)
	}
	path, err := w.e.ListPath(runs[0].List)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "[name 1]") || strings.Contains(string(b), "Mei Chen") {
		t.Fatalf("list: %s", b)
	}
	// The list is a copy, which puts the names back.
	c, err := copies.NewStore(w.dir, w.e.cfg.Env).Load(runs[0].ListCopy)
	if err != nil {
		t.Fatal(err)
	}
	if o, err := copies.Open(b, []*copies.Copy{c}); err != nil || !strings.Contains(o.Back.Sections[0].Rows[0][2], "Mei Chen") {
		t.Fatalf("opened: %+v %v", o, err)
	}
	// What the summary says has stand-ins too.
	st, _ := w.e.st.state()
	st.Summary.Runs = []string{runs[0].ID}
	if body := w.e.SummaryText(t.Context(), i18n.English, st.Summary, w.clock()); !strings.Contains(body, "[Person 1]") || strings.Contains(body, "Mei Chen") {
		t.Fatalf("summary: %s", body)
	}
}

func TestARunThatOnlyTellsOrStopsAtItsConditionDidNoWork(t *testing.T) {
	w := newWorld(t, time.Now())
	daily := contract.When{Schedule: &contract.Schedule{Every: "day", At: "08:00"}}
	for _, r := range []contract.Routine{
		{Name: "Reminder", When: daily, Do: []contract.Do{{Tell: &contract.DoTell{Here: true}}}},
		{Name: "Never", When: daily, If: "false", Do: []contract.Do{{Check: &contract.DoCheck{Watches: []string{"c1:not_shipped"}}}}},
	} {
		saved, err := w.e.Save(t.Context(), r)
		if err != nil {
			t.Fatal(err)
		}
		if run, err := w.e.RunNow(context.Background(), saved.ID); err != nil || run.Worked {
			t.Errorf("%s: %+v %v", r.Name, run, err)
		}
	}
}

func TestRoutinesFromFilesAndBadOnes(t *testing.T) {
	w := newWorld(t, time.Now())
	dir := filepath.Join(w.dir, FilesDir)
	_ = os.MkdirAll(dir, 0o700)
	_ = os.WriteFile(filepath.Join(dir, "nightly.json"), []byte(`{"name":"Nightly check","when":{"schedule":{"every":"day","at":"02:00"}},
		"do":[{"check":{"watches":["site_down"]}},{"tell":{"summary":true}}]}`), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "broken.json"), []byte(`{"name":"Broken","when":{},"do":[]}`), 0o600)
	items, err := w.e.List()
	if err != nil || len(items) != 2 {
		t.Fatalf("items: %+v %v", items, err)
	}
	for _, it := range items {
		switch it.ID {
		case "nightly":
			if !it.On || it.File == "" || it.Problem != "" || WhenWords(it.Routine).English() != "Every day at 02:00" {
				t.Fatalf("nightly: %+v", it)
			}
		case "broken":
			if it.On || it.Problem == "" {
				t.Fatalf("broken: %+v", it)
			}
		}
	}
	if err := w.e.SetOn(t.Context(), "nightly", false); err != nil {
		t.Fatal(err)
	}
	if it, _ := w.e.Get("nightly"); it.On {
		t.Fatal("still on")
	}
	if err := w.e.Delete("nightly"); err != ErrFromFile {
		t.Fatalf("delete: %v", err)
	}
}

func TestStandInsReplaceOnlyPeople(t *testing.T) {
	w := newWorld(t, time.Now())
	if err := w.idx.Save(&index.Snapshot{Conn: "c2", ConnName: "Example Directory", Connector: "dir", At: time.Now(),
		Accounts: []index.Account{{ID: "u1", Name: "Mei Chen", Email: "mei.chen@example.org"}}}); err != nil {
		t.Fatal(err)
	}
	got := StandIns(w.idx, nil)([]any{"Order 1041 for Mei Chen", "mei.chen@example.org", "jonas@example.org", "Order 1042"})
	want := []any{"Order 1041 for [person 1]", "[person 1]", "[person 2]", "Order 1042"}
	if b, _ := json.Marshal(got); string(b) != string(must(json.Marshal(want))) {
		t.Fatalf("got %s", b)
	}
	own := func() []copies.Word {
		return copies.OwnWords(local.Data{OwnWords: []string{"Chen", "Blue Heron"}})
	}
	got = StandIns(w.idx, own)([]any{"Mei Chen of Blue Heron", "Chen at blue heron"})
	want = []any{"[person 1] of [name 1]", "[name 2] at [name 1]"}
	if b, _ := json.Marshal(got); string(b) != string(must(json.Marshal(want))) {
		t.Fatalf("with own words: got %s", b)
	}
}

func must(b []byte, _ error) []byte { return b }

func TestAMonthlyReportIsEmailedWithStandInsAndAPDF(t *testing.T) {
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.Local)
	w := newWorld(t, now)
	if err := w.idx.Save(&index.Snapshot{Conn: "c1", Accounts: []index.Account{{ID: "u1", Name: "Mei Chen"}}}); err != nil {
		t.Fatal(err)
	}
	r, err := w.e.FromReady(t.Context(), "monthly_report", map[string]any{"to": "owner@example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if r, err = w.e.Save(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	run, err := w.e.RunNow(context.Background(), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Page == nil || run.ReportCopy == "" || !run.Worked {
		t.Fatalf("run: %+v", run)
	}
	page, _ := json.Marshal(run.Page)
	if strings.Contains(string(page), "Mei Chen") || !strings.Contains(string(page), "[name 1]") {
		t.Errorf("page: %s", page)
	}
	var sent string
	for _, c := range w.changes() {
		if strings.HasPrefix(c, "send ") {
			sent = c
		}
	}
	for _, want := range []string{"Orders: 12 (was 9, +3 (+33%))", "attached as a PDF", `"content_type":"application/pdf"`} {
		if !strings.Contains(sent, want) {
			t.Errorf("the email lacks %q: %.600s", want, sent)
		}
	}
	if strings.Contains(sent, "Mei Chen") {
		t.Error("the email names a person")
	}
}

func TestWhatARoutineToldOfHereStaysUntilSeen(t *testing.T) {
	now := time.Date(2026, 12, 14, 7, 0, 0, 0, time.Local)
	w := newWorld(t, now)
	here, err := w.e.Save(t.Context(), contract.Routine{Name: "Late orders", When: contract.When{Found: &contract.WhenFound{Watches: []string{"c1:not_shipped"}}},
		Do: []contract.Do{{Tell: &contract.DoTell{Here: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := w.e.Save(t.Context(), contract.Routine{Name: "Late orders by summary", When: contract.When{Found: &contract.WhenFound{Watches: []string{"c1:not_shipped"}}},
		Do: []contract.Do{{Tell: &contract.DoTell{Summary: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.idx.Save(&index.Snapshot{Conn: "c1", Accounts: []index.Account{{ID: "u1", Name: "Mei Chen"}}}); err != nil {
		t.Fatal(err)
	}
	w.tick()
	w.set(now.Add(2 * time.Hour))
	w.tick()
	runs := w.e.Runs(here.ID)
	if len(runs) != 1 {
		t.Fatalf("runs: %+v", runs)
	}
	unseen := func() map[string]string {
		items, err := w.e.List()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, it := range items {
			out[it.ID] = it.Unseen
		}
		return out
	}
	if u := unseen(); u[here.ID] != runs[0].ID || u[summary.ID] != "" {
		t.Fatalf("unseen: %+v", u)
	}
	if got, err := w.e.Unseen(); err != nil || len(got) != 1 || got[0].ID != runs[0].ID || len(got[0].Found) == 0 {
		t.Fatalf("unseen runs: %+v %v", got, err)
	}
	if err := w.e.Seen("0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	if err := w.e.Seen("../state"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a bad id: %v", err)
	}
	if u := unseen(); u[here.ID] != runs[0].ID {
		t.Fatalf("another run was marked as seen: %+v", u)
	}
	if err := w.e.Seen(runs[0].ID); err != nil {
		t.Fatal(err)
	}
	if got, err := w.e.Unseen(); err != nil || len(got) != 0 || unseen()[here.ID] != "" {
		t.Fatalf("after seen: %+v %v", got, err)
	}
}

func TestANewAdminIsCountedOnceWhenTheSystemHasItsOwnWatch(t *testing.T) {
	own := `{"key":"new_admin","title":"New admins","topic":"new_admin",` +
		`"index":{"kind":"person","changes":["admin_given"]},"says":"{count} people were made admins in {system}"},`
	people := `{"kind":"person","label":"People","action":"list_orders","rows":"out.people","fields":{"id":"row.id","title":"row.name"}},`
	module := strings.Replace(shopModule, `"index":{"kinds":[`, `"index":{"kinds":[`+people, 1)
	w := newWorldWith(t, time.Now(), strings.Replace(module, `"watches":[`, `"watches":[`+own, 1))
	// The other system lists people and relies on the built-in watch.
	other := newWorldWith(t, time.Now(), module)
	conns, _ := w.tasks.Conns(t.Context())
	second, _ := other.tasks.Conns(t.Context())
	second[0].ID, second[0].Name = "c2", "Second shop"
	w.e.cfg.Tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) {
		return append(conns, second...), nil
	}})
	ws := w.e.resolve(t.Context(), []string{"new_admin"})
	for conn, want := range map[string]string{"c1": "c1:new_admin", "c2": NewAdmins} {
		ev := index.Event{Conn: conn, Kind: index.AdminGiven, Item: index.EventItem{Kind: index.KindPerson, ID: "7"}}
		var got []string
		for _, x := range ws {
			if x.matches(ev, map[string]any{"kind": index.KindPerson, "id": "7"}, "") {
				got = append(got, x.ref())
			}
		}
		if len(got) != 1 || got[0] != want {
			t.Errorf("an admin on %s counted by %v, want only %s", conn, got, want)
		}
	}
}

func TestARoutineRunsATaskAPersonMadeAfterAsking(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	w := newWorld(t, now)
	own := tasks.NewOwnStore(w.dir, nil)
	task, err := contract.ParseOwnTask([]byte(`{"name":"Ship the first","systems":{"shop":{"integration":"shop"}},"steps":[
		{"key":"find","system":"shop","action":"orders"},
		{"key":"ship","system":"shop","action":"ship"},
		{"key":"again","system":"shop","action":"orders"},
		{"key":"tell","system":"shop","action":"send","input":{"to":{"always":"team@example.org"},"body":{"from":{"step":"again","value":"orders.title"}}}},
		{"key":"more","system":"shop","action":"send","optional":true,"input":{"to":{"always":"all@example.org"},"body":{"always":"Shipped"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if task, err = own.Save(task); err != nil {
		t.Fatal(err)
	}
	conns, _ := w.tasks.Conns(t.Context())
	w.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return conns, nil }, Run: w.run, Now: w.clock, Own: own})
	w.e.cfg.Tasks = w.tasks
	r, err := w.e.Save(t.Context(), contract.Routine{Name: "Every day", When: contract.When{Schedule: &contract.Schedule{Every: "day", At: "08:00"}},
		Do: []contract.Do{{Task: &contract.DoTask{ID: tasks.PrefixOwn + task.ID, Steps: map[string]bool{"@more": false}}}}})
	if err != nil {
		t.Fatal(err)
	}
	w.tick()
	w.set(now.Add(25 * time.Hour))
	w.tick()
	// The email summary is sent the same day: it is not the task's.
	did := func() []string {
		return slices.DeleteFunc(w.changes(), func(c string) bool { return strings.Contains(c, "incentru summary") })
	}
	runs := w.e.Runs(r.ID)
	if len(runs) != 1 || runs[0].State != StateWaiting || len(did()) != 0 {
		t.Fatalf("runs: %+v %v", runs, did())
	}
	c, err := w.ap.Find(runs[0].ApprovalID)
	if err != nil || c.Task != "Ship the first" {
		t.Fatalf("approval: %+v %v", c, err)
	}
	var says []string
	for _, st := range c.Steps {
		says = append(says, st.Summary)
	}
	if all := strings.Join(says, "\n"); !strings.Contains(all, "To: team@example.org") || !strings.Contains(all, "Body: from Orders in Example Shop") {
		t.Fatalf("the approval does not say where the details come from: %s", all)
	}
	if _, err := w.ap.Decide(c.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	w.tick()
	run, _ := w.e.Run(runs[0].ID)
	if run.TaskRun == "" {
		t.Fatalf("after the OK: %+v", run)
	}
	if tr, err := w.tasks.Wait(context.Background(), run.TaskRun); err != nil || tr.State != tasks.RunDone {
		t.Fatalf("task: %+v %v", tr, err)
	}
	if got := did(); len(got) != 2 || !strings.Contains(got[1], "Order 1041") {
		t.Fatalf("changes: %v", got)
	}
}

func TestReportSentencesAreMaskedWithTheTable(t *testing.T) {
	e := Engine{cfg: Config{Mask: func(v any) any {
		data, _ := json.Marshal(v)
		var masked any
		if err := json.Unmarshal([]byte(strings.ReplaceAll(string(data), "Mei Chen", "[name 1]")), &masked); err != nil {
			t.Fatal(err)
		}
		return masked
	}}}
	sh := &tasks.Shown{Says: []string{"Mei Chen replied."}, Rows: [][]string{{"Mei Chen"}}}
	got := e.maskReport([]*tasks.Shown{sh})[0]
	if !slices.Equal(got.Says, []string{"[name 1] replied."}) || len(got.Rows) != 1 || got.Rows[0][0] != "[name 1]" {
		t.Fatalf("masked report: %+v", got)
	}
}
