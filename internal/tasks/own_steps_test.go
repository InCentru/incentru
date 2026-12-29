// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/values"
)

// own2 is own for a task of version 2.
func own2(inputs, steps string) string {
	return strings.Replace(own(inputs, steps), `{"name"`, `{"version":2,"name"`, 1)
}

// peopleRows is what the action list of the test module gives in these tests.
func peopleRows(rows ...map[string]any) map[string]any {
	list := make([]any, len(rows))
	for i, r := range rows {
		list[i] = r
	}
	return map[string]any{"orders": list}
}

func person(id int, login, mail string, total any) map[string]any {
	return map[string]any{"id": float64(id), "login": login, "by": map[string]any{"email": mail}, "total": total}
}

const plainList = `{"key":"find","system":"shop","action":"list"}`

func TestATextAndAFormulaFillInADetail(t *testing.T) {
	e, f := ownEngine(t, nil, map[string]string{"x": own2(`{"key":"day","label":"Day","type":"date"}`, plainList+`,
	 {"key":"note","system":"shop","action":"note","input":{"id":{"formula":"plain(lower(steps.find.orders[0].login)) + '-' + ask.day"},
	   "text":{"text":"{{on}} {ask.day}: {steps.find.orders.login}"}}},
	 {"key":"tell","system":"desk","action":"send","input":{"text":{"text":"done {steps.note.id}"},"to":{"formula":"steps.find.orders.map(o, o.by.email)"}}}`)})
	f.outs["list"] = peopleRows(person(1, "Ștefan", "stefan@example.org", "1"))
	p := planOwnTask(t, e, "x", Request{Inputs: map[string]any{"day": "2026-05-01"}})
	if in := p.Systems[1].Steps[0].Items[0].Input; in["id"] != "stefan-2026-05-01" || in["text"] != "{on} 2026-05-01: Ștefan" {
		t.Fatalf("input: %v", in)
	}
	if s := p.Systems[2]; !s.Later || !reflect.DeepEqual(s.Known["to"], []any{"stefan@example.org"}) {
		t.Fatalf("a text over what a change gives waits: %+v", s)
	}
	r := startPlan(t, e, p)
	if in := r.Plan.Systems[2].Steps[0].Items[0].Input; r.State != RunDone || in["text"] != "done n1" {
		t.Fatalf("%s: %v", r.State, in)
	}
}

func TestATextWithoutOneValue(t *testing.T) {
	step := func(input string) string {
		return own2("", plainList+`,{"key":"note","system":"shop","action":"note","input":{"id":`+input+`}}`)
	}
	e, f := ownEngine(t, nil, map[string]string{
		"two":   step(`{"text":"{steps.find.orders.login}"}`),
		"from":  step(`{"from":{"step":"find","value":"orders.login"}}`),
		"first": step(`{"from":{"step":"find","value":"orders.login","take":"first"}}`),
		"gone":  step(`{"text":"a{steps.find.orders.created}"}`),
		"zero":  step(`{"formula":"1 / size(steps.find.orders[0].tags)"}`),
		"none":  step(`{"text":"{steps.find.orders.created}"}`)})
	f.outs["list"] = peopleRows(person(1, "ana", "ana@example.org", "1"), person(2, "ben", "ben@example.org", "2"))
	for id, want := range map[string]string{
		"two": "several values of Login", "from": "several values of Login", "zero": "divides by zero", "none": "nothing for Id"} {
		if b := planOwnTask(t, e, id, Request{}).Blocked(); len(b) != 1 || !strings.Contains(b[0].English(), want) {
			t.Errorf("%s: %v", id, b)
		}
	}
	for id, want := range map[string]string{"first": "ana", "gone": "a"} {
		if s := planOwnTask(t, e, id, Request{}).Systems[1]; s.Blocked != nil || s.Steps[0].Items[0].Input["id"] != want {
			t.Errorf("%s: %v %+v", id, s.Blocked, s.Steps[0])
		}
	}
}

func TestIfLeavesAStepOut(t *testing.T) {
	list := person(1, "ana", "ana@example.org", "12")
	list["created"] = "2026-03-01"
	for where, want := range map[string]bool{
		`"is":"is","value":"ANA"`: true, `"is":"is","value":["x","ana"]`: true, `"is":"is_not","value":"ana"`: false,
		`"is":"contains","value":"n"`: true, `"is":"contains_not","value":"n"`: false, `"is":"starts_with","value":"a"`: true,
		`"is":"ends_with","value":"b"`: false, `"is":"empty"`: false, `"is":"not_empty"`: true,
		`"is":"more_than","value":11|total`: true, `"is":"less_than","value":11|total`: false,
		`"is":"newer_than_days","value":3|created`: true, `"is":"older_than_days","value":3|created`: false,
		`"is":"looks","value":"word"`: true, `"is":"mail_domain","value":"own"|by.email`: true,
	} {
		where, field, _ := strings.Cut(where, "|")
		if field == "" {
			field = "login"
		}
		e, f := ownEngine(t, nil, map[string]string{"x": own2("", plainList+`,{"key":"note","system":"shop","action":"note",
		  "if":[{"from":{"step":"find","value":"orders.`+field+`"},`+where+`}],"input":{"id":{"always":"1"}}}`)})
		f.outs["list"] = peopleRows(list)
		p := planOwnTask(t, e, "x", Request{})
		if n, _ := p.Changes(); (n == 1) != want {
			t.Errorf("%s %s: %d changes, %v", field, where, n, p.Systems[1].LeftOut)
		}
	}
}

func TestMakeOrChange(t *testing.T) {
	file := own2(`{"key":"text","label":"Which?","type":"text"}`, plainList+`,
	 {"key":"make","system":"shop","action":"note","if":[{"from":{"step":"find","value":"orders.id"},"is":"empty"},{"ask":"text","is":"not_empty"}],"input":{"id":{"ask":"text"}}},
	 {"key":"tell","system":"desk","action":"send","if":[{"from":{"step":"make","value":"id"},"is":"not_empty"}],"input":{"text":{"always":"made"}}},
	 {"key":"change","system":"shop","action":"note","if":[{"from":{"step":"find","value":"orders.id"},"is":"not_empty"}],"input":{"id":{"from":{"step":"find","value":"orders.id"}}}}`)
	for _, there := range []bool{true, false} {
		e, f := ownEngine(t, nil, map[string]string{"x": file})
		f.outs["list"] = peopleRows()
		if there {
			f.outs["list"] = peopleRows(person(7, "ana", "", ""))
		}
		r := startPlan(t, e, planOwnTask(t, e, "x", Request{Inputs: map[string]any{"text": "new"}}))
		want := "shop note(new), desk send(made)"
		if there {
			want = "shop note(7)"
		}
		var got []string
		for _, s := range r.Plan.Systems {
			for _, it := range s.Steps[0].Items {
				if it.State == StateDone {
					got = append(got, fmt.Sprintf("%s %s(%v%v)", s.Conn, s.Steps[0].Action, orNone(it.Input["id"]), orNone(it.Input["text"])))
				}
			}
		}
		if r.State != RunDone || strings.Join(got, ", ") != want {
			t.Errorf("there %v: %s, did %v, want %s", there, r.State, got, want)
		}
	}
}

func orNone(v any) any {
	if v == nil {
		return ""
	}
	return v
}

func TestListSteps(t *testing.T) {
	rows := peopleRows(person(3, "Cid", "cid@example.org", "10"), person(1, "ana", "ana@example.org", "2.5"),
		person(2, "ANA", "ana@example.org", "1"), person(4, "", "", nil))
	for list, want := range map[string]string{
		`"do":"filter","where":[{"field":"login","is":"is","value":"ana"}]`: "1 2",
		`"do":"sort","by":"id"`:                     "1 2 3 4",
		`"do":"sort","by":"total","down":true`:      "3 1 2 4",
		`"do":"sort","by":"login"`:                  "1 2 3 4",
		`"do":"unique","by":"by.email"`:             "3 1 4",
		`"do":"unique"`:                             "3 1 2 4",
		`"do":"keep","fields":["by.email"]`:         "map[by:map[email:cid@example.org]] map[by:map[email:ana@example.org]] map[by:map[email:ana@example.org]] map[by:map[email:]]",
		`"do":"group","by":"login"`:                 "Cid=1 ana=2 <nil>=1",
		`"do":"total","by":"login","add":["total"]`: "Cid=1:10 ana=2:3.5 =1:0",
		`"do":"lookup","by":"login","in":{"step":"find","list":"orders","by":"login"},"as":"same"`: "3>3 1>1 2>1 4>",
	} {
		e, f := ownEngine(t, nil, map[string]string{"x": own2("", plainList+`,{"key":"work","list":{"step":"find","list":"orders",`+list+`}}`)})
		f.outs["list"] = rows
		p := planOwnTask(t, e, "x", Request{})
		s := p.Systems[1]
		if s.Blocked != nil || !p.Report || s.Steps[0].State != StateRead || s.Steps[0].Items[0].Shown == nil {
			t.Fatalf("%s: %v %+v", list, s.Blocked, s.Steps[0])
		}
		out := s.Steps[0].Items[0].Out.(map[string]any)
		var got []string
		for _, x := range out["items"].([]any) {
			m := x.(map[string]any)
			switch {
			case m["same"] != nil:
				got = append(got, fmt.Sprintf("%v>%v", m["id"], m["same"].(map[string]any)["id"]))
			case strings.Contains(list, "lookup"):
				got = append(got, fmt.Sprintf("%v>", m["id"]))
			case m["sums"] != nil:
				got = append(got, fmt.Sprintf("%v=%v:%v", orNone(m["key"]), m["count"], m["sums"].(map[string]any)["total"]))
			case m["items"] != nil:
				got = append(got, fmt.Sprintf("%v=%v", m["key"], m["count"]))
			case m["id"] != nil:
				got = append(got, fmt.Sprint(m["id"]))
			default:
				got = append(got, fmt.Sprint(m))
			}
		}
		if strings.Join(got, " ") != want || out["count"] != float64(len(got)) {
			t.Errorf("%s:\n got %s\nwant %s", list, strings.Join(got, " "), want)
		}
	}
}

func TestATotalStopsAtWhatIsNoNumber(t *testing.T) {
	e, f := ownEngine(t, nil, map[string]string{"x": own2("", plainList+`,{"key":"sum","list":{"step":"find","list":"orders","do":"total","add":["total"]}},
	 {"key":"tell","system":"desk","action":"send","input":{"text":{"text":"{steps.sum.count}: {steps.sum.sums.total}"}}}`)})
	f.outs["list"] = peopleRows(person(1, "a", "", "2"), person(2, "b", "", 3.5))
	if in := planOwnTask(t, e, "x", Request{}).Systems[2].Steps[0].Items[0].Input; in["text"] != "2: 5.5" {
		t.Errorf("sent %v", in)
	}
	f.outs["list"] = peopleRows(person(1, "a", "", "two"))
	if b := planOwnTask(t, e, "x", Request{}).Blocked(); len(b) == 0 || !strings.Contains(b[0].English(), "not a number everywhere") {
		t.Errorf("blocked: %v", b)
	}
}

func TestAListStepAfterAChangeRunsInTurn(t *testing.T) {
	st, _, _ := joiningStore(t)
	e, f := ownEngine(t, st, map[string]string{"x": own2("", `{"key":"note","system":"shop","action":"note","input":{"id":{"always":"1"}}},`+plainList+`,
	 {"key":"some","list":{"step":"find","list":"orders","do":"filter","where":[{"field":"id","is":"more_than","value":1}]}},
	 {"key":"tell","system":"desk","action":"send","input":{"text":{"text":"{steps.some.count} left"}}}`)})
	f.outs["list"] = peopleRows(person(1, "a", "", ""), person(2, "b", "", ""))
	p := planOwnTask(t, e, "x", Request{})
	if !p.Systems[2].Later || !p.Systems[3].Later {
		t.Fatalf("a list that is read after a change is known before it: %+v", p.Systems[2])
	}
	r := startPlan(t, e, p)
	if r.State != RunDone || r.Plan.Systems[3].Steps[0].Items[0].Input["text"] != "1 left" {
		t.Fatalf("%s %+v", r.State, r.Plan.Systems[3].Steps[0])
	}
	if raw := r.Plan.Systems[2]; raw.Conn != "" || raw.Steps[0].State != StateRead {
		t.Errorf("the list step: %+v", raw.Steps[0])
	}
}

func TestVersion2Refuses(t *testing.T) {
	e, _ := ownEngine(t, nil, nil)
	for steps, want := range map[string]string{
		plainList + `,{"key":"n","system":"shop","action":"note","input":{"id":{"text":"{steps.find.orders.nothing}"}}}`:                                                                                  "gives no orders.nothing",
		plainList + `,{"key":"n","system":"shop","action":"note","if":[{"from":{"step":"find","value":"x"},"is":"empty"}],"input":{"id":{"always":"1"}}}`:                                                 "gives no x",
		plainList + `,{"key":"n","list":{"step":"find","list":"title","do":"unique"}}`:                                                                                                                    "gives no list at title",
		plainList + `,{"key":"n","list":{"step":"find","list":"orders","do":"sort","by":"name"}}`:                                                                                                         "have no name",
		plainList + `,{"key":"n","system":"desk","action":"off","input":{"who":{"text":"{steps.find.orders.id}"}}}`:                                                                                       "only a person's email address",
		plainList + `,{"key":"s","list":{"step":"find","list":"orders","do":"keep","fields":["id"]}},{"key":"n","system":"desk","action":"off","input":{"who":{"from":{"step":"s","value":"items.id"}}}}`: "cannot come from shop",
		`{"key":"n","system":"shop","action":"reset","input":{"who":{"always":"5"},"password":{"text":"x"}}}`:                                                                                             "is a password",
	} {
		task, err := contract.ParseOwnTask([]byte(own2("", steps)))
		if err != nil {
			t.Fatalf("%s: %v", want, err)
		}
		d, err := e.OwnDef(t.Context(), task)
		if err != nil || d.Problem == nil || !strings.Contains(d.Problem.English(), want) {
			t.Errorf("%s: %v, %v", want, d.Problem, err)
		}
	}
}

func TestNoChangeWithoutARecord(t *testing.T) {
	st, dir, _ := joiningStore(t)
	e, f := ownEngine(t, st, map[string]string{"x": own("", `{"key":"note","system":"shop","action":"note","input":{"id":{"always":"1"}}}`)})
	p := planOwnTask(t, e, "x", Request{})
	it := p.Systems[0].Steps[0].Items[0]
	it.State = StatePending
	st.State = filepath.Join(dir, "file")
	if err := os.WriteFile(st.State, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.execute(context.Background(), &Run{ID: "0123456789abcdef", Plan: p, State: RunRunning}, false, func() {})
	if it.State != StateFailed || it.Note == nil || !strings.Contains(it.Note.English(), "could not keep a record") || len(f.changes()) != 0 {
		t.Errorf("%+v, changes %v", it, f.changes())
	}
}

func TestShareVersion2(t *testing.T) {
	e, _ := ownEngine(t, nil, nil)
	steps := func(words, is string) string {
		return plainList + `,{"key":"find_ana","list":{"step":"find","list":"orders","do":"filter","where":[{"field":"login","is":"is","value":"` + is + `"}]}},
		 {"key":"note","system":"shop","action":"note","if":[{"ask":"who","is":"not_empty"},{"from":{"step":"find_ana","value":"items"},"is":"not_empty"}],
		  "input":{"id":{"formula":"steps.find_ana.items[0].id + ask.who + 'x'"},"text":{"text":"` + words + ` {steps.find_ana.count} {ask.who}"}}}`
	}
	scan := func(s string) string { return strings.ReplaceAll(s, "Ana Pop", "[name]") }
	share := func(words, is string) (Shared, error) {
		task, err := contract.ParseOwnTask([]byte(strings.Replace(own2(`{"key":"who","label":"Who","type":"text","lines":"1"}`, steps(words, is)), "{", `{"script":{"name":"original.sh"},"left_out":[{"what":"print","lines":"4-8"}],`, 1)))
		if err != nil {
			t.Fatal(err)
		}
		d, err := e.OwnDef(t.Context(), task)
		if err != nil || d.Problem != nil {
			t.Fatalf("%v %v", err, d.Problem)
		}
		return d.Share(scan)
	}
	got, err := share("Found", "x")
	if err != nil {
		t.Fatal(err)
	}
	if got.Task.Script != nil || len(got.Task.LeftOut) > 0 || got.Task.Inputs[0].Lines != "" {
		t.Fatal(got.Task)
	}
	st := got.Task.Steps
	if v := st[2].Input; v["id"].Formula != "steps.s2.items[0].id + ask.q1 + 'x'" || v["text"].Text != "Found {steps.s2.count} {ask.q1}" ||
		st[1].List.Step != "s1" || st[2].If[0].Ask != "q1" || st[2].If[1].From.Step != "s2" || got.Task.Version != 2 {
		t.Errorf("shared: %+v", st)
	}
	for _, words := range [][2]string{{"Ana Pop", "x"}, {"Found", "Ana Pop"}} {
		if _, err := share(words[0], words[1]); err == nil || !strings.Contains(err.Error(), "names somebody") {
			t.Errorf("%v: %v", words, err)
		}
	}
}

func TestCompleteVersion2(t *testing.T) {
	task := contract.OwnTask{Version: 2, Steps: []contract.OwnStep{{System: "shop", Action: "list"},
		{List: &contract.OwnList{Step: "list", List: "orders", Do: contract.ListUnique}}, {System: "shop", Action: "list"}}}
	Complete(&task, nil)
	if a, b, c := task.Steps[0].Key, task.Steps[1].Key, task.Steps[2].Key; a != "list" || b != "unique" || c == a || c == "" {
		t.Errorf("keys %q %q %q", a, b, c)
	}
}

func TestASampleOnlyReads(t *testing.T) {
	e, f := ownEngine(t, nil, nil)
	f.outs["list"] = peopleRows(person(1, "ana", "ana@example.org", "2"), person(2, "ben", "", "3"))
	task, err := contract.ParseOwnTask([]byte(own2("", plainList+`,
	 {"key":"sum","list":{"step":"find","list":"orders","do":"total","add":["total"]}},
	 {"key":"note","system":"shop","action":"note","input":{"id":{"formula":"string(steps.sum.sums.total * 2)"},"text":{"text":"{steps.sum.count} of them"}}},
	 {"key":"tell","system":"desk","action":"send","input":{"text":{"text":"Made {steps.note.id}"}}}`)))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.Sample(context.Background(), task, nil)
	if err != nil || len(got) != 4 {
		t.Fatalf("%v %+v", err, got)
	}
	if v := got[2].Values; len(v) != 2 || v[0].Value != "10" || v[1].Value != "2 of them" {
		t.Errorf("the note: %+v", v)
	}
	if got[1].Shown == nil || got[3].Note == nil || !strings.Contains(got[3].Note.English(), "worked out when the task runs") {
		t.Errorf("the list and the last step: %+v %+v", got[1], got[3])
	}
	if len(f.calls) != 1 || f.calls[0].action != "list" {
		t.Errorf("it called %+v", f.calls)
	}
}

func TestAFormulaOverAHiddenValueFailsWhateverItsLength(t *testing.T) {
	sc := func(pad, name int) scope {
		long := strings.Repeat("a", pad)
		people := func(v any) map[string]any {
			return map[string]any{"pad": long, "people": []any{map[string]any{"name": v}, map[string]any{"name": "Ana"}}}
		}
		return scope{p: &Plan{}, item: &both{people(strings.Repeat("x", name)), people("[name 1]")}}
	}
	for source, fails := range map[string]bool{
		`item.pad + item.people[0].name`:                   false,
		`{'a': item.pad, 'b': item.people}`:                false,
		`item.pad + item.pad + upper(item.people[0].name)`: true,
	} {
		var first string
		for i, name := range []int{1, 100, 1500, 2000} {
			v, err := sc(values.MaxFormulaResult-100, name).formula(context.Background(), nil, Given{OwnValue: contract.OwnValue{Formula: source}}, &System{})
			got := fmt.Sprint(err)
			if i == 0 {
				first = got
			}
			if (err != nil) != fails || got != first || err == nil && v.seen != any(hidden{}) {
				t.Errorf("%s with a value of %d: %v", source, name, err)
			}
		}
	}
	if _, err := sc(1, 2001).formula(context.Background(), nil, Given{OwnValue: contract.OwnValue{Formula: `item.people[0].name`}}, &System{}); err == nil {
		t.Error("a hidden value that is too long is taken")
	}
}

func TestABindingHoldsTheAnswersOfAStepThatWaits(t *testing.T) {
	for _, text := range []string{`{"text":"{ask.day} {steps.note.id}"}`, `{"formula":"ask.day + steps.note.id"}`} {
		e, _ := ownEngine(t, nil, map[string]string{"x": own2(`{"key":"day","label":"Day","type":"date"}`,
			`{"key":"note","system":"shop","action":"note","input":{"id":{"always":"1"},"text":{"always":"x"}}},
	 {"key":"tell","system":"desk","action":"send","input":{"text":`+text+`,"to":{"always":["ana@example.org"]}}}`)})
		binding := func(day string) string {
			p := planOwnTask(t, e, "x", Request{Inputs: map[string]any{"day": day}})
			if !p.Systems[1].Later {
				t.Fatalf("%s does not wait", text)
			}
			return fmt.Sprint(p.Binding())
		}
		if a := binding("2026-05-01"); a != binding("2026-05-01") || a == binding("2026-05-02") {
			t.Errorf("%s: another answer has the same binding", text)
		}
	}
}
