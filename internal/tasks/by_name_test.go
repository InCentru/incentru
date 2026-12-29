// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"fmt"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

const trackerModule = `{"contract":1,"key":"tracker","name":"Example Tracker","kind":"builtin","version":"1","language":18,
"index":{"kinds":[
  {"kind":"group","label":"Teams","action":"list","rows":"out.teams","fields":{"id":"row.id","title":"row.name"}},
  {"kind":"issue","label":"Issues","action":"list","rows":"out.issues","fields":{"id":"row.id","title":"row.title","ref":"row.number"}},
  {"kind":"issue","label":"Merge requests","action":"list","rows":"out.merges","fields":{"id":"row.id","title":"row.title","ref":"row.number"}},
  {"kind":"other","label":"Repositories","action":"list","rows":"out.repositories","fields":{"id":"row.id","title":"row.name"}}]},
"actions":{
  "list":{"read_only":true},
  "change":{"input_schema":{"type":"object","properties":{
    "team":{"type":"string","x-kind":"group","x-field":"title"},
    "repository":{"type":"string","x-kind":"other","x-list":"Repositories","x-field":"title"},
    "issue":{"type":"integer","x-kind":"issue","x-list":"Issues","x-field":"ref"},
    "merge":{"type":"integer","x-kind":"issue","x-list":"Merge requests","x-field":"ref"},
    "any":{"type":"string","x-kind":"issue","x-field":"ref"},
    "several":{"type":"array","items":{"type":"integer"},"x-kind":"issue","x-list":"Issues","x-field":"ref"}}}}
}}`

func tracker(t *testing.T) *Engine {
	t.Helper()
	m, err := contract.Parse([]byte(trackerModule))
	if err != nil {
		t.Fatal(err)
	}
	snap := &index.Snapshot{Conn: "c1", ConnName: "tracker", Connector: "tracker",
		Groups: []index.Group{{ID: "12", Name: "maintainers"}},
		Records: []index.Record{
			{Kind: "other", ID: "12", Title: "example/website"},
			{Kind: "issue", ID: "12", Title: "Broken link", Ref: "7"},
			{Kind: "issue", ID: "7", Title: "Slow page", Ref: "3"},
			{Kind: "issue", ID: "20", Title: "No number"},
			{Kind: "issue", Entry: "Merge requests", ID: "12", Title: "Fix the link", Ref: "40"}},
		Labels: map[string]string{"group": "Teams", "issue": "Issues", "other": "Repositories"}}
	s := index.NewSearcher([]*index.Snapshot{snap}, nil)
	conn := Conn{Connection: local.Connection{ID: "c1", Name: "tracker", Connector: "tracker"}, C: fakeConn{m}}
	return New(Config{Conns: func() ([]Conn, error) { return []Conn{conn}, nil }, Run: (&fake{}).run,
		Index: func(context.Context) (*index.Searcher, error) { return s, nil }})
}

func TestAPickedThingIsSentByItsNameOrNumber(t *testing.T) {
	e := tracker(t)
	pick := func(id, kind, title string) map[string]any {
		return map[string]any{"id": id, "system": "tracker", "kind": kind, "title": title}
	}
	for name, c := range map[string]struct {
		input string
		given any
		want  string
	}{
		"a group's name":                     {"team", pick("12", "group", "maintainers"), "maintainers"},
		"a thing's title":                    {"repository", pick("12", "other", "example/website"), "example/website"},
		"a title someone typed":              {"repository", "example/new", "example/new"},
		"an issue's number":                  {"issue", pick("12", "issue", "Broken link"), "7"},
		"a typed number is not an id":        {"issue", "7", "7"},
		"the same id in the other list":      {"merge", pick("12", "issue", "Fix the link"), "40"},
		"the same id in two lists, by title": {"any", pick("12", "issue", "Fix the link"), "40"},
		"the same id in two lists, renamed":  {"any", pick("12", "issue", "Old title"), "left out: 12 is not in tracker."},
		"several":                            {"several", []any{pick("12", "issue", "Broken link"), "9"}, "[7 9]"},
		"without a number":                   {"issue", pick("20", "issue", "No number"), "left out: No number has no number or short name in what incentru found in tracker. Refresh the system, then pick it again."},
		"no longer there":                    {"issue", pick("99", "issue", "Gone"), "left out: 99 is not in tracker."},
		"of another system":                  {"issue", map[string]any{"id": "12", "system": "blog", "kind": "issue", "title": "Broken link"}, "left out: 12 is in another system."},
	} {
		p, err := e.Plan(context.Background(), "action:tracker:change", Request{Inputs: map[string]any{c.input: c.given}}, nil)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := ""
		if left := p.Systems[0].LeftOut; left != nil {
			got = "left out: " + left.English()
		} else {
			got = fmt.Sprint(p.Systems[0].Steps[0].Items[0].Input[c.input])
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

func TestANumberInAFileIsNotAnID(t *testing.T) {
	e := tracker(t)
	d, err := e.Def(context.Background(), "action:tracker:change")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := e.cfg.Index(t.Context())
	for _, c := range []struct{ input, cell, want string }{
		{"issue", "7", "12"},
		{"issue", "slow page", "7"},
		{"issue", "12", "12 as typed"},
		{"issue", "40", "40 as typed"},
		{"merge", "40", "12"},
		{"repository", "Example/Website", "12"},
		{"repository", "12", "12 is not in tracker."},
	} {
		for _, in := range d.Inputs {
			if in.Key != c.input {
				continue
			}
			f, why := newFinder(d, in, s, "Which", []listCell{{text: c.cell}})
			if why != nil {
				t.Fatal(why.English())
			}
			got := ""
			switch v, typed, why := f.one(c.cell); {
			case why != nil:
				got = why.English()
			case typed != "":
				got = typed + " as typed"
			default:
				got, _ = v.(map[string]any)["id"].(string)
			}
			if got != c.want {
				t.Errorf("%s %q: %s, want %s", c.input, c.cell, got, c.want)
			}
		}
	}
}
