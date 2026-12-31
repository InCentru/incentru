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
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const ownModule = `{"contract":1,"key":"KEY","name":"Example KEY","kind":"builtin","version":"1","language":10,
"index":{"kinds":[{"kind":"person","label":"People","action":"list","rows":"out.people","fields":{"id":"row.id","title":"row.name"}}]},
"actions":{
  "list":{"title":"List orders","read_only":true,"input_schema":{"type":"object","properties":{"status":{"type":"string"},"scope":{"type":"string","default":"every"}}},
     "output_schema":{"type":"object","properties":{"orders":{"type":"array","items":{"type":"object","properties":{"id":{"type":"integer","title":"Number"},"by":{"type":"object","properties":{"email":{"type":"string"}}},"login":{"type":"string","title":"Sign-in name"},"created":{"type":"string"},"total":{"type":"string"},"tags":{"type":"array","items":{"type":"string"}}}}}}}},
  "note":{"title":"Add a note","undo":"unnote","input_schema":{"type":"object","properties":{"id":{"type":"string"},"text":{"type":"string","x-long":true}},"required":["id"]},
     "output_schema":{"type":"object","properties":{"id":{"type":"string"},"text":{"type":"string"}}}},
  "unnote":{"title":"Remove a note"},
  "send":{"title":"Send a message","undo":"unsend","input_schema":{"type":"object","properties":{
     "to":{"type":"array","items":{"type":"string"}},"text":{"type":"string"},"body_html":{"type":"string"},"data":{"type":"object"}},"required":["text"]}},
  "unsend":{"title":"Take a message back"},
  "off":{"title":"Turn off","input_schema":{"type":"object","properties":{"who":{"type":"string","x-kind":"person"}},"required":["who"]}},
  "reset":{"title":"Reset a password","undo":false,"input_schema":{"type":"object","properties":{"who":{"type":"string"},"password":{"type":"string"}},"required":["who","password"]}}
},
"tasks":[{"key":"tidy","title":"Tidy up","inputs":[{"key":"id","label":"Which","type":"text","required":true}],"steps":[
  {"key":"note","title":"Note it","action":"note","input":{"id":"input.id"}},
  {"key":"tell","title":"Tell","action":"send","optional":true,"input":{"text":"input.id"}}]}]}`

// ownEngine has the systems shop and desk, and the own tasks given as files.
func ownEngine(t *testing.T, st *Store, files map[string]string) (*Engine, *fake) {
	t.Helper()
	e, f := newEngine(t, st)
	var conns []Conn
	var snaps []*index.Snapshot
	for _, c := range [][2]string{{"c1", "shop"}, {"c2", "desk"}} {
		m, err := contract.Parse([]byte(strings.ReplaceAll(ownModule, "KEY", c[1])))
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, Conn{Connection: local.Connection{ID: c[0], Name: c[1], Connector: c[1]}, C: fakeConn{m}})
		snaps = append(snaps, &index.Snapshot{Conn: c[0], ConnName: c[1], Connector: c[1],
			Accounts: []index.Account{{ID: "5", Name: "Mei Chen", Email: "mei@example.org"}}})
	}
	s := index.NewSearcher(snaps, nil)
	e.cfg.Conns = func() ([]Conn, error) { return conns, nil }
	e.cfg.Index = func(context.Context) (*index.Searcher, error) { return s, nil }
	f.outs = map[string]any{"list": map[string]any{"orders": []any{
		map[string]any{"id": 12345678, "by": map[string]any{"id": 5, "email": "mei@example.org"}}, map[string]any{"id": 9}},
		"title": `{"a":1}`, "none": []any{}},
		"note": map[string]any{"id": "n1", "text": "noted"}}
	e.cfg.Own = NewOwnStore(t.TempDir(), nil)
	for id, s := range files {
		saveOwn(t, e, id, s)
	}
	return e, f
}

func saveOwn(t *testing.T, e *Engine, id, file string) {
	t.Helper()
	task, err := contract.ParseOwnTask([]byte(file))
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	task.ID = id
	if _, err := e.cfg.Own.Save(task); err != nil {
		t.Fatal(err)
	}
}

// own is a task's file with the systems shop and desk and the steps.
func own(inputs, steps string) string {
	systems := []string{}
	for _, k := range []string{"shop", "desk"} {
		if strings.Contains(steps, `"`+k+`"`) {
			systems = append(systems, `"`+k+`":{"integration":"`+k+`"}`)
		}
	}
	return `{"name":"Friday clean-up","systems":{` + strings.Join(systems, ",") + `},"inputs":[` + inputs + `],"steps":[` + steps + `]}`
}

const (
	askText  = `{"key":"text","label":"What to write?","type":"long_text"}`
	listStep = `{"key":"find","system":"shop","action":"list","input":{"status":{"always":"on-hold"}}}`
	noteStep = `{"key":"note","system":"shop","action":"note","input":{"id":{"from":{"step":"find","value":"orders.id"}},"text":{"ask":"text"}}}`
	sendStep = `{"key":"tell","system":"desk","action":"send","optional":true,"input":{"text":{"from":{"step":"note","value":"text"}}}}`
)

func planOwnTask(t *testing.T, e *Engine, id string, req Request) *Plan {
	t.Helper()
	p, err := e.Plan(context.Background(), PrefixOwn+id, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func startPlan(t *testing.T, e *Engine, p *Plan) *Run {
	t.Helper()
	r, err := e.Start(context.Background(), p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return wait(t, e, r.ID)
}

func TestAnOwnTaskRunsItsStepsInOrderAndIsUndone(t *testing.T) {
	e, f := ownEngine(t, nil, map[string]string{"clean": own(askText, listStep+","+noteStep+","+sendStep)})
	ctx := context.Background()
	d, err := e.Def(ctx, "own:clean")
	if err != nil || d.Problem != nil || len(d.Inputs) != 1 || d.Inputs[0].Label != "What to write?" || len(d.Parts) != 3 || d.Many() != "" {
		t.Fatalf("def: %v %+v", err, d)
	}
	p := planOwnTask(t, e, "clean", Request{Inputs: map[string]any{"text": "call back"}})
	if got := p.Summary(); got != "2 changes in 2 systems" {
		t.Fatalf("summary: %s", got)
	}
	if n := p.Systems[1].Steps[0]; n.ID != "shop@note/run" || n.Later || n.Items[0].Input["id"] != "12345678" || n.Items[0].Input["text"] != "call back" {
		t.Fatalf("a step that uses what a read found: %+v", n.Items[0])
	}
	if s := p.Systems[2]; !s.Later || !s.Steps[0].Later || s.Given[0].Title != "Add a note" || s.Given[0].Conn != "shop" {
		t.Fatalf("a step that uses what a change gives: %+v", s)
	}
	if len(f.changes()) != 0 {
		t.Fatalf("planning changed something: %v", f.changes())
	}
	r := startPlan(t, e, p)
	want := []string{`note {"id":"12345678","text":"call back"}`, `send {"text":"noted"}`}
	if r.State != RunDone || !slices.Equal(f.changes(), want) {
		t.Fatalf("%s: %v", r.State, f.changes())
	}
	if _, r, err = e.Undo(ctx, r.ID, nil, false); err != nil || r.State != RunUndone {
		t.Fatalf("undo: %v %s", err, r.State)
	}
	if got := f.changes()[2:]; len(got) != 2 || !strings.HasPrefix(got[0], "unsend") || !strings.HasPrefix(got[1], "unnote") {
		t.Fatalf("undone in the wrong order: %v", got)
	}
}

func TestAnOwnTasksStepIsLeftOut(t *testing.T) {
	none := strings.Replace(noteStep, "orders.id", "none.id", 1)
	e, f := ownEngine(t, nil, map[string]string{
		"off":  own(askText, listStep+","+noteStep+","+sendStep),
		"none": own(askText, listStep+","+none+","+strings.Replace(sendStep, `"from":{"step":"note","value":"text"}`, `"always":"done"`, 1)),
	})
	r := startPlan(t, e, planOwnTask(t, e, "off", Request{Steps: map[string]bool{"@tell": false, "@note": false}}))
	if got := f.changes(); r.State != RunDone || len(got) != 1 || !strings.HasPrefix(got[0], "note") {
		t.Fatalf("a stage turned off ran, or one that is not optional did not: %v", got)
	}
	p := planOwnTask(t, e, "none", Request{})
	if s := p.Systems[1]; s.LeftOut == nil || s.LeftOut.English() != "Nothing came from List orders." || len(p.Blocked()) > 0 {
		t.Fatalf("a step nothing was found for: %+v", s)
	}
	if r := startPlan(t, e, p); r.State != RunDone || f.changes()[1] != `send {"text":"done"}` {
		t.Fatalf("%s: %v", r.State, f.changes())
	}
}

func TestAReadAfterAChangeInItsSystemWaitsForIt(t *testing.T) {
	first := `{"key":"first","system":"shop","action":"note","input":{"id":{"always":"1"}}}`
	e, f := ownEngine(t, nil, map[string]string{"after": own("", first+","+listStep+","+
		strings.Replace(noteStep, `,"text":{"ask":"text"}`, "", 1)+`,{"key":"other","system":"desk","action":"list"}`)})
	p := planOwnTask(t, e, "after", Request{})
	if !p.Systems[1].Steps[0].Later || !p.Systems[2].Later || p.Systems[3].Steps[0].State != StateRead {
		t.Fatalf("plan: %+v %+v %+v", p.Systems[1].Steps[0], p.Systems[2], p.Systems[3].Steps[0])
	}
	if r := startPlan(t, e, p); r.State != RunDone || f.changes()[1] != `note {"id":"12345678"}` {
		t.Fatalf("%s: %v", r.State, f.changes())
	}
}

func TestAFailureEndsAnOwnTask(t *testing.T) {
	e, f := ownEngine(t, nil, map[string]string{"clean": own(askText, listStep+","+noteStep+","+
		`{"key":"tell","system":"desk","action":"send","input":{"text":{"always":"x"}}}`)})
	p := planOwnTask(t, e, "clean", Request{})
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if task.GetInvoke().GetAction() == "note" {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Message: "refused"}}}}, ""
		}
		return f.run(ctx, task)
	}
	r := startPlan(t, e, p)
	if r.State != RunFailed || r.Plan.Systems[2].Steps[0].State != StateSkipped || len(f.changes()) != 0 {
		t.Fatalf("%s %s: %v", r.State, r.Plan.Systems[2].Steps[0].State, f.changes())
	}
}

func TestAReadThatFailsBlocksWhatNeedsIt(t *testing.T) {
	e, f := ownEngine(t, nil, map[string]string{"clean": own(askText, listStep+","+noteStep)})
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		if task.GetInvoke().GetAction() == "list" {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Message: "refused"}}}}, ""
		}
		return f.run(ctx, task)
	}
	p := planOwnTask(t, e, "clean", Request{})
	if b := p.Blocked(); len(b) != 1 || !strings.Contains(b[0].English(), "List orders could not be read in shop") {
		t.Fatalf("blocked: %+v", b)
	}
	if _, err := e.Start(context.Background(), p.ID, By{}, time.Time{}); !errors.Is(err, ErrBlocked) {
		t.Fatalf("start: %v", err)
	}
}

func TestADryRunProblemAfterAChangeInTheSameSystemDoesNotStopAnOwnTask(t *testing.T) {
	const note = `{"key":"note","system":"shop","action":"note","input":{"id":{"always":"1"}}}`
	for system, stopped := range map[string]bool{"shop": false, "desk": true} {
		e, f := ownEngine(t, nil, map[string]string{"tell": own("", note+`,{"key":"tell","system":"`+system+`","action":"send","input":{"text":{"always":"hello"}}}`)})
		f.outs["send"] = map[string]any{"problems": []string{"There is no such note."}}
		p := planOwnTask(t, e, "tell", Request{})
		if len(p.Systems[1].Steps[0].Items[0].Problems) != 1 {
			t.Fatalf("%s: the dry run found nothing", system)
		}
		if b := p.Blocked(); (len(b) > 0) != stopped {
			t.Fatalf("%s: blocked %v", system, b)
		}
	}
}

func TestAScheduledOwnTaskBindsWhatIsFoundLater(t *testing.T) {
	st, _, _ := joiningStore(t)
	files := map[string]string{"clean": own(askText, listStep+","+noteStep+","+sendStep)}
	e, f := ownEngine(t, st, files)
	schedule := func() *Run {
		// An AI tool asked for it, and is gone when it runs.
		seen := func(_ string, out any) any { return out }
		p := planOwnTask(t, e, "clean", Request{Inputs: map[string]any{"text": "hello"}, Seen: seen})
		r, err := e.Start(context.Background(), p.ID, By{}, f.now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	later := func(e *Engine, f *fake, r *Run) *Run {
		f.mu.Lock()
		f.now = r.At
		f.mu.Unlock()
		if err := e.Due(context.Background()); err != nil {
			t.Fatal(err)
		}
		return wait(t, e, r.ID)
	}
	r := schedule()
	again, f2 := ownEngine(t, st, files)
	if r = later(again, f2, r); r.State != RunDone || len(f2.changes()) != 2 || f2.changes()[1] != `send {"text":"noted"}` {
		t.Fatalf("%s: %v", r.State, f2.changes())
	}
	// The own task is a list of what to run; deleting it later does not touch a planned run. A
	// system whose action is gone does.
	r = schedule()
	gone, f3 := ownEngine(t, st, nil)
	conns, _ := gone.conns(t.Context())
	delete(conns[0].Module().Actions, "send")
	conns[0].C = without{conns[0].C, "send"}
	gone.cfg.Conns = func() ([]Conn, error) { return conns, nil }
	r = later(gone, f3, r)
	last := r.Plan.Systems[2].Steps[0]
	if r.State != RunFailed || last.Items[0].Note.English() != "The task changed since it was planned." || len(f3.changes()) != 1 {
		t.Fatalf("%s %+v: %v", r.State, last, f3.changes())
	}
}

func TestAnOwnTasksTextsStayText(t *testing.T) {
	e, _ := ownEngine(t, nil, map[string]string{"text": own("", listStep+
		`,{"key":"note","system":"shop","action":"note","input":{"id":{"always":"input.id"},"text":{"from":{"step":"find","value":"title"}}}}`+
		`,{"key":"tell","system":"desk","action":"send","input":{"text":{"always":"1 + 1"},"data":{"from":{"step":"find","value":"title"}},"to":{"from":{"step":"find","value":"orders.id","take":"all"}}}}`)})
	p := planOwnTask(t, e, "text", Request{})
	in := p.Systems[1].Steps[0].Items[0].Input
	if in["id"] != "input.id" || in["text"] != `{"a":1}` {
		t.Fatalf("note: %v", in)
	}
	in = p.Systems[2].Steps[0].Items[0].Input
	if raw, _ := json.Marshal(in); string(raw) != `{"data":"{\"a\":1}","text":"1 + 1","to":["12345678","9"]}` {
		t.Fatalf("send: %s", raw)
	}
}

func TestAPersonGoesToAnotherSystemOnlyByEmail(t *testing.T) {
	off := `{"key":"off","system":"desk","action":"off","input":{"who":{"from":{"step":"find","value":"PATH"}}}}`
	at := func(path, system string) string {
		return own("", listStep+","+strings.Replace(strings.Replace(off, "PATH", path, 1), "desk", system, 1))
	}
	e, f := ownEngine(t, nil, map[string]string{"id": at("orders.by.id", "desk"), "same": at("orders.by.id", "shop"),
		"email": at("orders.by.email", "desk"), "fake": at("orders.email_id", "desk")})
	d, err := e.Def(context.Background(), "own:id")
	if err != nil || d.Problem == nil || !strings.Contains(d.Problem.English(), "only a person's email address") {
		t.Fatalf("an id from another system: %v %+v", err, d.Problem)
	}
	var problem *ProblemError
	if _, err := e.Plan(context.Background(), "own:id", Request{}, nil); !errors.As(err, &problem) {
		t.Fatalf("a task with a problem was planned: %v", err)
	}
	for _, id := range []string{"same", "email"} {
		p := planOwnTask(t, e, id, Request{})
		if got := p.Systems[1].Steps[0]; len(got.Items) != 1 || got.Items[0].Input["who"] != "mei@example.org" {
			t.Fatalf("%s: %+v %v", id, got, p.Systems[1].LeftOut)
		}
	}
	f.outs["list"].(map[string]any)["orders"] = []any{map[string]any{"email_id": 5}}
	if b := planOwnTask(t, e, "fake", Request{}).Blocked(); len(b) != 1 || !strings.Contains(b[0].English(), "not an email address") {
		t.Fatalf("an id under an email's name: %+v", b)
	}
}

func TestAnOwnTaskIsCheckedAgainstTheSystems(t *testing.T) {
	e, _ := ownEngine(t, nil, nil)
	for _, c := range []struct{ name, inputs, steps, want string }{
		{"a required detail", "", `{"key":"a","system":"shop","action":"note"}`, "Fill in Id."},
		{"a detail that is not there", "", `{"key":"a","system":"shop","action":"list","input":{"x":{"always":"1"}}}`, "does not take x"},
		{"an action that is not there", "", `{"key":"a","system":"shop","action":"wipe"}`, "shop has no wipe"},
		{"a kept password", "", `{"key":"a","system":"shop","action":"reset","input":{"who":{"always":"mei"},"password":{"always":"x"}}}`, "is a password"},
		{"a question of another type", `{"key":"n","label":"How many","type":"number"}`,
			`{"key":"a","system":"shop","action":"note","input":{"id":{"ask":"n"}}}`, "does not ask for what Id takes"},
		{"a text for a person and a text", `{"key":"n","label":"Who","type":"text"}`,
			`{"key":"a","system":"shop","action":"off","input":{"who":{"ask":"n"}}},{"key":"b","system":"shop","action":"note","input":{"id":{"ask":"n"}}}`, "already fills in something of another kind: ask for Id with an input of its own"},
		{"all values for one", "", listStep + `,{"key":"a","system":"shop","action":"note","input":{"id":{"from":{"step":"find","value":"orders.id","take":"all"}}}}`, "takes one value"},
		{"making accounts", "", `{"key":"a","recipe":"someone_joining"}`, "No system here has"},
	} {
		task, err := contract.ParseOwnTask([]byte(own(c.inputs, c.steps)))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		d, err := e.OwnDef(t.Context(), task)
		if err != nil || d.Problem == nil || !strings.Contains(d.Problem.English(), c.want) {
			t.Errorf("%s: %v %+v", c.name, err, d.Problem)
		}
	}
	task, _ := contract.ParseOwnTask([]byte(own("", listStep)))
	task.Systems["shop"] = contract.OwnSystem{Integration: "shop", ID: "old", Name: "Old shop"}
	if d, _ := e.OwnDef(t.Context(), task); d.Problem == nil {
		t.Error("a task made for a system that is gone took another one")
	}
}

func TestChoicesInsideAStep(t *testing.T) {
	step := `{"key":"a","system":"shop","task":"tidy","choices":{"shop/tell":false},"input":{"id":{"always":"7"}}}`
	e, f := ownEngine(t, nil, map[string]string{"tidy": own("", step)})
	if startPlan(t, e, planOwnTask(t, e, "tidy", Request{})); len(f.changes()) != 1 {
		t.Fatalf("a step turned off in the task ran: %v", f.changes())
	}
	if startPlan(t, e, planOwnTask(t, e, "tidy", Request{Steps: map[string]bool{"shop@a/tell": true}})); len(f.changes()) != 3 {
		t.Fatalf("the person could not turn it on again: %v", f.changes())
	}
	task, _ := contract.ParseOwnTask([]byte(own("", strings.Replace(step, "shop/tell", "shop/note", 1))))
	if d, _ := e.OwnDef(t.Context(), task); d.Problem == nil || !strings.Contains(d.Problem.English(), "no step note to choose") {
		t.Fatalf("a step that always runs was turned off: %+v", d.Problem)
	}
}

func TestBindingCoversWhatIsWorkedOutLater(t *testing.T) {
	last := `{"key":"tell","system":"desk","action":"send","input":{"text":{"from":{"step":"note","value":"text"}},"to":{"always":["a"]}}}`
	steps := listStep + "," + noteStep + "," + last
	e, _ := ownEngine(t, nil, map[string]string{"a": own(askText, steps), "b": own(askText, strings.Replace(steps, `["a"]`, `["b"]`, 1)),
		"c": own(askText, strings.Replace(steps, `"value":"text"`, `"value":"id"`, 1))})
	binding := func(id string) string {
		raw, _ := json.Marshal(planOwnTask(t, e, id, Request{}).Binding())
		return string(raw)
	}
	if a := binding("a"); a != binding("a") || a == binding("b") || a == binding("c") {
		t.Fatal("two plans that send different things have the same binding")
	}
}

func TestBindingCoversAReadThatWaitsForAChange(t *testing.T) {
	ask := `{"key":"which","label":"Which orders?","type":"text"%s}`
	steps := `{"key":"first","system":"shop","action":"note","input":{"id":{"always":"1"}}},` +
		`{"key":"find","system":"shop","action":"list","input":{"status":%s}},` +
		`{"key":"tell","system":"desk","action":"send","input":{"text":{"from":{"step":"find","value":"title"}}}}`
	always := func(status string) string { return own("", fmt.Sprintf(steps, `{"always":"`+status+`"}`)) }
	asked := func(preset string) string {
		return own(fmt.Sprintf(ask, `,"default":"`+preset+`"`), fmt.Sprintf(steps, `{"ask":"which"}`))
	}
	e, _ := ownEngine(t, nil, map[string]string{"a": always("on-hold"), "b": always("paid"), "c": asked("on-hold"), "d": asked("paid")})
	binding := func(id string) string {
		raw, _ := json.Marshal(planOwnTask(t, e, id, Request{}).Binding())
		return string(raw)
	}
	if a := binding("a"); a != binding("a") || a == binding("b") {
		t.Fatal("a read that waits for a change looks for something else, with the same binding")
	}
	if binding("c") == binding("d") {
		t.Fatal("a read that waits for a change is asked for something else, with the same binding")
	}
}

func TestAnOwnTasksPasswordIsAskedForAndNotKept(t *testing.T) {
	st, dir, env := joiningStore(t)
	ask := `{"key":"pw","label":"New password","type":"password"}`
	e, f := ownEngine(t, st, map[string]string{"reset": own(ask, listStep+
		`,{"key":"note","system":"shop","action":"note","input":{"id":{"always":"1"}}}`+
		`,{"key":"a","system":"desk","action":"reset","input":{"who":{"from":{"step":"note","value":"id"}},"password":{"ask":"pw"}}}`)})
	p := planOwnTask(t, e, "reset", Request{Inputs: map[string]any{"pw": "Tulip-77"}})
	r := startPlan(t, e, p)
	if got := f.changes(); r.State != RunDone || got[1] != `reset {"password":"Tulip-77","who":"n1"}` {
		t.Fatalf("%s: %v", r.State, got)
	}
	b, err := os.ReadFile(filepath.Join(dir, Dir, "runs", r.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, plain, err := env.Get(strings.TrimSpace(string(b))); err != nil || strings.Contains(plain, "Tulip") {
		t.Fatalf("the password is kept: %v", err)
	}
}

func TestOwnTasksWrittenAsFiles(t *testing.T) {
	e, _ := ownEngine(t, nil, map[string]string{"mine": own("", listStep)})
	dir := t.TempDir()
	e.cfg.Own.Files = []string{dir}
	for name, s := range map[string]string{"team.json": own("", listStep), "mine.json": own("", listStep), "bad.json": `{"name":"Bad","run":"x"}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]OwnFile{}
	for _, f := range e.cfg.Own.List() {
		files[f.Task.ID] = f
	}
	if len(files) != 3 || files["mine"].Path != "" || files["team"].Path == "" || files["bad"].Problem == "" {
		t.Fatalf("files: %+v", files)
	}
	if err := e.cfg.Own.Delete("team"); !errors.Is(err, ErrFromFile) {
		t.Fatalf("delete: %v", err)
	}
	if _, err := e.cfg.Own.Save(files["team"].Task); !errors.Is(err, ErrFromFile) {
		t.Fatalf("save: %v", err)
	}
	if err := e.cfg.Own.Delete("../../x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a path as an id: %v", err)
	}
	if err := e.cfg.Own.Delete("mine"); err != nil {
		t.Fatal(err)
	}
	task := files["team"].Task
	task.ID, task.Name = "", "Ședință: Friday!"
	if task, err := e.cfg.Own.Save(task); err != nil || !strings.HasPrefix(task.ID, "task-") {
		t.Fatalf("%v %q", err, task.ID)
	}
}

// without is a connector that no longer has an action.
type without struct {
	connector.Connector
	action string
}

func (w without) Manifest() connector.Manifest {
	m := w.Connector.Manifest()
	m.Actions = slices.DeleteFunc(m.Actions, func(a connector.Action) bool { return a.Key == w.action })
	return m
}
func (w without) Module() *contract.Module { return connector.ModuleOf(w.Connector) }

// A search that finds everything when it is given nothing must not run in place of the one that was
// asked for: what it finds may be deleted by the next step.
func TestARequiredQuestionIsNotAnsweredByTheActionsDefault(t *testing.T) {
	const step = `{"key":"find","system":"shop","action":"list","input":{"scope":{"ask":"scope"}}}`
	e, f := ownEngine(t, nil, map[string]string{
		"required": own(`{"key":"scope","label":"Which orders","type":"text","required":true}`, step),
		"preset":   own(`{"key":"scope","label":"Which orders","type":"text","required":true,"default":"open"}`, step),
		"optional": own(`{"key":"scope","label":"Which orders","type":"text"}`, step),
	})
	for _, given := range []map[string]any{nil, {"scope": ""}} {
		if _, err := e.Plan(context.Background(), PrefixOwn+"required", Request{Inputs: given}, nil); err == nil || err.Error() != "Fill in Which orders." {
			t.Errorf("given %v: %v", given, err)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("the search ran: %+v", f.calls)
	}
	for id, want := range map[string]string{"preset": "open", "optional": "every"} {
		if got := planOwnTask(t, e, id, Request{}).Inputs["scope"]; got != want {
			t.Errorf("%s: %v, want %s", id, got, want)
		}
	}
}

func TestAPersonIsPickedFromTheOneSystemThatUsesTheAnswer(t *testing.T) {
	step := func(system string, input map[string]contract.OwnValue) Stage {
		return Stage{Input: input, Def: Def{Parts: []Part{{Conn: Conn{ID: system, Name: system}}},
			Inputs: []contract.TaskInput{{Key: "who", Type: index.KindPerson}, {Key: "email", Type: "text"}}}}
	}
	person := func(system, ask string) Stage {
		return step(system, map[string]contract.OwnValue{"who": {Ask: ask}})
	}
	email := func(system string) Stage {
		return step(system, map[string]contract.OwnValue{"email": {Formula: "ask.person"}})
	}
	own := func(stages ...Stage) Def { return Def{Own: &contract.OwnTask{}, Stages: stages} }
	read := func(name string) *index.Snapshot {
		return &index.Snapshot{Conn: name, ConnName: name, Accounts: []index.Account{{ID: "1"}}}
	}
	s := &index.Searcher{Snaps: []*index.Snapshot{read("helpdesk"), read("shop"), {Conn: "mail", ConnName: "mail"}}}
	for name, tc := range map[string]struct {
		def  Def
		want string
	}{
		"one system":                         {own(person("helpdesk", "person"), person("shop", "other"), person("helpdesk", "person")), "helpdesk"},
		"several systems":                    {own(person("helpdesk", "person"), Stage{Block: []Stage{person("shop", "person")}}), ""},
		"as text in another system":          {own(person("helpdesk", "person"), email("shop")), ""},
		"only as text":                       {own(email("helpdesk")), ""},
		"no list of people":                  {own(person("mail", "person")), ""},
		"never listed":                       {own(person("wiki", "person")), ""},
		"a system's own task":                {Def{Parts: person("helpdesk", "").Def.Parts}, "helpdesk"},
		"a ready-made task on several":       {Def{Parts: append(person("helpdesk", "").Def.Parts, person("shop", "").Def.Parts...)}, ""},
		"an action without a list of people": {Def{Parts: person("mail", "").Def.Parts}, ""},
	} {
		if got := tc.def.PersonPicksFrom("person", s); got != tc.want {
			t.Errorf("%s: picks from %q, want %q", name, got, tc.want)
		}
	}
	if got := own(person("helpdesk", "person")).PersonPicksFrom("person", nil); got != "" {
		t.Errorf("without an index: picks from %q, want any system", got)
	}
}
