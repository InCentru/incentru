// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/i18n"
)

// besideTwoLists compares the rows a person gives with the people of the directory: it makes a group
// for everyone who is new, removes those of the others, and corrects those whose name differs.
func besideTwoLists(t *testing.T) (*teams, *Engine, BesideGiven) {
	t.Helper()
	w := newTeams()
	w.groups["b"], w.groups["c"], w.groups["d"] = &team{name: "bo", about: "Bo"}, &team{name: "cy", about: "Old"}, &team{name: "di", about: "Di"}
	w.people = []any{map[string]any{"login": "bo", "name": "Bo"}, map[string]any{"login": "cy", "name": "Old"}, map[string]any{"login": "di", "name": "Di"}}
	doc := tableTask(strings.Replace(staffTable, `"key":"staff",`, `"key":"staff","id":"login",`, 1), `{"key":"people","system":"dir","action":"by_cursor"},
	  {"key":"diff","list":{"do":"compare","by":"login","first":{"table":"staff"},"second":{"step":"people","list":"people"},"fields":["name"]}},
	  {"key":"add","each":{"step":"diff","list":"only_first","steps":[{"key":"make","system":"dir","action":"create","input":{"name":{"item":"login"},"about":{"item":"name"}}}]}},
	  {"key":"fix","each":{"step":"diff","list":"different","steps":[{"key":"find","system":"dir","action":"search","input":{"name":{"item":"first.login"}}},
	    {"key":"change","system":"dir","action":"change","input":{"id":{"from":{"step":"find","value":"found.id"}},"about":{"item":"first.name"}}}]}},
	  {"key":"drop","each":{"step":"diff","list":"only_second","steps":[{"key":"left","system":"dir","action":"search","input":{"name":{"item":"login"}}},
	    {"key":"out","system":"dir","action":"delete","input":{"id":{"from":{"step":"left","value":"found.id"}}}}]}}`)
	e, _ := w.tables(t, withStop(strings.TrimSuffix(doc, "}")+"STOP}", `{"more_than":3,"of":"removed"},{"more_than":3,"of":"changed"}`))
	return w, e, BesideGiven{Tables: map[string]TableGiven{"staff": {Text: "login,name,seats\nana,Ana,\nbo,Bo,\ncy,Cyrus,\n"}}}
}

func TestBesideATaskThatComparesTwoLists(t *testing.T) {
	for _, c := range []struct {
		name    string
		script  func(w *teams)
		verdict string
	}{
		{"the same", func(w *teams) {
			w.groups["a"] = &team{name: "ana", about: "Ana"}
			w.groups["c"].about = "Cyrus"
			delete(w.groups, "d")
			w.people = []any{map[string]any{"login": "ana", "name": "Ana"}, map[string]any{"login": "bo", "name": "Bo"}, map[string]any{"login": "cy", "name": "Cyrus"}}
		}, BesideSame},
		{"new in another list", func(w *teams) {
			w.groups["a"] = &team{name: "ana", about: "Ana"}
			w.groups["c"].about = "Cyrus"
			delete(w.groups, "d")
			w.people = []any{map[string]any{"login": "ana", "name": "A."}, map[string]any{"login": "bo", "name": "Bo"}, map[string]any{"login": "cy", "name": "Cyrus"}}
		}, BesideSame},
		{"one that can't be read back", func(w *teams) {
			w.groups["a"] = &team{name: "ana", about: "Ana"}
			w.groups["c"].about = "Cyrus"
			w.people = []any{map[string]any{"login": "ana", "name": "Ana"}, map[string]any{"login": "bo", "name": "Bo"}, map[string]any{"login": "cy", "name": "Cyrus"}, map[string]any{"login": "di", "name": "Di"}}
		}, BesideSame},
		{"one more", func(w *teams) {
			w.groups["a"] = &team{name: "ana", about: "Ana"}
			w.groups["c"].about = "Cyrus"
			delete(w.groups, "d")
			w.people = []any{map[string]any{"login": "ana", "name": "Ana"}, map[string]any{"login": "bo", "name": "Bo"}, map[string]any{"login": "cy", "name": "Cyrus"}, map[string]any{"login": "eve", "name": "Eve"}}
		}, BesideDifferent},
	} {
		w, e, given := besideTwoLists(t)
		id, err := e.StartBefore(t.Context(), PrefixOwn+"x", given)
		if err != nil {
			t.Fatal(err)
		}
		if b := waitBeside(t, e, id); b.State != BesideWaiting {
			t.Fatalf("%s: %s: %v", c.name, b.State, b.Error)
		}
		w.mu.Lock()
		c.script(w)
		w.mu.Unlock()
		b := startAfter(t, e, id)
		if b.Verdict != c.verdict || b.Unseen != 2 {
			t.Errorf("%s: %s %+v, why %v, notes %v", c.name, b.Verdict, b.BesideCounts, texts(b.Why), texts(b.Notes))
			_ = e.VisitBeside(t.Context(), id, func(r BesideRow) bool { t.Logf("%+v", r); return true })
		}
	}
}

func texts(all []i18n.Msg) (out []string) {
	for _, m := range all {
		out = append(out, m.English())
	}
	return out
}

func TestBesideAFileAndTwoLists(t *testing.T) {
	try := func(steps string) (*Beside, error) {
		w := newTeams()
		w.people = []any{map[string]any{"login": "bo"}, map[string]any{"login": "di"}}
		e, _ := w.tables(t, tableTask(staffTable, `{"key":"people","system":"dir","action":"by_cursor"},
		  {"key":"diff","list":{"do":"compare","by":"login","first":{"table":"staff"},"second":{"step":"people","list":"people"}}}`+steps))
		b, err := e.ReadScriptFile(t.Context(), PrefixOwn+"x", "new.csv", []byte("login,name\nana,Ana\n"), "")
		if err != nil {
			t.Fatal(err)
		}
		if err := e.CompareFile(t.Context(), b.ID, "login", nil, BesideGiven{Tables: map[string]TableGiven{"staff": {Text: "login,name,seats\nana,Ana,\nbo,Bo,\n"}}}); err != nil {
			return nil, err
		}
		return waitBeside(t, e, b.ID), nil
	}
	if b, err := try(""); err != nil || b.Error == nil || !strings.Contains(b.Error.English(), "several tables") {
		t.Errorf("a comparison gives no one table: %v %+v", err, b)
	}
	b, err := try(`,{"key":"new","list":{"do":"filter","step":"diff","list":"only_first","where":[{"field":"login","is":"not_empty"}]}}`)
	if err != nil || b.Verdict != BesideSame {
		t.Errorf("%v %+v", err, b)
	}
}
