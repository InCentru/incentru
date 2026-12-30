// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// tableTask is a task with the table, that makes a group for each of its rows.
func tableTask(table, steps string) string {
	return `{"version":2,"name":"Groups from a table","systems":{"dir":{"integration":"teams"}},"tables":[` + table + `],"steps":[` + steps + `]}`
}

const (
	givenTable = `{"key":"staff","label":"Staff","id":"login","columns":[
	  {"key":"login","label":"Login","required":true},{"key":"name","label":"Name"},{"key":"seats","label":"Seats","type":"number"},{"key":"since","label":"Since","type":"date"}]}`
	logins       = `{"key":"staff","label":"Staff","id":"login","columns":[{"key":"login","label":"Login","required":true}]}`
	loginAndName = `{"key":"staff","label":"Staff","id":"login","columns":[{"key":"login","label":"Login","required":true},{"key":"name","label":"Name"}]}`
	eachLogin    = `{"key":"groups","each":{"table":"staff","steps":[{"key":"find","system":"dir","action":"search","input":{"name":{"text":"{item.login}"}}},
	  {"key":"make","system":"dir","action":"create","if":[{"from":{"step":"find","value":"found.id"},"is":"empty"}],"input":{"name":{"text":"{item.login}"}}}]}}`
	eachStaff = `{"key":"groups","each":{"table":"staff","steps":[{"key":"find","system":"dir","action":"search","input":{"name":{"text":"{item.login}"}}},
	  {"key":"make","system":"dir","action":"create","if":[{"from":{"step":"find","value":"found.id"},"is":"empty"}],
	   "input":{"name":{"text":"{item.login}"},"about":{"text":"{item.name}"}}}]}}`
)

func fromPeople(action, more string) string {
	return `{"key":"staff","label":"Staff","id":"login","columns":[{"key":"login","label":"Login"},{"key":"name","label":"Name"},{"key":"city","label":"City","name":"home.city"}],
	  "from":{"system":"dir","action":"` + action + `","list":"people"` + more + `}}`
}

func staffer(login, name, city string) any {
	return map[string]any{"login": login, "name": name, "home": map[string]any{"city": city}}
}

func csvFile(text string) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(text)), nil }
}

func (w *teams) tables(t *testing.T, doc string) (*Engine, string) {
	t.Helper()
	_, dir, env := joiningStore(t)
	e := w.engine(t, dir, env)
	saveOwn(t, e, "x", doc)
	return e, dir
}

func planFails(t *testing.T, e *Engine, req Request, want string) {
	t.Helper()
	p, err := e.Plan(context.Background(), PrefixOwn+"x", req, nil)
	var in *InputError
	if !errors.As(err, &in) || !strings.Contains(in.Msg.English(), want) {
		t.Errorf("the plan says %v, not %q (%v)", err, want, p != nil)
	}
}

func TestATaskTakesItsRowsFromAFileAPersonGives(t *testing.T) {
	w := newTeams()
	w.groups["a1"] = &team{name: "ana"}
	e, dir := w.tables(t, tableTask(givenTable, eachStaff))
	planFails(t, e, Request{}, "Give the rows of Staff")

	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Name: "staff.csv", Open: csvFile(
		"Name;LOGIN;Seats;Since\nAna;ana;1,5;2026-01-31\nBo;bo;2,25;2026-02-01\nNobody;;3;\nCy;cy;many;\nDi;di;;\nDee;DI;;\n")}}})
	s := p.Systems[0]
	if got := counts(t, s); got != "wrong 4, will_make 1, already 1" && got != "wrong 4, will_make 1, left_out 1" {
		t.Fatalf("the check says %s: %+v", got, lines(t, e, s, ""))
	}
	var why []string
	for _, l := range lines(t, e, s, "wrong") {
		why = append(why, fmt.Sprintf("%d: %s", max(l.Row, l.N), l.Why.English()))
	}
	for i, want := range []string{"4: There is nothing for Login.", "5: Seats: ", "6: Several rows have the same Login", "7: Several rows have the same Login"} {
		if !strings.HasPrefix(why[i], want) {
			t.Errorf("row %q, not %q", why[i], want)
		}
	}
	if len(p.Tables) != 1 || p.Tables[0].Count != 6 || p.Tables[0].Words().English() != "Staff: 6 rows from staff.csv" {
		t.Errorf("the plan's table: %+v", p.Tables)
	}
	// Kept sealed while the plan can be started, and gone once the run is over.
	parts, _ := filepath.Glob(filepath.Join(dir, Dir, tablesDir, "*", "*"))
	if len(parts) != 2 {
		t.Errorf("kept: %v", parts)
	}
	for _, f := range parts {
		if b, _ := os.ReadFile(f); strings.Contains(string(b), "Nobody") {
			t.Errorf("%s can be read", f)
		}
	}
	r := startPlan(t, e, p)
	if r.State != RunDone || w.names() != "ana=, bo=Bo" {
		t.Fatalf("%s: %s", r.State, w.names())
	}
	if parts, _ := filepath.Glob(filepath.Join(dir, Dir, tablesDir, "*")); len(parts) != 0 {
		t.Errorf("still kept: %v", parts)
	}
}

func TestATaskTakesItsRowsFromText(t *testing.T) {
	for name, text := range map[string]string{
		"one column":  "bo\ncy\n",
		"with a name": "Login\nbo\ncy\n",
		"two columns": "login\tname\nbo\tBo\ncy\tCy\n",
	} {
		t.Run(name, func(t *testing.T) {
			w := newTeams()
			table := logins
			if name == "two columns" {
				table = loginAndName
			}
			e, _ := w.tables(t, tableTask(table, eachLogin))
			p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: text}}})
			if got := counts(t, p.Systems[0]); got != "will_make 2" {
				t.Fatalf("the check says %s: %+v", got, lines(t, e, p.Systems[0], ""))
			}
		})
	}
	w := newTeams()
	e, _ := w.tables(t, tableTask(loginAndName, eachStaff))
	planFails(t, e, Request{Tables: map[string]TableGiven{"staff": {Text: "bo\ncy"}}}, "Staff has no column Name.")
	planFails(t, e, Request{Tables: map[string]TableGiven{"staff": {Text: "nick\tname\nbo\tBo\n"}}}, "Staff has no column Login. It has nick, name.")
	planFails(t, e, Request{Tables: map[string]TableGiven{"staff": {Text: "login\tname\n"}}}, "Staff has no rows")
	planFails(t, e, Request{Tables: map[string]TableGiven{"staff": {Text: "bo", Columns: map[string]string{"nick": "a"}}}}, "Staff has no column nick")
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "nick\tname\nbo\tBo\n", Columns: map[string]string{"login": "nick"}}}})
	if got := counts(t, p.Systems[0]); got != "will_make 1" {
		t.Errorf("with a column loginAndName by hand: %s", got)
	}
}

func TestATaskReadsAllTheRowsOfASystem(t *testing.T) {
	for _, action := range []string{"by_cursor", "by_offset", "by_page"} {
		t.Run(action, func(t *testing.T) {
			w := newTeams()
			for i := range 7 {
				w.people = append(w.people, staffer(fmt.Sprintf("p%d", i), fmt.Sprintf("Person %d", i), "Exampleton"))
			}
			e, _ := w.tables(t, tableTask(fromPeople(action, ""), strings.ReplaceAll(eachStaff, "{item.name}", "{item.city}")))
			p := planOwnTask(t, e, "x", Request{})
			if got := counts(t, p.Systems[0]); got != "will_make 7" || w.calls[action] != 4 {
				t.Fatalf("%s after %d calls", got, w.calls[action])
			}
			if got := p.Tables[0].Words().English(); !strings.HasSuffix(got, " in dir") {
				t.Errorf("the table is %s", got)
			}
			if r := startPlan(t, e, p); r.State != RunDone || w.groups["g1"].about != "Exampleton" {
				t.Errorf("%s: %s", r.State, w.names())
			}
		})
	}
	w := newTeams()
	w.people = []any{staffer("a", "A", ""), staffer("b", "B", ""), staffer("c", "C", "")}
	for action, want := range map[string]string{"stuck": "gave the same part of its list twice", "cut": "gave only the first 2 of a longer list, so nothing was changed"} {
		e, _ := w.tables(t, tableTask(fromPeople(action, ""), eachStaff))
		planFails(t, e, Request{}, want)
	}
	w.people = nil
	e, _ := w.tables(t, tableTask(fromPeople("by_cursor", ""), eachStaff))
	planFails(t, e, Request{}, "Staff has no rows")
	e, _ = w.tables(t, tableTask(strings.Replace(fromPeople("by_cursor", ""), `"id":"login"`, `"id":"login","may_be_empty":true`, 1), eachStaff))
	if p := planOwnTask(t, e, "x", Request{}); p.Systems[0].LeftOut == nil {
		t.Errorf("an empty table that may be empty: %+v", p.Systems[0])
	}
}

func TestTaskRowsUseTheTableIDThroughUndo(t *testing.T) {
	const staff = `{"key":"staff","label":"Staff","id":"uid","columns":[{"key":"uid","label":"UID","required":true},{"key":"dept","label":"Department"}]}`
	const lookup = `{"key":"with","list":{"table":"staff","do":"lookup","by":"uid","in":{"table":"staff","by":"uid"}}},`
	const filter = `{"key":"sales","list":{"step":"with","list":"items","do":"filter","where":[{"field":"dept","is":"is","value":"Sales"}]}},`
	for _, tc := range []struct{ name, steps, source string }{
		{"table", "", `"table":"staff"`},
		{"lookup", lookup, `"step":"with","list":"items"`},
		{"filter", lookup + filter, `"step":"sales","list":"items"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			each := strings.NewReplacer(`"table":"staff"`, tc.source, "item.login", "item.uid").Replace(eachLogin)
			e, _ := newTeams().tables(t, tableTask(staff, tc.steps+each))
			p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "uid,dept\nana,Sales\nbo,Sales\n"}}})
			check := func(p *Plan) {
				t.Helper()
				s := p.Systems[len(p.Systems)-1]
				got := lines(t, e, s, "")
				if len(got) != 2 || got[0].Name != "ana" || got[1].Name != "bo" {
					t.Fatalf("row names: %+v", got)
				}
				seen, _, err := e.SeenThings(s.Things.ID, ThingQuery{})
				if err != nil || len(seen) != 2 || seen[0].Name != "ana" || seen[1].Name != "bo" {
					t.Fatalf("visible row names: %+v, %v", seen, err)
				}
			}
			check(p)
			r := startPlan(t, e, p)
			check(r.Plan)
			_, r, err := e.Undo(context.Background(), r.ID, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			if r.State != RunUndone {
				t.Fatalf("undo: %v", r.State)
			}
			check(r.Plan)
		})
	}
}

func TestRowsWithTheSameNameShowTheirID(t *testing.T) {
	const staff = `{"key":"staff","label":"Staff","id":"uid","columns":[{"key":"uid","label":"UID","required":true},{"key":"name","label":"Name"}]}`
	e, _ := newTeams().tables(t, tableTask(staff, strings.ReplaceAll(eachLogin, "item.login", "item.uid")))
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "uid,name\nana,Ana Pop\nana2,Ana Pop\nbo,Bo Lind\n"}}})
	s := p.Systems[len(p.Systems)-1]
	seen, _, err := e.SeenThings(s.Things.ID, ThingQuery{})
	if err != nil {
		t.Fatal(err)
	}
	got := lines(t, e, s, "")
	for i, want := range []string{"Ana Pop (ana)", "Ana Pop (ana2)", "Bo Lind"} {
		if got[i].Name != want || seen[i].Name != want {
			t.Errorf("row %d: %q, and %q as seen, want %q", i+1, got[i].Name, seen[i].Name, want)
		}
	}
}

func TestListStepsWorkOnTables(t *testing.T) {
	w := newTeams()
	w.people = []any{staffer("bo", "Bo", ""), staffer("eve", "Eve", "")}
	doc := tableTask(givenTable+","+strings.Replace(fromPeople("by_cursor", ""), `"key":"staff","label":"Staff"`, `"key":"now","label":"Accounts"`, 1), `
	  {"key":"with","list":{"table":"staff","do":"lookup","by":"login","in":{"table":"now","by":"login"}}},
	  {"key":"new","list":{"step":"with","list":"items","do":"filter","where":[{"field":"match","is":"empty"}]}},
	  {"key":"sorted","list":{"step":"new","list":"items","do":"sort","by":"seats","down":true}},
	  {"key":"seats","list":{"table":"staff","do":"total","add":["seats"]}},
	  {"key":"groups","each":{"step":"sorted","list":"items","steps":[{"key":"make","system":"dir","action":"create","input":{"name":{"text":"{item.login}"},"about":{"text":"{item.seats} of {steps.seats.sums.seats}"}}}]}}`)
	e, _ := w.tables(t, doc)
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "login,seats,name,since\nana,2,,\nbo,3,,\ncy,10,,\n"}}})
	if len(p.Blocked()) > 0 {
		t.Fatal(p.Blocked())
	}
	last := p.Systems[len(p.Systems)-1]
	if got := counts(t, last); got != "will_make 2" || lines(t, e, last, "")[0].Name != "cy" {
		t.Fatalf("the check says %s", got)
	}
	if p.Systems[0].Table == "" || p.Systems[0].Steps[0].Items[0].Shown.More+len(p.Systems[0].Steps[0].Items[0].Shown.Rows) != 3 {
		t.Errorf("the rows are in the plan: %+v", p.Systems[0].Steps[0].Items[0])
	}
	if r := startPlan(t, e, p); r.State != RunDone || w.names() != "ana=2 of 15, cy=10 of 15" {
		t.Errorf("%s: %s", r.State, w.names())
	}
}

func TestAnUnreadableRowIsNotTakenForOneThatIsMissing(t *testing.T) {
	w := newTeams()
	doc := tableTask(logins+`,{"key":"old","label":"Accounts","id":"login","columns":[{"key":"login","label":"Login","required":true},{"key":"n","label":"N"}]}`, `
	  {"key":"with","list":{"table":"staff","do":"lookup","by":"login","in":{"table":"old","by":"login"}}},
	  {"key":"groups","each":{"step":"with","list":"items","steps":[{"key":"make","system":"dir","action":"create","input":{"name":{"text":"{item.login}"}}}]}}`)
	e, _ := w.tables(t, doc)
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "bo"}, "old": {Text: "login,n\nana,1\n,2\n"}}})
	if b := p.Blocked(); len(b) == 0 || !strings.Contains(p.Systems[0].Blocked.English(), "Row 3: There is nothing for Login.") {
		t.Errorf("blocked: %v, %+v", b, p.Systems[0].Blocked)
	}
}

func TestATaskUsesWhatFailedInAnotherOne(t *testing.T) {
	w := newTeams()
	e, _ := w.tables(t, tableTask(logins, eachLogin))
	doc := strings.Replace(tableTask(`{"key":"staff","label":"Not done","columns":[{"key":"login","label":"Login"},{"key":"ended","label":"Ended"}],
	  "from":{"result":{"task":"own:x","ended":["failed"]}}}`, strings.ReplaceAll(eachStaff, "{item.name}", "{item.ended}")), "Groups from a table", "Again", 1)
	saveOwn(t, e, "again", doc)
	if _, err := e.Plan(context.Background(), PrefixOwn+"again", Request{}, nil); err == nil || !strings.Contains(err.Error(), "no finished run yet") {
		t.Errorf("before the first run: %v", err)
	}
	w.stop = func(action string, in map[string]any) string {
		if action == "create" && in["name"] == "bo" {
			return "not now"
		}
		return ""
	}
	startPlan(t, e, planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "ana\nbo\ncy"}}}))
	w.stop = nil
	w.at(time.Minute)
	startPlan(t, e, planOwnTask(t, e, "again", Request{}))
	if w.names() != "ana=, bo=failed, cy=" {
		t.Errorf("after both: %s", w.names())
	}
}

// What failed in an older run is not what the last one did, also when that one had nothing to do.
func TestTheLastRunCountsWhenItHadNothingToDo(t *testing.T) {
	w := newTeams()
	e, _ := w.tables(t, tableTask(strings.Replace(logins, `"id":"login"`, `"id":"login","may_be_empty":true`, 1), eachLogin))
	saveOwn(t, e, "again", strings.Replace(tableTask(`{"key":"staff","label":"Not done","columns":[{"key":"login","label":"Login"}],
	  "from":{"result":{"task":"own:x","ended":["failed"]}}}`, eachLogin), "Groups from a table", "Again", 1))
	w.stop = func(action string, _ map[string]any) string {
		if action == "create" {
			return "not now"
		}
		return ""
	}
	startPlan(t, e, planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "ana\nbo"}}}))
	w.stop = nil
	w.at(time.Minute)
	startPlan(t, e, planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "login\n"}}}))
	if _, err := e.Plan(context.Background(), PrefixOwn+"again", Request{}, nil); err == nil || !strings.Contains(err.Error(), "has no rows") {
		t.Errorf("after a run with nothing to do: %v", err)
	}
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "ana\nbo"}}, Pick: &Choice{FailedLast: true}})
	if p.Systems[0].Things != nil || p.Systems[0].LeftOut == nil {
		t.Errorf("only those that failed: %+v", p.Systems[0].Things)
	}
}

// A list step in a block works on a list made from a table for each thing, and keeps no table.
func TestAListStepInABlockKeepsNoTable(t *testing.T) {
	w := newTeams()
	e, dir := w.tables(t, tableTask(logins, `{"key":"all","list":{"table":"staff","do":"unique","by":"login"}},
	  {"key":"groups","each":{"table":"staff","steps":[
	    {"key":"some","list":{"step":"all","list":"items","do":"filter","where":[{"field":"login","is":"is","value":"bo"}]}},
	    {"key":"make","system":"dir","action":"create","input":{"name":{"text":"{item.login}-{steps.some.count}"}}}]}}`))
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "ana\nbo\ncy"}}})
	kept, err := os.ReadDir(filepath.Join(dir, Dir, tablesDir))
	if err != nil || len(kept) != 2 {
		t.Errorf("%d tables are kept, not the task's and that of its first step: %v", len(kept), err)
	}
	startPlan(t, e, p)
	if w.names() != "ana-1=, bo-1=, cy-1=" {
		t.Errorf("made %s", w.names())
	}
}

func TestANestedBlockRunsThroughAListFromATable(t *testing.T) {
	w := newTeams()
	e, _ := w.tables(t, tableTask(logins, `
	  {"key":"sorted","list":{"table":"staff","do":"sort","by":"login"}},
	  {"key":"groups","each":{"step":"sorted","list":"items","steps":[
	    {"key":"group","system":"dir","action":"create","input":{"name":{"item":"login"}}},
	    {"key":"some","list":{"step":"sorted","list":"items","do":"filter","where":[{"field":"login","is":"is","value":"bo"}]}},
	    {"key":"members","each":{"step":"some","list":"items","steps":[
	      {"key":"make","system":"dir","action":"create","input":{"name":{"text":"{steps.groups.item.login}-{item.login}"}}}
	    ]}}
	  ]}}`))
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "bo\nana"}}})
	if got := counts(t, p.Systems[1]); got != "will_make 2" || len(p.Blocked()) != 0 || w.names() != "" {
		t.Fatalf("check: %s, %v, made %s", got, p.Blocked(), w.names())
	}
	if r := startPlan(t, e, p); r.State != RunDone || w.names() != "ana-bo=, ana=, bo-bo=, bo=" {
		t.Fatalf("run: %s, made %s", r.State, w.names())
	}
}

func TestALongListIsReadToItsEndOrNothingChanges(t *testing.T) {
	each := `,{"key":"groups","each":{"step":"list","list":"people","steps":[{"key":"make","system":"dir","action":"create","input":{"name":{"text":"{item.login}"}}}]}}`
	list := func(action, input string) string {
		return teamsTask(`{"key":"list","system":"dir","action":"` + action + `","input":{` + input + `}}` + each)
	}
	w := newTeams()
	for i := range 5 {
		w.people = append(w.people, staffer(fmt.Sprintf("p%d", i), "", ""))
	}
	for _, c := range []struct{ action, input, want string }{
		{"by_cursor", "", "will_make 5"},
		{"by_offset", "", "will_make 5"},
		{"by_page", "", "will_make 5"},
		{"by_offset", `"limit":{"always":2}`, "will_make 2"},
	} {
		e, _ := w.tables(t, list(c.action, c.input))
		p := planOwnTask(t, e, "x", Request{})
		if got := counts(t, p.Systems[1]); got != c.want {
			t.Errorf("%s %s: %s, not %s", c.action, c.input, got, c.want)
		}
	}
	// A last part that is as long as a part can be is still the last one.
	five := w.people
	for _, c := range []struct {
		action string
		n      int
	}{{"by_page", 2}, {"by_page", 4}, {"by_offset", 4}, {"by_cursor", 4}} {
		w.people = five[:c.n]
		e, _ := w.tables(t, list(c.action, ""))
		if got, want := counts(t, planOwnTask(t, e, "x", Request{}).Systems[1]), fmt.Sprintf("will_make %d", c.n); got != want {
			t.Errorf("%s with %d: %s", c.action, c.n, got)
		}
	}
	w.people = five
	e, _ := w.tables(t, list("cut", ""))
	p := planOwnTask(t, e, "x", Request{})
	if b := p.Systems[1].Blocked; b == nil || !strings.Contains(b.English(), "gave only the first 2 of a longer list, so nothing was changed") {
		t.Errorf("a list that was cut: %v", b)
	}
}

func TestATaskRunsOnlySomeOfItsRows(t *testing.T) {
	w := newTeams()
	e, _ := w.tables(t, tableTask(logins, eachLogin))
	rows := map[string]TableGiven{"staff": {Text: "ana\nbo\ncy\ndi"}}
	check := func(pick *Choice, want string, left int) *Plan {
		t.Helper()
		p := planOwnTask(t, e, "x", Request{Tables: rows, Pick: pick})
		var names []string
		for _, l := range lines(t, e, p.Systems[0], "") {
			names = append(names, l.Name)
		}
		if got := strings.Join(names, " "); got != want || p.Systems[0].Things.NotPicked != left {
			t.Errorf("%+v takes %q and leaves %d", *pick, got, p.Systems[0].Things.NotPicked)
		}
		return p
	}
	check(&Choice{First: 1}, "ana", 3)
	check(&Choice{IDs: []string{"BO", "di"}}, "bo di", 2)
	if p := planOwnTask(t, e, "x", Request{Tables: rows, Pick: &Choice{IDs: []string{"zoe"}}}); p.Systems[0].LeftOut == nil {
		t.Error("nobody was chosen, and the task goes on")
	}
	p := planOwnTask(t, e, "x", Request{Tables: rows})
	before := p.Systems[0].Things.Digest
	p, err := e.LeaveOut(context.Background(), p.ID, "groups", []int{2, 4}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := counts(t, p.Systems[0]); !strings.Contains(got, "will_make 2") || !strings.Contains(got, "left_out 2") || p.Systems[0].Things.Digest == before {
		t.Errorf("kept two: %s", got)
	}
	w.stop = func(action string, in map[string]any) string {
		if action == "create" && in["name"] == "cy" {
			return "not now"
		}
		return ""
	}
	startPlan(t, e, p)
	if w.names() != "ana=" {
		t.Errorf("made %s", w.names())
	}
	w.stop = nil
	check(&Choice{FailedLast: true}, "cy", 3)
}

func TestValuesOfAColumn(t *testing.T) {
	col := func(kind string, sample ...string) *tableColumn {
		c := &tableColumn{}
		c.Label, c.Type = "C", kind
		for _, s := range sample {
			c.learn(s, "")
		}
		return c
	}
	for _, c := range []struct {
		col  *tableColumn
		in   any
		want any
	}{
		{col("number", "1.234,5"), "2.000,25", 2000.25},
		{col("number"), 3.0, 3.0},
		{col("text"), 3.0, "3"},
		{col("text"), nil, ""},
		{col("date"), "2026-03-01T10:00:00Z", "2026-03-01"},
		{col("date", "31/01/2026"), "02/03/2026", "2026-03-02"},
		{col("yes_no"), "yes", true},
		{col("yes_no"), false, false},
		{col("number"), "", nil},
	} {
		got, why := c.col.value(c.in, "")
		if why != nil || got != c.want {
			t.Errorf("%s %v is %v (%v), not %v", c.col.Type, c.in, got, why, c.want)
		}
	}
	if _, why := col("number").value([]any{1.0, 2.0}, ""); why == nil {
		t.Error("two values are one number")
	}
	if v, _ := col("text").value([]any{"a", "b"}, ""); !slices.Equal(v.([]any), []any{"a", "b"}) {
		t.Errorf("a list of texts is %v", v)
	}
}

// checkHeap checks a file with so many rows, all of which are as they should be already, and gives
// the most memory that took.
func checkHeap(t *testing.T, rows int) uint64 {
	t.Helper()
	w := newTeams()
	e, dir := w.tables(t, tableTask(loginAndName, eachLogin))
	e.cfg.Run = func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: []byte(`{"found":[{"id":"a1","name":"x"}]}`)}}}, ""
	}
	open := func() (io.ReadCloser, error) {
		r, out := io.Pipe()
		go func() {
			b := bufio.NewWriter(out)
			_, _ = b.WriteString("login,name\n")
			for i := range rows {
				_, _ = fmt.Fprintf(b, "person%d,Person with the number %d of Example Org\n", i, i)
			}
			_ = b.Flush()
			_ = out.Close()
		}()
		return r, nil
	}
	// Collected often, what is in use is what the check keeps, and not what it let go of already.
	defer debug.SetGCPercent(debug.SetGCPercent(20))
	runtime.GC()
	var most atomic.Uint64
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			most.Store(max(most.Load(), m.HeapInuse))
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	}()
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Name: "staff.csv", Open: open}}})
	close(stop)
	<-stopped
	if got := p.Systems[0].Things.Of; got != rows {
		t.Fatalf("%d of %d rows were checked", got, rows)
	}
	files, _ := filepath.Glob(filepath.Join(dir, Dir, "*", "*", "*"))
	if most := rows/packOf + rows/partRows + 10; len(files) > most {
		t.Errorf("%d rows are %d files", rows, len(files))
	}
	return most.Load()
}

func TestLargeTableStaysFlat(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("it measures memory")
	}
	small, large := checkHeap(t, 5000), checkHeap(t, 50000)
	t.Logf("5,000 rows take %d MB, 50,000 take %d MB", small>>20, large>>20)
	if large > 150<<20 || large > small+60<<20 {
		t.Errorf("5,000 rows take %d MB, 50,000 take %d MB", small>>20, large>>20)
	}
}

func TestATaskWithTablesIsShared(t *testing.T) {
	w := newTeams()
	doc := tableTask(strings.Replace(fromPeople("by_cursor", `,"input":{"team":{"always":"ann@example.org"}}`), `"key":"staff"`, `"key":"ann_staff"`, 1)+`,
	  {"key":"before","label":"Before","columns":[{"key":"login","label":"Login"}],"from":{"result":{"task":"own:other"}}}`,
		`{"key":"with","list":{"table":"ann_staff","do":"lookup","by":"login","in":{"table":"before","by":"login"}}},`+
			strings.Replace(eachLogin, `"table":"staff"`, `"table":"ann_staff"`, 1))
	e, _ := w.tables(t, doc)
	d, err := e.Def(context.Background(), PrefixOwn+"x")
	if err != nil || d.Problem != nil {
		t.Fatal(err, d.Problem)
	}
	out, err := d.Share(func(s string) string { return strings.ReplaceAll(s, "ann@example.org", "[email 1]") })
	if err != nil {
		t.Fatal(err)
	}
	tb := out.Task.Tables
	if tb[0].Key != "t1" || tb[0].From.System != "teams" || tb[0].From.Input["team"].Ask == "" || tb[1].From != nil || len(out.Asked) != 2 ||
		out.Task.Steps[0].List.Table != "t1" || out.Task.Steps[0].List.In.Table != "t2" || out.Task.Steps[1].Each.Table != "t1" || out.Task.Steps[1].Each.Steps[0].System != "teams" {
		t.Errorf("shared as %+v, asking %q", out.Task, out.Asked)
	}
}

func TestAColumnHoldsSeveralValues(t *testing.T) {
	w := newTeams()
	e, _ := w.tables(t, `{"version":2,"name":"Members","systems":{"dir":{"integration":"teams"}},
	 "tables":[{"key":"staff","label":"Staff","id":"login","columns":[{"key":"login","label":"Login"},{"key":"teams","label":"Teams","type":"list"}]}],
	 "steps":[{"key":"each","each":{"table":"staff","steps":[
	  {"key":"sub","each":{"step":"each","list":"item.teams","steps":[{"key":"make","system":"dir","action":"create","input":{"name":{"text":"{item.value} of {steps.each.item.login}"}}}]}}]}}]}`)
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "login\tteams\nana\ta;b, c\nbo\t\ncy\td\n"}}})
	startPlan(t, e, p)
	if got := w.names(); !strings.Contains(got, "a of ana") || !strings.Contains(got, "c of ana") || !strings.Contains(got, "d of cy") || len(w.groups) != 4 {
		t.Errorf("groups: %s", got)
	}
}
