// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func filtersText(found map[string][]string) string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(found)) {
		out = append(out, k+": "+strings.Join(found[k], " "))
	}
	return strings.Join(out, "; ")
}

func TestTaskFilters(t *testing.T) {
	each := func(cond string) string { return "steps.find.out.users.filter(u, " + cond + ")" }
	for expr, want := range map[string]string{
		// A piece of a field is compared.
		each("u.email.contains(input.q)"):                                                                             "q: email",
		each("input.q == '' || u.email.contains(input.q) || u.name == input.q"):                                       "q: email",
		each("u.name.startsWith(input.q)"):                                                                            "q: name",
		each("u.name.matches('^' + input.q)"):                                                                         "q: name",
		each("u.created >= input.when.from"):                                                                          "when: created",
		each("u.name < input.q"):                                                                                      "q: name",
		each("input.q.contains(u.email)"):                                                                             "q: email",
		each("u.email.lowerAscii().contains(input['q'].lowerAscii())"):                                                "q: email",
		each("get(u, 'profile.email').contains(get(input, 'q'))"):                                                     "q: email",
		each("u[?'email'].orValue('').contains(input.?q.orValue(''))"):                                                "q: email",
		each("fact(u, 'email').contains(input.q)"):                                                                    "q: email",
		each("u.email.split('@')[1] == input.q"):                                                                      "q: email",
		each("u.email.substring(0, input.n) == 'a'"):                                                                  "n: email",
		each("u.email.replace(input.q, '') != u.email"):                                                               "q: email",
		each("u.email.indexOf(input.q) == 0"):                                                                         "q: email",
		each("size(u.email) > input.n"):                                                                               "n: email",
		each("size(u.email) == input.n"):                                                                              "n: email",
		each("[u.email, input.q].sort()[0] == input.q"):                                                               "q: email",
		each("(input.byname ? u.name : u.email).contains(input.q)"):                                                   "q: email name",
		each("[u.name, u.email].exists(x, x.contains(input.q))"):                                                      "q: email name",
		each("cel.bind(e, u.email, e.contains(input.q))"):                                                             "q: email",
		each("cel.bind(i, input, u.email.contains(i.q))"):                                                             "*: email",
		each("{u.email: 1}.exists(k, k.contains(input.q))"):                                                           "q: email",
		each("toJSON(u).contains(input.q)"):                                                                           "q: users",
		"steps.find.out.users.map(u, {'who': u.email}).filter(x, x.who.contains(input.q))":                            "q: email",
		"steps.find.out.users.map(u, {'name': u.status}).filter(x, x.name.contains(input.q))":                         "q: status",
		"steps.find.out.users.map(u, merge(u, {'who': u.email})).filter(x, x.who.contains(input.q))":                  "q: email who",
		"steps.find.out.users.sortBy(u, u.name).filter(u, u.email.contains(input.q))":                                 "q: email",
		"steps.find.out.users.map(u, {string(u.id): u.email, 'a': u.city}).filter(x, x.a.contains(input.q))":          "q: city email id",
		"steps.find.out.users.map(u, merge({string(u.id): u.email}, {'a': u.city})).filter(x, x.a.contains(input.q))": "q: city email id",
		each("textPart(u.note, 0, 100).text.contains(input.q)"):                                                       "q: note text",
		each("u.age in lists.range(input.n)"):                                                                         "n: age",
		"toJSON(steps.find.out).contains(input.q) ? [1] : []":                                                         "q: ",
		"toJSON(steps).contains(input.q) ? [1] : []":                                                                  "q: ",
		// Whole values are, or no field at all.
		each("u.email == input.q"):                                        "",
		each("u.email.lowerAscii() == input.q.trim().lowerAscii()"):       "",
		each("u.email != input.q"):                                        "",
		each("u.email in input.list"):                                     "",
		each("u.email in input.q.split(',')"):                             "",
		each("input.q in u.groups"):                                       "",
		each("u.groups.exists(g, g.name == input.q)"):                     "",
		each("input.q.contains('x') && u.email.endsWith('@example.org')"): "",
		each("input.all || u.status == 'open'"):                           "",
		"steps.find.ok ? input.list : []":                                 "",
	} {
		task := contract.Task{Steps: []contract.Step{{Key: "find", Action: "find"}, {Key: "do", Action: "do", Each: expr}}}
		found, err := TaskFilters(task, false)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
		} else if got := filtersText(found); got != want {
			t.Errorf("%s: found %q, want %q", expr, got, want)
		}
	}
}

func TestTaskFiltersInEveryPartOfAStep(t *testing.T) {
	const cond = "out.email.contains(input.q)"
	for name, st := range map[string]contract.Step{
		"input":  {Input: map[string]string{"x": "string(item.email.contains(input.q))"}, Each: "steps.a.out.users"},
		"when":   {When: "steps.a.out.email.contains(input.q)"},
		"expect": {Expect: cond},
		"taken":  {Taken: cond},
		"undo":   {Undo: &contract.StepUndo{Input: map[string]string{"x": "string(before.email.contains(input.q))"}}},
	} {
		found, err := TaskFilters(contract.Task{Steps: []contract.Step{st}}, false)
		if err != nil || filtersText(found) != "q: email" {
			t.Errorf("%s: %v %v", name, found, err)
		}
	}
	// What a step shows counts when it is given.
	show := contract.Task{Steps: []contract.Step{{Show: &contract.StepShow{Rows: "out.users", Columns: []contract.ShowColumn{{Value: "row.email < input.q ? 'x' : ''"}}}}}}
	for page, want := range map[bool]string{false: "", true: "q: email"} {
		if found, err := TaskFilters(show, page); err != nil || filtersText(found) != want {
			t.Errorf("page %v: %v %v", page, found, err)
		}
	}
	if _, err := TaskFilters(contract.Task{Steps: []contract.Step{{When: "input.q ==="}}}, false); err == nil {
		t.Error("an expression that cannot be read counts as one without a filter")
	}
}

// The filters of the tasks incentru comes with. An AI tool can't give one of these inputs where the
// field is hidden from it, so a new one is a choice to make, not an accident.
func TestFiltersOfTheBundledTasks(t *testing.T) {
	got := map[string]bool{}
	builtin := Builtin()
	for _, key := range builtin.Keys() {
		c, _ := builtin.Get(key)
		m := ModuleOf(c)
		if m == nil {
			continue
		}
		for _, task := range m.Tasks {
			inputs := task.Inputs
			if r := contract.Recipe(task.Recipe); r != nil {
				inputs = r.Inputs // a task that joins one is asked what the recipe asks
			}
			page := slices.ContainsFunc(inputs, func(in contract.TaskInput) bool { return in.Type == "period" })
			found, err := TaskFilters(task, page)
			if err != nil {
				t.Errorf("%s/%s: %v", m.Key, task.Key, err)
			}
			for input, fields := range found {
				got[fmt.Sprintf("%s/%s %s: %s", m.Key, task.Key, input, strings.Join(fields, " "))] = true
			}
		}
	}
	want := []string{
		"freshdesk/satisfaction period: created_at",
		"woocommerce/end_sale option: variation",
		"woocommerce/partial_refund amount: left_to_refund",
		"woocommerce/put_on_sale option: variation",
		"woocommerce/put_on_sale price: regular_price",
		"wordpress/moderate_comments contains: author_email author_name comment_text",
		"wordpress/spam_accounts contains: email username",
		"wordpress/spam_accounts when: registered",
		"zendesk/ratings period: created",
		"zendesk/unhappy_customers period: created",
	}
	if list := slices.Sorted(maps.Keys(got)); !slices.Equal(list, want) {
		t.Errorf("the filters are:\n%s", strings.Join(list, "\n"))
	}
}
