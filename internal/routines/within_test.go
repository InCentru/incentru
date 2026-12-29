// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/tasks"
)

const trackerModule = `{"contract":1,"key":"shop","name":"Example Tracker","kind":"builtin","version":"1","language":19,
"index":{"kinds":[
  {"kind":"other","label":"Repositories","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.name"}},
  {"kind":"issue","label":"Issues","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.title","ref":"row.number","within":"row.repository"}}]},
"actions":{"list":{"read_only":true},
  "comment":{"title":"Comment on an issue","input_schema":{"type":"object","properties":{
    "repository":{"title":"Repository","type":"string","x-kind":"other","x-list":"Repositories","x-field":"title"},
    "issue":{"title":"Issue","type":"integer","x-kind":"issue","x-field":"ref","x-within":"repository"}},"required":["repository","issue"]}}}}`

func TestARoutineDoesNotStartOnAnIssueOfAnotherRepository(t *testing.T) {
	const issue = `{"id":"i1","system":"Example Shop","kind":"issue","title":"Broken link"}`
	for name, c := range map[string]struct {
		input map[string]string
		want  string
	}{
		"alone":           {map[string]string{"issue": issue}, `"repository":"example/website"`},
		"another's issue": {map[string]string{"issue": issue, "repository": `"example/shop"`}, ""},
	} {
		now := time.Now().Truncate(time.Second)
		w := newWorldWith(t, now, trackerModule)
		conns, _ := w.tasks.Conns(t.Context())
		s := index.NewSearcher([]*index.Snapshot{{Conn: "c1", ConnName: "Example Shop", Connector: "shop", Records: []index.Record{
			{Kind: "other", ID: "r1", Title: "example/website"}, {Kind: "other", ID: "r2", Title: "example/shop"},
			{Kind: "issue", ID: "i1", Title: "Broken link", Ref: "12", Within: "example/website"}}}}, nil)
		w.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return conns, nil }, Run: w.run, Now: w.clock,
			Index: func(context.Context) (*index.Searcher, error) { return s, nil }})
		w.e.cfg.Tasks = w.tasks
		no := false
		r, err := w.e.Save(t.Context(), contract.Routine{Name: "Every day", AskFirst: &no, When: contract.When{Schedule: &contract.Schedule{Every: "day", At: "08:00"}},
			Do: []contract.Do{{Task: &contract.DoTask{ID: "action:Example Shop:comment", Input: c.input}}}})
		if err != nil {
			t.Fatal(err)
		}
		w.tick()
		w.set(now.Add(25 * time.Hour))
		w.tick()
		did := slices.DeleteFunc(w.changes(), func(c string) bool { return !strings.HasPrefix(c, "comment") })
		runs := w.e.Runs(r.ID)
		if len(runs) != 1 {
			t.Fatalf("%s: runs: %+v", name, runs)
		}
		if c.want == "" && len(did) != 0 || c.want != "" && (len(did) != 1 || !strings.Contains(did[0], c.want)) {
			t.Errorf("%s: %v, run %+v", name, did, runs[0])
		}
		if c.want == "" && (runs[0].TaskRun != "" || runs[0].State != StateBlocked ||
			runs[0].Did[0].English() != "Did not run Comment on an issue: Broken link is in example/website, not in example/shop. Leave Repository empty or pick the right one.") {
			t.Errorf("%s: the task started, or does not say why it did not: %+v", name, runs[0])
		}
	}
}
