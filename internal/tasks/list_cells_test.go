// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"fmt"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

func TestAColumnSaysHowItsNumbersAndDatesAreWritten(t *testing.T) {
	for _, c := range []struct {
		typ   string
		whole bool
		cells string // the first is read; "shown=stored" for a number of a workbook
		want  string
	}{
		{"number", false, "12.5", "12.5"},
		{"number", false, "12,5", "12.5"},
		{"number", false, "1.200,50", "1200.5"},
		{"number", false, "1,200.50", "1200.5"},
		{"number", false, "1 200,5", "1200.5"},
		{"number", false, "1'200", "1200"},
		{"number", false, "1.200.300", "1.2003e+06"},
		{"number", false, "007", "7"},
		{"number", false, "-3", "-3"},
		{"number", false, "0,125", "0.125"},
		{"number", false, "1,200", "1,200 can be read in two ways. Write 1200 or 1.20."},
		{"number", false, "1,234", "1,234 can be read in two ways. Write 1234 or 1.2340."},
		{"number", false, "1,200|3.50", "1200"},
		{"number", false, "1,200|3,5", "1.2"},
		{"number", false, "1,200|3,5|3.5", "1,200 can be read in two ways. Write 1200 or 1.20."},
		{"number", true, "1,200", "1200"},
		{"number", true, "1.200", "1200"},
		{"number", true, "1,200|3,5", "1,200 is not a whole number."},
		{"number", true, "2.5", "2.5 is not a whole number."},
		{"number", false, "1,200.00=1200", "1200"},
		{"number", false, "0.3=0.30000000000000004", "0.3"},
		{"number", false, "20%=0.2", `"20%" is not a number.`},
		{"number", false, "12 5", `"12 5" is not a number.`},
		{"number", false, "1,23,4", `"1,23,4" is not a number.`},
		{"number", false, "ten", `"ten" is not a number.`},
		{"date", false, "2026-4-3", "2026-04-03"},
		{"date", false, "3.4.2026", "2026-04-03"},
		{"date", false, "03/04/2026", "03/04/2026 can be read in two ways. Write 2026-04-03 or 2026-03-04."},
		{"date", false, "03/04/2026|25/04/2026", "2026-04-03"},
		{"date", false, "03/04/2026|04/25/2026", "2026-03-04"},
		{"date", false, "4-3-26=46115", "2026-04-03"},
		{"date", false, "31.02.2026", `"31.02.2026" is not a date. Write it as 2026-04-03.`},
		{"datetime", false, "3.4.2026 09:30", "2026-04-03T09:30"},
		{"yes_no", false, "x", "true"},
		{"yes_no", false, "Nu", "false"},
		{"yes_no", false, "maybe", `"maybe" is neither yes nor no.`},
		{"choice", false, "in review", "review"},
		{"choice", false, "gone", `"gone" is not one of the choices.`},
		{"text", false, "4.07E+11=407123456789", "407123456789"},
		{"text", false, "007", "007"},
		{"list", false, "a; b,c", "[a b c]"},
		{"statuses", false, "in review; review", "[review review]"},
		{"statuses", false, "review, gone", `"gone" is not one of the choices.`},
	} {
		var cells []listCell
		for _, x := range strings.Split(c.cells, "|") {
			text, raw, _ := strings.Cut(x, "=")
			cells = append(cells, listCell{text, raw})
		}
		in := contract.TaskInput{Key: "x", Label: "X", Type: c.typ, Options: []contract.Option{{Value: "review", Label: "In review"}}}
		switch c.typ {
		case "list":
			in.Options = nil
		case "statuses": // a list with choices
			in.Type = "list"
		}
		r := &colReader{in: in, lang: "ro", whole: c.whole}
		r.learn(cells)
		v, _, why := r.read(cells[0])
		got := fmt.Sprint(v)
		if why != nil {
			got = why.English()
		}
		if got != c.want {
			t.Errorf("%s %q: %s, want %s", c.typ, c.cells, got, c.want)
		}
	}
}

// catalogue is a shop with two mugs of the same name, and a product whose SKU is the number of
// another one.
func catalogue(facts bool) (Def, *index.Searcher) {
	product := func(id, title, sku string) index.Record {
		r := index.Record{Kind: "product", ID: id, Title: title}
		if facts {
			r.Facts = []index.Fact{{Label: "SKU", Value: sku}}
		}
		return r
	}
	s := index.NewSearcher([]*index.Snapshot{
		{Conn: "c1", ConnName: "shop", Records: []index.Record{product("1042", "Blue mug", "A-1"), product("1043", "Café chair", "1042"),
			product("1044", "Lamp", "A-3"), product("1045", "Lamp", "A-4")},
			Accounts: []index.Account{{ID: "5", Name: "Mei Chen", Login: "mei", Email: "mei@example.org"}, {ID: "6", Name: "Jo Park", Login: "jo"},
				{ID: "7", Name: "Omar Haddad", Login: "omar", Email: "omar@example.org"}, {ID: "8", Name: "Omar Haddad", Login: "omar.admin", Email: "omar@example.org"}}},
		{Conn: "c2", ConnName: "blog", Accounts: []index.Account{{ID: "9", Name: "Ana Popescu", Login: "ana", Email: "ana@example.org"}}},
	}, nil)
	d := Def{ID: "task:shop:x", Inputs: []contract.TaskInput{{Key: "product", Type: "product"}, {Key: "who", Type: "person"}},
		Parts: []Part{{Conn: Conn{Connection: local.Connection{ID: "c1", Name: "shop"}}}}}
	return d, s
}

func TestACellNamesOneThingOrNone(t *testing.T) {
	for _, c := range []struct {
		facts               bool
		input, column, cell string
		want                string
	}{
		{true, "product", "Product", "blue MUG", "1042"},
		{true, "product", "Product", "Cafe chair", "1043"},
		{true, "product", "Product", "1044", "1044"},
		{true, "product", "Product", "Lamp", "Lamp fits 2 things in shop. Write the number of the one you mean."},
		{true, "product", "Product", "Vase", "Vase is not in shop."},
		// By SKU it is the chair, never the mug with that number.
		{true, "product", "SKU", "1042", "1043"},
		{true, "product", "sku", "1044", "1044 is not in shop."},
		{false, "product", "SKU", "1042", "incentru doesn't know the SKU of what is in shop. Use a column with the name or the number instead."},
		{false, "who", "Badge", "5", "incentru doesn't know the Badge of what is in shop. Use a column with the name or the number instead."},
		{true, "who", "Who", "mei", "Mei Chen"},
		{true, "who", "Who", "MEI@example.org", "Mei Chen"},
		{true, "who", "Who", "5", "Mei Chen"},
		{true, "who", "Who", "ana@example.org", "Ana Popescu"},
		// Logins and numbers of another system can be someone else's here.
		{true, "who", "Who", "ana", "ana has no account in shop."},
		{true, "who", "Who", "9", "9 has no account in shop."},
		{true, "who", "Who", "Omar Haddad", "Omar Haddad fits 2 accounts. Write the email address or the login of the one you mean."},
		{true, "who", "Who", "omar.admin", "Omar Haddad [c1/8]"},
	} {
		d, s := catalogue(c.facts)
		in := d.Inputs[0]
		if c.input == "who" {
			in = d.Inputs[1]
		}
		f, why := newFinder(d, in, s, c.column, []listCell{{text: c.cell}})
		got := ""
		if why == nil {
			var v any
			if v, _, why = f.one(c.cell); why == nil {
				m := v.(map[string]any)
				if got, _ = m["id"].(string); c.input == "who" {
					got = m["title"].(string)
					if m["accounts"] != nil {
						got += fmt.Sprint(" ", m["accounts"])
					}
				}
			}
		}
		if why != nil {
			got = why.English()
		}
		if got != c.want {
			t.Errorf("%s %q: %s, want %s", c.column, c.cell, got, c.want)
		}
	}
}

func TestColumnsAreMatchedByName(t *testing.T) {
	d, s := catalogue(false)
	d.Inputs = []contract.TaskInput{{Key: "product_id", Label: "Product", Type: "product"}, {Key: "quantity", Label: "New stock", Type: "number"}}
	same := func(s string) string { return s }
	m := guess(d, s, []string{"SKU", "Name", "Stoc", "Shelf"}, nil, same)
	if fmt.Sprint(m) != "map[Name:product_id SKU: Shelf: Stoc:quantity]" {
		t.Errorf("guessed: %v", m)
	}
	// What the person chose the last time wins.
	m = guess(d, s, []string{"SKU", "Name", "Stoc", "Shelf"}, map[string]string{"shelf": "quantity", "stoc": "", "name": "gone"}, same)
	if fmt.Sprint(m) != "map[Name:product_id SKU: Shelf:quantity Stoc:]" {
		t.Errorf("remembered: %v", m)
	}
	if m = guess(d, s, []string{"Product", "Old stock", "New stock"}, nil, same); fmt.Sprint(m) != "map[New stock:quantity Old stock: Product:product_id]" {
		t.Errorf("by a word: %v", m)
	}
	d.Inputs = []contract.TaskInput{{Key: "first_name", Label: "First name", Type: "text"}, {Key: "last_name", Label: "Last name", Type: "text"}}
	for columns, want := range map[string]string{
		"Prenume,Nume":    "map[Nume:last_name Prenume:first_name]",
		"Nume si prenume": "map[Nume si prenume:@name_turns]",
		"Full name,Class": "map[Class: Full name:@name]",
	} {
		if m := guess(d, s, strings.Split(columns, ","), nil, same); fmt.Sprint(m) != want {
			t.Errorf("%s: %v", columns, m)
		}
	}
	for _, c := range [][4]string{{"Ana Maria Popescu", "", "Ana Maria", "Popescu"}, {"Popescu Ana Maria", "turns", "Ana Maria", "Popescu"}, {"Popescu, Ana", "", "Ana", "Popescu"}} {
		if f, l := splitFull(c[0], c[1] != ""); f != c[2] || l != c[3] {
			t.Errorf("%s: %q %q", c[0], f, l)
		}
	}
}
