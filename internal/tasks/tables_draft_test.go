// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/rules"
)

// filesWith are the files under dir that have the text in them.
func filesWith(t *testing.T, dir, text string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if strings.Contains(string(b), text) {
			out = append(out, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func readTable(t *testing.T, e *Engine, name, text, sheet string) *TableDraft {
	t.Helper()
	dr, err := e.ReadTable(context.Background(), PrefixOwn+"x", "staff", name, []byte(text), sheet)
	if err != nil {
		t.Fatal(err)
	}
	return dr
}

func TestAFileForATableIsMatchedBeforeTheCheck(t *testing.T) {
	ctx := context.Background()
	w := newTeams()
	e, dir := w.tables(t, tableTask(givenTable, eachStaff))
	now := w.clock()
	e.cfg.Now = func() time.Time { return now }

	// Semicolons, Windows-1252, and names of the file's own.
	dr := readTable(t, e, "staff.csv", "LOGIN;Full n\xe2me;Seats\nana;Ana M\xfcller;1,5\nbo;Bo;2\n", "")
	if dr.Count != 2 || dr.Alone != "" || dr.First[0][1] != "Ana Müller" || dr.Match["LOGIN"] != "login" || dr.Match["Full nâme"] != "" || dr.Match["Seats"] != "seats" {
		t.Fatalf("%+v", dr)
	}
	given, err := e.Given(ctx, dr.ID, map[string]string{"LOGIN": "login", "Full nâme": "name"})
	if err != nil {
		t.Fatal(err)
	}
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": given}})
	if got := counts(t, p.Systems[0]); got != "will_make 2" {
		t.Fatal(got)
	}
	startPlan(t, e, p)
	if got := w.names(); !strings.Contains(got, "ana=Ana Müller") {
		t.Errorf("made %s", got)
	}
	// The next file with the same names needs no choice.
	if dr := readTable(t, e, "staff.csv", "LOGIN;Full nâme\ncy;Cy\n", ""); dr.Match["Full nâme"] != "name" {
		t.Errorf("the choice is not remembered: %v", dr.Match)
	}
	if _, err := e.Given(ctx, dr.ID, map[string]string{"LOGIN": "login", "Seats": "login"}); err == nil {
		t.Error("two columns are one")
	}
	// A column a row needs has to be chosen.
	given, err = e.Given(ctx, dr.ID, map[string]string{"LOGIN": ""})
	if err != nil {
		t.Fatal(err)
	}
	planFails(t, e, Request{Tables: map[string]TableGiven{"staff": given}}, "Staff has no column Login")

	// A single column without a name.
	if dr := readTable(t, e, "", "ana\nbo\n\ncy", ""); dr.Alone != "login" || dr.Count != 3 || dr.First[0][0] != "ana" {
		t.Errorf("one column: %+v", dr)
	}
	// Too many rows, and none.
	var many strings.Builder
	many.WriteString("login\n")
	for i := range contract.MaxOwnRows + 1 {
		fmt.Fprintf(&many, "u%d\n", i)
	}
	var bad *ListError
	if _, err := e.ReadTable(ctx, PrefixOwn+"x", "staff", "a.csv", []byte(many.String()), ""); !errors.As(err, &bad) || !strings.Contains(bad.Error(), "50000 rows") {
		t.Errorf("too many: %v", err)
	}
	if _, err := e.ReadTable(ctx, PrefixOwn+"x", "staff", "a.csv", []byte("login\n"), ""); !errors.As(err, &bad) || !strings.Contains(bad.Error(), "no rows") {
		t.Errorf("none: %v", err)
	}

	// Sheets: the first one with rows, or the one that was chosen.
	f := excelize.NewFile()
	_, _ = f.NewSheet("People")
	_, _ = f.NewSheet("Other")
	_ = f.SetSheetRow("People", "A1", &[]any{"Login"})
	_ = f.SetSheetRow("People", "A2", &[]any{"dee"})
	_ = f.SetSheetRow("Other", "A1", &[]any{"Login"})
	_ = f.SetSheetRow("Other", "A2", &[]any{"eve"})
	var book bytes.Buffer
	if err := f.Write(&book); err != nil {
		t.Fatal(err)
	}
	if dr := readTable(t, e, "b.xlsx", book.String(), ""); dr.Sheet != "People" || len(dr.Sheets) != 3 || dr.First[0][0] != "dee" {
		t.Errorf("sheets: %+v", dr)
	}
	if dr := readTable(t, e, "b.xlsx", book.String(), "Other"); dr.First[0][0] != "eve" {
		t.Errorf("the other sheet: %+v", dr)
	}

	// Drafts end, and only the last ones stay.
	dr = readTable(t, e, "", "ana", "")
	for range maxTableDrafts {
		readTable(t, e, "", "bo", "")
	}
	if _, err := e.Given(ctx, dr.ID, nil); err == nil || !strings.Contains(err.Error(), "Choose it again") {
		t.Errorf("the oldest is still there: %v", err)
	}
	dr = readTable(t, e, "", "ana", "")
	now = now.Add(tableDraftFor + time.Second)
	if _, err := e.Given(ctx, dr.ID, nil); err == nil {
		t.Error("an old one is still there")
	}
	if found := filesWith(t, dir, "Müller"); len(found) > 0 {
		t.Errorf("a value is on the disk: %v", found)
	}
}

func TestReadSourceOnlyReads(t *testing.T) {
	w := newTeams()
	w.people = []any{staffer("ana", "Ana A", "Oslo"), staffer("bo", "Bo B", "")}
	e, _ := w.tables(t, tableTask(fromPeople("by_cursor", ""), eachLogin))
	conns, err := e.Conns(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, conn := context.Background(), conns[0].Name
	d, err := e.ReadSource(ctx, conn, "by_cursor", nil, By{})
	if err != nil || len(d.Lists) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	if l := d.Lists[0]; l.Path != "people" || l.Count != 2 || strings.Join(l.Columns, " ") != "home.city login name" || strings.Join(l.First[0], "|") != "Oslo|ana|Ana A" {
		t.Errorf("%+v", l)
	}
	before := len(w.groups)
	if _, err := e.ReadSource(ctx, conn, "create", map[string]any{"name": "x"}, By{}); err == nil || !strings.Contains(err.Error(), "a table only reads") {
		t.Errorf("a change is no source: %v", err)
	}
	if len(w.groups) != before || w.calls["create"] != 0 {
		t.Error("it made something")
	}
}

func TestSpreadsheetRowsAreTheirCells(t *testing.T) {
	var out any
	if err := json.Unmarshal([]byte(`{"sheet":"A","columns":["b","a"],"rows":[{"row":2,"values":{"a":"1","b":"2"}}],"more":true}`), &out); err != nil {
		t.Fatal(err)
	}
	d := &SourceDraft{}
	d.find(out, nil, true)
	want := []SourceList{{Path: "rows.values", Columns: []string{"b", "a"}, First: [][]string{{"2", "1"}}, Count: 1, More: true}}
	if !reflect.DeepEqual(d.Lists, want) {
		t.Errorf("%+v", d.Lists)
	}
}

func TestLeavingOutCanBeTakenBack(t *testing.T) {
	ctx := context.Background()
	w := newTeams()
	second := strings.NewReplacer(`"key":"groups"`, `"key":"more"`, `"key":"find"`, `"key":"find2"`, `"step":"find"`, `"step":"find2"`, `"key":"make"`, `"key":"make2"`,
		`{item.login}`, `{item.login}-2`).Replace(eachLogin)
	e, _ := w.tables(t, `{"version":2,"name":"Two lists","systems":{"dir":{"integration":"teams"}},"stop_if":[{"more_than":4,"of":"made"}],"tables":[`+logins+`],"steps":[`+eachLogin+`,`+second+`]}`)
	p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "ana\nbo\ncy"}}})
	if p.Brake == nil || p.Brake.N != 6 {
		t.Fatalf("the brake: %+v", p.Brake)
	}
	look := func(p *Plan) string {
		var b strings.Builder
		for _, s := range p.Blocks() {
			raw, _ := json.Marshal([]any{s.Things.Digest, s.Things.Counts, s.Things.Changes, s.Things.Kinds, s.Things.Touched, lines(t, e, s, "")})
			b.Write(raw)
		}
		raw, _ := json.Marshal(p.Brake)
		return b.String() + string(raw) + p.Bound()
	}
	first := look(p)
	leave := func(block string, out bool, numbers ...int) *Plan {
		t.Helper()
		p, err := e.LeaveOut(ctx, p.ID, block, numbers, out)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	one := leave("groups", true, 2)
	if one.Brake == nil || one.Brake.N != 5 || !one.kept || one.Systems[0].Things.LeftOut != 1 || p.Systems[0].Things.LeftOut != 0 {
		t.Fatalf("one out: %+v", one.Brake)
	}
	two := look(leave("groups", true, 3))
	leave("groups", false, 2)
	leave("groups", false, 3)
	if back := look(leave("groups", true, 3, 2)); back != two || two == first {
		t.Error("the same ticks in another order are another plan")
	}
	none := leave("groups", true)
	if none.Brake != nil || none.Systems[0].Things.Changes != 0 || none.Systems[1].Things.Changes != 3 {
		t.Errorf("none of the first list: %+v", none.Brake)
	}
	leave("more", true, 1)
	leave("groups", false)
	if back := leave("more", false); look(back) != first || back.kept {
		t.Error("all taken back is not as it was checked")
	}
	last := leave("groups", true, 1, 3)
	leave("more", true)
	if last, _ = e.LeaveOut(ctx, p.ID, "more", []int{2}, false); last.Brake != nil {
		t.Fatalf("two are too many: %+v", last.Brake)
	}
	startPlan(t, e, last)
	if got := w.names(); got != "bo-2=, bo=" {
		t.Errorf("made %q", got)
	}
	if _, err := e.LeaveOut(ctx, p.ID, "groups", nil, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("a plan that runs can still be changed: %v", err)
	}
	if h := e.History(PrefixOwn + "x"); len(h) != 1 || !h[0].Picked || h[0].Kinds.Made != 2 {
		t.Errorf("history: %+v", h)
	}
}

// A start holds the plan it looked at: what is taken back at the same moment never runs with it.
func TestLeavingOutWhileItStarts(t *testing.T) {
	ctx := context.Background()
	for range 20 {
		w := newTeams()
		e, _ := w.tables(t, tableTask(logins, eachLogin))
		p := planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "ana\nbo"}}, StopIf: []contract.OwnStop{{MoreThan: new(int)}}})
		if _, err := e.LeaveOut(ctx, p.ID, "groups", nil, true); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { defer close(done); _, _ = e.LeaveOut(ctx, p.ID, "groups", nil, false) }()
		r, err := e.Start(ctx, p.ID, By{}, time.Time{})
		<-done
		if err == nil {
			waitDone(t, e, r.ID)
		}
		if len(w.groups) != 0 {
			t.Fatalf("%d were made over the brake", len(w.groups))
		}
	}
}

func TestOnlyWhoMadeAPlanLeavesThingsOut(t *testing.T) {
	w := newTeams()
	e, _ := w.tables(t, tableTask(logins, eachLogin))
	rulesOn(e)(rule(contract.LevelChange), contract.Rule{Who: contract.RuleWho{Person: "tomas"}, System: "c1", Level: contract.LevelChange})
	priya, tomas := rules.For(context.Background(), rules.Caller{Person: "priya"}), rules.For(context.Background(), rules.Caller{Person: "tomas"})
	dr, err := e.ReadTable(priya, PrefixOwn+"x", "staff", "", []byte("ana\nbo"), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Given(tomas, dr.ID, nil); err == nil {
		t.Error("somebody else uses the file")
	}
	given, err := e.Given(priya, dr.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.Plan(priya, PrefixOwn+"x", Request{Tables: map[string]TableGiven{"staff": given}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.LeaveOut(tomas, p.ID, "groups", []int{1}, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("somebody else changes the plan: %v", err)
	}
	if _, err := e.LeaveOut(priya, p.ID, "groups", []int{1}, true); err != nil {
		t.Error(err)
	}
}

func TestFailedLastCounts(t *testing.T) {
	w := newTeams()
	e, _ := w.tables(t, tableTask(logins, eachLogin))
	if n := e.FailedLast(PrefixOwn + "x"); n != 0 {
		t.Errorf("%d before any run", n)
	}
	w.stop = func(_ string, in map[string]any) string {
		if in["name"] == "bo" {
			return "no"
		}
		return ""
	}
	startPlan(t, e, planOwnTask(t, e, "x", Request{Tables: map[string]TableGiven{"staff": {Text: "ana\nbo\ncy"}}}))
	if n := e.FailedLast(PrefixOwn + "x"); n != 1 {
		t.Errorf("%d did not work", n)
	}
}
