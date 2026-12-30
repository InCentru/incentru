// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"strings"
	"testing"
)

const (
	// makeOne makes the same group for every thing, and nowIn reads its members once it is there.
	makeOne = `{"key":"one","system":"dir","action":"create","input":{"name":{"always":"x"}}},`
	nowIn   = `{"key":"now","system":"dir","action":"get","input":{"id":{"from":{"step":"one","value":"id"}}}},`
)

func sayText(text string) string {
	return `{"key":"tell","system":"dir","action":"say","input":{"text":` + text + `}}`
}

func statesOf(t *testing.T, e *Engine, p *Plan, step string) string {
	t.Helper()
	var out []string
	for _, x := range lines(t, e, p.source(step), "") {
		out = append(out, strings.TrimPrefix(x.State, "will_"))
	}
	return strings.Join(out, " ")
}

func TestThingsWithOtherValuesForAWaitingStepAreNotTheSame(t *testing.T) {
	for name, steps := range map[string]string{
		"a text":               makeOne + sayText(`{"text":"{item.name} {steps.one.id}"}`),
		"a formula":            makeOne + sayText(`{"formula":"item.name + steps.one.id"}`),
		"the size of a list":   makeOne + sayText(`{"formula":"string(size(item.members)) + steps.one.id"}`),
		"what a step found":    findTeam + "," + makeOne + sayText(`{"text":"{steps.find.found.id} {steps.one.id}"}`),
		"a list to compare":    makeOne + nowIn + `{"key":"diff","list":{"do":"compare","by":"value","first":{"step":"g","list":"item.members"},"second":{"step":"now","list":"members"}}},` + `{"key":"look","system":"dir","action":"search","input":{"name":{"text":"{steps.diff.counts.only_first}"}}}`,
		"a list that waits":    findTeam + "," + makeOne + nowIn + forEach("in", "now", "members", `{"key":"look","system":"dir","action":"search","input":{"name":{"text":"{steps.g.item.name} {item.value}"}}}`),
		"a condition in it":    findTeam + "," + makeOne + nowIn + forEach("in", "now", "members", `{"key":"look","system":"dir","action":"search","if":[{"from":{"step":"g","value":"item.name"},"is":"is","value":"Sales"}],"input":{"name":{"item":"value"}}}`),
		"a list that is there": findTeam + "," + forEach("in", "rows", "rows", `{"key":"look","system":"dir","action":"search","input":{"name":{"item":"name"}}},`+makeOne+sayText(`{"text":"{steps.g.item.name} {steps.one.id}"}`)),
	} {
		t.Run(name, func(t *testing.T) {
			w := newTeams(row("Sales", "a", "ana"), row("Support", "a", "bo", "cy"), row("Sales", "b", "ana"))
			w.groups["s1"], w.groups["s2"] = &team{name: "Sales"}, &team{name: "Support"}
			e, _, _ := w.with(t, rowsStep+","+forEach("g", "rows", "rows", steps))
			p := planOwnTask(t, e, "x", Request{})
			if got := statesOf(t, e, p, "g"); got != "make make already" {
				t.Error(got)
			}
			if again := planOwnTask(t, e, "x", Request{}); again.Bound() != p.Bound() {
				t.Error("the same plan is bound to something else")
			}
		})
	}
}

func TestEachThingWithItsOwnWaitingTextRuns(t *testing.T) {
	w := newTeams(row("Sales", "a"), row("Support", "a"), row("Sales", "b"))
	e, _, _ := w.with(t, rowsStep+","+forEach("g", "rows", "rows", makeOne+sayText(`{"text":"{item.name} in {steps.one.id}"}`)))
	r := startPlan(t, e, planOwnTask(t, e, "x", Request{}))
	said := strings.Join(w.said, ", ")
	if r.State != RunDone || len(w.said) != 2 || !strings.Contains(said, "Sales in g") || !strings.Contains(said, "Support in g") {
		t.Errorf("%s, it said %s", r.State, said)
	}
}

func TestAWaitingStepNeverTellsAHiddenValueFromAReadableOne(t *testing.T) {
	inner := `{"key":"look","system":"dir","action":"search","input":{"name":{"always":"x"}},"if":[{"item":"home.city","is":"not_empty"}]},` +
		forEach("in", "people", "people", makeOne+sayText(`{"text":"{steps.g.item.login} {item.home.city} {steps.one.id}"}`))
	for _, c := range []struct{ people, steps, seen, person string }{
		// A list of one system shows the same value in the same way everywhere.
		{"ana* ana bo", makeOne + sayText(`{"text":"{item.login} {steps.one.id}"}`), "make make make", "make already make"},
		{"ana* cy bo", makeOne + sayText(`{"text":"{item.login} {steps.one.id}"}`), "make make make", "make make make"},
		{"ana* ana* bo", makeOne + sayText(`{"text":"{item.login} {steps.one.id}"}`), "make already make", "make already make"},
		// What a block inside took is not one value of that list.
		{"ana* ana bo", inner, "wrong make make", "make already make"},
		{"ana* cy bo", inner, "wrong make make", "make make make"},
		{"ana* ana* bo*", inner, "make already make", "make already make"},
	} {
		w := newTeams()
		w.people = peopleOf(c.people)
		e, _ := w.tables(t, oneList(false, `{"key":"g","each":{FROM,"steps":[`+c.steps+`]}}`, ""))
		if got := statesOf(t, e, planOwnTask(t, e, "x", Request{Seen: seesPeople}), "g"); got != c.seen {
			t.Errorf("%s: %s", c.people, got)
		}
		if got := statesOf(t, e, planOwnTask(t, e, "x", Request{}), "g"); got != c.person {
			t.Errorf("%s, run by a person: %s", c.people, got)
		}
	}
}
