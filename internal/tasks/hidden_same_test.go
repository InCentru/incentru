// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"fmt"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

// peopleOf gives the people of one list, with logins as in hiddenPeople.
func peopleOf(logins string) []any { return hiddenPeople(logins, "") }

// oneList is a task on the list of one read, or on the same people as rows of a table.
func oneList(table bool, step, more string) string {
	const say = `,{"key":"say","system":"dir","action":"search","input":{"name":{"always":"x"}}}`
	from, city, def, read := `"step":"people","list":"people"`, "home.city", "", `{"key":"people","system":"dir","action":"by_cursor"},`
	if table {
		from, city, def = `"table":"staff"`, "city", strings.Replace(fromPeople("by_cursor", ""), `"id":"login",`, "", 1)
	}
	return tableTask(def, read+strings.NewReplacer("FROM", from, "CITY", city).Replace(step)+more+say)
}

func TestAStepOnOneListKeepsHiddenAndReadableValuesApart(t *testing.T) {
	for _, c := range []struct{ do, people, seen, person string }{
		{`"do":"unique","by":"login"`, "ana* ana bo* bo* ANA", "ana ana bo", "ana bo"},
		{`"do":"group","by":"login"`, "ana* ana bo* bo* ANA", "ana ana bo", "ana bo"},
		{`"do":"total","by":"login"`, "ana* ana bo* bo* ANA", "ana ana bo", "ana bo"},
		{`"do":"sort","by":"login"`, "dan cy* bo ana*", "bo dan cy ana", "ana bo cy dan"},
		{`"do":"sort","by":"login","down":true`, "bo cy* dan ana*", "dan bo cy ana", "dan cy bo ana"},
	} {
		for _, table := range []bool{false, true} {
			w := newTeams()
			w.people = peopleOf(c.people)
			e, _ := w.tables(t, oneList(table, `{"key":"out","list":{FROM,`+c.do+`}}`, ""))
			got := func(req Request) string {
				it := planOwnTask(t, e, "x", req).source("out").Steps[0].Items[0]
				if warned := len(it.Warnings) > 0; warned != (req.Seen != nil && strings.Contains(c.do, "sort")) {
					t.Errorf("%s, table %v: warned %v", c.do, table, warned)
				}
				var out []string
				items, _ := fieldOf(it.Out, listItems).([]any)
				for _, x := range items {
					login, ok := x.(map[string]any)["key"] // of a group
					if !ok {
						login = fieldOf(x, "login")
					}
					out = append(out, fmt.Sprint(login))
				}
				return strings.Join(out, " ")
			}
			if x := got(Request{Seen: seesPeople}); x != c.seen {
				t.Errorf("%s, table %v: %s", c.do, table, x)
			}
			if x := got(Request{}); x != c.person {
				t.Errorf("%s, table %v, run by a person: %s", c.do, table, x)
			}
		}
	}
}

func TestAHiddenAndAReadableThingAreNeverSaidToBeTheSame(t *testing.T) {
	const add = `{"key":"add","each":{FROM,"steps":[{"key":"make","system":"dir","action":"create","input":{"name":NAME}}]}}`
	const alone, dated, joined = `{"item":"login"}`, `{"text":"{item.login} {today}"}`, `{"text":"{item.login} {item.CITY}"}`
	for _, c := range []struct{ people, name, seen, person string }{
		// A list of one system shows the same value in the same way everywhere.
		{"ana* ana* bo", alone, "make already make", "make already make"},
		{"ana* ana bo", alone, "make make make", "make already make"},
		{"ana* cy bo", alone, "make make make", "make make make"},
		{"ana* ana bo", dated, "make make make", "make already make"},
		// A text of several values can be the same another way.
		{"ana* ana* bo", joined, "wrong wrong make", "make already make"},
		{"ana* ana* bo*", joined, "make already make", "make already make"},
		{"ana ana bo", joined, "make already make", "make already make"},
		{"ana* ana bo", joined, "wrong make make", "make already make"},
		{"ana* cy bo", joined, "wrong make make", "make make make"},
	} {
		w := newTeams()
		w.people = peopleOf(c.people)
		for _, table := range []bool{false, true} {
			e, _ := w.tables(t, oneList(table, strings.Replace(add, "NAME", c.name, 1), ""))
			plan := func(req Request) (string, *Plan) {
				p := planOwnTask(t, e, "x", req)
				var out []string
				for _, x := range lines(t, e, p.source("add"), "") {
					out = append(out, strings.TrimPrefix(x.State, "will_"))
					if x.State == ThingWrong && (x.Changes != 0 || x.Same != 0 || !strings.Contains(x.Why.English(), "could be the same as another one")) {
						t.Errorf("%s: %+v", c.people, x)
					}
				}
				return strings.Join(out, " "), p
			}
			got, p := plan(Request{Seen: seesPeople})
			if got != c.seen {
				t.Errorf("%s, table %v, %s: %s", c.people, table, c.name, got)
			}
			if _, again := plan(Request{Seen: seesPeople}); again.Bound() != p.Bound() {
				t.Errorf("%s: the same plan is bound to something else", c.people)
			}
			if got, _ := plan(Request{}); got != c.person {
				t.Errorf("%s, table %v, %s, run by a person: %s", c.people, table, c.name, got)
			}
		}
	}
}

func TestWhatWasSetAsideNeverRuns(t *testing.T) {
	w := newTeams()
	w.people = peopleOf("ana* cy bo")
	e, _ := w.tables(t, oneList(true, `{"key":"add","each":{FROM,"steps":[{"key":"make","system":"dir","action":"create","input":{"name":{"text":"{item.login} {item.CITY}"}}}]}}`, ""))
	r := startPlan(t, e, planOwnTask(t, e, "x", Request{Seen: seesPeople}))
	if w.calls["create"] != 2 || r.State != RunDone {
		t.Errorf("%s, it made %d groups", r.State, w.calls["create"])
	}
}

// Two values put together from a hidden and a readable part are the same only when the AI tool sees
// the same parts in the same places.
func TestPartsOfAHiddenTextAreToldApart(t *testing.T) {
	hid := func(s string) both { return both{s, "[login 1]"} }
	open := func(s string) both { return both{s, s} }
	sees := func(a, b both) string {
		item := both{map[string]any{"a": a.real, "b": b.real}, map[string]any{"a": a.seen, "b": b.seen}}
		sc := scope{p: &Plan{}, item: &item}
		g := Given{Key: "name", OwnValue: contract.OwnValue{Text: "{item.a}{item.b}"}}
		s := &System{}
		v, err := sc.text(&Engine{}, g, s)
		if err != nil {
			t.Fatal(err)
		}
		return hiddenView([]handedValue{sc.handedOf(&Engine{}, g, v, s)})
	}
	if sees(hid("ana"), open("ana")) == sees(open("ana"), hid("ana")) {
		t.Error("the places do not count")
	}
	if sees(hid("ana pop"), open("")) == sees(hid("ana"), open(" pop")) {
		t.Error("the readable part does not count")
	}
	if sees(hid("ana"), open("x")) != sees(hid("bo"), open("x")) {
		t.Error("the hidden part counts")
	}
	if sees(open("ana"), open("x")) != "" {
		t.Error("nothing is hidden")
	}
}

func TestABlockInsideCountsByWhereSomethingIsHidden(t *testing.T) {
	inside := func(hides ...bool) handedValue {
		b := &Things{Digest: "x", Of: len(hides)}
		var list [][]handedValue
		for _, h := range hides {
			list = append(list, []handedValue{{key: "name", hides: h}})
		}
		b.look(list)
		return (&Plan{Systems: []*System{{Stage: "in", Things: b}}}).handed(&Engine{})[0]
	}
	if a, b := inside(true, false), inside(false, true); !a.hides || !b.hides || a.view == b.view {
		t.Error("two blocks that hide something in other things look the same")
	}
	if inside(true, false).view != inside(true, false).view || inside(false, false).hides {
		t.Error("two blocks that hide the same do not look the same, or nothing counts as hidden")
	}
}

func TestADetailTakesAHiddenAndAReadableValueAsTwo(t *testing.T) {
	list := func(seen ...any) both {
		return both{map[string]any{"x": []any{"ana", "ana"}}, map[string]any{"x": seen}}
	}
	for _, c := range []struct {
		item both
		take string
		want int // 0 for a problem
	}{
		{list("[login 1]", "ana"), contract.TakeAll, 2},
		{list("[login 1]", "[login 1]"), contract.TakeAll, 1},
		{list("ana", "ana"), contract.TakeAll, 1},
		{list("[login 1]", "ana"), "", 0},
		{list("[login 1]", "[login 1]"), "", 1},
	} {
		sc := scope{p: &Plan{}, step: func(string) *System { return nil }, hands: map[string]*both{"b": &c.item}}
		g := Given{Key: "who", OwnValue: contract.OwnValue{From: &contract.OwnFrom{Step: "b", Value: "item.x", Take: c.take}}}
		v, err := sc.taken(&Engine{}, g, contract.TaskInput{Key: "who", Many: true}, Part{}, &System{})
		got, _ := v.real.([]any)
		if len(got) != c.want || (err != nil) != (c.want == 0) {
			t.Errorf("take %q of %v: %v, %v", c.take, c.item.seen, got, err)
		}
		if _, err := one(c.item, []string{"x"}, []string{"x"}); (err != nil) != (len(got) != 1) {
			t.Errorf("one of %v: %v", c.item.seen, err)
		}
	}
}

// Two objects with the same values are the same only when they hide the same ones.
func TestObjectsThatHideOtherFieldsAreNotTheSame(t *testing.T) {
	object := func(first, second any) both {
		return both{map[string]any{"a": "ana", "b": "ana"}, map[string]any{"a": first, "b": second}}
	}
	for _, c := range []struct {
		x, y both
		same bool
	}{
		{object("[login 1]", "ana"), object("ana", "[login 1]"), false},
		{object("[login 1]", "ana"), object("ana", "ana"), false},
		{object("[login 1]", "ana"), object("[login 1]", "ana"), true},
		{object("ana", "ana"), object("ana", "ana"), true},
	} {
		if (keyOf(c.x) == keyOf(c.y)) != c.same {
			t.Errorf("the keys of %v and %v", c.x.seen, c.y.seen)
		}
		list := both{map[string]any{"x": []any{c.x.real, c.y.real}}, map[string]any{"x": []any{c.x.seen, c.y.seen}}}
		if _, err := one(list, []string{"x"}, []string{"x"}); (err == nil) != c.same {
			t.Errorf("one of %v and %v: %v", c.x.seen, c.y.seen, err)
		}
	}
}

func TestTheIDBesideANameConfirmsNoGuess(t *testing.T) {
	table := strings.NewReplacer(`"id":"login"`, `"id":"city"`, `{"key":"name","label":"Name"},`, "").Replace(fromPeople("by_cursor", ""))
	for _, c := range []struct{ guess, person string }{{"ana", "ana (one), ana (two), bo"}, {"cy", "ana, cy, bo"}} {
		w := newTeams()
		w.people = []any{staffer("ana", "hidden", "one"), staffer(c.guess, "seen", "two"), staffer("bo", "seen", "three")}
		e, _ := w.tables(t, tableTask(table, eachLogin))
		names := func(req Request) string {
			seen, _, err := e.SeenThings(planOwnTask(t, e, "x", req).Blocks()[0].Things.ID, ThingQuery{})
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, x := range seen {
				out = append(out, x.Name)
			}
			return strings.Join(out, ", ")
		}
		if got := names(Request{Seen: seesPeople}); got != "[login ana], "+c.guess+", bo" {
			t.Errorf("the AI tool sees %s", got)
		}
		if got := names(Request{}); got != c.person {
			t.Errorf("a person sees %s, want %s", got, c.person)
		}
	}
}

// A list of one system shows the same value in the same way everywhere, also to a block in a block.
func TestABlockInABlockKeepsHiddenThingsOfOneListApart(t *testing.T) {
	for _, table := range []bool{false, true} {
		w := newTeams()
		w.people = peopleOf("ana* cy bo")
		e, _ := w.tables(t, oneList(table, `{"key":"sorted","list":{FROM,"do":"sort","by":"login"}},
		  {"key":"one","list":{FROM,"do":"filter","where":[{"field":"login","is":"is","value":"bo"}]}},
		  {"key":"outer","each":{"step":"one","list":"items","steps":[
		    {"key":"use","system":"dir","action":"search","input":{"name":{"item":"login"}}},
		    {"key":"inner","each":{"step":"sorted","list":"items","steps":[{"key":"make","system":"dir","action":"create","input":{"name":{"item":"login"}}}]}}]}}`, ""))
		p := planOwnTask(t, e, "x", Request{Seen: seesPeople})
		thing, err := e.Thing(p.source("outer").Things.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if got := counts(t, thing.Plan.source("inner")); got != "will_make 3" {
			t.Errorf("table %v: %s", table, got)
		}
	}
}
