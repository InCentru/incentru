// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package repeats

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

// now is a Wednesday.
var now = time.Date(2026, 6, 17, 12, 0, 0, 0, time.UTC)

func conn(t *testing.T, name, key string) tasks.Conn {
	t.Helper()
	c, ok := connector.Builtin().Get(key)
	if !ok {
		t.Fatalf("no connector %s", key)
	}
	return tasks.Conn{Connection: local.Connection{ID: "id-" + name, Name: name, Connector: key}, C: c}
}

type world struct {
	t     *testing.T
	conns map[string]tasks.Conn
	defs  []tasks.Def
	n     int
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, conns: map[string]tasks.Conn{
		"Shop": conn(t, "Shop", "wordpress"), "Helpdesk": conn(t, "Helpdesk", "freshdesk")}}
	defs, err := tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) {
		return []tasks.Conn{w.conns["Shop"], w.conns["Helpdesk"]}, nil
	}}).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	w.defs = defs
	return w
}

type did struct {
	conn, action string
	input        map[string]any
}

// job is the record of one session that did those things from at on.
func (w *world) job(at time.Time, do ...did) []Call {
	w.n++
	var out []Call
	for i, d := range do {
		c := w.conns[d.conn]
		fits, lookup := Fits(c, d.action, d.input, at)
		out = append(out, Call{Time: at.Add(time.Duration(i) * time.Minute), Session: fmt.Sprint(w.n), Connection: d.conn,
			Action: d.action, Change: !c.Module().Actions[d.action].ReadOnly, OK: true, Fits: fits, Lookup: lookup})
	}
	return out
}

func (w *world) ran(at time.Time, id string, inputs map[string]any) []Call {
	w.n++
	i := slices.IndexFunc(w.defs, func(d tasks.Def) bool { return d.ID == id })
	if i < 0 {
		w.t.Fatalf("no task %s", id)
	}
	d := w.defs[i]
	return []Call{{Time: at, Session: fmt.Sprint(w.n), Action: RunTask, Change: d.Changes(), OK: true, Fits: []string{TaskFit(d, inputs)}}}
}

func day(n int) time.Time { return now.AddDate(0, 0, -n).Add(-3 * time.Hour) }

var (
	subscribers = did{"Shop", "find_users", map[string]any{"role": "subscriber", "max": 100}}
	removed     = did{"Shop", "remove_user", map[string]any{"user_id": 7, "delete_their_content": true}}
)

func TestFits(t *testing.T) {
	shop, desk := conn(t, "Shop", "wordpress"), conn(t, "Helpdesk", "freshdesk")
	for _, c := range []struct {
		conn   tasks.Conn
		action string
		input  map[string]any
		want   []string
		lookup bool
	}{
		{shop, "find_users", map[string]any{"role": "subscriber", "max": 100}, []string{"task:Shop:spam_accounts/find"}, false},
		{shop, "find_users", map[string]any{"role": "subscriber", "search": ""}, []string{"task:Shop:spam_accounts/find"}, false},
		{shop, "find_users", map[string]any{"role": "administrator", "max": 100}, nil, true},
		{shop, "find_users", map[string]any{"role": "subscriber", "search": "jordan"}, nil, true},
		{shop, "change_role", map[string]any{"user_id": 7, "role": "editor"}, []string{"task:Shop:make_editor/"}, false},
		{desk, "search_tickets", map[string]any{"query": "priority:4 AND tag:'printer'"}, nil, false},
		{desk, "overdue_tickets", map[string]any{"before": "2026-06-17"}, []string{"watch:Helpdesk:tickets_overdue"}, false},
	} {
		got, lookup := Fits(c.conn, c.action, c.input, now)
		ok := len(got) >= len(c.want) && (len(c.want) > 0 || len(got) == 0)
		for _, w := range c.want {
			ok = ok && slices.ContainsFunc(got, func(g string) bool { return strings.HasPrefix(g, w) })
		}
		if !ok || (c.want == nil && lookup != c.lookup) {
			t.Errorf("%s %v: got %q, lookup %v", c.action, c.input, got, lookup)
		}
	}
	leaving := func(role string) bool {
		got, _ := Fits(shop, "change_role", map[string]any{"user_id": 7, "role": role}, now)
		return slices.ContainsFunc(got, func(g string) bool { return strings.HasPrefix(g, "task:Shop:leaving/") })
	}
	if !leaving("subscriber") || leaving("editor") {
		t.Error("taking someone's role away is part of leaving, and making them an editor is not")
	}
}

func TestARepeatedJobIsFoundOnlyWhenATaskCoversIt(t *testing.T) {
	w := newWorld(t)
	other := did{"Shop", "site_health", nil}
	for _, c := range []struct {
		name string
		on   []int
		do   []did
		want string
	}{
		{"three times on three days", []int{9, 4, 1}, []did{subscribers, removed, removed}, "task:Shop:spam_accounts"},
		{"twice", []int{4, 1}, []did{subscribers, removed}, ""},
		{"three times on one day", []int{1, 1, 1}, []did{subscribers, removed}, ""},
		{"too long ago", []int{40, 4, 1}, []did{subscribers, removed}, ""},
		{"with something no task does", []int{9, 4, 1}, []did{subscribers, other, removed}, ""},
		{"removing without the list the task removes from", []int{9, 4, 1}, []did{removed}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			var calls []Call
			for _, d := range c.on {
				calls = append(calls, w.job(day(d), c.do...)...)
			}
			got := Find(calls, w.defs, nil, nil, now)
			if c.want == "" {
				if len(got) != 0 {
					t.Fatalf("found %+v", got[0].Key)
				}
				return
			}
			if len(got) != 1 || got[0].Key != c.want || got[0].Times != 3 || !got[0].Extra || got[0].Routine != nil {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestTheSameCallsGiveTheSameJob(t *testing.T) {
	w := newWorld(t)
	var calls []Call
	for _, d := range []int{9, 4, 1} {
		calls = append(calls, w.job(day(d), subscribers)...)
		calls = append(calls, w.job(day(d), subscribers, removed)...)
	}
	first := Find(calls, w.defs, nil, nil, now)
	if len(first) != 1 || first[0].Times != 3 {
		t.Fatalf("got %+v", first)
	}
	for range 50 {
		if got := Find(calls, w.defs, nil, nil, now); len(got) != 1 || got[0].Extra != first[0].Extra || got[0].Calls != first[0].Calls {
			t.Fatalf("got %+v, then %+v", first, got)
		}
	}
}

func TestLeavingNeedsEveryChangeItMakes(t *testing.T) {
	leaving := contract.Task{Key: "leaving", Title: "Someone is leaving", Inputs: []contract.TaskInput{
		{Key: "person", Type: "person", Required: true}, {Key: "successor", Type: "person"}},
		Steps: []contract.Step{
			{Key: "off", Action: "disable", When: "input.person.found"},
			{Key: "groups", Action: "leave_groups", When: "input.person.found"},
			{Key: "files", Action: "give_files", When: "input.person.found && input.successor.found"}}}
	d := tasks.Def{ID: "task:Mail:leaving", Inputs: leaving.Inputs, Parts: []tasks.Part{{Conn: conn(t, "Mail", "wordpress"), Task: leaving}}}
	call := func(action, step string) Call {
		return Call{Connection: "Mail", Action: action, Change: true, OK: true, Fits: []string{"task:Mail:leaving/" + step}}
	}
	off, groups := call("disable", "off"), call("leave_groups", "groups")
	lookup := Call{Connection: "Mail", Action: "find_users", OK: true, Lookup: true}
	failed := groups
	failed.OK = false
	for _, c := range []struct {
		name  string
		calls []Call
		want  bool
	}{
		{"all of it", []Call{lookup, off, groups}, true},
		{"only turning the account off", []Call{lookup, off}, false},
		{"in another order", []Call{groups, off}, false},
		{"a change that failed", []Call{off, failed}, false},
	} {
		if _, ok := covers(d, job{c.calls}); ok != c.want {
			t.Errorf("%s: covered is %v", c.name, ok)
		}
	}
}

func TestARoutineIsSuggestedOnlyForReadingAtRegularTimes(t *testing.T) {
	w := newWorld(t)
	weekly := func(f func(at time.Time) []Call) []Call {
		var calls []Call
		for _, d := range []int{23, 16, 9, 2} { // Mondays
			calls = append(calls, f(day(d).Add(17*time.Minute))...)
		}
		return calls
	}
	got := Find(weekly(func(at time.Time) []Call {
		return w.ran(at, "recipe:report", map[string]any{"period": "last_week"})
	}), w.defs, nil, nil, now)
	if len(got) != 1 || got[0].Key != "recipe:report" || got[0].Times != 4 || got[0].Routine == nil {
		t.Fatalf("got %+v", got)
	}
	r := *got[0].Routine
	if s := r.When.Schedule; s.Every != "week" || s.At != "09:00" || !slices.Equal(s.Days, []string{"mon"}) {
		t.Errorf("schedule %+v", s)
	}
	if r.Do[0].Task.Input["period"] != "'last_week'" {
		t.Errorf("input %v", r.Do[0].Task.Input)
	}
	if err := routines.Check(r); err != nil {
		t.Error(err)
	}
	if !got[0].Runs([]contract.Routine{r}) || got[0].Runs(nil) {
		t.Error("a routine that runs the task does the job")
	}

	// With a change, at the same regular times, it is the task that is offered.
	got = Find(weekly(func(at time.Time) []Call { return w.job(at, subscribers, removed) }), w.defs, nil, nil, now)
	if len(got) != 1 || got[0].Routine != nil {
		t.Errorf("got %+v", got)
	}
}

func TestWatchesCoverAMorningLook(t *testing.T) {
	w := newWorld(t)
	watches := []routines.WatchInfo{{Ref: "id-Helpdesk:tickets_overdue", System: "Helpdesk", Key: "tickets_overdue",
		Title: "Tickets past their due date", Topic: "tickets_waiting"}}
	var calls []Call
	for _, d := range []int{6, 5, 2, 1, 0} { // Thursday, Friday, Monday, Tuesday, Wednesday
		at := day(d)
		calls = append(calls, w.job(at, did{"Helpdesk", "overdue_tickets", map[string]any{"before": at.Format("2006-01-02")}})...)
	}
	got := Find(calls, nil, watches, nil, now)
	if len(got) != 1 || got[0].Key != "id-Helpdesk:tickets_overdue" || got[0].Routine.When.Schedule.Every != "weekdays" {
		t.Fatalf("got %+v", got)
	}
	if err := routines.Check(*got[0].Routine); err != nil {
		t.Error(err)
	}
	if !got[0].Runs([]contract.Routine{{Do: []contract.Do{{Check: &contract.DoCheck{Watches: []string{"tickets_waiting"}}}}}}) {
		t.Error("a routine that checks the topic does the job")
	}
}

func TestRecordKeepsAMonthAndSkipsWhatItCannotRead(t *testing.T) {
	dir := t.TempDir()
	old := Call{Time: now.AddDate(0, 0, -50), Session: "a", Connection: "Shop", Action: "find_users", OK: true}
	if err := Record(dir, old); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(filepath.Join(dir, RecordFile), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("{broken\n")
	f.Close()
	recent := old
	recent.Time = now
	if err := Record(dir, recent); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir, time.Time{})
	if err != nil || len(got) != 1 || !got[0].Time.Equal(now) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if info, _ := os.Stat(filepath.Join(dir, RecordFile)); info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("mode %v", info.Mode())
	}
}

func TestOffersDoNotNag(t *testing.T) {
	dir := t.TempDir()
	jobs := []Job{{Key: "a"}, {Key: "b"}, {Key: "c"}}
	next := func(at time.Time) string {
		o, err := LoadOffers(dir)
		if err != nil {
			t.Fatal(err)
		}
		if j := o.Next(jobs, at); j != nil {
			return j.Key
		}
		return ""
	}
	answer := func(key, answer string, at time.Time) {
		if err := Answer(dir, key, answer, at); err != nil {
			t.Fatal(err)
		}
	}
	in := func(days int) time.Time { return now.AddDate(0, 0, days) }
	expect := func(day int, want string) {
		t.Helper()
		if got := next(in(day)); got != want {
			t.Errorf("day %d: offered %q, want %q", day, got, want)
		}
	}
	expect(0, "a")
	answer("a", Shown, in(0))
	answer("a", Shown, in(3)) // showing it again does not keep it longer
	expect(3, "a")
	answer("a", No, in(3))
	expect(3, "")
	expect(9, "")
	expect(10, "b")
	answer("b", Shown, in(10))
	expect(16, "b")
	expect(17, "") // nobody answered for a week
	expect(24, "c")
	answer("c", Opened, in(24))
	expect(60, "")
}

func TestARepeatedJobNoTaskCoversIsKnownByItsSteps(t *testing.T) {
	w := newWorld(t)
	conns := []tasks.Conn{w.conns["Shop"], w.conns["Helpdesk"]}
	health := did{"Shop", "site_health", nil}
	search := did{"Helpdesk", "search_tickets", map[string]any{"query": "priority:4"}}
	times := func(do ...did) []Call {
		var calls []Call
		for _, n := range []int{9, 4, 1} {
			calls = append(calls, w.job(day(n), do...)...)
		}
		return calls
	}
	got := Find(times(health, search, search), w.defs, nil, conns, now)
	if len(got) != 1 || got[0].Task != nil || got[0].Times != 3 || !slices.Equal(got[0].Steps, []Step{{"Shop", "site_health"}, {"Helpdesk", "search_tickets"}}) {
		t.Fatalf("found %+v", got)
	}
	if strings.Contains(got[0].Key, "Shop") || got[0].Key != Find(times(health, search), w.defs, nil, conns, now)[0].Key {
		t.Errorf("its key: %s", got[0].Key)
	}
	for name, calls := range map[string][]Call{
		"one step":            times(health, health),
		"covered by a task":   times(subscribers, removed),
		"an action that went": times(health, did{"Helpdesk", "search_tickets", nil}),
	} {
		cs := conns
		if name == "an action that went" {
			cs = conns[:1]
		}
		if got := Find(calls, w.defs, nil, cs, now); slices.ContainsFunc(got, func(j Job) bool { return len(j.Steps) > 0 }) {
			t.Errorf("%s: found %+v", name, got)
		}
	}
	// A task the person made of the same steps does it already.
	mine := tasks.Def{ID: "own:x", Own: &contract.OwnTask{}, Stages: []tasks.Stage{
		{Def: tasks.Def{ID: "action:Shop:site_health"}}, {Def: tasks.Def{ID: "action:Helpdesk:search_tickets"}}}}
	if got := Find(times(health, search), append(slices.Clone(w.defs), mine), nil, conns, now); len(got) != 0 {
		t.Errorf("with a task of their own: %+v", got)
	}
}
