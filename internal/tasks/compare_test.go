// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

const (
	staffTable = `{"key":"staff","label":"Staff","columns":[{"key":"login","label":"Login"},{"key":"name","label":"Name"},{"key":"seats","label":"Seats","type":"number"}]}`
	usersTable = `{"key":"users","label":"Accounts","columns":[{"key":"uid","label":"Account"},{"key":"cn","label":"Full name"},{"key":"seats","label":"Seats"}]}`
	diffStep   = `{"key":"diff","list":{"do":"compare","first":{"table":"staff","by":"login"},"second":{"table":"users","by":"uid"}FIELDS}}`
	twoNames   = `,"fields":[{"first":"name","second":"cn"},"seats"]`

	makeNew = `{"key":"add","each":{"step":"diff","list":"only_first","steps":[{"key":"make","system":"dir","action":"create","input":{"name":{"item":"login"}}}]}}`
	dropOld = `{"key":"drop","each":{"step":"diff","list":"only_second","steps":[{"key":"find","system":"dir","action":"search","input":{"name":{"item":"uid"}}},
	  {"key":"out","system":"dir","action":"delete","input":{"id":{"from":{"step":"find","value":"found.id"}}}}]}}`
	stopRemoved = `{"more_than":3,"of":"removed"}`
)

// compareTask compares the staff with the accounts, and then does the steps.
func compareTask(fields, stops, steps string) string {
	if steps == "" {
		// Something has to use the system.
		steps = rowsStep
	}
	steps = "," + steps
	doc := tableTask(staffTable+","+usersTable, strings.Replace(diffStep, "FIELDS", fields, 1)+steps)
	return withStop(strings.TrimSuffix(doc, "}")+"STOP}", stops)
}

func both2(staff, users string) map[string]TableGiven {
	return map[string]TableGiven{"staff": {Text: "login,name,seats\n" + staff}, "users": {Text: "uid,cn,seats\n" + users}}
}

// numbersOf are the numbers of the comparison with the key, as "first second only_first only_second
// different same apart".
func numbersOf(t *testing.T, p *Plan, key string) string {
	t.Helper()
	s := p.source(key)
	if s == nil || len(s.Steps[0].Items) == 0 || s.Steps[0].Items[0].Out == nil {
		t.Fatalf("%s gave nothing: %v", key, p.Blocked())
	}
	c := fieldOf(s.Steps[0].Items[0].Out, contract.ListCounts)
	var out []string
	for _, k := range []string{"first", "second", "only_first", "only_second", "different", "same", "apart"} {
		out = append(out, plainText(fieldOf(c, k)))
	}
	return strings.Join(out, " ")
}

// saveFails says what is wrong with a task as it is built.
func saveFails(t *testing.T, doc, want string) {
	t.Helper()
	e, _ := newTeams().tables(t, doc)
	d, err := e.def(context.Background(), PrefixOwn+"x")
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case want == "" && d.Problem != nil:
		t.Errorf("the task is refused: %s", d.Problem.English())
	case want != "" && (d.Problem == nil || !strings.Contains(d.Problem.English(), want)):
		t.Errorf("the problem is %v, not %q", d.Problem, want)
	}
}

func TestTwoListsAreCompared(t *testing.T) {
	for _, c := range []struct{ name, fields, staff, users, want string }{
		{"in each list", twoNames, "ana,Ana,1\nbo,Bo,2\ncy,Cy,3", "bo,Bo,2\ncy,Cyrus,3\ndi,Di,4", "3 3 1 1 1 1 0"},
		{"without fields nothing differs", "", "ana,Ana,1", "ana,Other,9", "1 1 0 0 0 1 0"},
		{"capitals and spaces of what they are matched by", twoNames, "Ana,Ana,1", " ana ,Ana,1", "1 1 0 0 0 1 0"},
		{"capitals of a field count", twoNames, "ana,Ana,1", "ana,ANA,1", "1 1 0 0 1 0 0"},
		{"a number is the same as its text", twoNames, "ana,Ana,10", "ana,Ana,10.0", "1 1 0 0 0 1 0"},
		{"nothing is the same as nothing", twoNames, "ana,,", "ana,,", "1 1 0 0 0 1 0"},
		{"twice in the first", twoNames, "ana,Ana,1\nANA,Ana,1\nbo,,", "ana,Ana,1\nbo,,", "3 2 0 0 0 1 3"},
		{"twice in the second", twoNames, "ana,Ana,1\nbo,,", "ana,Ana,1\nana,,\nbo,,", "2 3 0 0 0 1 3"},
		{"nothing to match by", twoNames, ",Ana,1\nbo,,", "ana,Ana,1\nbo,,", "2 2 0 1 0 1 1"},
	} {
		e, _ := newTeams().tables(t, compareTask(c.fields, "", ""))
		if got := numbersOf(t, planOwnTask(t, e, "x", Request{Tables: both2(c.staff, c.users)}), "diff"); got != c.want {
			t.Errorf("%s: %s, not %s", c.name, got, c.want)
		}
	}
}

func TestSameValues(t *testing.T) {
	for _, c := range []struct {
		a, b []any
		want bool
	}{
		{[]any{"x", "y"}, []any{"y", "x"}, true},
		{[]any{"x", "y"}, []any{"x"}, false},
		{[]any{" x"}, []any{"x "}, true},
		{nil, []any{""}, true},
		{[]any{7.0}, []any{"7"}, true},
		{[]any{"07"}, []any{"7"}, false},
		{[]any{true}, []any{"TRUE"}, true},
		{[]any{map[string]any{"a": 1.0, "b": "x"}}, []any{map[string]any{"b": "x", "a": 1.0}}, true},
		{[]any{map[string]any{"a": 1.0}}, []any{map[string]any{"a": 2.0}}, false},
	} {
		if got := sameValues(c.a, c.b); got != c.want {
			t.Errorf("%v and %v: %v", c.a, c.b, got)
		}
	}
}

func TestAComparisonMatchesByAFormula(t *testing.T) {
	doc := strings.Replace(compareTask("", "", ""), `"first":{"table":"staff","by":"login"}`, `"first":{"table":"staff","formula":"'uid=' + item.login + ',ou=people'"}`, 1)
	e, _ := newTeams().tables(t, doc)
	p := planOwnTask(t, e, "x", Request{Tables: both2("ana,,\nbo,,\n,Nobody,1", `"uid=ANA,ou=people",,`+"\n"+`"uid=,ou=people",,`)})
	if got := numbersOf(t, p, "diff"); got != "3 2 1 1 0 1 1" {
		t.Errorf("found %s", got)
	}
}

func TestAComparisonSaysWhatDiffers(t *testing.T) {
	e, _ := newTeams().tables(t, compareTask(twoNames, "", ""))
	p := planOwnTask(t, e, "x", Request{Tables: both2("ana,Ana,1\nbo,Bo,2\nbo,Bo,2", "ana,Anna,1\ncy,Cy,3")})
	it := p.Systems[0].Steps[0].Items[0]
	raw, _ := json.Marshal(fieldOf(it.Out, contract.ListDifferent))
	if want := `[{"fields":[{"field":"name","first":"Ana","second":"Anna"}],"first":{"login":"ana","name":"Ana","seats":1},"second":{"cn":"Anna","seats":"1","uid":"ana"}}]`; string(raw) != want {
		t.Errorf("different: %s", raw)
	}
	var shown []string
	for _, part := range it.Shown.Parts {
		shown = append(shown, fmt.Sprintf("%s %v", part.Label, part.Rows))
	}
	want := []string{"Only in the second [[Cy 3 cy]]", "Different [[Ana Name Ana Anna]]", "Set apart: more than one row with the same value [[Bo Staff] [Bo Staff]]"}
	if fmt.Sprint(it.Shown.Rows) != "[[0 1 1 0 2]]" || len(shown) != 3 || shown[1] != want[1] || shown[2] != want[2] {
		t.Errorf("shown: %v %q", it.Shown.Rows, shown)
	}
}

func TestComparisonAndExamplesNameRowsByTableID(t *testing.T) {
	const staff = `{"key":"staff","label":"Staff","id":"uid","columns":[
	  {"key":"uid","label":"Login","name":"login"},{"key":"dept","label":"Department","name":"home.city"}],
	  "from":{"system":"dir","action":"by_cursor","list":"people"}}`
	accounts := strings.NewReplacer(`"staff"`, `"accounts"`, `"Staff"`, `"Accounts"`, `"name":"login"`, `"name":"name"`).Replace(staff)
	doc := tableTask(staff+","+accounts, `
	  {"key":"sorted","list":{"do":"sort","table":"staff","by":"uid"}},
	  {"key":"diff","list":{"do":"compare","first":{"step":"sorted","list":"items","by":"dept"},
	    "second":{"table":"accounts","by":"dept"},"fields":["uid"]}},
	  {"key":"repeat","each":{"step":"diff","list":"same","steps":[
	    {"key":"inside","list":{"do":"compare","first":{"step":"sorted","list":"items","by":"uid"},
	      "second":{"step":"sorted","list":"items","by":"uid"}}},
	    {"key":"say","system":"dir","action":"say","input":{"text":{"text":"{item.first.uid}"}}}]}}`)
	w := newTeams()
	w.people = []any{
		staffer("ana", "ana2", "Support"),
		staffer("bo", "bo", "Engineering"),
		staffer("cy", "cy2", "Sales"),
		staffer("di", "di2", "Sales"),
	}
	e, _ := w.tables(t, doc)
	p := planOwnTask(t, e, "x", Request{})
	s := p.source("diff")
	if s.Blocked != nil || len(s.Steps[0].Items) == 0 {
		t.Fatalf("comparison: %v", p.Blocked())
	}
	var shown []string
	for _, part := range s.Steps[0].Items[0].Shown.Parts {
		shown = append(shown, fmt.Sprintf("%s %v", part.Label, part.Rows))
	}
	want := []string{
		"Different [[ana Uid ana ana2]]",
		"Set apart: more than one row with the same value [[cy Sort a list] [di Sort a list] [cy2 Accounts] [di2 Accounts]]",
		"The same [[bo]]",
	}
	if !slices.Equal(shown, want) {
		t.Errorf("shown: %q, want %q", shown, want)
	}

	task := unfinished(t, doc)
	side := &contract.OwnSide{Step: "sorted", List: "items"}
	for _, c := range []struct {
		of   ExampleOf
		want []string
	}{
		{ExampleOf{Step: "diff", Side: side, Value: contract.OwnValue{Formula: "upper(item.dept)"}}, []string{"ana", "bo", "cy", "di"}},
		{ExampleOf{Step: "inside", Side: side, Value: contract.OwnValue{Formula: "upper(item.uid)"}}, []string{"ana", "bo", "cy", "di"}},
		{ExampleOf{Step: "say", Value: contract.OwnValue{Formula: "upper(item.first.uid)"}}, []string{"bo"}},
	} {
		x, err := e.Examples(context.Background(), task, c.of)
		var names []string
		for _, row := range x.Rows {
			names = append(names, row.Name)
		}
		if err != nil || x.Note != nil || !slices.Equal(names, c.want) {
			t.Errorf("%s examples: %+v, %v, want names %v", c.of.Step, x, err, c.want)
		}
	}
}

func TestAComparisonIsActedOn(t *testing.T) {
	w := newTeams()
	w.groups["a1"], w.groups["a2"] = &team{name: "bo"}, &team{name: "di"}
	e, dir := w.tables(t, compareTask("", stopRemoved, makeNew+","+dropOld))
	given := both2("ana,,\nbo,,", "bo,,\ndi,,")
	p := planOwnTask(t, e, "x", Request{Tables: given})
	if b := p.Blocked(); len(b) > 0 {
		t.Fatal(b)
	}
	kept := func() int {
		x, _ := os.ReadDir(filepath.Join(dir, Dir, tablesDir))
		return len(x)
	}
	if n := kept(); n != 6 {
		t.Errorf("%d tables are kept", n)
	}
	if r := startPlan(t, e, p); r.State != RunDone || w.names() != "ana=, bo=" {
		t.Errorf("%s: %s", r.State, w.names())
	}
	ids := planOwnTask(t, e, "x", Request{Tables: given}).tableIDs()
	if len(ids) != 6 {
		t.Errorf("the plan has %d tables", len(ids))
	}
}

func TestWhatIsNotSureIsNotTakenAway(t *testing.T) {
	const filtered = `{"key":"named","list":{"table":"staff","do":"filter","where":[{"field":"login","is":"not_empty"}]}},`
	for _, c := range []struct{ name, staff, users, want, left string }{
		{"no value on the other side", ",Ana,\nbo,,", "ana,,\nbo,,", "One of them could be what seems to be missing", "ana=, bo="},
		{"twice on the other side", "ana,,\nana,,\nbo,,", "ana,,\nbo,,", "", "ana=, bo="},
		{"twice on its own side", "bo,,", "ana,,\nana,,\nbo,,", "", "ana=, bo="},
		{"an empty first list", "", "ana,,\nbo,,", "Staff gave nothing to compare with, so everything in Accounts would seem to be too much.", "ana=, bo="},
		{"no value on its own side", "bo,,", ",Ana,\nana,,\nbo,,", "", "bo="},
	} {
		w := newTeams()
		w.groups["a1"], w.groups["a2"] = &team{name: "ana"}, &team{name: "bo"}
		e, _ := w.tables(t, compareTask("", stopRemoved, dropOld))
		p, err := e.Plan(context.Background(), PrefixOwn+"x", Request{Tables: both2(c.staff, c.users)}, nil)
		if err != nil {
			// A table a person gives without any rows is refused before anything is compared.
			if c.staff != "" {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		var why []string
		for _, s := range p.Systems {
			if s.Blocked != nil {
				why = append(why, s.Blocked.English())
			}
		}
		if got := strings.Join(why, " "); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", c.name, got)
		}
		if c.want == "" {
			startPlan(t, e, p)
		}
		if w.names() != c.left {
			t.Errorf("%s leaves %s", c.name, w.names())
		}
	}

	// The rows left out with a filter first are no longer in doubt, and adding never is.
	w := newTeams()
	w.groups["a1"] = &team{name: "ana"}
	doc := compareTask("", stopRemoved, dropOld)
	doc = strings.Replace(doc, `{"key":"diff"`, filtered+`{"key":"diff"`, 1)
	doc = strings.Replace(doc, `"first":{"table":"staff",`, `"first":{"step":"named","list":"items",`, 1)
	e, _ := w.tables(t, doc)
	if startPlan(t, e, planOwnTask(t, e, "x", Request{Tables: both2(",Ana,\nbo,,", "ana,,\nbo,,")})); w.names() != "" {
		t.Errorf("with the filter it leaves %s", w.names())
	}
	e, _ = w.tables(t, compareTask("", "", makeNew))
	p := planOwnTask(t, e, "x", Request{Tables: both2("ana,,\nbo,,", ",Ana,\nbo,,")})
	if startPlan(t, e, p); w.names() != "ana=" || len(p.Systems[0].Steps[0].Items[0].Warnings) != 1 {
		t.Errorf("adding: %s, %v", w.names(), p.Systems[0].Steps[0].Items[0].Warnings)
	}
}

// peopleTask compares the people of the directory with the accounts of a file, and deletes the
// groups of those that are only in the file.
func peopleTask(action string, more string) string {
	return compareSteps(`{"key":"people","system":"dir","action":"`+action+`"},`+more, `{"step":"people","list":"people","by":"login"}`)
}

func compareSteps(before, first string) string {
	doc := withStop(strings.TrimSuffix(tableTask(usersTable, before+`{"key":"diff","list":{"do":"compare","first":`+first+`,"second":{"table":"users","by":"uid"}}},`+dropOld), "}")+"STOP}", stopRemoved)
	return doc
}

func TestAComparisonNeedsBothListsWhole(t *testing.T) {
	filter := `{"key":"some","list":{"step":"people","list":"people","do":"filter","where":[{"field":"login","is":"not_empty"}]}},`
	for _, c := range []struct{ name, doc, want string }{
		{"cut", peopleTask("cut", ""), "gave only the first 2 of a longer list"},
		{"cut before a filter", compareSteps(`{"key":"people","system":"dir","action":"cut"},`+filter, `{"step":"some","list":"items","by":"login"}`), "gave only the first 2 of a longer list"},
		{"in pages", peopleTask("by_cursor", ""), ""},
	} {
		w := newTeams()
		for _, n := range []string{"ana", "bo", "cy", "di", "eve"} {
			w.people = append(w.people, staffer(n, "", ""))
		}
		w.groups["a1"] = &team{name: "eve"}
		e, _ := w.tables(t, c.doc)
		p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"users": {Text: "uid,cn,seats\neve,,\nana,,\n"}}})
		var why string
		for _, s := range p.Systems {
			if s.Blocked != nil {
				why += s.Blocked.English()
			}
		}
		if (c.want == "") != (why == "") || !strings.Contains(why, c.want) {
			t.Errorf("%s: %q", c.name, why)
		}
		if c.want == "" {
			startPlan(t, e, p)
		}
		if w.names() != "eve=" {
			t.Errorf("%s: %q is left", c.name, w.names())
		}
	}

	// Nobody at all in the directory is more often a broken answer.
	w := newTeams()
	w.groups["a1"] = &team{name: "eve"}
	e, _ := w.tables(t, peopleTask("by_cursor", ""))
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"users": {Text: "uid,cn,seats\neve,,\n"}}})
	if b := p.source("diff").Blocked; b == nil || !strings.Contains(b.English(), "would seem to be too much") {
		t.Errorf("an empty first list: %v", b)
	}
}

func TestAnUnreadableRowStopsAComparison(t *testing.T) {
	doc := strings.Replace(compareTask("", stopRemoved, dropOld), `{"key":"login","label":"Login"}`, `{"key":"login","label":"Login","required":true}`, 1)
	e, _ := newTeams().tables(t, doc)
	p := planOwnTask(t, e, "x", Request{Tables: both2("bo,,\n,Ana,2", "ana,,")})
	if b := p.source("diff").Blocked; b == nil || !strings.Contains(b.English(), "Row 3: There is nothing for Login.") {
		t.Errorf("a row nobody can name: %v", b)
	}
	// With a name, only that row and the one it belongs to are left alone.
	e, _ = newTeams().tables(t, compareTask("", stopRemoved, dropOld))
	p = planOwnTask(t, e, "x", Request{Tables: both2("ana,Ana,many\nbo,,", "ana,,\ndi,,")})
	if got := numbersOf(t, p, "diff"); got != "2 2 1 1 0 0 2" {
		t.Errorf("found %s", got)
	}
}

func TestAComparisonNeedsABrake(t *testing.T) {
	change := func(list string) string {
		return `{"key":"fix","each":{"step":"diff","list":"` + list + `","steps":[{"key":"say","system":"dir","action":"change","input":{"id":{"text":"a1"},"about":{"text":"{item}"}}}]}}`
	}
	const need = "the task needs a rule that stops it"
	for _, c := range []struct{ name, stops, steps, want string }{
		{"only told", "", "", ""},
		{"making", "", makeNew, ""},
		{"removing", "", dropOld, `"stop_if": [{"more_than":10,"of":"removed"}]`},
		{"removing with a rule for something else", `{"more_than":3,"of":"made"}`, dropOld, need},
		{"removing with a rule", stopRemoved, dropOld, ""},
		{"removing with a share", `{"more_than_percent":5}`, dropOld, ""},
		{"changing what only one has", "", change("only_second"), `"of":"changed"`},
		{"changing what differs", "", change("different"), ""},
		{"behind a filter", "", `{"key":"some","list":{"step":"diff","list":"only_second","do":"filter","where":[{"field":"uid","is":"not_empty"}]}},` +
			strings.Replace(dropOld, `"step":"diff","list":"only_second"`, `"step":"some","list":"items"`, 1), need},
		{"behind a group", "", `{"key":"some","list":{"step":"diff","list":"only_second","do":"group","by":"seats"}},` +
			strings.Replace(strings.Replace(dropOld, `"step":"diff","list":"only_second"`, `"step":"some","list":"items"`, 1), `{"item":"uid"}`, `{"item":"key"}`, 1), need},
	} {
		t.Run(c.name, func(t *testing.T) { saveFails(t, compareTask("", c.stops, c.steps), c.want) })
	}
	saveFails(t, compareTask("", "", strings.Replace(makeNew, `"list":"only_first"`, `"list":"apart"`, 1)), "gives no list at apart")
}

func TestARowSetApartIsNotMissingFromALookup(t *testing.T) {
	steps := `{"key":"with","list":{"table":"users","do":"lookup","by":"uid","in":{"step":"diff","list":"only_first","by":"login"}}},
	  {"key":"gone","list":{"step":"with","list":"items","do":"filter","where":[{"field":"match","is":"empty"}]}},` +
		strings.Replace(dropOld, `"step":"diff","list":"only_second"`, `"step":"gone","list":"items"`, 1)
	w := newTeams()
	w.groups["a1"] = &team{name: "bo"}
	e, _ := w.tables(t, compareTask("", stopRemoved, steps))
	p := planOwnTask(t, e, "x", Request{Tables: both2("ana,,\nbo,,\nbo,,", "bo,,\ncy,,")})
	if b := p.source("with").Blocked; b == nil || !strings.Contains(b.English(), "a step was not sure of 3 rows") {
		t.Errorf("blocked: %v", b)
	}
}

// The things a run leaves out of a block are not missing for a lookup that looks in what the block gives.
func TestALookupInWhatABlockGives(t *testing.T) {
	const (
		looks = `{"key":"look","system":"dir","action":"search","input":{"name":{"item":"login"}}}`
		gone  = `{"key":"gone","list":{"step":"with","list":"items","do":"filter","where":[{"field":"match","is":"empty"}]}},`
	)
	doc := func(each, steps, more string) string {
		return tableTask(strings.Replace(staffTable, `"label":"Staff",`, `"label":"Staff","id":"login",`, 1)+","+usersTable,
			`{"key":"each","each":{`+each+`"table":"staff","steps":[`+steps+`]}},`+more+
				`{"key":"with","list":{"table":"users","do":"lookup","by":"uid","in":{"step":"each","by":"item.login"}}},`+gone+
				strings.Replace(dropOld, `"step":"diff","list":"only_second"`, `"step":"gone","list":"items"`, 1))
	}
	start := func() *teams {
		w := newTeams()
		w.groups["a1"], w.groups["a2"], w.groups["a3"], w.groups["a4"] = &team{name: "ana"}, &team{name: "bo"}, &team{name: "cy"}, &team{name: "di"}
		return w
	}
	const three, four = "ana,,\nbo,,\ncy,,", "ana,,\nbo,,\ncy,,\ndi,,"
	partly := func(t *testing.T, e *Engine, p *Plan, w *teams, want string) {
		t.Helper()
		if b := p.source("with").Blocked; b == nil || !strings.Contains(b.English(), "has only a part of its things in this run") {
			t.Errorf("a part of a block: %v", b)
		}
		if _, err := e.Start(context.Background(), p.ID, By{}, time.Time{}); err == nil {
			t.Error("it starts")
		}
		if w.names() != want {
			t.Errorf("it leaves %s", w.names())
		}
	}

	for name, c := range map[string]*Choice{"the first": {First: 1}, "one by name": {IDs: []string{"di"}}, "all": nil} {
		t.Run("a block that only reads, "+name, func(t *testing.T) {
			w := start()
			e, _ := w.tables(t, doc("", looks, ""))
			p := planOwnTask(t, e, "x", Request{Tables: both2(three, four), Pick: c})
			if startPlan(t, e, p); w.names() != "ana=, bo=, cy=" {
				t.Errorf("it leaves %s", w.names())
			}
		})
	}
	t.Run("a block chosen by its key", func(t *testing.T) {
		w := start()
		e, _ := w.tables(t, doc("", looks, ""))
		partly(t, e, planOwnTask(t, e, "x", Request{Tables: both2(three, four), Pick: &Choice{Block: "each", First: 1}}), w, w.names())
	})
	t.Run("what changed", func(t *testing.T) {
		w := start()
		e, _ := w.tables(t, doc(`"only":"changed",`, looks, ""))
		if startPlan(t, e, planOwnTask(t, e, "x", Request{Tables: both2(three, four)})); w.names() != "ana=, bo=, cy=" {
			t.Errorf("the first run leaves %s", w.names())
		}
		partly(t, e, planOwnTask(t, e, "x", Request{Tables: both2("ana,,\nbo,Bo,\ncy,,", three)}), w, "ana=, bo=, cy=")
		partly(t, e, planOwnTask(t, e, "x", Request{Tables: both2(three, three)}), w, "ana=, bo=, cy=")
	})
	t.Run("through a list step", func(t *testing.T) {
		w := start()
		more := `{"key":"some","list":{"step":"each","do":"filter","where":[{"field":"item.login","is":"not_empty"}]}},`
		e, _ := w.tables(t, strings.Replace(doc("", looks, more), `"in":{"step":"each"`, `"in":{"step":"some","list":"items"`, 1))
		partly(t, e, planOwnTask(t, e, "x", Request{Tables: both2(three, four), Pick: &Choice{Block: "each", First: 1}}), w, w.names())
	})
}

// A lookup in what a comparison found needs all of it, also when a person chose some by name.
func TestALookupInAComparisonOfThoseChosen(t *testing.T) {
	steps := `{"key":"with","list":{"table":"users","do":"lookup","by":"uid","in":{"step":"diff","list":"same","by":"first.login"}}},
	  {"key":"gone","list":{"step":"with","list":"items","do":"filter","where":[{"field":"match","is":"empty"}]}},` +
		strings.Replace(dropOld, `"step":"diff","list":"only_second"`, `"step":"gone","list":"items"`, 1)
	for _, id := range []string{"ana", "di"} {
		w := newTeams()
		w.groups["a1"], w.groups["a2"], w.groups["a3"] = &team{name: "ana"}, &team{name: "bo"}, &team{name: "di"}
		e, _ := w.tables(t, compareTask("", stopRemoved, steps))
		p := planOwnTask(t, e, "x", Request{Tables: both2("ana,,\nbo,,", "ana,,\nbo,,\ndi,,"), Pick: &Choice{IDs: []string{id}}})
		if got := numbersOf(t, p, "diff"); got != "2 3 0 1 0 2 0" {
			t.Errorf("%s: found %s", id, got)
		}
		want := map[string]string{"ana": "ana=, bo=, di=", "di": "ana=, bo="}[id]
		if len(p.Blocked()) == 0 {
			startPlan(t, e, p)
		}
		if w.names() != want {
			t.Errorf("%s: it leaves %s", id, w.names())
		}
	}
}

func TestTheBrakeStopsAComparison(t *testing.T) {
	w := newTeams()
	users := "x0,,\n"
	for i := range 5 {
		name := fmt.Sprintf("u%d", i)
		w.groups["a"+name] = &team{name: name}
		users += name + ",,\n"
	}
	before := w.names()
	e, _ := w.tables(t, compareTask("", stopRemoved, dropOld))
	p := planOwnTask(t, e, "x", Request{Tables: both2("x0,,", users)})
	if p.Brake == nil {
		t.Fatal("five are removed, and it goes on")
	}
	// Rules given for one run take the place of the task's, but not of those it needs.
	p = planOwnTask(t, e, "x", Request{Tables: both2("x0,,", users), StopIf: []contract.OwnStop{}})
	if p.Brake == nil || w.names() != before {
		t.Error("without a rule in the run, nothing stops it")
	}
	// The share is one of the list the things come from: five of six accounts, and not of one person.
	e, _ = w.tables(t, compareTask("", `{"more_than_percent":84}`, dropOld))
	if p = planOwnTask(t, e, "x", Request{Tables: both2("x0,,", users)}); p.Brake != nil {
		t.Errorf("five of six is more than 84%%: %+v", p.Brake)
	}
	e, _ = w.tables(t, compareTask("", `{"more_than_percent":80}`, dropOld))
	if p = planOwnTask(t, e, "x", Request{Tables: both2("x0,,", users)}); p.Brake == nil {
		t.Error("five of six is not more than 80%")
	}
}

func TestAComparisonForOnlyOne(t *testing.T) {
	w := newTeams()
	w.groups["a1"], w.groups["a2"] = &team{name: "di"}, &team{name: "eve"}
	e, _ := w.tables(t, compareTask("", stopRemoved, makeNew+","+dropOld))
	given := both2("ana,,\nbo,,\ncy,,", "cy,,\ndi,,\neve,,")
	p := planOwnTask(t, e, "x", Request{Tables: given, Pick: &Choice{IDs: []string{" DI"}}})
	if got := numbersOf(t, p, "diff"); got != "0 1 0 1 0 0 0" {
		t.Errorf("found %s", got)
	}
	if startPlan(t, e, p); w.names() != "eve=" {
		t.Errorf("it leaves %s", w.names())
	}
	p = planOwnTask(t, e, "x", Request{Tables: given, Pick: &Choice{IDs: []string{"zoe"}}})
	if b := p.source("diff").Blocked; b == nil || b.English() != "None of those you chose is in Staff or Accounts." {
		t.Errorf("nobody: %v", b)
	}
	// The first of a list are still the first of what each step goes through.
	p = planOwnTask(t, e, "x", Request{Tables: given, Pick: &Choice{First: 1}})
	if got := numbersOf(t, p, "diff"); got != "3 3 2 2 0 1 0" || p.source("add").Things.Of != 1 {
		t.Errorf("the first: %s", got)
	}
}

func TestAComparisonInABlock(t *testing.T) {
	w := newTeams()
	all := func(key, table, by string) string {
		return `{"key":"` + key + `","list":{"table":"` + table + `","do":"unique","by":"` + by + `"}},`
	}
	doc := tableTask(staffTable+","+usersTable, all("a", "staff", "login")+all("b", "users", "uid")+`{"key":"each","each":{"table":"staff","steps":[
	  {"key":"diff","list":{"do":"compare","first":{"step":"a","list":"items","by":"login"},"second":{"step":"b","list":"items","by":"uid"}}},
	  {"key":"make","system":"dir","action":"create","input":{"name":{"text":"{item.login}-{steps.diff.counts.only_first}"}}}]}}`)
	e, dir := w.tables(t, doc)
	p := planOwnTask(t, e, "x", Request{Tables: both2("ana,,\nbo,,", "bo,,")})
	if kept, _ := os.ReadDir(filepath.Join(dir, Dir, tablesDir)); len(kept) != 4 {
		t.Errorf("%d tables are kept", len(kept))
	}
	if startPlan(t, e, p); w.names() != "ana-1=, bo-1=" {
		t.Errorf("made %s", w.names())
	}
}

func TestLongListsAreComparedInLittleMemory(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("it measures memory")
	}
	e, _ := newTeams().tables(t, compareTask(twoNames, "", ""))
	long := func(from int) func() (io.ReadCloser, error) {
		return func() (io.ReadCloser, error) {
			r, out := io.Pipe()
			go func() {
				b := bufio.NewWriter(out)
				_, _ = b.WriteString(map[int]string{0: "login,name,seats\n", 100: "uid,cn,seats\n"}[from])
				for i := from; i < from+50000; i++ {
					_, _ = fmt.Fprintf(b, "person%d,Person with the number %d of Example Org,%d\n", i, i-i%25000/24999, i)
				}
				_ = b.Flush()
				_ = out.Close()
			}()
			return r, nil
		}
	}
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Name: "a.csv", Open: long(0)}, "users": {Name: "b.csv", Open: long(100)}}})
	if got := numbersOf(t, p, "diff"); got != "50000 50000 100 100 0 49900 0" {
		t.Errorf("found %s", got)
	}
	runtime.GC()
	var m runtime.MemStats
	if runtime.ReadMemStats(&m); m.HeapInuse > 150<<20 {
		t.Errorf("the plan keeps %d MB", m.HeapInuse>>20)
	}
	if n := len(p.source("diff").Steps[0].Items[0].Out.(map[string]any)[contract.ListSame].([]any)); n != firstShown {
		t.Errorf("%d rows are in the plan", n)
	}
}

func TestAPlanKeepsTheTablesOfAComparison(t *testing.T) {
	old := `{"stage":"with","title":"Look up","table":"t1"}`
	var s System
	if err := json.Unmarshal([]byte(old), &s); err != nil || s.tableAt(listItems) != "t1" || s.tableAt(contract.ListSame) != "" {
		t.Errorf("a step kept before: %v, %+v", err, s.Table)
	}
	s = System{Tables: map[string]string{contract.ListSame: "t2"}}
	raw, _ := json.Marshal(&s)
	var again System
	if err := json.Unmarshal(raw, &again); err != nil || again.tableAt(contract.ListSame) != "t2" || slices.Contains([]string{again.tableAt(listItems)}, "t2") {
		t.Errorf("a comparison: %v, %s", err, raw)
	}
}

// The things a run leaves out of a block are not missing from what the block gives.
func TestAComparisonOfWhatABlockGives(t *testing.T) {
	block := func(step string) string {
		doc := compareTask("", stopRemoved, dropOld)
		doc = strings.Replace(doc, `{"key":"diff"`, `{"key":"each","each":{"table":"staff","steps":[`+step+`]}},{"key":"diff"`, 1)
		return strings.Replace(doc, `"first":{"table":"staff","by":"login"}`, `"first":{"step":"each","by":"item.login"}`, 1)
	}
	const looks = `{"key":"look","system":"dir","action":"search","input":{"name":{"item":"login"}}}`
	given := both2("ana,,\nbo,,\ncy,,", "ana,,\nbo,,\ncy,,\ndi,,")
	start := func() *teams {
		w := newTeams()
		w.groups["a1"], w.groups["a2"], w.groups["a3"], w.groups["a4"] = &team{name: "ana"}, &team{name: "bo"}, &team{name: "cy"}, &team{name: "di"}
		return w
	}

	// A block that only reads goes through everything, so only what is really too much is removed.
	w := start()
	e, _ := w.tables(t, block(looks))
	p := planOwnTask(t, e, "x", Request{Tables: given, Pick: &Choice{First: 1}})
	if got := numbersOf(t, p, "diff"); got != "3 4 0 1 0 3 0" {
		t.Errorf("found %s", got)
	}
	if startPlan(t, e, p); w.names() != "ana=, bo=, cy=" {
		t.Errorf("it leaves %s", w.names())
	}

	// One that goes through what changed gives only that, and then nothing is removed.
	doc := strings.Replace(block(looks), `"each":{"table":"staff"`, `"each":{"only":"changed","table":"staff"`, 1)
	w = start()
	e, _ = w.tables(t, strings.Replace(doc, `"label":"Staff",`, `"label":"Staff","id":"login",`, 1))
	if startPlan(t, e, planOwnTask(t, e, "x", Request{Tables: given})); w.names() != "ana=, bo=, cy=" {
		t.Errorf("the first run leaves %s", w.names())
	}
	p = planOwnTask(t, e, "x", Request{Tables: both2("ana,,\nbo,Bo,\ncy,,", "ana,,\nbo,,\ncy,,")})
	if b := p.source("diff").Blocked; b == nil || !strings.Contains(b.English(), "has only a part of its things in this run") {
		t.Errorf("a part of a block: %v", b)
	}
}

func TestWhichReasonsQuoteAValue(t *testing.T) {
	label := i18n.V("Login")
	for _, c := range []struct {
		why  i18n.Msg
		want bool
	}{
		{rowMsg(3, i18n.F("There is nothing for %s.", label)), false},
		{rowMsg(3, i18n.F("Several rows have the same %s, so it is not clear which one counts.", label)), false},
		{rowMsg(3, i18n.F(`"%s" is not a number.`, i18n.V("many"))), true},
		{i18n.F("The list"), false},
	} {
		if SaysValue(c.why) != c.want {
			t.Errorf("%s: %v", c.why.English(), !c.want)
		}
	}
}

func TestOnlyOneListGivesTheRowItself(t *testing.T) {
	row := &Shape{Open: true}
	gives := compareShape(contract.OwnList{}, row, row)
	b := &ownBuild{}
	for _, list := range []string{"only_first", "only_second"} {
		st := Stage{sees: sees{item: gives.thing([]string{list})}}
		for _, v := range []contract.OwnValue{{Item: "first.dn"}, {Text: "{item.second.dn}"}, {Formula: "lower(item.second.dn)"}} {
			if m := b.names(st, v); m == nil || !strings.Contains(m.English(), "Use item.dn") {
				t.Errorf("%s: %v gives %v", list, v, m)
			}
		}
		if m := b.names(st, contract.OwnValue{Item: "dn"}); m != nil {
			t.Error(m)
		}
	}
	for _, list := range []string{"different", "same"} {
		st := Stage{sees: sees{item: gives.thing([]string{list})}}
		if m := b.names(st, contract.OwnValue{Item: "second.dn"}); m != nil {
			t.Error(m)
		}
	}
}

// The rows only one list has are still that when another step kept some of them.
func TestASideOfARowOnlyOneListHas(t *testing.T) {
	for steps, want := range map[string]string{
		`{"key":"few","list":{"do":"filter","step":"diff","list":"only_second","where":[{"field":"second.about","is":"not_empty"}]}}`:                                                           "Use about instead of second.about",
		`{"key":"few","each":{"step":"diff","list":"only_second","where":[{"field":"second.about","is":"not_empty"}],"steps":[ADD]}}`:                                                           "Use about instead of second.about",
		`{"key":"few","list":{"do":"filter","step":"diff","list":"only_second","where":[{"field":"about","is":"not_empty"}]}},{"key":"all","each":{"step":"few","list":"items","steps":[ADD]}}`: "Use item.name instead of item.second.name",
	} {
		add := `{"key":"add","system":"dir","action":"create","input":{"name":{"item":"second.name"}}}`
		doc := tableTask(staffTable, `{"key":"groups","system":"dir","action":"rows"},
		{"key":"diff","list":{"do":"compare","first":{"table":"staff","by":"login"},"second":{"step":"groups","list":"rows","by":"name"}}},`+strings.Replace(steps, "ADD", add, 1))
		e, _ := newTeams().tables(t, doc)
		d, err := e.def(context.Background(), PrefixOwn+"x")
		if err != nil || d.Problem == nil || !strings.Contains(d.Problem.English(), want) {
			t.Errorf("%s: %v %v", steps, err, d.Problem)
		}
	}
}

func TestWritingAComparedValueBackToItsSystem(t *testing.T) {
	const (
		diff   = `"second":{"step":"groups","list":"rows","by":"name"},"fields":["name",{"first":"name","second":"about"}]`
		table  = `"first":{"table":"staff","by":"login"},` + diff
		system = `"first":{"step":"groups","list":"rows","by":"about"},` + diff
	)
	change := func(about string) string {
		return `{"key":"update","system":"dir","action":"change","input":{"id":{"item":"second.name"},"about":` + about + `}}`
	}
	call := func(action, who string) string {
		return `{"key":"` + action + `","system":"dir","action":"` + action + `","input":{"id":{"text":"a1"},"who":{"item":"` + who + `"}}}`
	}
	for title, tc := range map[string]struct {
		lists, steps string
		warns        bool
	}{
		"its own value":                {table, change(`{"item":"second.about"}`), true},
		"its own value in a text":      {table, change(`{"text":"{item.second.about}"}`), true},
		"its own value in a formula":   {table, change(`{"formula":"item.second.about"}`), true},
		"made into another value":      {table, change(`{"formula":"lower(item.second.about)"}`), false},
		"a part of a text":             {table, change(`{"text":"was {item.second.about}"}`), false},
		"the other value":              {table, change(`{"item":"first.name"}`), false},
		"the field it is matched by":   {table, change(`{"item":"second.name"}`), false},
		"both lists of one system":     {system, change(`{"item":"second.about"}`), false},
		"only taken away":              {table, `{"key":"out","system":"dir","action":"delete","input":{"id":{"item":"second.about"}}}`, false},
		"used for something new":       {table, `{"key":"make","system":"dir","action":"create","input":{"name":{"item":"second.about"}}}`, false},
		"given again":                  {table, call("join", "second.about"), true},
		"changed from one to the next": {table, call("join", "first.name") + "," + change(`{"item":"second.about"}`), false},
	} {
		t.Run(title, func(t *testing.T) {
			doc := withStop(strings.TrimSuffix(tableTask(staffTable, `{"key":"groups","system":"dir","action":"rows"},
			{"key":"diff","list":{"do":"compare",`+tc.lists+`}},
			{"key":"fix","each":{"step":"diff","list":"different","steps":[`+tc.steps+`]}}`), "}")+"STOP}", `{"more_than":3}`)
			if tc.lists == system {
				doc = strings.Replace(doc, `"tables":[`+staffTable+`],`, "", 1)
			}
			e, _ := newTeams().tables(t, doc)
			d, err := e.def(context.Background(), PrefixOwn+"x")
			if err != nil || d.Problem != nil {
				t.Fatalf("%v %v", err, d.Problem)
			}
			draft, err := e.Draft(context.Background(), *d.Own)
			if err != nil || len(draft.Problems) != 0 {
				t.Fatalf("%v %v", err, draft.Problems)
			}
			for _, def := range []Def{d, draft.Def} {
				ws := def.ComparisonWarnings()
				if !tc.warns && len(ws) == 0 {
					continue
				}
				if !tc.warns || len(ws) != 1 || !strings.HasPrefix(ws[0].Part, "input.") || !strings.HasPrefix(ws[0].Msg.English(), "item.second.about is") || !strings.Contains(ws[0].Msg.English(), "use item.first.name") {
					t.Errorf("warnings: %+v", ws)
				}
			}
		})
	}
}
