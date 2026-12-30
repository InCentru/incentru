// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// hiddenPeople gives the people of the two lists: those of the first are in the city of that name. A
// login with a star is one the AI tool sees only as a placeholder there.
func hiddenPeople(first, second string) (people []any) {
	for city, logins := range map[string]string{"first": first, "second": second} {
		for _, login := range strings.Fields(logins) {
			name := "seen"
			if strings.HasSuffix(login, "*") {
				login, name = strings.TrimSuffix(login, "*"), "hidden"
			}
			people = append(people, staffer(login, name, city))
		}
	}
	return people
}

// seesPeople is the copy of an answer in which the logins of the people named hidden are placeholders.
func seesPeople(_ string, out any) any {
	raw, _ := json.Marshal(out)
	var v any
	_ = json.Unmarshal(raw, &v)
	list, _ := fieldOf(v, "people").([]any)
	for _, x := range list {
		if m := x.(map[string]any); m["name"] == "hidden" {
			m["login"] = "[login " + strings.ToLower(m["login"].(string)) + "]"
		}
	}
	return v
}

// halves are two list steps, first and second, over the people of one read. With long, they are read
// from a table, and the lists are kept tables.
func halves(long bool, steps string) string {
	const read = `{"key":"people","system":"dir","action":"by_cursor"},`
	from, city, table := `"step":"people","list":"people"`, "home.city", ""
	if long {
		from, city, table = `"table":"staff"`, "city", strings.Replace(fromPeople("by_cursor", ""), `"id":"login",`, "", 1)
	}
	half := func(name string) string {
		return `{"key":"` + name + `","list":{` + from + `,"do":"filter","where":[{"field":"` + city + `","is":"is","value":"` + name + `"}]}},`
	}
	return tableTask(table, read+half("first")+half("second")+steps)
}

func TestAComparisonMatchesHiddenAndReadableValuesApart(t *testing.T) {
	const diff = `{"key":"diff","list":{"do":"compare","first":{"step":"first","list":"items","by":"login"},"second":{"step":"second","list":"items","by":"login"}}}`
	for _, c := range []struct{ name, first, second, want, holes, person string }{
		{"hidden in both", "ana* bo* cy", "ANA* di* cy", "3 3 1 1 0 2 0", "", "3 3 1 1 0 2 0"},
		{"all hidden, some in one list", "ana* bo*", "ana*", "2 1 1 0 0 1 0", "", "2 1 1 0 0 1 0"},
		{"hidden in the first only", "ana* bo", "ana bo", "2 2 0 1 0 1 1", "first", "2 2 0 0 0 2 0"},
		{"hidden in the second only", "ana bo", "ana* bo", "2 2 1 0 0 1 1", "second", "2 2 0 0 0 2 0"},
		{"no readable one is left", "ana* bo", "bo", "2 1 1 0 0 1 0", "", "2 1 1 0 0 1 0"},
		{"hidden alone in both", "ana* bo", "cy* di", "2 2 1 1 0 0 2", "first second", "2 2 2 2 0 0 0"},
		{"hidden twice", "ana* ana* bo", "ana bo", "3 2 0 1 0 1 2", "first", "3 2 0 0 0 1 3"},
	} {
		for _, long := range []bool{false, true} {
			w := newTeams()
			w.people = hiddenPeople(c.first, c.second)
			e, _ := w.tables(t, halves(long, diff+`,{"key":"say","system":"dir","action":"search","input":{"name":{"always":"x"}}}`))
			p := planOwnTask(t, e, "x", Request{Seen: seesPeople})
			var holes []string
			for _, side := range sideWords {
				if h, ok := p.source("diff").Holes[side]; ok {
					holes = append(holes, side)
					if !strings.Contains(h.English(), "the AI tool cannot see what they are matched by") {
						t.Errorf("%s: %s", c.name, h.English())
					}
				}
			}
			if got := numbersOf(t, p, "diff"); got != c.want || strings.Join(holes, " ") != c.holes {
				t.Errorf("%s, long %v: %s with holes in %v", c.name, long, got, holes)
			}
			p = planOwnTask(t, e, "x", Request{})
			if got := numbersOf(t, p, "diff"); got != c.person || len(p.source("diff").Holes) > 0 {
				t.Errorf("%s, long %v, run by a person: %s", c.name, long, got)
			}
		}
	}
}

func TestALookupMatchesHiddenAndReadableValuesApart(t *testing.T) {
	const look = `{"key":"with","list":{"step":"first","list":"items","do":"lookup","by":"login","in":{"step":"second","list":"items","by":"login"}}}`
	const missing = `,{"key":"add","each":{"step":"with","list":"items","where":[{"field":"match","is":"empty"}],"steps":[{"key":"make","system":"dir","action":"create","input":{"name":{"item":"login"}}}]}}`
	for _, c := range []struct {
		name, first, second, found string
		sure                       bool
	}{
		{"hidden in both", "ana* bo", "ana* bo", "ana bo", true},
		{"hidden in the first only", "ana* bo", "ana bo", "bo", false},
		{"hidden in the second only", "ana bo", "ana* bo", "bo", false},
		{"no readable one is left", "ana* bo", "bo", "bo", true},
		{"one nobody looks up", "bo", "ana* bo", "bo", true},
	} {
		for _, long := range []bool{false, true} {
			w := newTeams()
			w.people = hiddenPeople(c.first, c.second)
			e, _ := w.tables(t, halves(long, look+`,{"key":"say","system":"dir","action":"search","input":{"name":{"always":"x"}}}`))
			found := func(p *Plan) string {
				var out []string
				items, _ := fieldOf(p.source("with").Steps[0].Items[0].Out, listItems).([]any)
				for _, x := range items {
					if login, ok := fieldOf(fieldOf(x, "match"), "login").(string); ok {
						out = append(out, login)
					}
				}
				return strings.Join(out, " ")
			}
			p := planOwnTask(t, e, "x", Request{Seen: seesPeople})
			if warned := len(p.source("with").Steps[0].Items[0].Warnings) > 0; found(p) != c.found || warned == c.sure {
				t.Errorf("%s, long %v: found %q, warned %v", c.name, long, found(p), warned)
			}

			e, _ = w.tables(t, halves(long, look+missing))
			if b := planOwnTask(t, e, "x", Request{Seen: seesPeople}).source("with").Blocked; (b == nil) != c.sure || b != nil && b.English() != lookupHidden.English() {
				t.Errorf("%s, long %v, with a change after it: %v", c.name, long, b)
			}
			if b := planOwnTask(t, e, "x", Request{}).source("with").Blocked; b != nil {
				t.Errorf("%s, long %v, run by a person: %s", c.name, long, b.English())
			}
		}
	}
}

func TestFieldsAreComparedWithoutConfirmingAHiddenValue(t *testing.T) {
	list := func(words string) (out []both) {
		for _, x := range strings.Fields(words) {
			v := both{x, x}
			if name, hidden := strings.CutSuffix(x, "*"); hidden {
				v = both{name, "[name " + name + "]"}
			}
			out = append(out, v)
		}
		return out
	}
	for _, c := range []struct{ a, b, want string }{
		{"ana", "ana", "same"},
		{"ana*", "ana*", "same"},
		{"ana* bo", "bo ana*", "same"},
		{"ana*", "cy*", "different"},
		{"ana*", "", "different"},
		{"ana* bo", "bo", "different"},
		{"ana*", "ana", "not sure"},
		{"ana*", "nobody", "not sure"},
		{"bo ana", "ana* bo", "not sure"},
		{"bo", "ana* bo", "different"},
	} {
		same, sure := sameSeen(list(c.a), list(c.b))
		if got := map[string]string{"true true": "same", "false true": "different", "false false": "not sure"}[fmt.Sprint(same, sure)]; got != c.want {
			t.Errorf("%q and %q: %s, not %s", c.a, c.b, got, c.want)
		}
	}
}

// A row set apart at its second field is not counted as different at its first.
func TestARowSetApartHasNoDifferences(t *testing.T) {
	x, y := map[string]any{"a": "1", "b": "ana"}, map[string]any{"a": "2", "b": "ana"}
	c := &comparison{s: &System{List: &contract.OwnList{Fields: []contract.OwnField{{First: "a", Second: "a"}, {First: "b", Second: "b"}}}},
		sides: [2]*comparedSide{{word: "first", name: i18n.V("A")}, {word: "second", name: i18n.V("B")}}, reasons: map[string]*apartGroup{}}
	hiddenX := both{x, map[string]any{"a": "1", "b": "[name 1]"}}
	if err := c.pair(rowOf{both: hiddenX}, rowOf{both: both{y, y}}); err != nil || c.nApart != 2 || c.s.differs != 0 {
		t.Errorf("%v: %d set apart, %d differences", err, c.nApart, c.s.differs)
	}
}
