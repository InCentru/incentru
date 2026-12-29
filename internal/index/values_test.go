// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func TestFieldValues(t *testing.T) {
	c := newValueCounter()
	for i := range 600 {
		c.record(map[string]any{
			"Stare":    []string{"On hold", "În lucru", "Gata"}[i%3],
			"code":     fmt.Sprintf("X%d", i),
			"one":      "same",
			"level":    float64(i % 3),
			"size":     fmt.Sprintf("%d.5 GB", i%3),
			"day":      "2026-03-0" + fmt.Sprint(i%3+1),
			"owner":    []string{"ada", "Ben", "cora.test"}[i%3],
			"mail":     []string{"ada.example@example.org", "ben@example.org", "cora.test@example.org"}[i%3],
			"closedBy": []string{"x", "y"}[i%2], "agent": map[string]any{"state": []string{"x", "y"}[i%2]}, "assignee": []any{map[string]any{"short": []string{"x", "y"}[i%2]}},
			"tags": []any{"a", map[string]any{"deep": []string{"x", "y"}[i%2]}},
			"none": nil, "yes": true, "empty": " ",
		})
	}
	got := c.done(true)
	for name, want := range map[string]struct{ plain, repeats bool }{
		"stare": {true, true}, "deep": {true, true}, "level": {true, false}, "size": {true, false},
		"code": {}, "one": {}, "day": {}, "owner": {}, "mail": {}, "tags": {},
	} {
		if v := got[name]; v.Read == 0 || v.Plain() != want.plain || v.Repeats() != want.repeats {
			t.Errorf("%s: %+v", name, v)
		}
	}
	for _, name := range []string{"none", "yes", "empty"} {
		if _, ok := got[name]; ok {
			t.Errorf("%s was counted", name)
		}
	}
	if v := got["stare"]; v.Distinct != 3 || len(v.Top) != 3 || v.Top[0].Times != 200 {
		t.Errorf("stare: %+v", v)
	}
	for name, who := range map[string]bool{"closedby": true, "short": true, "state": false, "stare": false} {
		if got[name].Who != who {
			t.Errorf("%s: %+v", name, got[name])
		}
	}
	if v := got["code"]; !v.Many || v.Top != nil {
		t.Errorf("code: %+v", v)
	}
	if v := got["owner"]; !v.People || v.Top != nil {
		t.Errorf("owner: %+v", v)
	}
	for name, v := range c.done(false) {
		if v.Top != nil {
			t.Errorf("%s keeps its values", name)
		}
	}
}

func TestLooksNamed(t *testing.T) {
	values := func(all ...string) FieldValues {
		var v FieldValues
		for _, x := range all {
			v.Top = append(v.Top, ValueCount{x, 1})
		}
		return v
	}
	if !values("Ada Example", "Sample, Ben", "none").LooksNamed() {
		t.Error("names")
	}
	if values("On hold", "Open", "In progress").LooksNamed() || values().LooksNamed() {
		t.Error("states")
	}
	people := PeopleNames([]*Snapshot{{Accounts: []Account{{ID: "1", Name: "Ada Example", Email: "ada@example.org", Login: "aex"}}}})
	for _, x := range []string{"Ada", "Example, Ada", "AEX", "ada@example.org"} {
		if !values(x).NamePeople(people) {
			t.Error(x)
		}
	}
	if values("open", "closed").NamePeople(people) {
		t.Error("states name people")
	}
}

func TestValuesAreSealedAndGoWithTheSnapshot(t *testing.T) {
	s := testStore(t)
	kind := func(label, action string) contract.IndexKind {
		return contract.IndexKind{Kind: "other", Label: label, Action: action, Rows: "out.rows", Fields: map[string]string{"id": "row.id", "title": "row.id"}}
	}
	spec := &contract.Index{Kinds: []contract.IndexKind{kind("Orders", "orders"), kind("Repairs", "repairs")}}
	keep := true
	var broken error
	r := &Refresher{Store: s, Activity: t.TempDir(), KeepValues: func() bool { return keep },
		Conns: func() ([]Conn, error) { return []Conn{{ID: "c1", Name: "Shop", Connector: "shop", Spec: spec}}, nil },
		Read: func(_ context.Context, _ Conn, action string, _ map[string]any) (map[string]any, error) {
			var rows []any
			for i := range 10 {
				rows = append(rows, map[string]any{"id": fmt.Sprint(action, i), "stare": []string{"asteapta piese", "gata"}[i%2]})
			}
			if action == "repairs" {
				if broken != nil {
					return nil, broken
				}
				rows = append(rows, map[string]any{"id": "r", "stare": "predat"})
			}
			return map[string]any{"rows": rows}, nil
		}}
	check := func(when string, distinct, read, top int) {
		t.Helper()
		v, err := s.Values("c1")
		if err != nil || v["stare"].Distinct != distinct || v["stare"].Read != read || len(v["stare"].Top) != top {
			t.Fatalf("%s: %+v %v", when, v["stare"], err)
		}
	}
	if err := r.Refresh(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	check("both lists", 3, 21, 3)
	file := filepath.Join(s.dir(), "c1"+valuesExt)
	b, err := os.ReadFile(file)
	if err != nil || bytes.Contains(b, []byte("gata")) || bytes.Contains(b, []byte("stare")) {
		t.Fatalf("not sealed: %v", err)
	}
	broken = fmt.Errorf("out of order")
	_ = r.Refresh(t.Context(), "")
	check("one list failed", 3, 21, 3)
	broken, keep = nil, false
	if err := r.Refresh(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	check("values not kept", 3, 21, 0)
	if err := s.Remove("c1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("the counts stay")
	}
}
