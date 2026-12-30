// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"fmt"
	"strings"
	"testing"
)

func value(s string) besideValue { return besideValue{Text: s} }

// fileThing is a thing as a comparison with a file makes it: the script's and the task's value of
// one field, or only one side's row.
func fileThing(n int, script, task string) besideThing {
	c := besideCell{Field: "Name", Script: value(script), Task: value(task), State: BesideSame}
	if !c.Script.sameAs(c.Task) {
		c.State = BesideDifferent
	}
	return besideThing{N: n, Key: fmt.Sprint("k", n), Cells: []besideCell{c}}
}

func tallied(t *testing.T, things ...besideThing) (*besideTally, []BesideGroup, []BesideRow) {
	t.Helper()
	var rows []BesideRow
	tally := newBesideTally(func(r BesideRow) error { rows = append(rows, r); return nil })
	for _, x := range things {
		if err := tally.add(x); err != nil {
			t.Fatal(err)
		}
	}
	groups, now := tally.done()
	for i := range rows {
		rows[i].Group = now[rows[i].Group]
	}
	n := 0
	for _, g := range groups {
		n += g.Count
	}
	if n != len(rows) {
		t.Fatalf("the groups hold %d of %d differences", n, len(rows))
	}
	return tally, groups, rows
}

func TestBesideGuesses(t *testing.T) {
	for name, c := range map[string]struct {
		pairs [][2]string
		want  string
	}{
		"cut":                         {[][2]string{{"Alexandra Montgo", "Alexandra Montgomery"}, {"Christopher Bart", "Christopher Bartholomew"}, {"Mei Chen", "Mei Chen"}}, "The script cuts at 16 letters."},
		"cut after a space":           {[][2]string{{"Alexandra", "Alexandra Montgomery"}, {"Christophe", "Christopher Bartholomew"}}, "The script cuts at 10 letters."},
		"cut by the task":             {[][2]string{{"Alexandra", "Alexandr"}, {"Bartholomew", "Bartholo"}}, "The task cuts at 8 letters."},
		"one short cut is no guess":   {[][2]string{{"Ana", "Anamaria"}}, ""},
		"one long cut":                {[][2]string{{"Alexandra Montgo", "Alexandra Montgomery"}}, "The script cuts at 16 letters."},
		"longer values stay uncut":    {[][2]string{{"Alexandra", "Alexandra M"}, {"Christoph", "Christoph B"}, {"Bartholomew Jones", "Bartholomew Jones"}}, ""},
		"always the same end":         {[][2]string{{"North", "North SRL"}, {"Southern", "Southern SRL"}, {"Eastland", "Eastland SRL"}}, "The task always puts the same text after it."},
		"always the same start":       {[][2]string{{"RO123", "123"}, {"RO4567", "4567"}}, "The script always puts the same text before it."},
		"capitals":                    {[][2]string{{"MEI", "Mei"}, {"Ines", "ines"}}, "Only capital letters differ."},
		"spaces":                      {[][2]string{{"Mei  Chen", "Mei Chen"}, {"InesDuarte", "Ines Duarte"}}, "Only spaces differ."},
		"accents":                     {[][2]string{{"Stefan", "Ștefan"}, {"Inês", "Ines"}}, "Only accents differ, such as ș and s."},
		"numbers":                     {[][2]string{{"1,234.50", "1234.5"}, {"007", "7"}}, "The same number, written another way."},
		"dates":                       {[][2]string{{"2026-04-03", "3.4.2026"}, {"2026-04-03T00:00:00Z", "2026-04-03"}}, "The same date, written another way."},
		"days first":                  {[][2]string{{"2026-04-03", "03/04/2026"}, {"2026-05-06", "06/05/2026"}}, "The same date, written another way."},
		"days first and months first": {[][2]string{{"2026-04-03", "03/04/2026"}, {"2026-05-06", "05/06/2026"}}, ""},
		"empty in the script":         {[][2]string{{"", "Sales"}, {" ", "IT"}}, "The script leaves it empty."},
		"empty in the task":           {[][2]string{{"Sales", ""}}, "The task leaves it empty."},
		"nothing in common":           {[][2]string{{"Sales", "IT"}, {"HR", "Finance"}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var things []besideThing
			for i, p := range c.pairs {
				things = append(things, fileThing(i+1, p[0], p[1]))
			}
			_, groups, _ := tallied(t, things...)
			if len(groups) != 1 {
				t.Fatalf("%d groups: %+v", len(groups), groups)
			}
			got := ""
			if groups[0].Say != nil {
				got = groups[0].Say.English()
			}
			if got != c.want {
				t.Errorf("guess %q, want %q", got, c.want)
			}
		})
	}
}

func TestBesideGroupsApart(t *testing.T) {
	tally, groups, rows := tallied(t,
		fileThing(1, "Alexandra Montgo", "Alexandra Montgomery"),
		fileThing(2, "Christopher Bart", "Christopher Bartholomew"),
		fileThing(3, "MEI", "Mei"),
		fileThing(4, "Ana", "Anamaria"),
		fileThing(5, "Sales", "IT"),
		fileThing(6, "Ines", "Ines"),
		fileThing(7, "Ines", "Ines "),
	)
	if len(groups) != 3 {
		t.Fatalf("groups %+v", groups)
	}
	// The value that only looked cut is among those nothing is known of.
	if rows[3].Group != rows[4].Group || groups[rows[3].Group].Guess != "" {
		t.Errorf("rows %+v", rows)
	}
	if groups[0].Guess != "cut_script_16" && groups[0].Guess != "" {
		t.Errorf("the largest groups come first: %+v", groups)
	}
	if got := tally.marks.String(); got != "d5s2" {
		t.Errorf("marks %q", got)
	}
	if c := tally.counts; c.Same != 2 || c.Different != 5 || c.verdict() != BesideDifferent {
		t.Errorf("counts %+v", c)
	}
}

func TestBesideSkippedRows(t *testing.T) {
	only := func(n int, state, dept string) besideThing {
		return besideThing{N: n, Look: []besideLook{{"Mail", "x"}, {"Department", dept}}, Cells: []besideCell{{Field: "Row", State: state, Task: value("x")}}}
	}
	_, groups, _ := tallied(t, only(1, BesideSame, "IT"), only(2, BesideOnlyTask, ""), only(3, BesideOnlyTask, " "))
	if len(groups) != 1 || groups[0].Say.English() != "The script skips every row without Department." {
		t.Errorf("groups %+v", groups)
	}
	_, groups, _ = tallied(t, only(1, BesideSame, "IT"), only(2, BesideOnlyScript, ""))
	if len(groups) != 1 || groups[0].Say.English() != "The task skips every row without Department." {
		t.Errorf("groups %+v", groups)
	}
	for name, things := range map[string][]besideThing{
		"one of them has a department":     {only(1, BesideSame, "IT"), only(2, BesideOnlyTask, ""), only(3, BesideOnlyTask, "HR")},
		"one both did has none":            {only(1, BesideSame, "IT"), only(2, BesideSame, ""), only(3, BesideOnlyTask, "")},
		"nothing that both did to go by":   {only(2, BesideOnlyTask, "")},
		"a thing both did, in part unlike": {only(1, BesideSame, "IT"), {N: 2, Look: []besideLook{{"Department", ""}}, Cells: []besideCell{{State: BesideSame}, {State: BesideOnlyTask}}}},
	} {
		if _, groups, _ := tallied(t, things...); groups[0].Guess != "" {
			t.Errorf("%s: %+v", name, groups[0].Say)
		}
	}
}

func TestBesideJudge(t *testing.T) {
	for _, c := range []struct {
		start, script, task string
		planned             bool
		want                string
		idle                bool
	}{
		{"a", "b", "b", true, BesideSame, false},
		{"a", "b ", "b", true, BesideSame, false},
		{"a", "B", "b", true, BesideDifferent, false},
		{"a", "a", "b", true, BesideOnlyTask, false},
		{"a", "c", "b", true, BesideDifferent, false},
		{"b", "b", "b", true, BesideSame, true},
		{"b", "a", "b", true, BesideDifferent, false},
		{"a", "b", "", false, BesideOnlyScript, false},
		{"a", "a", "", false, "", true},
		{"", " ", "", false, "", true},
	} {
		x := besideCell{Start: value(c.start), Script: value(c.script), Task: value(c.task)}
		if idle := x.judge(c.planned); idle != c.idle || x.State != c.want {
			t.Errorf("%+v: %q, idle %v", c, x.State, idle)
		}
	}
}

func TestBesideSameValue(t *testing.T) {
	long := strings.Repeat("x", 200)
	list := func(s string) besideValue { return besideValue{Text: s, List: true} }
	for _, c := range []struct {
		a, b besideValue
		want bool
	}{
		{value(" 5 "), value("5"), true},
		{value("a"), value("A"), false},
		{value(long + "a"), value(long + "b"), false},
		{list("a, b"), value("b, a"), true},
		{list("a, b"), value("a, b, b"), false},
		{value("a, b"), value("b, a"), false},
	} {
		if c.a.sameAs(c.b) != c.want || c.b.sameAs(c.a) != c.want {
			t.Errorf("%+v and %+v: want %v", c.a, c.b, c.want)
		}
	}
}

func TestBesideMarks(t *testing.T) {
	in := "ssssddTSuuuuuuuuuuuuan"
	short := runMarks([]byte(in))
	if short != "s4d2TSu12an" {
		t.Errorf("short %q", short)
	}
	out := ""
	eachMark(short, func(m byte, n int) { out += strings.Repeat(string(m), n) })
	if out != in {
		t.Errorf("back %q", out)
	}
}

// A value read besides those the task changes is passed over only when it is the same one.
func TestBesideCoveredValues(t *testing.T) {
	val := func(s string) besideValue { return besideValue{Text: s} }
	changed := besideCell{Field: "Name", Start: val("Mei Chen"), Script: val("Mei Chen-Berg")}
	still := besideCell{Field: "Name", Start: val("Mei Chen"), Script: val("Mei Chen")}
	for name, c := range map[string]struct {
		cell  besideCell
		extra besideExtra
		want  bool
	}{
		"the same value":              {changed, besideExtra{Name: "profile name", Start: val("Mei Chen"), Now: val("Mei Chen-Berg")}, true},
		"another name for it":         {changed, besideExtra{Name: "title", Start: val("M."), Now: val("Mei Chen-Berg")}, true},
		"another field":               {changed, besideExtra{Name: "manager name", Start: val("Ines Duarte"), Now: val("Hana Sato")}, false},
		"another field, none changed": {still, besideExtra{Name: "manager name", Start: val("Ines Duarte"), Now: val("Hana Sato")}, false},
		"in other words":              {besideCell{Field: "Active", Start: val("yes"), Script: val("no")}, besideExtra{Name: "user active", Start: val("true"), Now: val("false")}, true},
	} {
		s := &besideSeen{covered: map[string][]besideCell{"c1": {c.cell}}}
		if got := s.covers(besideEntry{}, "c1", c.extra); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestBesideWhatSystemsCount(t *testing.T) {
	for _, c := range []struct {
		name, start, now string
		want             bool
	}{
		{"comment_count", "4", "5", true},
		{"version", "11", "12", true},
		{"quota", "10", "20", false},
		{"account", "10", "20", false},
		{"enabled", "true", "false", false},
		{"expires", "2026-01-01", "2027-01-01", false},
		{"version", "11", "beta", false},
		{"department", "", "12", false},
	} {
		if got := besideAlong(besideExtra{Name: c.name, Start: besideValue{Text: c.start}, Now: besideValue{Text: c.now}}); got != c.want {
			t.Errorf("%s %s to %s: %v", c.name, c.start, c.now, got)
		}
	}
}
