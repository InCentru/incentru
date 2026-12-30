// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

// unfinished reads a task's file without checking it.
func unfinished(t *testing.T, file string) contract.OwnTask {
	t.Helper()
	var task contract.OwnTask
	if err := json.Unmarshal([]byte(file), &task); err != nil {
		t.Fatal(err)
	}
	return task
}

func draftOf(t *testing.T, e *Engine, file string) Draft {
	t.Helper()
	task := unfinished(t, file)
	d, err := e.Draft(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func placesOf(d Draft) []string {
	var out []string
	for _, p := range d.Problems {
		out = append(out, strings.TrimSuffix(p.Step+":"+p.Part, ":"))
	}
	return out
}

func TestADraftSaysWhereEachProblemIs(t *testing.T) {
	e, _ := ownEngine(t, nil, nil)
	for file, want := range map[string][]string{
		own2("", plainList+`,{"key":"note","system":"shop","action":"note","input":{"id":{"text":"{steps.find.orders.id}"}}}`): nil,
		own2("", ``): {":steps"},
		own2("", plainList+`,
		 {"key":"note","system":"shop","action":"note","input":{"id":{"formula":"lower("}}},
		 {"key":"gone","system":"shop","action":"nothing"},
		 {"key":"loop","each":{"step":"find","list":"orders","steps":[]}},
		 {"key":"last","list":{"step":"find","list":"orders","do":"sort"}}`): {"note:input.id", "gone:run", "loop:each", "last:list"},
		own2("", plainList+`,{"key":"loop","if":[{"step":"find","field":"nowhere","is":"empty"}],"each":{"step":"find","list":"orders","steps":[
		 {"key":"note","system":"shop","action":"note","input":{"id":{"formula":"item.nowhere"}}}]}}`): {"loop:if.0", "note:input.id"},
	} {
		d := draftOf(t, e, file)
		got := placesOf(d)
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Errorf("%s:\n got %v\nwant %v", file, got, want)
				break
			}
		}
		if len(want) == 0 && len(got) > 0 {
			t.Errorf("%s: %v %s", file, got, d.Problems[0].Msg.English())
		}
	}
}

func TestExamplesOfAFormula(t *testing.T) {
	e, f := ownEngine(t, nil, nil)
	var rows []map[string]any
	for i := range 6 {
		rows = append(rows, person(i+1, fmt.Sprintf("Ștefan%d", i+1), "", "1"))
	}
	f.outs["list"] = peopleRows(rows...)
	// The block's step is not finished: the text it needs is missing.
	file := own2("", plainList+`,{"key":"loop","each":{"step":"find","list":"orders","steps":[{"key":"note","system":"shop","action":"note"}]}}`)
	task := unfinished(t, file)
	for _, formula := range []string{"plain(lower(item.login))", "upper(item.login)"} {
		got, err := e.Examples(context.Background(), task, ExampleOf{Step: "note", Value: contract.OwnValue{Formula: formula}})
		if err != nil || got.Note != nil || len(got.Rows) != MaxExamples || got.Of != 6 {
			t.Fatalf("%v %+v", err, got)
		}
		x := got.Rows[1]
		if want := map[bool]string{true: "stefan2", false: "ȘTEFAN2"}[formula[0] == 'p']; x.Name != "Ștefan2" || x.Value != want || x.Read[0] != "Ștefan2" || got.Reads[0] != "item.login" {
			t.Errorf("%+v", x)
		}
		if got.Counts["find"]["orders"] != 6 || got.Counts["loop"][""] != 6 {
			t.Errorf("counts: %v", got.Counts)
		}
	}
	if len(f.calls) != 1 {
		t.Errorf("it read %d times", len(f.calls))
	}
	got, err := e.Examples(context.Background(), task, ExampleOf{Step: "note", Value: contract.OwnValue{Formula: "number(item.login)"}})
	if err != nil || len(got.Rows) == 0 || got.Rows[0].Why == nil {
		t.Errorf("a formula that fails: %v %+v", err, got)
	}
	side := &contract.OwnSide{Step: "find", List: "orders"}
	got, err = e.Examples(context.Background(), task, ExampleOf{Step: "loop", Value: contract.OwnValue{Formula: "lower(item.login)"}, Side: side})
	if err != nil || len(got.Rows) != MaxExamples || got.Rows[0].Value != "ștefan1" {
		t.Errorf("a side: %v %+v", err, got)
	}
}

func TestExamplesDistinguishUnreadAndEmptyLists(t *testing.T) {
	e, f := ownEngine(t, nil, nil)
	f.outs["list"] = peopleRows()
	file := own2("", plainList)
	file = strings.Replace(file, `"steps":`, `"tables":[`+givenTable+`],"steps":`, 1)
	got, err := e.Examples(context.Background(), unfinished(t, file), ExampleOf{})
	if err != nil {
		t.Fatal(err)
	}
	if _, counted := got.Counts["staff"]; counted || got.Unread["staff"] == nil {
		t.Fatalf("the table needs rows: counts %v, unread %v", got.Counts, got.Unread)
	}
	if n, counted := got.Counts["find"]["orders"]; !counted || n != 0 || got.Unread["find"] != nil {
		t.Fatalf("the empty list was read: counts %v, unread %v", got.Counts, got.Unread)
	}
}

func TestADraftTellsWhatIsMissingFromWhatIsWrong(t *testing.T) {
	e, _ := ownEngine(t, nil, nil)
	for steps, want := range map[string]DraftProblem{
		"": {Part: "steps", Missing: MissingStep},
		`{"key":"note","system":"shop","action":"note"}`:                                                                    {Step: "note", Part: "input.id", Missing: MissingValue},
		`{"key":"note","system":"shop","action":"note","input":{"id":{}}}`:                                                  {Step: "note", Part: "input.id", Missing: MissingValue},
		`{"key":"note","system":"shop","action":"note","input":{"id":{"from":{"step":"gone","value":"x","take":"first"}}}}`: {Step: "note", Part: "input.id"},
	} {
		got := draftOf(t, e, own2("", steps)).Problems
		if len(got) != 1 || got[0].Step != want.Step || got[0].Part != want.Part || got[0].Missing != want.Missing {
			t.Errorf("%s: %+v", steps, got)
		}
	}
}

func TestADraftSaysPlainlyWhatIsNotFilledIn(t *testing.T) {
	e, _ := ownEngine(t, nil, nil)
	for steps, want := range map[string]string{
		// A step that uses one after it, or one that is gone.
		`{"key":"note","system":"shop","action":"note","input":{"id":{"from":{"step":"find","value":"orders.id","take":"first"}}}},` + plainList: "It uses a step that is gone or comes later. Choose again.",
		plainList + `,{"key":"note","if":[{"is":"is"}],"system":"shop","action":"note","input":{"id":{"always":"1"}}}`:                           "",
		plainList + `,{"key":"loop","each":{"step":"find","list":"orders","where":[{"field":"","is":"is"}],"steps":[]}}`:                         "",
		plainList + `,{"key":"some","list":{"do":"filter","step":"find","list":"orders","where":[{"field":"login","is":"is"}]}}`:                 "",
		plainList + `,{"key":"two","list":{"do":"compare","first":{},"second":{}}}`:                                                              "",
	} {
		d := draftOf(t, e, own2("", steps))
		if len(d.Problems) == 0 {
			t.Errorf("%s: nothing is wrong", steps)
			continue
		}
		var all []string
		for _, p := range d.Problems {
			s := p.Msg.English()
			all = append(all, s)
			// The words of the file are for who writes the file.
			for _, word := range []string{"\"", "where", "each.", "steps.", "input."} {
				if strings.Contains(s, word) {
					t.Errorf("%s: %s", steps, s)
				}
			}
		}
		if want != "" && !slices.Contains(all, want) {
			t.Errorf("%s: %q", steps, all)
		}
	}
}
