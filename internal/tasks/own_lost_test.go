// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

const (
	oneTable   = `{"key":"one","label":"One","columns":[{"key":"n","label":"N"}]}`
	lostPeople = `{"key":"people","system":"dir","action":"by_cursor","input":{"team":{"item":"n"},"facts":{"always":["active"]}}}`
	lostActive = `{"key":"active","list":{"step":"people","list":"people","do":"filter","where":[{"field":"active","is":"is","value":true}]}}`
	lostBlock  = `{"key":"b","each":{"table":"one","steps":[` + lostPeople + `,` + lostActive + `]}},`
	lostRows   = `{"key":"all","system":"dir","action":"rows"},`
	lostAll    = `{"key":"all","system":"dir","action":"by_cursor","input":{"facts":{"always":["active"]}}},`
	// lostLook looks for each account's group, so that it gives what the system found.
	lostLook = `{"key":"b","each":{"table":"users","steps":[{"key":"look","system":"dir","action":"search","input":{"name":{"item":"uid"}}}]}},`
)

// lostCase is a task that deletes the groups of the accounts that are not in a list from inside a
// block.
type lostCase struct {
	name, steps, in string
	// people are the logins with whether they are active, by default ana, who is, and bo, of whom it
	// is not known.
	people []any
	// fails is the group whose search fails before the lookup.
	fails string
	// rows are what the action rows gives.
	rows []any
	// says is why the lookup stops, or "" when it runs, and left what is left then.
	says string
	left string
	// looked is what is left after the lookup, when that is not left: the step that deletes is held
	// back by a comparison the lookup looked in, which was not sure.
	looked string
}

// uses are the tables of the task, and tables what is in them.
func (c lostCase) uses() string {
	if strings.Contains(c.steps, `"table":"one"`) {
		return usersTable + "," + oneTable
	}
	return usersTable
}

func (c lostCase) tables() Request {
	in := map[string]TableGiven{"users": {Text: "uid,cn,seats\nana,,\nbo,,\n"}}
	if c.uses() != usersTable {
		in["one"] = TableGiven{Text: "n\nx\n"}
	}
	return Request{Tables: in}
}

func (c lostCase) world() *teams {
	w := newTeams(c.rows...)
	w.groups["a1"], w.groups["a2"] = &team{name: "ana"}, &team{name: "bo"}
	if w.people = c.people; w.people == nil {
		w.people = []any{knownAs("ana", true), knownAs("bo", nil)}
	}
	if c.fails != "" {
		failed := false
		w.stop = func(action string, in map[string]any) string {
			if action == "search" && in["name"] == c.fails && !failed {
				failed = true
				return "no answer"
			}
			return ""
		}
	}
	return w
}

func knownAs(login string, active any) any {
	return map[string]any{"login": login, "active": active}
}

func lostDrop(from, list string) string {
	return strings.Replace(dropOld, `"step":"diff","list":"only_second"`, `"step":"`+from+`","list":"`+list+`"`, 1)
}

// lookTask looks in the list and deletes the groups of the accounts it did not find.
func (c lostCase) lookTask() string {
	return withStop(strings.TrimSuffix(tableTask(c.uses(), c.steps+`{"key":"with","list":{"table":"users","do":"lookup","by":"uid","in":`+c.in+`}},
	 {"key":"gone","list":{"step":"with","list":"items","do":"filter","where":[{"field":"match","is":"empty"}]}},`+lostDrop("gone", "items")), "}")+"STOP}", stopRemoved)
}

// compareTask is lookTask with a comparison.
func (c lostCase) compareTask() string {
	return withStop(strings.TrimSuffix(tableTask(c.uses(), c.steps+`{"key":"diff","list":{"do":"compare","first":`+c.in+`,"second":{"table":"users","by":"uid"}}},`+dropOld), "}")+"STOP}", stopRemoved)
}

func TestAListFromInsideABlockThatLostSomething(t *testing.T) {
	const (
		inActive = `{"step":"b","list":"steps.active.items","by":"login"}`
		row      = "a step was not sure of 1 row."
		thing    = "1 thing in it could not be worked out."
	)
	four := []any{knownAs("ana", true), knownAs("cy", true), knownAs("di", true), knownAs("bo", true)}
	for _, c := range []lostCase{
		{name: "a filter in the block", steps: lostBlock, in: inActive, says: row},
		{name: "a sort of what the block gave", steps: lostBlock + `{"key":"sorted","list":{"step":"b","list":"steps.active.items","do":"sort","by":"login"}},`,
			in: `{"step":"sorted","list":"items","by":"login"}`, says: row},
		{name: "a filter of the things", steps: lostBlock + `{"key":"some","list":{"step":"b","do":"filter","where":[{"field":"item.n","is":"is","value":"x"}]}},`,
			in: `{"step":"some","list":"items.steps.active.items","by":"login"}`, says: row},
		{name: "groups of the things", steps: lostBlock + `{"key":"by","list":{"step":"b","do":"group","by":"item.n"}},`,
			in: `{"step":"by","list":"items.items.steps.active.items","by":"login"}`, says: row},
		{name: "a block in the block", steps: lostRows + `{"key":"o","each":{"step":"all","list":"rows","steps":[{"key":"i","each":{"step":"o","list":"item.members","steps":[` +
			strings.Replace(lostPeople, `"item":"n"`, `"item":"value"`, 1) + `,` + lostActive + `]}}]}},`,
			rows: []any{map[string]any{"name": "x", "members": []any{"y"}}},
			in:   `{"step":"o","list":"steps.i.steps.active.items","by":"login"}`, says: row},
		{name: "a step left out for a fact", steps: lostAll + `{"key":"b","each":{"step":"all","list":"people","steps":[
			{"key":"mine","system":"dir","action":"search","if":[{"item":"active","is":"is","value":true}],"input":{"name":{"item":"login"}}}]}},`,
			in: `{"step":"b","list":"steps.mine.found","by":"name"}`, says: thing},
		{name: "a step that surely has nothing to do", steps: lostAll + `{"key":"b","each":{"step":"all","list":"people","steps":[
			{"key":"mine","system":"dir","action":"search","if":[{"item":"active","is":"is","value":true}],"input":{"name":{"item":"login"}}}]}},`,
			people: []any{knownAs("ana", true), knownAs("bo", false)},
			in:     `{"step":"b","list":"steps.mine.found","by":"name"}`, left: "ana="},
		{name: "a step that another condition surely leaves out", steps: lostAll + `{"key":"b","each":{"step":"all","list":"people","steps":[
			{"key":"mine","system":"dir","action":"search","if":[{"item":"active","is":"is","value":true},{"item":"login","is":"is","value":"ana"}],"input":{"name":{"item":"login"}}}]}},`,
			in: `{"step":"b","list":"steps.mine.found","by":"name"}`, left: "ana="},
		{name: "a step after one that lost a row", steps: `{"key":"b","each":{"table":"one","steps":[` + lostPeople + `,
			{"key":"active","list":{"step":"people","list":"people","do":"filter","where":[{"field":"active","is":"is","value":false}]}},
			{"key":"mine","system":"dir","action":"search","if":[{"from":{"step":"active","value":"count"},"is":"more_than","value":0}],"input":{"name":{"always":"bo"}}}]}},`,
			in: `{"step":"b","list":"steps.mine.found","by":"name"}`, says: thing},
		{name: "a thing that fails", steps: lostLook, fails: "bo", in: `{"step":"b","list":"steps.look.found","by":"name"}`, says: thing},
		{name: "what a thing was taken from, when it fails", steps: lostLook, fails: "bo", in: `{"step":"b","by":"item.uid"}`, left: "ana=, bo="},
		{name: "a list read in pages", people: four, steps: `{"key":"b","each":{"table":"one","steps":[` + lostPeople + `]}},`,
			in: `{"step":"b","list":"steps.people.people","by":"login"}`, left: "ana=, bo="},
		{name: "a list that can't be read to its end", people: four, steps: `{"key":"b","each":{"table":"one","steps":[{"key":"people","system":"dir","action":"stuck"},{"key":"group","system":"dir","action":"search","input":{"name":{"item":"n"}}}]}},`,
			in: `{"step":"b","list":"steps.people.people","by":"login"}`, says: "of a longer list"},
		{name: "a block of one action that reads in pages", people: four, steps: `{"key":"b","each":{"table":"one"},"system":"dir","action":"by_cursor","input":{"team":{"item":"n"}}},`,
			in: `{"step":"b","list":"steps.b.people","by":"login"}`, left: "ana=, bo="},
		{name: "a block of one action", steps: `{"key":"b","each":{"table":"users"},"system":"dir","action":"search","input":{"name":{"item":"uid"}}},`,
			in: `{"step":"b","list":"steps.b.found","by":"name"}`, left: "ana=, bo="},
		{name: "a block of one action that fails", steps: `{"key":"b","each":{"table":"users"},"system":"dir","action":"search","input":{"name":{"item":"uid"}}},`, fails: "bo",
			in: `{"step":"b","list":"steps.b.found","by":"name"}`, says: thing},
		{name: "all is known", steps: lostBlock, people: []any{knownAs("ana", true), knownAs("bo", false)}, in: inActive, left: "ana="},
		{name: "one side of a comparison in the block", people: []any{knownAs("ana", true), knownAs("bo", nil)},
			steps: `{"key":"accounts","list":{"table":"users","do":"sort","by":"uid"}},{"key":"b","each":{"table":"one","steps":[` + lostPeople + `,` + lostActive + `,
			 {"key":"both","list":{"do":"compare","first":{"step":"accounts","list":"items","by":"uid"},"second":{"step":"active","list":"items","by":"login"}}}]}},`,
			in: `{"step":"b","list":"steps.both.only_first","by":"uid"}`, left: "bo=", looked: "ana=, bo="},
	} {
		if c.left == "" {
			c.left = "ana=, bo="
		}
		if c.looked == "" {
			c.looked = c.left
		}
		t.Run(c.name, func(t *testing.T) {
			w := c.world()
			e, _ := w.tables(t, c.lookTask())
			p := planOwnTask(t, e, "x", c.tables())
			b := p.source("with").Blocked
			if c.says == "" {
				if b != nil {
					t.Fatalf("it stops: %s", b.English())
				}
				if len(p.Blocked()) == 0 && p.source("drop").LeftOut == nil {
					startPlan(t, e, p)
				}
			} else if b == nil || !strings.Contains(b.English(), c.says) {
				t.Errorf("blocked: %v", b)
				startPlan(t, e, p)
			}
			if got := w.names(); got != c.looked {
				t.Errorf("a lookup leaves %s", got)
			}

			w = c.world()
			e, _ = w.tables(t, c.compareTask())
			p = planOwnTask(t, e, "x", c.tables())
			if c.says == "" {
				if len(p.source("diff").Holes) > 0 {
					t.Errorf("a comparison is not sure: %v", p.source("diff").Holes)
				}
			} else if len(p.Blocked()) == 0 {
				t.Error("a comparison does not stop")
			}
			if len(p.Blocked()) == 0 && p.source("drop").LeftOut == nil {
				startPlan(t, e, p)
			}
			if got := w.names(); got != c.left {
				t.Errorf("a comparison leaves %s", got)
			}
		})
	}
}

// Inside a block a step can look in what an earlier block gave for the thing in hand.
func TestALookupInTheThingInHand(t *testing.T) {
	const (
		gone = `{"key":"gone","list":{"step":"with","list":"items","do":"filter","where":[{"field":"match","is":"empty"}]}},
		 {"key":"find","system":"dir","action":"search","if":[{"from":{"step":"gone","value":"count"},"is":"more_than","value":0}],"input":{"name":{"from":{"step":"gone","value":"NAME","take":"first"}}}},
		 {"key":"out","system":"dir","action":"delete","input":{"id":{"from":{"step":"find","value":"found.id"}}}}]}}`
		// with looks for the members of each team among those that a step before found to be active.
		with = `{"key":"b2","each":{"step":"b","steps":[{"key":"with","list":{"step":"b2","list":"item.item.members","do":"lookup","by":"value","in":{"step":"b2","list":"item.steps.active.items","by":"login"}}},`
	)
	inner := strings.Replace(lostPeople, `"item":"n"`, `"item":"name"`, 1) + `,` + lostActive
	teams := lostRows + `{"key":"b","each":{"step":"all","list":"rows","steps":[` + inner + `]}},` + with + strings.Replace(gone, "NAME", "items.value", 1)
	for _, c := range []struct {
		name, steps string
		bo          any
		says, left  string
	}{
		{"a step before lost a row of it", teams, nil, "a step was not sure of 1 row.", "ana=, bo="},
		{"nothing is lost", teams, false, "", "ana="},
		// The members of ana's team are all there, whoever else was left out.
		{"another thing was left out for a fact", lostAll + `{"key":"rows","system":"dir","action":"rows"},
		 {"key":"full","list":{"step":"all","list":"people","do":"lookup","by":"login","as":"team","in":{"step":"rows","list":"rows","by":"name"}}},
		 {"key":"active","list":{"step":"full","list":"items","do":"filter","where":[{"field":"active","is":"is","value":true}]}},
		 {"key":"b2","each":{"step":"active","list":"items","steps":[
		 {"key":"with","list":{"step":"rows","list":"rows","do":"lookup","by":"name","in":{"step":"b2","list":"item.team.members","by":"value"}}},` + strings.Replace(gone, "NAME", "items.name", 1), nil, "", "ana="},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := lostCase{rows: []any{row("ana", "", "ana", "bo")}, people: []any{knownAs("ana", true), knownAs("bo", c.bo)}}.world()
			if strings.Contains(c.steps, "full") {
				w.rows = []any{row("ana", "", "ana"), row("bo", "", "bo")}
			}
			e, _ := w.tables(t, `{"version":2,"name":"Groups","systems":{"dir":{"integration":"teams"}},"steps":[`+c.steps+`]}`)
			p := planOwnTask(t, e, "x", Request{})
			if c.says == "" {
				startPlan(t, e, p)
			} else if b := p.Blocked(); len(b) == 0 || !strings.Contains(b[0].English(), c.says) {
				t.Errorf("blocked: %v", b)
			}
			if got := w.names(); got != c.left {
				t.Errorf("it leaves %s", got)
			}
		})
	}
}

// A block that changes something ends before the lookup, so the lookup stops the run.
func TestALookupInABlockThatDidNotDoEverything(t *testing.T) {
	for _, fails := range []string{"", "bo"} {
		c := lostCase{steps: `{"key":"b","each":{"table":"users","steps":[{"key":"made","system":"dir","action":"create","input":{"name":{"text":"new {item.uid}"}}},
		 {"key":"look","system":"dir","action":"search","input":{"name":{"item":"uid"}}}]}},`, in: `{"step":"b","list":"steps.look.found","by":"name"}`}
		w := c.world()
		e, _ := w.tables(t, tableTask(usersTable, c.steps+`{"key":"with","list":{"table":"users","do":"lookup","by":"uid","in":`+c.in+`}}`))
		p := planOwnTask(t, e, "x", c.tables())
		if fails != "" {
			w.stop = func(action string, in map[string]any) string {
				if action == "create" && in["name"] == "new "+fails {
					return "no room"
				}
				return ""
			}
		}
		r := startPlan(t, e, p)
		want := "ana=, bo=, new ana=, new bo="
		if fails != "" {
			want = "ana=, bo=, new ana="
			if n := r.Plan.source("with").Steps[0].Items[0].Note; n == nil || !strings.Contains(n.English(), "1 thing in it could not be worked out.") {
				t.Errorf("the lookup says %v", n)
			}
		}
		if got := w.names(); got != want {
			t.Errorf("with %q failing it leaves %s", fails, got)
		}
	}
}

func TestWhereTheValuesOfAListComeFrom(t *testing.T) {
	one, two := contract.OwnSide{Step: "one", List: "a"}, contract.OwnSide{Step: "two", List: "b"}
	compare := contract.OwnList{Do: contract.ListCompare, First: &one, Second: &two}
	of := func(do string) contract.OwnList {
		return contract.OwnList{Do: do, Step: "one", List: "a", In: &contract.OwnIn{Step: "two", List: "b"}}
	}
	for _, c := range []struct {
		list       contract.OwnList
		path, want string
	}{
		{of(contract.ListFilter), "items", "one a"},
		{of(contract.ListSort), "items.x.y", "one a.x.y"},
		{of(contract.ListGroup), "items", "one a"},
		{of(contract.ListGroup), "items.key", "one a"},
		{of(contract.ListGroup), "items.items.x", "one a.x"},
		{of(contract.ListTotal), "items.x", "one a"},
		{of(contract.ListLookup), "items.x", "one a.x"},
		{of(contract.ListLookup), "items.match.x", "one a, two b.x"},
		{compare, "only_first.x", "one a.x"},
		{compare, "only_second", "two b"},
		{compare, "same.first.x", "one a.x, two b"},
		{compare, "different.second.x", "one a, two b.x"},
		{compare, "different", "one a, two b"},
		{compare, "counts.same", "one a, two b"},
	} {
		var got []string
		for _, v := range through(&c.list, splitPath(c.path)) {
			got = append(got, v.side.Step+" "+strings.Join(v.path, "."))
		}
		if s := strings.Join(got, ", "); s != c.want {
			t.Errorf("%s in %s: %s, not %s", c.path, c.list.Do, s, c.want)
		}
	}
}

const (
	innerAccounts = `{"key":"accounts","list":{"table":"users","do":"sort","by":"uid"}},`
	innerDiff     = `{"key":"diff","list":{"do":"compare","first":{"step":"active","list":"items","by":"login"},"second":{"step":"accounts","list":"items","by":"uid"}}}`
	// innerBlock compares inside a block: for each row of the table, the active people with the accounts.
	innerBlock = innerAccounts + `{"key":"b","each":{"table":"one","steps":[` + lostPeople + `,` + lostActive + `,` + innerDiff + `]}},`
)

// innerDrops are ways to delete the groups of what a comparison inside a block found.
func innerDrops() []lostCase {
	inThing := `{"key":"b2","each":{"step":"b","steps":[` + strings.Replace(dropOld, `"step":"diff","list":"only_second"`, `"step":"b2","list":"item.steps.diff.only_second"`, 1) + `]}}`
	return []lostCase{
		{name: "the list in the block", steps: innerBlock + lostDrop("b", "steps.diff.only_second")},
		{name: "a filter of it", steps: innerBlock + `{"key":"some","list":{"step":"b","list":"steps.diff.only_second","do":"filter","where":[{"field":"uid","is":"not_empty"}]}},` + lostDrop("some", "items")},
		{name: "a filter of the things", steps: innerBlock + `{"key":"some","list":{"step":"b","do":"filter","where":[{"field":"item.n","is":"is","value":"x"}]}},` + lostDrop("some", "items.steps.diff.only_second")},
		{name: "groups of the things", steps: innerBlock + `{"key":"by","list":{"step":"b","do":"group","by":"item.n"}},` + lostDrop("by", "items.items.steps.diff.only_second")},
		{name: "a lookup in it", steps: innerBlock + `{"key":"with","list":{"table":"users","do":"lookup","by":"uid","in":{"step":"b","list":"steps.diff.only_second","by":"uid"}}},
		 {"key":"some","list":{"step":"with","list":"items","do":"filter","where":[{"field":"match","is":"not_empty"}]}},` + lostDrop("some", "items")},
		{name: "a list step in the block", steps: strings.Replace(innerBlock, innerDiff, innerDiff+`,{"key":"old","list":{"step":"diff","list":"only_second","do":"sort","by":"uid"}}`, 1) + lostDrop("b", "steps.old.items")},
		{name: "the thing in hand", steps: innerBlock + inThing},
		{name: "a block in the block", rows: []any{map[string]any{"name": "x", "members": []any{"y"}}},
			steps: innerAccounts + lostRows + `{"key":"o","each":{"step":"all","list":"rows","steps":[{"key":"i","each":{"step":"o","list":"item.members","steps":[` +
				strings.Replace(lostPeople, `"item":"n"`, `"item":"value"`, 1) + `,` + lostActive + `,` + innerDiff + `]}}]}},` + lostDrop("o", "steps.i.steps.diff.only_second")},
	}
}

func (c lostCase) dropTask(stop string) string {
	return withStop(strings.TrimSuffix(tableTask(c.uses(), c.steps), "}")+"STOP}", stop)
}

func TestAComparisonInsideABlockNeedsABrake(t *testing.T) {
	for _, c := range innerDrops() {
		t.Run(c.name, func(t *testing.T) {
			saveFails(t, c.dropTask(""), `"stop_if": [{"more_than":10,"of":"removed"}]`)
			saveFails(t, c.dropTask(stopRemoved), "")
		})
	}
	// Only looking at what it found needs no rule.
	saveFails(t, lostCase{steps: innerBlock + `{"key":"say","each":{"step":"b","list":"steps.diff.only_second","steps":[{"key":"find","system":"dir","action":"search","input":{"name":{"item":"uid"}}}]}}`}.dropTask(""), "")
}

func TestAComparisonInsideABlockThatIsNotSure(t *testing.T) {
	for _, c := range innerDrops() {
		for _, x := range []struct {
			name string
			bo   any
			left string
		}{{"not known", nil, "ana=, bo="}, {"not active", false, "ana="}} {
			t.Run(c.name+", "+x.name, func(t *testing.T) {
				c.people = []any{knownAs("ana", true), knownAs("bo", x.bo)}
				w := c.world()
				e, _ := w.tables(t, c.dropTask(stopRemoved))
				p := planOwnTask(t, e, "x", c.tables())
				b := p.Blocked()
				if x.bo == nil && (len(b) == 0 || !strings.Contains(b[0].English(), "an earlier step was not sure of them. One of them could be what seems to be missing")) {
					t.Errorf("blocked: %v", b)
				}
				if len(b) == 0 {
					startPlan(t, e, p)
				} else if x.bo != nil {
					t.Errorf("it stops: %s", b[0].English())
				}
				if got := w.names(); got != x.left {
					t.Errorf("it leaves %s", got)
				}
			})
		}
	}
}

// Everything a comparison found can't be taken away by one action, because nothing counts that.
func TestAllThatAComparisonFoundInOneAction(t *testing.T) {
	const once = "It takes away everything a comparison found at once"
	drop := func(from string) string {
		return `{"key":"out","system":"dir","action":"delete","input":{"id":{"from":{"step":"` + from + `,"take":"first"}}}}`
	}
	find := `{"key":"find","system":"dir","action":"search","input":{"name":{"item":"uid"}}}`
	for _, c := range []struct{ name, steps, want string }{
		{"of a comparison in a block", innerBlock + drop(`b","value":"steps.diff.only_second.uid"`), once},
		{"looked up for each thing a comparison found", strings.TrimSuffix(innerBlock, ",") + `,{"key":"c","each":{"step":"b","list":"steps.diff.only_second","steps":[` + find + `]}},` + drop(`c","value":"steps.find.found.id"`), once},
		{"in the thing in hand", innerBlock + `{"key":"b2","each":{"step":"b","steps":[{"key":"out","system":"dir","action":"delete","input":{"id":{"item":"steps.diff.only_second.uid"}}}]}}`, once},
		{"what one thing holds", innerBlock + `{"key":"c","each":{"step":"b","list":"steps.diff.only_second","steps":[` + find + `,` + drop(`find","value":"found.id"`) + `]}}`, ""},
		{"a list of what one thing holds", innerBlock + `{"key":"c","each":{"step":"b","list":"steps.diff.only_second","steps":[` + find + `,{"key":"mine","list":{"step":"find","list":"found","do":"sort","by":"id"}},` + drop(`mine","value":"items.id"`) + `]}}`, ""},
		{"how many there were", innerBlock + strings.Replace(innerDiff, `"key":"diff","list":{"do":"compare","first":{"step":"active","list":"items"`, `"key":"diff2","list":{"do":"compare","first":{"step":"b","list":"steps.active.items"`, 1) + `,{"key":"out","system":"dir","action":"delete","input":{"id":{"text":"{steps.diff2.counts.only_second}"}}}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) { saveFails(t, lostCase{steps: c.steps}.dropTask(stopRemoved), c.want) })
	}
}
