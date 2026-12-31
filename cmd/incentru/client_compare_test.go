// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

// comparedOps has Felix in two systems, which name his department and his team differently.
func comparedOps(t *testing.T) (map[string]string, *nodeOps, string) {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "state")
	env := map[string]string{"INCENTRU_STATE_DIR": directory}
	o := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog()}
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(local.Data{Connections: []local.Connection{{ID: "c1", Name: "staff", Connector: "scim"}, {ID: "c2", Name: "office", Connector: "scim"}}}); err != nil {
		t.Fatal(err)
	}
	st, err := openIndex(directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ id, name, department, group string }{{"c1", "staff", "Sales", "Sales"}, {"c2", "office", "Selling", "SALES"}} {
		member := map[string][]string{"c1": {"felix.novak@example.org"}}[x.id]
		if err := st.Save(&index.Snapshot{Conn: x.id, ConnName: x.name, Connector: "scim", At: time.Now(), LastFull: time.Now(),
			Labels:  map[string]string{index.KindPerson: "People", index.KindGroup: "Groups"},
			Entries: []index.SnapshotEntry{{Kind: index.KindPerson, Label: "People"}, {Kind: index.KindGroup, Label: "Groups"}},
			Groups:  []index.Group{{ID: "g", Name: x.group, Members: member}},
			Accounts: []index.Account{{ID: "f", Name: "Felix Novak", Email: "felix.novak@example.org", Login: "felix.novak",
				Facts: []index.Fact{{Label: "Department", Value: x.department}}}}}); err != nil {
			t.Fatal(err)
		}
	}
	s, _, err := o.searcher(context.Background())
	if err != nil || s == nil || len(s.People.List) != 1 {
		t.Fatalf("people: %v %v", s, err)
	}
	return env, o, s.People.List[0].ID
}

func lineState(v client.CompareView, label string) string {
	if i := slices.IndexFunc(v.Lines, func(l client.ComparedLine) bool { return l.Label == label }); i >= 0 {
		return v.Lines[i].State
	}
	return ""
}

func TestComparingAPersonTakesAnswersAndGivesThemBack(t *testing.T) {
	_, o, felix := comparedOps(t)
	ctx, about := context.Background(), client.ComparedOf{Person: felix}
	v, err := o.Compare(ctx, about)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Several || lineState(v, "Department") != index.LineDifferent || lineState(v, "Sales") != index.LineOnlyIn || lineState(v, "Email") != index.LineSame {
		t.Fatalf("got %+v", v.Lines)
	}
	at := slices.IndexFunc(v.Lines, func(l client.ComparedLine) bool { return l.Label == "Department" })
	line := v.Lines[at]
	v, err = o.SetPair(ctx, client.PairEdit{ComparedOf: about, What: "value", Line: line.Detail})
	if err != nil || lineState(v, "Department") != index.LineSame || len(v.Said) != 1 {
		t.Fatalf("the same: %v %+v", err, v)
	}
	if want := "“Sales” in staff is the same as “Selling” in office."; v.Said[0].Text != want {
		t.Errorf("said %q, want %q", v.Said[0].Text, want)
	}
	v, err = o.SetPair(ctx, client.PairEdit{ComparedOf: about, What: "forget", ID: v.Said[0].ID})
	if err != nil || lineState(v, "Department") != index.LineDifferent || len(v.Said) != 0 {
		t.Fatalf("taken back: %v %+v", err, v)
	}
	v, err = o.SetPair(ctx, client.PairEdit{ComparedOf: about, What: "apart", Line: line.Detail, Side: line.Values[1].Side})
	if err != nil || lineState(v, "Department") != "" || len(v.Alone) != 2 {
		t.Fatalf("apart: %v %+v", err, v)
	}
	if _, err = o.SetPair(ctx, client.PairEdit{ComparedOf: about, What: "value", Line: line.Detail}); err == nil {
		t.Error("an answer about a line that is gone was kept")
	}
}

func TestIndexCompareHidesValuesAwayFromATerminal(t *testing.T) {
	env, _, _ := comparedOps(t)
	code, out, errOut := invoke(t, env, "index", "compare", "felix.novak@example.org", "--json")
	var v client.CompareView
	if err := json.Unmarshal([]byte(out), &v); code != 0 || err != nil {
		t.Fatalf("%d %v %s%s", code, err, out, errOut)
	}
	for _, hidden := range []string{"Felix", "felix", "Novak"} {
		if strings.Contains(out, hidden) {
			t.Errorf("shows %q: %s", hidden, out)
		}
	}
	if lineState(v, "Department") != index.LineDifferent {
		t.Errorf("got %s", out)
	}
	if code, _, errOut := invoke(t, env, "index", "compare", "nobody.here"); code != 1 || !strings.Contains(errOut, "nobody and nothing") {
		t.Errorf("nobody: %d %s", code, errOut)
	}
}
