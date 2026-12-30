// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// welcome makes a group for each new or changed account of the directory.
const welcome = `{"version":2,"name":"A group each","systems":{"dir":{"integration":"teams"}},
 "tables":[{"key":"now","label":"Accounts","id":"login","columns":[{"key":"login","label":"Login"},{"key":"name","label":"Name"}],"from":{"system":"dir","action":"by_cursor","list":"people"}}],
 "steps":[{"key":"each","each":{"table":"now","only":"changed","where":[{"field":"name","is":"not_empty"}],"steps":[
  {"key":"make","system":"dir","action":"create","input":{"name":{"text":"{item.login} {item.name}"}}}]}}],
 "result":{"columns":[{"name":"Login","value":{"item":"login"}},{"name":"Group","value":{"from":{"step":"make","value":"id"}}},{"name":"Note","value":{"text":"for {item.name}"}},{"name":"Day","value":{"text":"{today}"}}]}}`

func blockOf(p *Plan) string {
	s := p.Systems[0]
	if s.Things == nil {
		return s.LeftOut.English()
	}
	return ThingsMsg(s).English()
}

func TestABlockTakesOnlyTheChangedRows(t *testing.T) {
	w := newTeams()
	for _, n := range []string{"ana", "bo", "cy", "di"} {
		w.people = append(w.people, staffer(n, strings.ToUpper(n), ""))
	}
	e, dir := w.tables(t, welcome)
	plan := func(want int) *Plan {
		t.Helper()
		p := planOwnTask(t, e, "x", Request{})
		got := 0
		if b := p.Systems[0].Things; b != nil {
			got = b.Of
		}
		if got != want {
			t.Fatalf("%d rows, not %d: %s", got, want, blockOf(p))
		}
		return p
	}
	// One fails and one is chosen by nobody: both come again.
	p := planOwnTask(t, e, "x", Request{Pick: &Choice{First: 3}})
	w.stop = func(_ string, in map[string]any) string {
		if name, _ := in["name"].(string); strings.HasPrefix(name, "bo") {
			return "no"
		}
		return ""
	}
	startPlan(t, e, p)
	w.stop = nil
	p = plan(2)
	if got := blockOf(p); !strings.Contains(got, "2 are as they were the last time.") || p.Systems[0].Things.Read != 4 {
		t.Errorf("it says %q, read %d", got, p.Systems[0].Things.Read)
	}
	// One that a person leaves out comes again too, also after a restart.
	kept, err := e.LeaveOut(context.Background(), p.ID, "each", []int{2}, true)
	if err != nil {
		t.Fatal(err)
	}
	startPlan(t, e, kept)
	e = w.engine(t, dir, e.cfg.Store.Env)
	startPlan(t, e, plan(1))
	p = plan(0)
	if got := blockOf(p); got != "Nothing in Accounts is new or changed. 4 are as they were the last time." {
		t.Errorf("all the same: %q", got)
	}
	if changes, _ := p.Changes(); changes != 0 || len(p.NothingRuns()) != 1 || len(p.Stopped()) != 0 {
		t.Errorf("all the same is not nothing to do: %+v", p)
	}
	// A changed column, and one that left and came back.
	was := w.people
	w.people = append([]any{staffer("ana", "Ana B", "")}, was[1:3]...)
	startPlan(t, e, plan(1))
	w.people = append([]any{}, w.people...)
	w.people = append(w.people, was[3])
	startPlan(t, e, plan(1))
	plan(0)
	// The rows of a run that had nothing to change count as well.
	w.people = w.people[1:]
	e.Settled(plan(0), By{}, "")
	w.people = append(w.people, staffer("ana", "Ana B", ""))
	plan(1)

	// Nothing of a row can be read in the notes.
	files, _ := filepath.Glob(filepath.Join(dir, "*", "seen", "*"))
	if len(files) == 0 {
		files, _ = filepath.Glob(filepath.Join(dir, Dir, seenDir, "*"))
	}
	if len(files) != 1 {
		t.Fatalf("notes: %v", files)
	}
	if b, _ := os.ReadFile(files[0]); len(b) == 0 || strings.Contains(string(b), "marks") {
		t.Error("the notes are not sealed")
	}
	e.cfg.Store.dropOldNotes(time.Now().Add(notesFor + time.Hour))
	plan(4)
}

func TestTwoRunsAtOnceForgetNoChangedRow(t *testing.T) {
	w := newTeams()
	w.people = []any{staffer("ana", "Ana", ""), staffer("bo", "Bo", "")}
	e, dir := w.tables(t, welcome)
	startPlan(t, e, planOwnTask(t, e, "x", Request{}))
	other := w.engine(t, dir, e.cfg.Store.Env)
	w.people = append(w.people, staffer("cy", "Cy", ""))
	early := planOwnTask(t, e, "x", Request{}) // ana and bo are as they were
	w.people[0] = staffer("ana", "Ana B", "")
	late := planOwnTask(t, other, "x", Request{})
	w.stop = func(string, map[string]any) string { return "no" }
	startPlan(t, other, late) // the changed ana fails
	w.stop = nil
	startPlan(t, e, early)
	w.people[0] = staffer("ana", "Ana", "")
	if p := planOwnTask(t, e, "x", Request{}); p.Systems[0].Things == nil || p.Systems[0].Things.Of != 1 {
		t.Errorf("the row another run could not do is forgotten: %s", blockOf(p))
	}
}

func TestTheResultIsATable(t *testing.T) {
	w := newTeams()
	w.people = []any{staffer("ana", "=Ana", ""), staffer("bo", "Bo", "")}
	e, _ := w.tables(t, welcome)
	w.stop = func(_ string, in map[string]any) string {
		if name, _ := in["name"].(string); strings.HasPrefix(name, "bo") {
			return "no room"
		}
		return ""
	}
	r := startPlan(t, e, planOwnTask(t, e, "x", Request{}))
	seen := func(hide string) func(conn, path string, number bool) bool {
		return func(_, path string, _ bool) bool { return !strings.HasSuffix(path, hide) }
	}
	res, err := e.Result(context.Background(), r, "", i18n.Msg.English, seen(".name"))
	if err != nil || len(res.Rows) != 2 || strings.Join(res.Columns, "|") != "Login|Group|Note|Day|What happened|Why" {
		t.Fatalf("%+v %v", res, err)
	}
	ana, bo := res.Rows[0], res.Rows[1]
	if ana.Cells[0] != "ana" || ana.Cells[1] == "" || ana.Cells[2] != "for =Ana" || ana.Cells[3] != "2026-03-02" || ana.What != "Made" || ana.Problem {
		t.Errorf("a row: %+v", ana)
	}
	if ana.Hidden[0] || !ana.Hidden[2] || ana.Hidden[3] {
		t.Errorf("hidden: %v", ana.Hidden)
	}
	if bo.Cells[1] != "" || bo.What != "Failed" || !strings.Contains(bo.Why, "no room") || !bo.WhyHidden || !bo.Problem {
		t.Errorf("one that failed: %+v", bo)
	}
	if res, err = e.Result(context.Background(), r, "", i18n.Msg.English, nil); err != nil || !res.Rows[0].Hidden[0] {
		t.Errorf("without knowing what is hidden, not all is: %v", err)
	}
	raw, err := (&Result{Columns: []string{"A"}, Rows: []ResultRow{{Cells: []string{"=1+1"}}}}).File("csv", i18n.Msg.English)
	if err != nil || !strings.Contains(string(raw), "'=1+1") {
		t.Errorf("a formula in a cell: %s %v", raw, err)
	}

	// Without columns of its own the result has those of the table; when the task has changed since,
	// nothing says where the values come from.
	doc, err := contract.ParseOwnTask([]byte(strings.Replace(welcome, `,
 "result"`, `,"description":"d",
 "result"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	doc.ID, doc.Result = "x", nil
	if _, err := e.cfg.Own.Save(doc); err != nil {
		t.Fatal(err)
	}
	res, err = e.Result(context.Background(), r, r.Plan.Blocks()[0].Things.ID, i18n.Msg.English, seen("none"))
	if err != nil || strings.Join(res.Columns, "|") != "Row|Login|Name|What happened|Why" || !res.Rows[0].Hidden[1] {
		t.Errorf("without a result of its own: %+v %v", res, err)
	}
}

// The columns of the result read the steps by the keys the shared file gives them.
func TestATaskWithAResultIsShared(t *testing.T) {
	share := func(from, to string) (Shared, error) {
		w := newTeams()
		e, _ := w.tables(t, strings.Replace(strings.Replace(welcome, `"result":{`, `"result":{"of":["each"],`, 1), from, to, 1))
		d, err := e.Def(t.Context(), PrefixOwn+"x")
		if err != nil || d.Problem != nil {
			t.Fatalf("%v %v", err, d.Problem)
		}
		return d.Share(func(s string) string { return strings.ReplaceAll(s, "Ana Pop", "[name]") })
	}
	got, err := share(`"name":"Day"`, `"name":"Day of Ana Pop"`)
	if err != nil {
		t.Fatal(err)
	}
	r := got.Task.Result
	if r.Of[0] != got.Task.Steps[0].Key || r.Columns[1].Value.From.Step != got.Task.Steps[0].Each.Steps[0].Key || r.Columns[3].Name != "Day of [name]" || !got.Reworded {
		t.Errorf("shared: %+v", r)
	}
	if _, err := share("for {item.name}", "for Ana Pop"); err == nil || !strings.Contains(err.Error(), "names somebody") {
		t.Errorf("a column that names somebody: %v", err)
	}
}
