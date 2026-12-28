// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func formulaNames() map[string]any {
	return map[string]any{
		NameItem: map[string]any{"first": "Ștefan", "last": "Doe-Møller ", "n": 5.0, "tags": "a; b;c", "about": "Print room",
			"members": []any{map[string]any{"id": 1.0, "name": "Ana"}, map[string]any{"id": 2.0}}},
		NameAsk:   map[string]any{"start": "2026-01-31"},
		NameSteps: map[string]any{"find": map[string]any{"rows": []any{map[string]any{"dn": "cn=a"}}}},
		NameToday: "2026-03-01",
	}
}

func TestFormulaGives(t *testing.T) {
	for source, want := range map[string]any{
		`plain(lower(item.first + '.' + trim(item.last)))`: "stefan.doe-moller",
		`item.first.lower().plain()`:                       "stefan",
		`item.first + ' ' + item.middle + item.gone.name`:  "Ștefan ",
		`'nr ' + item.n`:                         "nr 5",
		`item.n + 1`:                             6.0,
		`item.n * 2 - 1.5`:                       8.5,
		`-item.n`:                                -5.0,
		`item.n / 2`:                             2.5,
		`item.n > 3 ? 'many' : 'few'`:            "many",
		`split(item.tags, ';').map(x, upper(x))`: []any{"A", "B", "C"},
		`item.members.filter(m, m.name != null).map(m, m.name)`:               []any{"Ana"},
		`item.members.map(m, m.name + '!')`:                                   []any{"Ana!", "!"},
		`join(['a', 'b'], ', ')`:                                              "a, b",
		`replace(item.about, ' ', '-')`:                                       "Print-room",
		`first(item.first, 1) + item.last.part(0, 3)`:                         "ȘDoe",
		`capital('ANA-MARIA popescu')`:                                        "Ana-Maria Popescu",
		`number('12') + 1`:                                                    13.0,
		`day(ask.start, 1)`:                                                   "2026-02-01",
		`date(today, '%d.%m.%Y')`:                                             "01.03.2026",
		`size(steps.find.rows)`:                                               1.0,
		`size(item.nothing)`:                                                  0.0,
		`steps.find.rows[0].dn`:                                               "cn=a",
		`has(item.first) && !has(item.gone)`:                                  true,
		`{'description': {'op': 'replace', 'values': [item.about, item.no]}}`: map[string]any{"description": map[string]any{"op": "replace", "values": []any{"Print room", nil}}},
		`[item.first] + ['x']`:                                                []any{"Ștefan", "x"},
		`string(item.n) == '5'`:                                               true,
	} {
		f, err := ParseFormula(source)
		if err != nil {
			t.Errorf("%s: %v", source, err)
			continue
		}
		got, err := f.Eval(context.Background(), formulaNames())
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, %v; want %#v", source, got, err, want)
		}
	}
}

func TestFormulaRefuses(t *testing.T) {
	for source, want := range map[string]string{
		`item.`:                       "",
		`conn.host`:                   "there is no 'conn'",
		`steps`:                       "steps.<key>",
		`steps[ask.x].y`:              "steps.<key>",
		`ask`:                         "ask.<key>",
		`first(item.a)`:               "first takes 2 values",
		`lower(item.a) // hidden`:     "no comments",
		`item.a.map(item, item.b)`:    "another name",
		`today.name`:                  "today is a date",
		strings.Repeat("(", 33) + "1": "nests too deeply",
		`item.a.map(x, item.b.map(y, item.c.map(z, x + y + z)))`: "too many",
	} {
		if _, err := ParseFormula(source); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v; want %q", source, err, want)
		}
	}
}

func TestFormulaFails(t *testing.T) {
	long := strings.Repeat("x", 40<<10)
	names := map[string]any{NameItem: map[string]any{"long": long, "name": "Ana", "n": 0.0, "list": make([]any, 9000)}}
	for source, want := range map[string]error{
		`number(item.name)`:                     ErrFormulaKind,
		`item.name.gone.further`:                ErrFormulaKind,
		`1 / item.n`:                            ErrFormulaZero,
		`split(item.name, ',')[3]`:              ErrFormulaIndex,
		`item.long + item.long`:                 ErrFormulaSize,
		`replace(item.long, 'x', item.long)`:    ErrFormulaSize,
		`item.list.map(x, item.list.map(y, 1))`: ErrFormulaCost,
		`day('soon')`:                           ErrFormulaKind,
	} {
		f, err := ParseFormula(source)
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		if _, err := f.Eval(context.Background(), names); !errors.Is(err, want) {
			t.Errorf("%s: %v; want %v", source, err, want)
		}
	}
	f, _ := ParseFormula(`item.list.map(x, 1)`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.Eval(ctx, names); !errors.Is(err, context.Canceled) {
		t.Errorf("a formula went on after it was stopped: %v", err)
	}
}

func TestFormulaReads(t *testing.T) {
	refs := func(f *Formula) string {
		var out []string
		for _, r := range f.Refs {
			s := strings.Join(r.Path, ".")
			if r.Size {
				s += "#"
			}
			out = append(out, s)
		}
		return strings.Join(out, " ")
	}
	for source, want := range map[string]string{
		`item.a + steps.find['first name']`:        "item.a steps.find.first name|whole",
		`lower(item.a).trim() + 'x'`:               "item.a|whole",
		`{'a': [item.b], 'c': upper(item.d)}`:      "item.b item.d|whole",
		`{item.a: 1}`:                              "item.a|",
		`steps.find.rows[0].dn`:                    "steps.find.rows.dn|whole",
		`size(steps.find.rows) > 0`:                "steps.find.rows#|",
		`item.rows.map(r, r.name)`:                 "item.rows# item.rows.name|whole",
		`item.rows.exists(r, r.name == item.name)`: "item.rows# item.rows.name item.name|",
		`first(item.a, 1)`:                         "item.a|",
		`item.a == 'x'`:                            "item.a|",
		`has(item.a)`:                              "item.a|",
		`item[ask.col]`:                            "item ask.col|",
		`item.a.matches('^x')`:                     "item.a|",
		`item.a - 1`:                               "item.a|",
		`[1, 2].map(x, item.a + x)`:                "item.a|",
	} {
		f, err := ParseFormula(source)
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		got := refs(f) + "|"
		if f.Whole {
			got += "whole"
		}
		if got != want {
			t.Errorf("%s reads %q, want %q", source, got, want)
		}
	}
}

func TestRename(t *testing.T) {
	up := func(name, key string) string { return name[:1] + "_" + key }
	in := `steps.find.steps + ask . who + 'steps.find' + steps['find'].x + item.steps.find + mysteps.find`
	want := `steps.s_find.steps + ask . a_who + 'steps.find' + steps['s_find'].x + item.steps.find + mysteps.find`
	if got := RenameFormula(in, up); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := RenameText("{{x}} {steps.find.a} {ask.who} {item.b} {today}", up); got != "{{x}} {steps.s_find.a} {ask.a_who} {item.b} {today}" {
		t.Error(got)
	}
}

func TestText(t *testing.T) {
	parts, err := ParseText("a {{b}} { item.c }{today}")
	want := []TextPart{{Words: "a {b} "}, {Path: []string{"item", "c"}}, {Path: []string{"today"}}}
	if err != nil || !reflect.DeepEqual(parts, want) {
		t.Errorf("%#v, %v", parts, err)
	}
	for _, s := range []string{"{", "}", "{conn.x}", "{item.a b}", "{steps}", "{ask.a.b}", strings.Repeat("x", 1001)} {
		if _, err := ParseText(s); err == nil {
			t.Errorf("%.20q was read", s)
		}
	}
}

func FuzzText(f *testing.F) {
	f.Add("{item.a} and {{b}}")
	f.Fuzz(func(t *testing.T, s string) {
		parts, err := ParseText(s)
		if err != nil {
			return
		}
		if again, err := ParseText(JoinText(parts)); err != nil && len(s) < MaxText/2 || err == nil && !reflect.DeepEqual(parts, again) {
			t.Errorf("%q is read as %#v, and written again as %#v", s, parts, again)
		}
	})
}

func FuzzFormula(f *testing.F) {
	f.Add(`plain(lower(item.first + '.' + item.last))`)
	f.Add(`item.members.map(m, m.id)[0]`)
	f.Fuzz(func(t *testing.T, s string) {
		x, err := ParseFormula(s)
		if err != nil {
			return
		}
		for _, r := range x.Refs {
			if len(r.Path) == 0 {
				t.Error("a value without a name")
			}
		}
		_, _ = x.Eval(context.Background(), formulaNames())
	})
}

func TestALimitDoesNotTellHowLongAHiddenValueIs(t *testing.T) {
	source := `ask.pad` + strings.Repeat(` + item.name`, maxPlaces-1)
	f, err := ParseFormula(source)
	if err != nil {
		t.Fatal(err)
	}
	names := func(pad, name int) map[string]any {
		return map[string]any{NameAsk: map[string]any{"pad": strings.Repeat("a", pad)}, NameItem: map[string]any{"name": strings.Repeat("<", name)}}
	}
	for _, pad := range []int{0, MaxFormulaResult - 10, MaxFormulaResult + 1} {
		_, want := f.Eval(context.Background(), names(pad, 0))
		if (want != nil) != (pad > 0) {
			t.Errorf("%d and nothing: %v", pad, want)
		}
		for _, name := range []int{1, 20, MaxHiddenValue} {
			if _, err := f.EvalWhole(context.Background(), names(pad, name), names(pad, 0)); err != want {
				t.Errorf("%d and a hidden value of %d: %v; want %v", pad, name, err, want)
			}
		}
	}
	if _, err := ParseFormula(source + ` + item.name`); err == nil {
		t.Error("a formula that names too many values is taken")
	}
	part, _ := ParseFormula(`first(item.name, 1)`)
	if _, err := part.EvalWhole(context.Background(), names(0, 5), names(0, 0)); err == nil {
		t.Error("a part of a hidden value was worked out")
	}
}

func TestAMapThatKeepsValuesWholeIsWhole(t *testing.T) {
	for source, want := range map[string]bool{
		`{'member': {'op': 'replace', 'values': item.items.map(m, m.match.dn)}}`: true,
		`item.items.map(m, lower(m.first + '.' + item.site))`:                    true,
		`item.rows.map(r, r.items.map(x, x.dn))`:                                 true,
		`item.items.map(m, m.dn != '', m.dn)`:                                    false,
		`item.items.filter(m, m.dn != '')`:                                       false,
		`item.items.map(m, first(m.dn, 1))`:                                      false,
		`item.items.map(m, size(m.dn))`:                                          false,
		`item.items.map(m, m.dn == 'a')`:                                         false,
		`item.items.map(m, m)[0].dn`:                                             false,
		`item.items.exists(m, m.dn == 'a')`:                                      false,
		`split(item.dn, ',').map(x, x)`:                                          false,
	} {
		if f, err := ParseFormula(source); err != nil || f.Whole != want {
			t.Errorf("%s: %v, %v", source, f != nil && f.Whole, err)
		}
	}
}
