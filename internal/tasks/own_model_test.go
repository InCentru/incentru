// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
)

const modelModule = `{"contract":1,"key":"llm","name":"The model","kind":"builtin","version":"1","language":10,
"actions":{"chat":{"title":"Ask","read_only":true,"input_schema":{"type":"object","properties":{"messages":{"type":"array","items":{"type":"object"}},"temperature":{"type":"number"},"response_format":{"type":"object"}},"required":["messages"]},
 "output_schema":{"type":"object","properties":{"content":{"type":"string"}}}}}}`

// askEach sorts each order by its sign-in name and notes the answer.
func askEach(ask, value, top string) string {
	return `{"version":2,"name":"Sort"` + top + `,"systems":{"shop":{"integration":"shop"},"model":{"integration":"llm"}},"steps":[` + plainList + `,
 {"key":"each","each":{"step":"find","list":"orders","steps":[
  {"key":"sort","system":"model","ask_model":{"question":"Which?","look_at":[{"name":"Login","value":{"item":"login"}}],` + ask + `}},
  {"key":"note","system":"shop","action":"note","input":{"id":{"item":"id"},"text":{"from":{"step":"sort","value":"` + value + `"}}}}]}}]}`
}

const chooseAB = `"choose":[{"value":"a"},{"value":"b"}]`

// said is what a model answers.
func said(sure bool, answer any) map[string]any {
	b, _ := json.Marshal(map[string]any{"sure": sure, "answer": answer})
	return map[string]any{"content": string(b), "finish_reason": "stop"}
}

// modelEngine is ownEngine with a model. answer gives what it says to the question of a login, the nth
// time it is asked about it.
func modelEngine(t *testing.T, files map[string]string, answer func(login string, n int) map[string]any) (*Engine, *fake) {
	t.Helper()
	st, _, _ := joiningStore(t)
	e, f := ownEngine(t, st, nil)
	m, err := contract.Parse([]byte(modelModule))
	if err != nil {
		t.Fatal(err)
	}
	conns, _ := e.cfg.Conns()
	conns = append(conns, Conn{Connection: local.Connection{ID: "c9", Name: "model", Connector: "llm", Config: map[string]any{"model": "invented"}}, C: fakeConn{m}})
	e.cfg.Conns = func() ([]Conn, error) { return conns, nil }
	e.cfg.ModelHere = func(Conn) bool { return true }
	for id, s := range files {
		saveOwn(t, e, id, s)
	}
	f.outs["list"] = peopleRows(person(1, "ana", "", ""), person(2, "ben", "", ""), person(3, "cleo", "", ""))
	asked := map[string]int{}
	f.outFor = func(action string) any {
		if action != "chat" {
			return nil
		}
		messages, _ := f.calls[len(f.calls)-1].input["messages"].([]any)
		var q modelQuestion
		_ = json.Unmarshal([]byte(messages[1].(map[string]any)["content"].(string)), &q)
		login, _ := q.Data[0].Value.(string)
		asked[login]++
		return answer(login, asked[login])
	}
	return e, f
}

func (f *fake) asked() (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c.action == "chat" {
			n++
		}
	}
	return n
}

// notes are the texts the run noted, by the order's number.
func (f *fake) notes() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]any{}
	for _, c := range f.calls {
		if c.action == "note" && !c.dry {
			out[c.input["id"].(string)] = c.input["text"]
		}
	}
	return out
}

func TestAModelAnswersOrIsNotSure(t *testing.T) {
	right := said(true, "a")
	for name, c := range map[string]struct {
		ben   func(n int) map[string]any
		asked int
		notes map[string]any
	}{
		"it fits": {func(int) map[string]any { return said(true, "b") }, 3, map[string]any{"1": "a", "2": "b", "3": "a"}},
		"it fits when asked again": {func(n int) map[string]any {
			if n == 1 {
				return said(true, "c")
			}
			return said(true, "b")
		}, 4, map[string]any{"1": "a", "2": "b", "3": "a"}},
		"outside the list": {func(int) map[string]any { return said(true, "c") }, 4, map[string]any{"1": "a", "3": "a"}},
		"other letters":    {func(int) map[string]any { return said(true, "B") }, 4, map[string]any{"1": "a", "3": "a"}},
		"not sure":         {func(int) map[string]any { return said(false, "b") }, 3, map[string]any{"1": "a", "3": "a"}},
		"no JSON":          {func(int) map[string]any { return map[string]any{"content": "It is b."} }, 4, map[string]any{"1": "a", "3": "a"}},
		"it calls a tool": {func(int) map[string]any {
			x := said(true, "b")
			x["tool_calls"] = []any{map[string]any{"function": map[string]any{"name": "note"}}}
			return x
		}, 4, map[string]any{"1": "a", "3": "a"}},
	} {
		e, f := modelEngine(t, map[string]string{"x": askEach(chooseAB, "answer", "")}, func(login string, n int) map[string]any {
			if login == "ben" {
				return c.ben(n)
			}
			return right
		})
		p := planOwnTask(t, e, "x", Request{})
		if f.asked() != c.asked || p.Questions == nil || p.Questions.Asked != c.asked {
			t.Errorf("%s: asked %d, counted %+v, not %d", name, f.asked(), p.Questions, c.asked)
		}
		unsure := 3 - len(c.notes)
		if got := p.Blocks()[0].Things.Counts[ThingUnsure]; got != unsure || p.Questions.Unsure != unsure {
			t.Errorf("%s: %d not sure, counted %+v", name, got, p.Questions)
		}
		r := startPlan(t, e, p)
		if r.State != RunDone || !reflect.DeepEqual(f.notes(), c.notes) || f.asked() != c.asked {
			t.Errorf("%s: %s, noted %v, asked %d", name, r.State, f.notes(), f.asked())
		}
	}
}

func TestTheFieldsAndTheTextOfAnAnswer(t *testing.T) {
	fields := `"fields":[{"key":"what","label":"What","kind":"text"},{"key":"due","label":"Due","kind":"date"},{"key":"n","label":"How many","kind":"number"},{"key":"ok","label":"Fine","kind":"yes_no"}]`
	for name, c := range map[string]struct {
		ask, value string
		answer     any
		want       any
	}{
		"a field":         {fields, "what", map[string]any{"what": " A lap\u200btop ", "due": "2026-05-01", "n": 2, "ok": true}, "A laptop"},
		"a date":          {fields, "due", map[string]any{"what": nil, "due": "2026-05-01", "n": nil, "ok": nil}, "2026-05-01"},
		"no such day":     {fields, "due", map[string]any{"due": "2026-02-30"}, nil},
		"a wrong number":  {fields, "what", map[string]any{"what": "x", "n": "two"}, nil},
		"a text":          {`"write":{"most":10}`, "answer", "Hello", "Hello"},
		"too long a text": {`"write":{"most":10}`, "answer", "Hello, Ana!", nil},
		"an empty text":   {`"write":{}`, "answer", " \u200b", nil},
	} {
		e, f := modelEngine(t, map[string]string{"x": askEach(c.ask, c.value, "")}, func(string, int) map[string]any { return said(true, c.answer) })
		startPlan(t, e, planOwnTask(t, e, "x", Request{}))
		if got := f.notes()["1"]; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: noted %#v, not %#v", name, got, c.want)
		}
	}
}

func TestTooManyQuestionsStopBeforeAnythingChanges(t *testing.T) {
	e, f := modelEngine(t, map[string]string{"x": askEach(chooseAB, "answer", `,"most_questions":2`)}, func(string, int) map[string]any { return said(true, "a") })
	p := planOwnTask(t, e, "x", Request{})
	if b := p.Blocked(); len(b) == 0 || !strings.Contains(b[0].English(), "more than 2 questions") {
		t.Fatalf("blocked: %v", b)
	}
	if f.asked() > 2 || len(f.notes()) > 0 {
		t.Errorf("asked %d, noted %v", f.asked(), f.notes())
	}
}

func TestTheSamePlanAsksNothingAgain(t *testing.T) {
	e, f := modelEngine(t, map[string]string{"x": askEach(chooseAB, "answer", "")}, func(login string, n int) map[string]any {
		if n > 1 {
			return said(true, "b") // it would say something else now
		}
		return said(login != "ben", "a")
	})
	first := planOwnTask(t, e, "x", Request{})
	again := planOwnTask(t, e, "x", Request{})
	if f.asked() != 3 || again.Bound() != first.Bound() || !reflect.DeepEqual(again.Questions, first.Questions) {
		t.Fatalf("asked %d, %+v and %+v, the same: %v", f.asked(), first.Questions, again.Questions, again.Bound() == first.Bound())
	}
	f.mu.Lock()
	f.now = f.now.Add(answersFor + time.Hour)
	f.mu.Unlock()
	if planOwnTask(t, e, "x", Request{}); f.asked() != 6 {
		t.Errorf("an old answer counts: asked %d", f.asked())
	}
}

func TestOnlyALookAtTheAnswersAsks(t *testing.T) {
	file := askEach(chooseAB, "answer", "")
	e, f := modelEngine(t, map[string]string{"x": file}, func(string, int) map[string]any { return said(true, "a") })
	task, err := contract.ParseOwnTask([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	of := ExampleOf{Step: "note", Value: contract.OwnValue{Text: "It is {steps.sort.answer}"}}
	if _, err := e.Examples(ctx, task, of); err != nil || f.asked() != 0 {
		t.Fatalf("an example asked %d: %v", f.asked(), err)
	}
	x, err := e.LookAnswers(ctx, task, AnswersAsk{Step: "sort", N: 2})
	if err != nil || f.asked() != 2 || x.Of != 3 || len(x.Rows) != 2 || x.Rows[0].Out["answer"] != "a" || x.Questions == nil || x.Questions.Asked != 2 {
		t.Fatalf("asked %d: %+v %v", f.asked(), x, err)
	}
	if got, err := e.Examples(ctx, task, of); err != nil || f.asked() != 2 || !strings.Contains(mustRaw(got), "It is a") {
		t.Errorf("the answer that is there is not used: asked %d, %s %v", f.asked(), mustRaw(got), err)
	}
	if planOwnTask(t, e, "x", Request{}); f.asked() != 3 {
		t.Errorf("the check asked again: %d", f.asked())
	}
	if len(f.notes()) > 0 {
		t.Errorf("a look noted %v", f.notes())
	}
}

func mustRaw(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestATaskThatAsksAModelIsForThePerson(t *testing.T) {
	after := strings.Replace(askEach(chooseAB, "answer", ""), `"steps":[`+plainList, `"steps":[{"key":"made","system":"shop","action":"note","input":{"id":{"always":"9"}}},`+plainList, 1)
	after = strings.Replace(after, `"value":{"item":"login"}`, `"value":{"from":{"step":"made","value":"text"}}`, 1)
	e, f := modelEngine(t, map[string]string{"x": askEach(chooseAB, "answer", ""), "after": after}, func(string, int) map[string]any { return said(true, "a") })
	ctx := context.Background()
	if _, err := e.Plan(ctx, PrefixOwn+"x", Request{Seen: func(string, any) any { return nil }}, nil); err == nil {
		t.Error("it is planned for an AI tool")
	}
	if d, err := e.Def(ctx, PrefixOwn+"x"); err != nil || d.ListOffered() {
		t.Errorf("it is offered for a list: %v", err)
	}
	if d, err := e.Def(ctx, PrefixOwn+"after"); err != nil || d.Problem == nil {
		t.Errorf("a question about what a change gives is taken: %v", err)
	}
	if f.asked() != 0 {
		t.Errorf("asked %d", f.asked())
	}
}

func TestAModelElsewhereNeedsToKnowWhatItMaySee(t *testing.T) {
	e, f := modelEngine(t, map[string]string{"x": askEach(chooseAB, "answer", "")}, func(string, int) map[string]any { return said(true, "a") })
	e.cfg.ModelHere = nil // the connection has no address, so it could be anywhere
	p := planOwnTask(t, e, "x", Request{})
	if f.asked() != 0 || p.Blocks()[0].Things.Counts[ThingWrong] != 3 {
		t.Errorf("asked %d: %v", f.asked(), p.Blocks()[0].Things.Counts)
	}
}
