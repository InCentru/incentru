// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
)

func TestOutputsAreWhatTheSchemaNames(t *testing.T) {
	e, _ := ownEngine(t, nil, nil)
	d, err := e.Def(context.Background(), "action:shop:list")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range Outputs(d.ActionOf()) {
		if !o.Many {
			t.Errorf("%s stands in a list", o.Path)
		}
		got = append(got, o.Path+"="+strings.Join(o.Labels, " · "))
	}
	slices.Sort(got)
	if want := []string{"orders.by.email=Orders · By · Email", "orders.created=Orders · Created", "orders.id=Orders · Number",
		"orders.login=Orders · Sign-in name", "orders.tags=Orders · Tags", "orders.total=Orders · Total"}; !slices.Equal(got, want) {
		t.Fatalf("outputs: %v", got)
	}
	if d, _ = e.Def(context.Background(), "action:shop:off"); len(Outputs(d.ActionOf())) != 0 {
		t.Fatal("an action without a schema says what it gives")
	}
}

func runAction(t *testing.T, e *Engine, id string, req Request) *Run {
	t.Helper()
	p, err := e.Plan(context.Background(), id, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	return startPlan(t, e, p)
}

func TestATaskIsMadeOfWhatRan(t *testing.T) {
	st, _, _ := joiningStore(t)
	e, _ := ownEngine(t, st, map[string]string{"clean": own(askText, listStep+","+noteStep)})
	var seconds atomic.Int64
	start := e.cfg.Now()
	e.cfg.Now = func() time.Time { return start.Add(time.Duration(seconds.Add(1)) * time.Millisecond) }
	person := map[string]any{"person": "mei@example.org", "title": "Mei Chen"}
	first := runAction(t, e, "action:shop:note", Request{Inputs: map[string]any{"id": "77", "text": "call back"}})
	again := runAction(t, e, "action:shop:note", Request{Inputs: map[string]any{"id": "n1", "text": "called"}})
	off := runAction(t, e, "action:desk:off", Request{Inputs: map[string]any{"who": person}})
	offShop := runAction(t, e, "action:shop:off", Request{Inputs: map[string]any{"who": person}})
	reset := runAction(t, e, "action:desk:reset", Request{Inputs: map[string]any{"who": "mei", "password": "s3cret-Word"}})
	tidy := runAction(t, e, "task:shop:tidy", Request{Inputs: map[string]any{"id": "5"}, Steps: map[string]bool{"shop/tell": false}})

	made, err := e.OwnFromRuns(t.Context(), []string{offShop.ID, again.ID, off.ID, first.ID, reset.ID, tidy.ID})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(made)
	if strings.Contains(string(raw), "s3cret") || strings.Contains(string(raw), "Mei") {
		t.Fatalf("a password or a person was kept: %s", raw)
	}
	if len(made.Steps) != 6 || made.Steps[0].Input["id"].Always != "77" {
		t.Fatalf("steps: %s", raw)
	}
	from := made.Steps[1].Input["id"].From
	if from == nil || from.Step != made.Steps[0].Key || from.Value != "id" || made.Steps[1].Input["text"].Always != "called" {
		t.Fatalf("an id an earlier step gave: %s", raw)
	}
	if a, b := made.Steps[2].Input["who"].Ask, made.Steps[3].Input["who"].Ask; a == "" || a != b {
		t.Fatalf("the same person is asked for twice: %s", raw)
	}
	if made.Steps[4].Input["password"].Ask == "" {
		t.Fatalf("a password is not asked for: %s", raw)
	}
	if on, ok := made.Steps[5].Choices["shop/tell"]; !ok || on {
		t.Fatalf("a step left out comes back: %s", raw)
	}
	made.Name = "Again"
	if d, err := e.OwnDef(t.Context(), made); err != nil || d.Problem != nil {
		t.Fatalf("the task cannot run: %v %v", err, d.Problem)
	}

	mine := startPlan(t, e, planOwnTask(t, e, "clean", Request{Inputs: map[string]any{"text": "x"}}))
	var problem *ProblemError
	if _, err := e.OwnFromRuns(t.Context(), []string{mine.ID}); !errors.As(err, &problem) {
		t.Fatalf("an own task became a step: %v", err)
	}
	if one, err := e.OwnFromRuns(t.Context(), []string{first.ID}); err != nil || one.Name == "" {
		t.Fatalf("one run: %v %q", err, one.Name)
	}
}

func TestASharedTaskHoldsNothingOfItsMaker(t *testing.T) {
	e, _ := ownEngine(t, nil, map[string]string{"off": strings.Replace(own(`{"key":"mei","label":"Mei or somebody","type":"text","default":"mei@example.org"}`,
		`{"key":"mei_off","system":"desk","action":"off","input":{"who":{"always":{"person":"mei@example.org","title":"Mei Chen"}}}},
		 {"key":"tell","system":"shop","action":"send","input":{"text":{"always":"Write to mei@example.org"},"to":{"always":["ops"]}}},
		 {"key":"note","system":"shop","action":"note","optional":true,"input":{"id":{"ask":"mei"},"text":{"always":"Checked"}}}`),
		"Friday clean-up", "Friday with Mei", 1)})
	own := e.cfg.Own
	f, err := own.Get("off")
	if err != nil {
		t.Fatal(err)
	}
	for k, s := range f.Task.Systems {
		s.ID, s.Name = map[string]string{"desk": "c2", "shop": "c1"}[k], k
		f.Task.Systems[k] = s
	}
	if _, err := own.Save(f.Task); err != nil {
		t.Fatal(err)
	}
	d, err := e.Def(context.Background(), "own:off")
	if err != nil || d.Problem != nil {
		t.Fatalf("%v %v", err, d.Problem)
	}
	scan := func(s string) string {
		return strings.NewReplacer("mei@example.org", "[email 1]", "Mei", "[name 1]").Replace(s)
	}
	d.Own.Script = &contract.OwnScript{Name: "mei.py"}
	d.Own.LeftOut = []contract.OwnLeftOut{{What: "print", Lines: "1"}}
	d.Own.Steps[0].Lines = "2"
	d.Own.Inputs[0].Lines = "3"
	if err := contract.CheckOwnTask(*d.Own); err != nil {
		t.Fatal(err)
	}
	got, err := d.Share(scan)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got.Task)
	for _, s := range []string{"mei", "Mei", "left_out", "lines", "script", `"id":"c`, `"name":"desk"`} {
		if strings.Contains(string(raw), s) {
			t.Errorf("the file holds %s: %s", s, raw)
		}
	}
	if !got.Reworded || !slices.Equal(got.Asked, []string{"Mei or somebody", "Who", "Text"}) {
		t.Errorf("said: %v %v", got.Reworded, got.Asked)
	}
	steps := got.Task.Steps
	if steps[0].Input["who"].Ask == "" || steps[1].Input["text"].Ask == "" || steps[1].Input["to"].Always == nil || steps[2].Input["text"].Always != "Checked" {
		t.Errorf("what is asked for: %s", raw)
	}
	back, err := contract.ParseOwnTask(raw)
	if err != nil {
		t.Fatalf("the file cannot be opened: %v", err)
	}
	if d, err := e.OwnDef(t.Context(), back); err != nil || d.Problem != nil || !slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Type == index.KindPerson }) {
		t.Fatalf("the file cannot run: %v %v", err, d.Problem)
	}
	if f, _ := own.Get("off"); f.Task.Systems["desk"].ID != "c2" || f.Task.Steps[0].Key != "mei_off" {
		t.Error("sharing changed the task itself")
	}
}

func TestWhatOnlyAStepLeftOutAsksForIsNotNeeded(t *testing.T) {
	steps := listStep + `,{"key":"note","system":"shop","action":"note","optional":true,"input":{"id":{"ask":"id"}}}`
	e, _ := ownEngine(t, nil, map[string]string{"clean": own(`{"key":"id","label":"Which order?","type":"text","required":true}`, steps)})
	var missing *InputError
	if _, err := e.Plan(context.Background(), "own:clean", Request{}, nil); !errors.As(err, &missing) || missing.Input != "id" {
		t.Fatalf("a question of a step that runs: %v", err)
	}
	p := planOwnTask(t, e, "clean", Request{Steps: map[string]bool{"@note": false}})
	if !p.Systems[1].Off || len(p.Blocked()) != 0 {
		t.Fatalf("the step left out: %+v", p.Systems[1])
	}
}
