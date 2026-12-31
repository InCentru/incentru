// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// teamsModule is a directory of groups, and the file they come from.
const teamsModule = `{"contract":1,"key":"teams","name":"Example Teams","kind":"builtin","version":"1","language":24,"actions":{
 "rows":{"title":"Read a file","read_only":true,"input_schema":{"type":"object","properties":{}},"output_schema":{"type":"object","properties":{
   "rows":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"},"about":{"type":"string"},"members":{"type":"array","items":{"type":"string"}}}}}}}},
 "search":{"title":"Find a group","read_only":true,"input_schema":{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]},
   "output_schema":{"type":"object","properties":{"found":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"},"name":{"type":"string"},"about":{"type":"string"}}}}}}},
 "get":{"title":"Read a group","read_only":true,"input_schema":{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]},
   "output_schema":{"type":"object","properties":{"id":{"type":"string"},"about":{"type":"string"},"members":{"type":"array","items":{"type":"string"}}}}},
 "create":{"title":"Make a group","at_once":4,"undo":{"action":"delete","input":{"id":"out.id"}},"input_schema":{"type":"object","properties":{"name":{"type":"string"},"about":{"type":"string"}},"required":["name"]},
   "output_schema":{"type":"object","properties":{"id":{"type":"string"}}}},
 "delete":{"title":"Delete a group","input_schema":{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}},
 "change":{"title":"Change a group","undo":{"action":"restore","input":{"id":"input.id","about":"before.about"}},
   "input_schema":{"type":"object","properties":{"id":{"type":"string"},"about":{"type":"string"}},"required":["id"]}},
 "restore":{"title":"Put the text back","input_schema":{"type":"object","properties":{"id":{"type":"string"},"about":{"type":"string"}},"required":["id"]}},
 "join":{"title":"Add a member","undo":"leave","input_schema":{"type":"object","properties":{"id":{"type":"string"},"who":{"type":"string"}},"required":["id","who"]}},
 "leave":{"title":"Remove a member","input_schema":{"type":"object","properties":{"id":{"type":"string"},"who":{"type":"string"}},"required":["id","who"]}},
 "by_cursor":{"title":"People by cursor","read_only":true,"input_schema":{"type":"object","properties":{"cursor":{"type":"string"},"team":{"type":"string"},"facts":{"type":"array","items":{"type":"string","enum":["active"]}}}},"output_schema":PEOPLE_WITH_FACTS},
 "by_offset":{"title":"People by offset","read_only":true,"input_schema":{"type":"object","properties":{"offset":{"type":"integer"},"limit":{"type":"integer","default":2}}},"output_schema":PEOPLE},
 "by_page":{"title":"People by page","read_only":true,"parts":{"ask":"page","first":"","next":"next"},"input_schema":{"type":"object","properties":{"page":{"type":"string"},"page_size":{"type":"integer","default":2}}},"output_schema":PEOPLE},
 "stuck":{"title":"The same people","read_only":true,"input_schema":{"type":"object","properties":{"cursor":{"type":"string"}}},"output_schema":PEOPLE},
 "cut":{"title":"The first people","read_only":true,"input_schema":{"type":"object","properties":{}},"output_schema":PEOPLE},
 "say":{"title":"Send a message","undo":false,"input_schema":{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}}}}`

const peopleOut = `{"type":"object","properties":{"people":{"type":"array","items":{"type":"object","properties":{
  "name":{"type":"string"},"login":{"type":"string"},"home":{"type":"object","properties":{"city":{"type":"string"}}}}}},
  "next_cursor":{"type":"string"},"next":{"type":"string"},"more":{"type":"boolean"}}}`

func mustModule(t *testing.T) *contract.Module {
	t.Helper()
	peopleWithFacts := strings.Replace(peopleOut, `"login":{"type":"string"}`,
		`"login":{"type":"string"},"active":{"type":["boolean","null"],"x-fact":"facts"}`, 1)
	m, err := contract.Parse([]byte(strings.NewReplacer("PEOPLE_WITH_FACTS", peopleWithFacts, "PEOPLE", peopleOut).Replace(teamsModule)))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// teamsConn shows what changing a group changes.
type teamsConn struct{ fakeConn }

func (teamsConn) PreviewPlan(action string, in map[string]any) *connector.PreviewPlan {
	if action != "change" {
		return nil
	}
	return &connector.PreviewPlan{Read: "get", ReadInput: map[string]any{"id": in["id"]}, Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
		return "", []connector.PreviewRow{{Field: "about", Before: fmt.Sprint(before["about"]), After: fmt.Sprint(in["about"]), HasBefore: before != nil}}, nil
	}}
}

// teams is the directory: groups by id, each with its name, its text and its members.
type teams struct {
	mu     sync.Mutex
	now    time.Time
	rows   []any
	groups map[string]*team
	next   int
	said   []string
	calls  map[string]int
	// people are what the actions that list people give, two at a time.
	people []any
	// stop, when set, is asked before a call: an answer is the error the call gives.
	stop func(action string, in map[string]any) string
}

type team struct {
	name, about string
	members     []string
}

func (w *teams) at(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = w.now.Add(d)
}

func (w *teams) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

func (w *teams) run(_ context.Context, t *agentv2.Task) (*agentv2.Result, string) {
	inv := t.GetInvoke()
	var in map[string]any
	_ = json.Unmarshal(inv.GetInputJson(), &in)
	fail := func(msg string) (*agentv2.Result, string) {
		return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Message: msg}}}}, ""
	}
	if w.stop != nil && !t.GetDryRun() {
		if msg := w.stop(inv.GetAction(), in); msg != "" {
			return fail(msg)
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !t.GetDryRun() {
		w.calls[inv.GetAction()]++
	}
	text := func(k string) string { s, _ := in[k].(string); return s }
	g := w.groups[text("id")]
	out := map[string]any{}
	switch a := inv.GetAction(); a {
	case "rows":
		out["rows"] = w.rows
	case "search":
		found := []any{}
		for id, g := range w.groups {
			if g.name == text("name") {
				found = append(found, map[string]any{"id": id, "name": g.name, "about": g.about})
			}
		}
		out["found"] = found
	case "by_cursor", "by_offset", "by_page", "stuck", "cut":
		from, _ := in["offset"].(float64)
		for _, k := range []string{"cursor", "page"} {
			if n, err := strconv.Atoi(text(k)); err == nil {
				from = float64(n)
			}
		}
		if a == "stuck" {
			from = 0
		}
		if _, asked := in["page"]; a == "by_page" && !asked {
			return fail("a list this long is read in pages")
		}
		end := min(int(from)+2, len(w.people))
		out["people"] = w.people[int(from):end]
		if end < len(w.people) {
			switch a {
			case "by_cursor", "stuck":
				out["next_cursor"] = strconv.Itoa(end)
			case "by_page":
				out["next"] = strconv.Itoa(end)
			default:
				out["more"] = true
			}
		}
	case "say":
		if !t.GetDryRun() {
			w.said = append(w.said, text("text"))
		}
	case "create":
		if !t.GetDryRun() {
			w.next++
			id := fmt.Sprintf("g%d", w.next)
			w.groups[id] = &team{name: text("name"), about: text("about")}
			out["id"] = id
		}
	default:
		if g == nil {
			if t.GetDryRun() {
				break
			}
			return fail("no such group")
		}
		switch {
		case a == "get":
			out = map[string]any{"id": text("id"), "about": g.about, "members": g.members}
		case t.GetDryRun():
		case a == "delete":
			delete(w.groups, text("id"))
		case a == "change" || a == "restore":
			g.about = text("about")
		case a == "join":
			g.members = append(g.members, text("who"))
		case a == "leave":
			g.members = slices.DeleteFunc(g.members, func(x string) bool { return x == text("who") })
		}
	}
	raw, _ := json.Marshal(out)
	return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
}

func (w *teams) names() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, g := range w.groups {
		out = append(out, strings.TrimSuffix(g.name+"="+g.about+" "+strings.Join(g.members, "+"), " "))
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

func newTeams(rows ...any) *teams {
	return &teams{now: time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC), rows: rows, groups: map[string]*team{}, calls: map[string]int{}}
}

func row(name, about string, members ...any) map[string]any {
	if members == nil {
		members = []any{}
	}
	return map[string]any{"name": name, "about": about, "members": members}
}

// engine is an engine on the directory, whose runs and own tasks are in dir: a second one stands
// for another process, or the next one.
func (w *teams) engine(t *testing.T, dir string, env *secrets.Envelope) *Engine {
	t.Helper()
	m := mustModule(t)
	return New(Config{Run: w.run, Now: w.clock, Store: NewStore(dir, env), Own: NewOwnStore(dir, nil),
		Conns: func() ([]Conn, error) {
			return []Conn{{Connection: local.Connection{ID: "c1", Name: "dir", Connector: "teams"}, C: teamsConn{fakeConn{m}}}}, nil
		}})
}

func (w *teams) with(t *testing.T, steps string) (*Engine, string, *secrets.Envelope) {
	t.Helper()
	_, dir, env := joiningStore(t)
	e := w.engine(t, dir, env)
	saveOwn(t, e, "x", teamsTask(steps))
	return e, dir, env
}

func teamsTask(steps string) string {
	return `{"version":2,"name":"Groups from a list","systems":{"dir":{"integration":"teams"}},"steps":[` + steps + `]}`
}

const (
	rowsStep = `{"key":"rows","system":"dir","action":"rows"}`
	findTeam = `{"key":"find","system":"dir","action":"search","input":{"name":{"text":"{item.name}"}}}`
	makeTeam = `{"key":"make","system":"dir","action":"create","if":[{"from":{"step":"find","value":"found.id"},"is":"empty"}],"input":{"name":{"item":"name"},"about":{"item":"about"}}}`
	editTeam = `{"key":"change","system":"dir","action":"change","if":[{"from":{"step":"find","value":"found.id"},"is":"not_empty"}],
	  "input":{"id":{"from":{"step":"find","value":"found.id"}},"about":{"item":"about"}}}`
)

func forEach(key, step, list, steps string) string {
	return `{"key":"` + key + `","each":{"step":"` + step + `","list":"` + list + `","steps":[` + steps + `]}}`
}

func counts(t *testing.T, s *System) string {
	t.Helper()
	if s.Things == nil {
		t.Fatalf("no things: blocked %v, left out %v", s.Blocked, s.LeftOut)
	}
	var out []string
	for _, k := range ThingStates {
		if n := s.Things.Counts[k]; n > 0 {
			out = append(out, fmt.Sprintf("%s %d", k, n))
		}
	}
	return strings.Join(out, ", ")
}

func lines(t *testing.T, e *Engine, s *System, state string) []Thing {
	t.Helper()
	all, _, err := e.Things(s.Things.ID, ThingQuery{State: state})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestListApprovalSummaryInRomanian(t *testing.T) {
	w := newTeams(row("Sales", "Sells"), row("Support", "Helps"), row("Finance", "Counts"))
	w.groups["a1"] = &team{name: "Sales"}
	w.groups["a2"] = &team{name: "Support"}
	w.groups["a3"] = &team{name: "Finance"}
	e, _, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+editTeam))
	p := planOwnTask(t, e, "x", Request{})
	var change approval.Change
	p.Describe(&change, false)
	if len(change.Steps) != 1 || change.Steps[0].SummaryMsg == nil {
		t.Fatalf("expected one approval summary, got %+v", change.Steps)
	}
	step := change.Steps[0]
	if got, want := step.SummaryMsg.In("ro", nil), "Pentru fiecare dintr-o listă. Se va schimba: 3"; got != want {
		t.Errorf("Romanian summary = %q, want %q", got, want)
	}
	if got, want := step.Summary, "For each one in a list. Will change: 3"; got != want {
		t.Errorf("English summary = %q, want %q", got, want)
	}
}

func TestABlockMakesOrChangesEachThing(t *testing.T) {
	w := newTeams(row("Sales", "Sells"), row("Support", "Helps"), row("Finance", "Counts"), row("Twice", ""), row("Sales", "Sells"))
	w.groups["a1"] = &team{name: "Support", about: "old"}
	w.groups["a2"] = &team{name: "Finance", about: "Counts"}
	w.groups["a3"], w.groups["a4"] = &team{name: "Twice"}, &team{name: "Twice"}
	e, _, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+makeTeam+","+editTeam)+`,
	 {"key":"bad","list":{"step":"groups","do":"filter","where":[{"field":"ended","is":"is","value":"failed"}]}},
	 {"key":"tell","system":"dir","action":"say","input":{"text":{"formula":"string(size(steps.groups)) + ' groups, not done: ' + join(steps.bad.items.map(x, x.item.name), ', ')"}}}`)
	p := planOwnTask(t, e, "x", Request{})
	if len(p.Blocked()) > 0 {
		t.Fatal(p.Blocked())
	}
	s := p.Systems[1]
	if got := counts(t, s); got != "wrong 1, will_make 1, will_change 1, already 2" {
		t.Fatalf("the check says %s: %+v", got, lines(t, e, s, ""))
	}
	if n, in := p.Changes(); n != 3 || in != 1 {
		t.Errorf("%d changes in %d systems", n, in)
	}
	if l := lines(t, e, s, ""); l[3].Why == nil || !strings.Contains(l[3].Why.English(), "several values") || !strings.Contains(l[4].Why.English(), "number 1") {
		t.Errorf("why: %v, %v", l[3].Why, l[4].Why)
	}
	if w.names() != "Finance=Counts, Support=old, Twice=, Twice=" {
		t.Fatalf("the check changed something: %s", w.names())
	}
	r := startPlan(t, e, p)
	if got := counts(t, r.Plan.Systems[1]); r.State != RunDone || got != "wrong 1, made 1, changed 1, already 2" {
		t.Fatalf("%s: %s, %+v", r.State, got, lines(t, e, r.Plan.Systems[1], ""))
	}
	if w.names() != "Finance=Counts, Sales=Sells, Support=Helps, Twice=, Twice=" || !slices.Equal(w.said, []string{"5 groups, not done: Twice"}) {
		t.Fatalf("%s, said %q", w.names(), w.said)
	}
	if n, in := r.Changes(); n != 3 || in != 1 {
		t.Errorf("made %d changes in %d systems", n, in)
	}
	if _, err := e.StartUndo(context.Background(), r.ID, UndoWhat{State: ThingChanged}); err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); counts(t, r.Plan.Systems[1]) != "wrong 1, made 1, undone 1, already 2" || w.names() != "Finance=Counts, Sales=Sells, Support=old, Twice=, Twice=" {
		t.Fatalf("one outcome undone: %s, %s", counts(t, r.Plan.Systems[1]), w.names())
	}
	if _, err := e.StartUndo(context.Background(), r.ID, UndoWhat{Numbers: []int{2}}); !errors.Is(err, ErrNothingUndo) {
		t.Errorf("undone twice: %v", err)
	}
	if _, r, err := e.Undo(context.Background(), r.ID, nil, false); err != nil || counts(t, r.Plan.Systems[1]) != "wrong 1, undone 2, already 2" {
		t.Fatalf("%v, %s", err, counts(t, r.Plan.Systems[1]))
	}
	if w.names() != "Finance=Counts, Support=old, Twice=, Twice=" {
		t.Errorf("after the undo: %s", w.names())
	}
}

func TestABlockInABlock(t *testing.T) {
	w := newTeams(row("Sales", "", "ana", "ben"), row("Empty", ""), row("Support", "", "cy", "cy"))
	e, _, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", `{"key":"make","system":"dir","action":"create","input":{"name":{"item":"name"}}},`+
		forEach("people", "groups", "item.members", `{"key":"add","system":"dir","action":"join","input":{"id":{"from":{"step":"make","value":"id"}},"who":{"text":"{item.value}@example.org"}}}`)))
	p := planOwnTask(t, e, "x", Request{})
	if n, _ := p.Changes(); n != 6 || len(p.Blocked()) > 0 {
		t.Fatalf("%d changes, %v, %+v", n, p.Blocked(), lines(t, e, p.Systems[1], ""))
	}
	inner, err := e.Thing(p.Systems[1].Things.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if s := inner.Plan.Systems[1]; counts(t, s) != "will_change 2" || !strings.HasPrefix(s.Things.ID, p.Systems[1].Things.ID+"/") {
		t.Fatalf("inside: %+v", s.Things)
	}
	r := startPlan(t, e, p)
	if got := counts(t, r.Plan.Systems[1]); r.State != RunDone || got != "made 3" || w.names() != "Empty=, Sales= ana@example.org+ben@example.org, Support= cy@example.org" {
		t.Fatalf("%s: %s, %s, %+v", r.State, got, w.names(), lines(t, e, r.Plan.Systems[1], ""))
	}
	if _, r, err = e.Undo(context.Background(), r.ID, nil, false); err != nil || r.State != RunUndone || w.names() != "" || w.calls["leave"] != 3 {
		t.Fatalf("%v, %s: %s left, %d leaves", err, r.State, w.names(), w.calls["leave"])
	}
}

func TestABlockRefuses(t *testing.T) {
	e, _, _ := newTeams().with(t, rowsStep)
	make1 := `{"key":"make","system":"dir","action":"create","input":{"name":{"item":"name"}}}`
	for steps, want := range map[string]string{
		// The list is read after a change in the same system, or is what a changing block gave.
		`{"key":"n","system":"dir","action":"create","input":{"name":{"always":"x"}}},` + rowsStep + "," + forEach("g", "rows", "rows", make1):                                       "only known after another change",
		rowsStep + "," + forEach("g", "rows", "rows", make1) + "," + forEach("h", "g", "", `{"key":"again","system":"dir","action":"create","input":{"name":{"item":"item.name"}}}`): "only known after another change",
		// A change uses what is read after the change before it.
		rowsStep + "," + forEach("g", "rows", "rows", make1+`,{"key":"look","system":"dir","action":"get","input":{"id":{"from":{"step":"make","value":"id"}}}},
		  {"key":"c","system":"dir","action":"change","input":{"id":{"from":{"step":"look","value":"id"}}}}`): "only read after another change",
		rowsStep + "," + forEach("g", "rows", "nothing", make1):                                                                              "no list at nothing",
		rowsStep + "," + forEach("g", "rows", "rows", `{"key":"make","system":"dir","action":"create","input":{"name":{"item":"nothing"}}}`): "nothing",
	} {
		task, err := contract.ParseOwnTask([]byte(teamsTask(steps)))
		if err != nil {
			t.Errorf("%s: %v", want, err)
			continue
		}
		if d, err := e.OwnDef(t.Context(), task); err != nil || d.Problem == nil || !strings.Contains(d.Problem.English(), want) {
			t.Errorf("%s: %v, %v", want, d.Problem, err)
		}
	}
}

func TestABlockPausesWhenTheFirstFail(t *testing.T) {
	rows := []any{}
	for i := range 12 {
		rows = append(rows, row(fmt.Sprintf("Team %d", i), ""))
	}
	w := newTeams(rows...)
	down := true
	w.stop = func(action string, _ map[string]any) string {
		if action == "create" && down {
			return "no room"
		}
		return ""
	}
	e, _, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+makeTeam))
	r := startPlan(t, e, planOwnTask(t, e, "x", Request{}))
	s := r.Plan.Systems[1]
	if r.State != RunPaused || r.Why == nil || s.Things.Counts[ThingFailed] < listGivesUp || s.Things.Counts[ThingWillMake] == 0 {
		t.Fatalf("%s, %v: %s", r.State, r.Why, counts(t, s))
	}
	lost := s.Things.Counts[ThingFailed]
	if l := lines(t, e, s, ThingFailed); l[0].Text != "dir: no room" {
		t.Errorf("why: %+v", l[0])
	}
	down = false
	if _, err := e.GoOn(context.Background(), r.ID); err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); r.State != RunFailed || len(w.groups) != 12-lost || r.Plan.Systems[1].Things.Counts[ThingMade] != 12-lost {
		t.Fatalf("%s: %s, %d groups", r.State, counts(t, r.Plan.Systems[1]), len(w.groups))
	}
	if _, err := e.GoOn(context.Background(), r.ID); !errors.Is(err, ErrNotPaused) {
		t.Errorf("went on with a finished run: %v", err)
	}
}

func TestAPausedRunIsGoneAfterADay(t *testing.T) {
	w := newTeams(row("a", ""), row("b", ""), row("c", ""), row("d", ""), row("e", ""), row("f", ""), row("g", ""), row("h", ""), row("i", ""), row("j", ""))
	w.stop = func(action string, _ map[string]any) string {
		if action == "create" {
			return "no room"
		}
		return ""
	}
	e, dir, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+makeTeam))
	r := startPlan(t, e, planOwnTask(t, e, "x", Request{}))
	planOwnTask(t, e, "x", Request{}) // a check nobody starts
	w.at(GoOnFor + time.Minute)
	if _, err := e.GoOn(context.Background(), r.ID); !errors.Is(err, ErrGoOnOver) {
		t.Fatalf("went on after a day: %v", err)
	}
	if err := e.Due(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r, _ = e.Get(r.ID); r.State != RunStopped || r.Plan.Systems[1].Things.Counts[ThingWillMake] != 0 || r.Plan.Systems[1].Things.Counts[ThingNotRun] == 0 {
		t.Fatalf("%s: %s", r.State, counts(t, r.Plan.Systems[1]))
	}
	folders := func() int {
		all, err := os.ReadDir(filepath.Join(dir, Dir, blocksDir))
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	if n := folders(); n != 2 {
		t.Fatalf("%d folders", n)
	}
	// The files are as old as this test, so the clock is moved past the time they are kept.
	w.at(time.Since(w.clock()) + checksKept + time.Hour)
	if r.Finished = w.clock(); e.save(r) != nil || e.Due(context.Background()) != nil || folders() != 1 {
		t.Fatalf("a check nobody started is still there: %d folders", folders())
	}
	w.at(UndoFor + time.Hour)
	if err := e.Due(context.Background()); err != nil || folders() != 0 {
		t.Errorf("%v, %d folders after the run is gone", err, folders())
	}
}

func TestARowIsNamedByItsNameOrItsID(t *testing.T) {
	for want, c := range map[string]struct {
		row map[string]any
		id  string
	}{
		"Ana Pop":         {map[string]any{"uid": "ana", "title": "Manager", "display_name": "Ana Pop"}, "uid"},
		"ana@example.org": {map[string]any{"uid": 1001.0, "dept": "Sales", "email": "ana@example.org"}, "uid"},
		"1001":            {map[string]any{"uid": 1001.0, "dept": "Sales", "title": "Manager"}, "uid"},
		"Manager":         {map[string]any{"uid": "", "dept": "Sales", "title": "Manager"}, "uid"},
		"Sales":           {map[string]any{"uid": "ana", "dept": "Sales"}, ""},
		"bo":              {map[string]any{"first": map[string]any{"uid": "bo", "dept": "Sales"}, "second": map[string]any{"login": "bo2"}}, "first.uid"},
	} {
		if got := rowName(c.row, c.id); got != want {
			t.Errorf("%v: %q, want %q", c.row, got, want)
		}
	}
}

func TestAThingHasTheNameAPersonWouldUse(t *testing.T) {
	for want, thing := range map[string]any{
		"ana":             "ana",
		"Ana Pop":         map[string]any{"id": 4.0, "Name": "Ana Pop"},
		"print-room":      map[string]any{"count": 1.0, "key": "print-room", "items": []any{map[string]any{"name": "x"}}},
		"ana@example.org": map[string]any{"row": 2.0, "values": map[string]any{"title": "Clerk", "email": "ana@example.org"}},
		"Broken door":     map[string]any{"number": 7.0, "title": "Broken door"},
		"2":               map[string]any{"row": 2.0, "values": map[string]any{"colour": "red"}},
	} {
		if got := thingName(thing); got != want {
			t.Errorf("%v is called %q, want %q", thing, got, want)
		}
	}
}

// A step has nothing under it for a thing that a value was wrong for. What the thing gave is read all the same.
func TestWhatAThingGaveWhenAStepCouldNotBePlanned(t *testing.T) {
	w := newTeams()
	w.rows = []any{map[string]any{"name": "Sales"}}
	e, _, _ := w.with(t, rowsStep+","+forEach("each", "rows", "rows", findTeam))
	b := planOwnTask(t, e, "x", Request{}).Blocks()[0].Things
	r, err := e.Thing(b.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range r.Plan.Systems {
		s.Steps = nil
	}
	if err := e.cfg.Store.saveThing(r, true); err != nil {
		t.Fatal(err)
	}
	seen, _, err := e.SeenThings(b.ID, ThingQuery{})
	if err != nil || len(seen) == 0 || len(seen[0].Outs) != 0 {
		t.Fatalf("%v %+v", err, seen)
	}
}
