// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const reportModule = `{"contract":1,"key":"desk","name":"Example Desk","kind":"builtin","version":"1","language":9,"category":"helpdesk",
"actions":{"tickets":{"read_only":true}},
"tasks":[{"key":"tickets","title":"Tickets","recipe":"report","steps":[
  {"key":"count","title":"Count tickets","action":"tickets","input":{"from":"input.period.from"},
   "show":{"label":"Tickets","rows":"[out]","columns":[{"label":"Opened","value":"row.opened"},{"label":"Solved","value":"row.solved"}]}},
  {"key":"open","title":"Oldest open","action":"tickets","input":{"from":"input.period.from"},
   "show":{"label":"Oldest open tickets","rows":"out.oldest","columns":[{"label":"Subject","value":"row"}]}},
  {"key":"none","title":"Waiting","action":"tickets","input":{"from":"input.period.from"},
   "show":{"label":"Waiting on you","rows":"out.none","columns":[{"label":"Subject","value":"row"}]}}]}]}`

const shopModule = `{"contract":1,"key":"shop","name":"Example Shop","kind":"builtin","version":"1","language":9,"category":"shop",
"actions":{"sales":{"read_only":true}},
"tasks":[{"key":"sales","title":"Sales","recipe":"report","steps":[
  {"key":"sales","title":"Sales","action":"sales","input":{"from":"input.period.from"},"show":{"label":"Orders","value":"out.orders"}}]}]}`

func reportEngine(t *testing.T, events []index.Event) *Engine {
	t.Helper()
	desk, err := contract.Parse([]byte(reportModule))
	if err != nil {
		t.Fatal(err)
	}
	shop, err := contract.Parse([]byte(shopModule))
	if err != nil {
		t.Fatal(err)
	}
	conns := []Conn{
		{Connection: local.Connection{ID: "c1", Name: "Desk", Connector: "desk"}, C: fakeConn{desk}},
		{Connection: local.Connection{ID: "c2", Name: "Shop", Connector: "shop"}, C: fakeConn{shop}},
	}
	run := func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		var in map[string]any
		_ = json.Unmarshal(task.GetInvoke().GetInputJson(), &in)
		out := map[string]any{"opened": 12, "solved": 10, "orders": 120, "none": []any{},
			"oldest": []any{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"}}
		if in["from"] == "2026-01-01" { // the month before
			out["opened"], out["orders"] = 8, 100
		}
		raw, _ := json.Marshal(out)
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
	}
	snap := &index.Snapshot{Conn: "c3", ConnName: "Directory", Accounts: []index.Account{{ID: "u1"}}}
	return New(Config{
		Conns: func() ([]Conn, error) { return conns, nil },
		Run:   run,
		Now:   func() time.Time { return time.Date(2026, 3, 4, 9, 0, 0, 0, time.Local) },
		Index: func(context.Context) (*index.Searcher, error) {
			return &index.Searcher{Snaps: []*index.Snapshot{snap}}, nil
		},
		Events: func(from, to time.Time) []index.Event { return inRange(events, from, to) },
	})
}

func inRange(evs []index.Event, from, to time.Time) []index.Event {
	var out []index.Event
	for _, e := range evs {
		if !e.Time.Before(from) && e.Time.Before(to) {
			out = append(out, e)
		}
	}
	return out
}

func TestPeriodBefore(t *testing.T) {
	for _, c := range []struct{ p, want Period }{
		{Period{"2026-02-01", "2026-02-28", "last_month"}, Period{From: "2026-01-01", To: "2026-01-31"}},
		{Period{"2026-03-01", "2026-03-04", "this_month"}, Period{From: "2026-02-01", To: "2026-02-04"}},
		{Period{"2026-02-23", "2026-03-01", "last_week"}, Period{From: "2026-02-16", To: "2026-02-22"}},
		{Period{"2026-02-25", "2026-03-04", "last_7_days"}, Period{From: "2026-02-17", To: "2026-02-24"}},
		{Period{"2026-02-10", "2026-02-12", ""}, Period{From: "2026-02-07", To: "2026-02-09"}},
	} {
		if got := PeriodBefore(c.p); got != c.want {
			t.Errorf("%v: %v, want %v", c.p, got, c.want)
		}
	}
	if Change("12", "8") != "+4 (+50%)" || Change("1,000", "1,100") != "−100 (−9%)" || Change("5", "5") != "no change" ||
		Change("99.5%", "99%") != "+0.5" || Change("Ana", "4") != "" {
		t.Error("changes")
	}
}

func TestReportComparesWithThePeriodBefore(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 2, d, 10, 0, 0, 0, time.Local) }
	events := []index.Event{
		{Time: day(3), ConnName: "Directory", Kind: index.Added, Item: index.EventItem{Kind: index.KindPerson, Title: "Ana Pop", Email: "ana@example.org"}},
		{Time: day(4), ConnName: "Mail", Kind: index.Added, Item: index.EventItem{Kind: index.KindPerson, Title: "Ana Pop", Email: "ana@example.org"}},
		{Time: day(9), ConnName: "Directory", Kind: index.Removed, Item: index.EventItem{Kind: index.KindPerson, Title: "Dan Ionescu"}},
		{Time: day(9), ConnName: "Directory", Kind: index.Added, Item: index.EventItem{Kind: index.KindGroup, Title: "Staff"}},
	}
	e := reportEngine(t, events)
	ctx := context.Background()
	p, err := e.Plan(ctx, "recipe:report", Request{Inputs: map[string]any{"period": "last_month"}}, nil)
	if err != nil || !p.Report {
		t.Fatalf("plan: %v %v", err, p)
	}
	r := e.Report(ctx, p)
	if r == nil || r.Before.From != "2026-01-01" || len(r.Sections) != 3 {
		t.Fatalf("report: %+v", r)
	}
	if r.Sections[0].Title != "Shop" || r.Sections[1].Title != "Desk" || r.Sections[2].Title != "People" {
		t.Fatalf("order: %s %s %s", r.Sections[0].Title, r.Sections[1].Title, r.Sections[2].Title)
	}
	if f := r.Sections[0].Figures[0]; f.Value != "120" || f.Was != "100" || f.Change != "+20 (+20%)" {
		t.Errorf("orders: %+v", f)
	}
	desk := r.Sections[1]
	if f := desk.Figures[0]; f.Group != "Tickets" || f.Label != "Opened" || f.Change != "+4 (+50%)" {
		t.Errorf("opened: %+v", f)
	}
	if f := desk.Figures[1]; f.Change != "no change" {
		t.Errorf("solved: %+v", f)
	}
	if len(desk.Lists) != 2 || len(desk.Lists[0].Rows) != ReportRows || desk.Lists[0].More != 2 || len(desk.Lists[1].Rows) != 0 {
		t.Errorf("lists: %+v", desk.Lists)
	}
	people := r.Sections[2]
	if people.Figures[0].Value != "1" || people.Figures[1].Value != "1" || len(people.Lists[0].Rows) != 1 {
		t.Errorf("people: %+v %+v", people.Figures, people.Lists)
	}
	if again, _ := e.ReportOf(ctx, p.ID); again != r {
		t.Error("the page is made once per plan")
	}
	text := r.Text("en", nil)
	for _, want := range []string{"1–28 February 2026, compared with 1–31 January 2026", "Orders: 120 (was 100, +20 (+20%))", "Nothing in this period"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestReadyMadeReportsTakeTheirSections(t *testing.T) {
	e := reportEngine(t, nil)
	d, err := e.Def(context.Background(), "recipe:helpdesk_report")
	if err != nil || len(d.Parts) != 1 || d.Parts[0].Conn.Name != "Desk" {
		t.Fatalf("helpdesk report: %v %+v", err, d.Parts)
	}
	if _, err := e.Def(context.Background(), "recipe:website_report"); err == nil {
		t.Error("a website report with no website")
	}
}

func TestSourceField(t *testing.T) {
	for expr, want := range map[string]string{
		"row.quantity":        "quantity",
		" row.quantity ":      "quantity",
		"row.customer.email":  "email",
		"row":                 "",
		"size(row.items)":     "",
		"row.a + row.b":       "",
		`row["quantity"]`:     "",
		"row.items[0].name":   "",
		"string(row.minutes)": "",
		"out.quantity":        "",
		"rows.quantity":       "",
	} {
		if got := sourceField(expr); got != want {
			t.Errorf("%s: %q, want %q", expr, got, want)
		}
	}
}

func TestSignColumns(t *testing.T) {
	spec := contract.Task{Steps: []contract.Step{{Key: "list", Show: &contract.StepShow{Rows: "out.items",
		Columns: []contract.ShowColumn{{Label: "Login", Value: "row.login"}, {Label: "Signs", Value: "signs(row.login).join(', ')"}}}}}}
	if got := signColumns(spec, "list"); !slices.Equal(got, []bool{false, true}) {
		t.Errorf("sign columns: %v", got)
	}
}

func TestSourceFieldsFollowTheColumns(t *testing.T) {
	spec := contract.Task{Steps: []contract.Step{{Key: "plain"}, {Key: "top", Show: &contract.StepShow{Rows: "out.top",
		Columns: []contract.ShowColumn{{Label: "Product", Value: "row.product"}, {Label: "Share", Value: "row.quantity / out.total"}, {Label: "Sold", Value: "row.quantity"}}}}}}
	if got := sourceFields(spec, "top"); !slices.Equal(got, []string{"product", "", "quantity"}) {
		t.Errorf("fields: %q", got)
	}
	if got := sourceFields(spec, "plain"); got != nil {
		t.Errorf("a step that shows nothing: %q", got)
	}
}

func TestReportMasksSentences(t *testing.T) {
	const line = "Write to mei@example.org."
	r := &Report{Sections: []*Section{{Title: "Accounts", Says: []string{line}}}}
	masked, _ := r.Masked("en", nil, time.Now())
	if !strings.Contains(r.Text("en", nil), line) || strings.Contains(masked.Text("en", nil), "mei@example.org") || !strings.Contains(masked.Text("en", nil), "Write to") {
		t.Fatal("the report and its masked copy must keep separate sentences")
	}
}
