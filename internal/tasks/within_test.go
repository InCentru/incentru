// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

const hubModule = `{"contract":1,"key":"hub","name":"Example Hub","kind":"builtin","version":"1","language":19,
"index":{"kinds":[
  {"kind":"group","label":"Teams","action":"list","rows":"out.teams","fields":{"id":"row.id","title":"row.name"}},
  {"kind":"other","label":"Repositories","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.name"}},
  {"kind":"other","label":"Tables","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.name","within":"row.repository"}},
  {"kind":"issue","label":"Issues","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.title","ref":"row.number","within":"row.repository"}},
  {"kind":"ticket","label":"Tickets","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.title","ref":"row.number","within":"row.project_id"}},
  {"kind":"task","label":"Tasks","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.title","ref":"row.number","within":"row.team"}},
  {"kind":"file","label":"Rows","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.title","ref":"row.number","within":"row.table"}}]},
"actions":{
  "list":{"title":"List issues","read_only":true,"input_schema":{"type":"object","properties":{
      "repository":{"title":"Repository","type":"string","x-kind":"other","x-list":"Repositories","x-field":"title"}}},
    "output_schema":{"type":"object","properties":{"issues":{"type":"array","items":{"type":"object","properties":{"number":{"type":"integer"},"repository":{"type":"string"},
      "parent":{"type":"object","properties":{"number":{"type":"integer"}}}}}}}}},
  "create":{"title":"Create an issue","input_schema":{"type":"object","properties":{
      "repository":{"title":"Repository","type":"string","x-kind":"other","x-list":"Repositories","x-field":"title"},"title":{"title":"Title","type":"string"}},"required":["repository"]},
    "output_schema":{"type":"object","properties":{"number":{"type":"integer"},"iid":{"type":"integer"},"repository":{"type":"string"}}}},
  "comment":{"title":"Comment on an issue","input_schema":{"type":"object","properties":{
      "repository":{"title":"Repository","type":"string","x-kind":"other","x-list":"Repositories","x-field":"title"},
      "issue":{"title":"Issue","type":"integer","x-kind":"issue","x-field":"ref","x-within":"repository"},
      "text":{"title":"Comment","type":"string"}},"required":["repository","issue"]}},
  "label":{"title":"Label issues","input_schema":{"type":"object","properties":{
      "repository":{"title":"Repository","type":"string"},
      "issues":{"title":"Issues","type":"array","items":{"type":"integer"},"x-kind":"issue","x-field":"ref","x-within":"repository"}},"required":["repository","issues"]}},
  "answer":{"title":"Answer a ticket","input_schema":{"type":"object","properties":{
      "project":{"title":"Project","type":"string","x-kind":"other","x-list":"Repositories"},
      "ticket":{"title":"Ticket","type":"integer","x-kind":"ticket","x-field":"ref","x-within":"project"}},"required":["project","ticket"]}},
  "finish":{"title":"Finish a task","input_schema":{"type":"object","properties":{
      "team":{"title":"Team","type":"string","x-kind":"group"},
      "task":{"title":"Task","type":"integer","x-kind":"task","x-field":"ref","x-within":"team"}},"required":["team","task"]}},
  "fill":{"title":"Fill in a row","input_schema":{"type":"object","properties":{
      "row":{"title":"Row","type":"integer","x-kind":"file","x-field":"ref","x-within":"table"},
      "table":{"title":"Table","type":"string","x-kind":"other","x-list":"Tables","x-within":"repository"},
      "repository":{"title":"Repository","type":"string","x-kind":"other","x-list":"Repositories","x-field":"title"}},"required":["row","table","repository"]}}
},
"tasks":[{"key":"close","title":"Close a ticket","inputs":[{"key":"ticket","label":"Ticket","type":"ticket","required":true}],"steps":[
  {"key":"close","title":"Close it","action":"create","input":{"repository":"input.ticket.id"}}]}]}`

// hub is an engine on one system with two repositories, each with an issue number 12.
func hub(t *testing.T, st *Store, own map[string]string) (*Engine, *fake) {
	t.Helper()
	e, f := newEngine(t, st)
	m, err := contract.Parse([]byte(hubModule))
	if err != nil {
		t.Fatal(err)
	}
	snap := &index.Snapshot{Conn: "c1", ConnName: "hub", Connector: "hub",
		Groups: []index.Group{{ID: "t1", Name: "Support"}},
		Records: []index.Record{
			{Kind: "other", ID: "r1", Title: "example/website"},
			{Kind: "other", ID: "r2", Title: "example/shop"},
			{Kind: "other", ID: "r3", Title: "example/shared"},
			{Kind: "other", ID: "r4", Title: "example/shared"},
			{Kind: "other", ID: "r5", Title: "r1"},
			{Kind: "other", Entry: "Tables", ID: "b2", Title: "example/shop"},
			{Kind: "other", ID: "r6", Title: "short"},
			{Kind: "issue", ID: "i7", Title: "Missing title", Ref: "17", Within: "short"},
			{Kind: "ticket", ID: "k2", Title: "Shared ticket", Ref: "13", Within: "r3"},
			{Kind: "ticket", ID: "k3", Title: "Other ticket", Ref: "14", Within: "r5"},
			{Kind: "other", Entry: "Tables", ID: "b1", Title: "Prices", Within: "example/shop"},
			{Kind: "issue", ID: "i1", Title: "Broken link", Ref: "12", Within: "example/website"},
			{Kind: "issue", ID: "i2", Title: "Wrong price", Ref: "12", Within: "example/shop"},
			{Kind: "issue", ID: "i3", Title: "Slow page", Ref: "13", Within: "example/website"},
			{Kind: "issue", ID: "i4", Title: "Lost", Ref: "14"},
			{Kind: "issue", ID: "i6", Title: "404", Ref: "16", Within: "example/website"},
			{Kind: "issue", ID: "i5", Title: "Not listed", Ref: "15", Within: "example/new"},
			{Kind: "ticket", ID: "k1", Title: "No email", Ref: "12", Within: "r2"},
			{Kind: "task", ID: "a1", Title: "Call back", Ref: "3", Within: "t1"},
			{Kind: "file", ID: "f1", Title: "Row one", Ref: "1", Within: "b1"}},
		Labels: map[string]string{"group": "Teams", "other": "Repositories", "issue": "Issues", "ticket": "Tickets", "task": "Tasks", "file": "Rows"}}
	s := index.NewSearcher([]*index.Snapshot{snap}, nil)
	conn := Conn{Connection: local.Connection{ID: "c1", Name: "hub", Connector: "hub"}, C: fakeConn{m}}
	e.cfg.Conns = func() ([]Conn, error) { return []Conn{conn}, nil }
	e.cfg.Index = func(context.Context) (*index.Searcher, error) { return s, nil }
	e.cfg.Own = NewOwnStore(t.TempDir(), nil)
	for id, file := range own {
		saveOwn(t, e, id, file)
	}
	return e, f
}

func hubPick(kind, id, title string) map[string]any {
	return map[string]any{"id": id, "system": "hub", "kind": kind, "title": title}
}

var (
	website = hubPick("other", "r1", "example/website")
	shop    = hubPick("other", "r2", "example/shop")
	link    = hubPick("issue", "i1", "Broken link")
	price   = hubPick("issue", "i2", "Wrong price")
	slow    = hubPick("issue", "i3", "Slow page")
)

// outcome runs the task and says what it changed, or why it was refused.
func outcome(t *testing.T, e *Engine, f *fake, task string, inputs map[string]any) string {
	t.Helper()
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
	p, err := e.Plan(context.Background(), task, Request{Inputs: inputs}, nil)
	var missing *InputError
	if errors.As(err, &missing) {
		return missing.Msg.English()
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Systems {
		if s.LeftOut != nil {
			if len(f.changes()) > 0 {
				t.Errorf("something was sent: %v", f.changes())
			}
			return s.LeftOut.English()
		}
	}
	startPlan(t, e, p)
	return strings.Join(f.changes(), "; ")
}

func TestAPickedThingBringsWhatItIsInside(t *testing.T) {
	e, f := hub(t, nil, nil)
	for name, c := range map[string]struct {
		action string
		inputs map[string]any
		want   string
	}{
		"alone":                                      {"comment", map[string]any{"issue": link}, `comment {"issue":12,"repository":"example/website"}`},
		"with its repository":                        {"comment", map[string]any{"issue": price, "repository": shop}, `comment {"issue":12,"repository":"example/shop"}`},
		"with another repository":                    {"comment", map[string]any{"issue": link, "repository": shop}, "Broken link is in example/website, not in example/shop."},
		"with another one typed":                     {"comment", map[string]any{"issue": link, "repository": "example/new"}, "Broken link is in example/website, not in example/new. Leave Repository empty or pick the right one."},
		"with its own typed":                         {"comment", map[string]any{"issue": link, "repository": "Example/Website"}, `comment {"issue":12,"repository":"example/website"}`},
		"a typed number":                             {"comment", map[string]any{"issue": "12", "repository": shop}, `comment {"issue":12,"repository":"example/shop"}`},
		"a typed number alone":                       {"comment", map[string]any{"issue": "12"}, "Fill in Repository."},
		"no place in the index":                      {"comment", map[string]any{"issue": hubPick("issue", "i4", "Lost"), "repository": shop}, "Lost does not say where it is in what incentru found in hub. Refresh the system, then pick it again."},
		"a repository not in the list":               {"comment", map[string]any{"issue": hubPick("issue", "i5", "Not listed")}, `comment {"issue":15,"repository":"example/new"}`},
		"several of one":                             {"label", map[string]any{"issues": []any{link, slow}}, `label {"issues":[12,13],"repository":"example/website"}`},
		"several of one, typed":                      {"label", map[string]any{"issues": []any{link, slow}, "repository": "EXAMPLE/website"}, `label {"issues":[12,13],"repository":"example/website"}`},
		"several of two":                             {"label", map[string]any{"issues": []any{link, price}, "repository": "example/website"}, "What you picked for Issues is not all in the same place."},
		"a project typed by title":                   {"answer", map[string]any{"ticket": hubPick("ticket", "k1", "No email"), "project": "example/shop"}, `answer {"project":"r2","ticket":12}`},
		"a project title shared in its list":         {"answer", map[string]any{"ticket": hubPick("ticket", "k2", "Shared ticket"), "project": "example/shared"}, "Shared ticket is in r3, not in example/shared. Leave Project empty or pick the right one."},
		"a project title that is another project id": {"answer", map[string]any{"ticket": hubPick("ticket", "k3", "Other ticket"), "project": "r1"}, "Other ticket is in r1, not in example/website. Leave Project empty or pick the right one."},
		"a repository typed with its owner":          {"comment", map[string]any{"issue": hubPick("issue", "i7", "Missing title"), "repository": "example/short"}, "Missing title is in short, not in example/short. Leave Repository empty or pick the right one."},
		"a place sent by its id":                     {"answer", map[string]any{"ticket": hubPick("ticket", "k1", "No email")}, `answer {"project":"r2","ticket":12}`},
		"another place by its id":                    {"answer", map[string]any{"ticket": hubPick("ticket", "k1", "No email"), "project": website}, "No email is in example/shop, not in example/website."},
		"a group":                                    {"finish", map[string]any{"task": hubPick("task", "a1", "Call back")}, `finish {"task":3,"team":"t1"}`},
		"a place inside another":                     {"fill", map[string]any{"row": hubPick("file", "f1", "Row one")}, `fill {"repository":"example/shop","row":1,"table":"b1"}`},
		"the outer place is wrong":                   {"fill", map[string]any{"row": hubPick("file", "f1", "Row one"), "repository": website}, "Prices is in example/shop, not in example/website."},
	} {
		if got := outcome(t, e, f, "action:hub:"+c.action, c.inputs); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	given := map[string]any{"issue": link}
	if outcome(t, e, f, "action:hub:comment", given); len(given) != 1 {
		t.Errorf("the request was changed: %v", given)
	}
}

// firstIssue is a task of one's own that comments on the first issue it finds.
var firstIssue = hubTask("", `{"key":"find","system":"hub","action":"list"},
	{"key":"say","system":"hub","action":"comment","input":{"issue":{"from":{"step":"find","value":"issues.number"}},"repository":{"from":{"step":"find","value":"issues.repository"}}}}`)

func hubTask(inputs, steps string) string {
	return `{"name":"Comment","systems":{"hub":{"integration":"hub"}},"inputs":[` + inputs + `],"steps":[` + steps + `]}`
}

const (
	askIssue = `{"key":"which","label":"Which issue?","type":"issue","required":true}`
	askRepo  = `{"key":"where","label":"Which repository?","type":"other","required":true}`
)

func TestATaskOfOnesOwnKeepsAThingInItsPlace(t *testing.T) {
	e, f := hub(t, nil, map[string]string{
		"asks": hubTask(askIssue+","+askRepo, `{"key":"say","system":"hub","action":"comment","input":{"issue":{"ask":"which"},"repository":{"ask":"where"}}}`),
		"fixed": hubTask(askIssue, `{"key":"say","system":"hub","action":"comment","input":{"issue":{"ask":"which"},
			"repository":{"always":{"id":"r2","system":"hub","kind":"other","title":"example/shop"}}}}`),
		"each": hubTask("", `{"key":"find","system":"hub","action":"list"},
			{"key":"say","system":"hub","action":"comment","each":{"step":"find","list":"issues"},"input":{"issue":{"item":"number"},"repository":{"item":"repository"}}}`),
		"each_in": hubTask(askRepo, `{"key":"find","system":"hub","action":"list","input":{"repository":{"ask":"where"}}},
			{"key":"say","system":"hub","action":"comment","each":{"step":"find","list":"issues"},"input":{"issue":{"item":"number"},"repository":{"ask":"where"}}}`),
		"first": firstIssue,
		"create": hubTask(askRepo, `{"key":"new","system":"hub","action":"create","input":{"repository":{"ask":"where"}}},
			{"key":"say","system":"hub","action":"comment","input":{"issue":{"from":{"step":"new","value":"number"}},"repository":{"ask":"where"}}}`),
		"later": hubTask(askIssue, `{"key":"new","system":"hub","action":"create","input":{"repository":{"always":"example/shop"}}},
			{"key":"say","system":"hub","action":"comment","input":{"issue":{"ask":"which"},"repository":{"from":{"step":"new","value":"repository"}}}}`),
	})
	f.outs = map[string]any{"list": map[string]any{"issues": []any{map[string]any{"number": 12, "repository": "example/website"}, map[string]any{"number": 12, "repository": "example/shop"}}},
		"create": map[string]any{"number": 40, "repository": "example/shop"}}
	for name, c := range map[string]struct {
		task   string
		inputs map[string]any
		want   string
	}{
		"asked, alone":         {"asks", map[string]any{"which": link}, `comment {"issue":12,"repository":"example/website"}`},
		"asked, wrong":         {"asks", map[string]any{"which": link, "where": shop}, "Broken link is in example/website, not in example/shop."},
		"a fixed repository":   {"fixed", map[string]any{"which": price}, `comment {"issue":12,"repository":"example/shop"}`},
		"not the fixed one":    {"fixed", map[string]any{"which": link}, "Broken link is in example/website, not in example/shop."},
		"the first of a list":  {"first", nil, `comment {"issue":12,"repository":"example/website"}`},
		"both of one item":     {"each", nil, `comment {"issue":12,"repository":"example/website"}; comment {"issue":12,"repository":"example/shop"}`},
		"the list's own":       {"each_in", map[string]any{"where": shop}, `comment {"issue":12,"repository":"example/shop"}`},
		"created there":        {"create", map[string]any{"where": shop}, `create {"repository":"example/shop"}; comment {"issue":40,"repository":"example/shop"}`},
		"found later, right":   {"later", map[string]any{"which": price}, `create {"repository":"example/shop"}; comment {"issue":12,"repository":"example/shop"}`},
		"found later, refused": {"later", map[string]any{"which": link}, `create {"repository":"example/shop"}`},
	} {
		if got := outcome(t, e, f, PrefixOwn+c.task, c.inputs); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	// The first issue has no repository, and the next one's is not its own.
	f.outs["list"] = map[string]any{"issues": []any{map[string]any{"number": 12}, map[string]any{"number": 13, "repository": "example/shop"}}}
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
	p, err := e.Plan(context.Background(), PrefixOwn+"first", Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if why := p.Blocked(); len(why) != 1 || why[0].English() != "The first Issue and the first Repository that came from List issues are not of the same thing." || len(f.changes()) > 0 {
		t.Errorf("values of two issues: %v, sent %v", why, f.changes())
	}
	for name, file := range map[string]string{
		"a number inside an item, the item's repository": hubTask("", `{"key":"find","system":"hub","action":"list"},
			{"key":"say","system":"hub","action":"comment","each":{"step":"find","list":"issues"},"input":{"issue":{"item":"parent.number"},"repository":{"item":"repository"}}}`),
		"a number of a list, a repository asked for": hubTask(askRepo, `{"key":"find","system":"hub","action":"list"},
			{"key":"say","system":"hub","action":"comment","input":{"issue":{"from":{"step":"find","value":"issues.number"}},"repository":{"ask":"where"}}}`),
		"an item, a repository asked for": hubTask(askRepo, `{"key":"find","system":"hub","action":"list"},
			{"key":"say","system":"hub","action":"comment","each":{"step":"find","list":"issues"},"input":{"issue":{"item":"number"},"repository":{"ask":"where"}}}`),
	} {
		task, err := contract.ParseOwnTask([]byte(file))
		if err != nil {
			t.Fatal(err)
		}
		d, err := e.OwnDef(t.Context(), task)
		if err != nil || d.Problem == nil || !strings.Contains(d.Problem.English(), "Issue and Repository have to come from the same thing in List issues: take both from there.") {
			t.Errorf("%s: %v %v", name, d.Problem, err)
		}
	}
}

func sameInput(input map[string]any, want string) bool {
	b, _ := json.Marshal(input)
	return string(b) == want
}

func TestANumberInAFileNeedsItsPlace(t *testing.T) {
	e, f := hub(t, nil, map[string]string{
		"asks":  hubTask(askIssue+","+askRepo, `{"key":"say","system":"hub","action":"comment","input":{"issue":{"ask":"which"},"repository":{"ask":"where"}}}`),
		"fixed": hubTask(askIssue, `{"key":"say","system":"hub","action":"comment","input":{"issue":{"ask":"which"},"repository":{"always":"example/shop"}}}`),
		"close": hubTask(`{"key":"which","label":"Which ticket?","type":"ticket","required":true}`, `{"key":"close","system":"hub","task":"close","input":{"ticket":{"ask":"which"}}}`),
	})
	for name, c := range map[string]struct {
		task, csv string
		match     map[string]string
		inputs    map[string]any
		want      []string
	}{
		"number and repository": {"action:hub:comment", "No,Repo\n12,example/website\n12,Example/Shop\n99,example/shop\nBroken link,example/shop\n",
			map[string]string{"No": "issue", "Repo": "repository"}, nil,
			[]string{`{"issue":12,"repository":"example/website"}`, `{"issue":12,"repository":"example/shop"}`, "99 is not in hub.", "Broken link is not in example/shop."}},
		"without a repository": {"action:hub:comment", "No\nBroken link\n12\n13\n99\n404\n", map[string]string{"No": "issue"}, nil,
			[]string{`{"issue":12,"repository":"example/website"}`, "12 can be in more than one place: fill in Repository too.",
				"13 can be in more than one place: fill in Repository too.", "99 can be in more than one place: fill in Repository too.",
				"404 can be in more than one place: fill in Repository too."}},
		"one repository for all": {"action:hub:comment", "No\n12\nSlow page\n", map[string]string{"No": "issue"}, map[string]any{"repository": shop},
			[]string{`{"issue":12,"repository":"example/shop"}`, "Slow page is not in example/shop."}},
		"a task of one's own": {"own:asks", "No,Repo\n12,example/website\n12,example/shop\n", map[string]string{"No": "which", "Repo": "where"}, nil,
			[]string{`{"issue":12,"repository":"example/website"}`, `{"issue":12,"repository":"example/shop"}`}},
		"the id a system's task takes": {"own:close", "No\nk1\n12\n", map[string]string{"No": "which"}, nil,
			[]string{`{"repository":"k1"}`, "12 is not in hub."}},
		"a task with its own place": {"own:fixed", "No\n12\nBroken link\n", map[string]string{"No": "which"}, nil,
			[]string{`{"issue":12,"repository":"example/shop"}`, "Broken link is not in example/shop."}},
	} {
		f.mu.Lock()
		f.calls = nil
		f.mu.Unlock()
		ctx := context.Background()
		dr, err := e.ReadList(ctx, c.task, "list.csv", []byte(c.csv), "")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		l, err := e.CheckList(ctx, ListRequest{Draft: dr.ID, Match: c.match, Inputs: c.inputs})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		l = waitList(t, e, l.ID)
		var got []string
		f.mu.Lock()
		sent := f.calls
		f.mu.Unlock()
		for _, r := range l.Rows {
			if r.Why != nil {
				got = append(got, r.Why.English())
				continue
			}
			got = append(got, "ok")
		}
		for i, w := range c.want {
			if i >= len(got) || got[i] != w && (got[i] != "ok" || !slices.ContainsFunc(sent, func(x call) bool { return sameInput(x.input, w) })) {
				t.Errorf("%s, row %d: %v, want %s (sent %v)", name, i+1, got, w, sent)
			}
		}
	}
}

func TestAStepMadeOfARunKeepsAThingInItsPlace(t *testing.T) {
	st, _, _ := joiningStore(t)
	e, f := hub(t, st, nil)
	f.outs = map[string]any{"create": map[string]any{"iid": 12, "repository": "example/shop"}}
	seconds := 0
	start := e.cfg.Now()
	created := runAction(t, e, "action:hub:create", Request{Inputs: map[string]any{"repository": shop, "title": "Wrong price"}})
	for _, c := range []struct {
		issue any
		from  bool
	}{{price, true}, {link, false}} {
		seconds++
		e.cfg.Now = func() time.Time { return start.Add(time.Duration(seconds) * time.Second) }
		said := runAction(t, e, "action:hub:comment", Request{Inputs: map[string]any{"issue": c.issue}})
		made, err := e.OwnFromRuns(t.Context(), []string{created.ID, said.ID})
		if err != nil {
			t.Fatal(err)
		}
		if v := made.Steps[1].Input["issue"]; (v.From != nil) != c.from || (v.Ask == "") != c.from {
			t.Errorf("the issue comes from the step before: %+v, want %v", v, c.from)
		}
		made.Name = "Again"
		if d, err := e.OwnDef(t.Context(), made); err != nil || d.Problem != nil {
			t.Errorf("the task cannot run: %v %v", err, d.Problem)
		}
	}
}

func TestAFormAsksWhereAThingIs(t *testing.T) {
	ctx := context.Background()
	e, _ := hub(t, nil, nil)
	for name, c := range map[string]struct {
		action, input string
		value, want   any
	}{
		"picked":           {"comment", "issue", link, website},
		"not in the list":  {"comment", "issue", hubPick("issue", "i5", "Not listed"), "example/new"},
		"no place":         {"comment", "issue", hubPick("issue", "i4", "Lost"), nil},
		"typed":            {"comment", "issue", "12", nil},
		"a plain text":     {"comment", "text", "12", nil},
		"another's inside": {"fill", "table", hubPick("other", "b1", "Prices"), shop},
	} {
		if got, err := e.Within(ctx, "action:hub:"+c.action, c.input, c.value); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v %v, want %v", name, got, err, c.want)
		}
	}
	s, _ := e.cfg.Index(t.Context())
	found := func(action, input, kind string, place any) string {
		only, err := e.Inside(ctx, "action:hub:"+action, input, place)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, g := range s.Search("", index.Options{Kinds: []string{kind}, List: true, Only: only}) {
			for _, h := range g.Hits {
				out = append(out, h.Record.ID)
			}
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		place any
		want  string
	}{{website, "i1 i3 i6"}, {"Example/Shop", "i2"}, {nil, "i1 i2 i3 i4 i5 i6 i7"}} {
		if got := found("comment", "issue", "issue", c.place); got != c.want {
			t.Errorf("inside %v: %s, want %s", c.place, got, c.want)
		}
	}
	// A project is sent by its id. Its title does as well, unless two projects have it.
	for place, want := range map[string]string{"r2": "k1", "example/shop": "k1", "example/shared": "", "example/new": ""} {
		if got := found("answer", "ticket", "ticket", place); got != want {
			t.Errorf("tickets inside %s: %s, want %s", place, got, want)
		}
	}
}
