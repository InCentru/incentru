// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
)

const stepsModule = `{"contract":1,"key":"desk","name":"Example Desk","kind":"builtin","version":"1","language":9,
"actions":{
  "stale":{"read_only":true,"input_schema":{"type":"object","properties":{"days":{"type":"integer"}}}},
  "close":{"undo":false,"defaults":{"notify":true},"input_schema":{"type":"object","properties":{
    "notify":{"type":"boolean"},"wait":{"type":"integer"},"label":{"type":"string"}}}}
},
"tasks":[{"key":"tidy","title":"Close old tickets","inputs":[
    {"key":"days","label":"Days","type":"number"},{"key":"notify","label":"Tell them","type":"yes_no"},
    {"key":"tag","label":"Tag it","type":"yes_no"}],
  "steps":[
    {"key":"find","title":"Find","action":"stale","input":{"days":"int(input.days)"}},
    {"key":"close","title":"Close","action":"close","input":{"notify":"input.notify","wait":"input.days > 0.0 ? 1 : 2",
      "label":"input.tag ? 'old' : 'none'"}}]}]}`

func TestAStepLeavesOutAnEmptyNumberItOnlyPassesOn(t *testing.T) {
	m, err := contract.Parse([]byte(stepsModule))
	if err != nil {
		t.Fatal(err)
	}
	_, f := newEngine(t, nil)
	e := New(Config{Run: f.run, Conns: func() ([]Conn, error) {
		return []Conn{{Connection: local.Connection{ID: "c1", Name: "desk", Connector: "desk"}, C: fakeConn{m}}}, nil
	}})
	d, err := e.Def(t.Context(), "task:desk:tidy")
	if err != nil {
		t.Fatal(err)
	}
	if d.Inputs[0].Default != nil || d.Inputs[1].Default != true || d.Inputs[2].Default != false {
		t.Fatalf("defaults: %+v", d.Inputs)
	}
	if m.Tasks[0].Inputs[1].Default != nil {
		t.Fatal("the module itself was changed")
	}
	for _, c := range []struct {
		in          map[string]any
		find, close string
	}{
		{nil, `{}`, `{"label":"none","notify":true,"wait":2}`},
		{map[string]any{"days": 0.0, "notify": false, "tag": true}, `{"days":0}`, `{"label":"old","notify":false,"wait":2}`},
	} {
		p, err := e.Plan(t.Context(), "task:desk:tidy", Request{Inputs: c.in}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range []string{c.find, c.close} {
			if got, _ := json.Marshal(p.Systems[0].Steps[i].Items[0].Input); string(got) != want {
				t.Errorf("%v: step %d is sent %s, want %s", c.in, i, got, want)
			}
		}
	}
}

func TestCutList(t *testing.T) {
	list := func(n int, more map[string]any) map[string]any {
		out := map[string]any{"items": make([]any, n)}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	a := &contract.Action{Defaults: map[string]any{"max": 5.0, "page": 1.0}}
	for name, c := range map[string]struct {
		in   map[string]any
		out  map[string]any
		n    int
		want bool
	}{
		"says more":             {nil, list(3, map[string]any{"more": true}), 3, true},
		"says no more":          {nil, list(5, map[string]any{"more": false}), 5, false},
		"next page":             {nil, list(3, map[string]any{"next_page": 2.0}), 3, true},
		"last page":             {nil, list(3, map[string]any{"next_page": nil}), 3, false},
		"larger total":          {nil, list(3, map[string]any{"total": 9.0}), 3, true},
		"total is all":          {nil, list(5, map[string]any{"total": 5.0}), 5, false},
		"as long as its limit":  {nil, list(5, nil), 5, true},
		"shorter than limit":    {nil, list(4, nil), 4, false},
		"limit given":           {map[string]any{"max": 4.0}, list(4, nil), 4, true},
		"a later page":          {map[string]any{"page": 2.0}, list(5, map[string]any{"more": true}), 5, false},
		"rows picked by a step": {nil, list(5, map[string]any{"more": true}), 2, false},
	} {
		if got := cutList(a, c.in, c.out, c.n); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
