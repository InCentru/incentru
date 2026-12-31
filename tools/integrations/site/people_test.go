// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package site

import (
	"reflect"
	"slices"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/ready"
)

func TestConnect(t *testing.T) {
	linked := []contract.Field{{Key: "token", Secret: true, Link: &contract.FieldLink{URL: "https://example.org"}}}
	advanced := []contract.Field{{Key: "token", Secret: true, Group: "advanced", Link: &contract.FieldLink{URL: "https://example.org"}}}
	steps := func(n int) []string { return make([]string, n) }
	for name, c := range map[string]struct {
		in   contract.Connection
		want Connect
	}{
		"a site's own sign-in page": {contract.Connection{SignIn: &contract.SignIn{Type: contract.SignInWordPress}, Fields: linked, Setup: steps(3)}, Connect{connectButton, 3}},
		"oauth":                     {contract.Connection{SignIn: &contract.SignIn{ClientID: "abc"}}, Connect{connectButton, 0}},
		"oauth with your own app":   {contract.Connection{SignIn: &contract.SignIn{ClientID: "{app_key}"}, Fields: linked, Setup: steps(4)}, Connect{connectSteps, 4}},
		"a key and 5 steps":         {contract.Connection{Fields: linked, Setup: steps(5)}, Connect{connectKey, 5}},
		"a key and 6 steps":         {contract.Connection{Fields: linked, Setup: steps(6)}, Connect{connectSteps, 6}},
		"a key under advanced":      {contract.Connection{Fields: advanced, Setup: steps(2)}, Connect{connectSteps, 2}},
		"a key without a link":      {contract.Connection{Fields: []contract.Field{{Key: "token", Secret: true}}}, Connect{connectSteps, 0}},
		"nothing secret":            {contract.Connection{Fields: []contract.Field{{Key: "address"}}}, Connect{connectNone, 0}},
	} {
		if got := connect(&contract.Module{Connection: c.in}); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}

func TestReports(t *testing.T) {
	steps := []contract.Step{
		{Show: &contract.StepShow{Label: "Tickets", Rows: "[out]", Columns: []contract.ShowColumn{{Label: "Opened"}, {Label: "Solved"}, {Label: "Opened"}}}},
		{Show: &contract.StepShow{Label: "Oldest open tickets", Rows: "out.tickets", Columns: []contract.ShowColumn{{Label: "Subject"}}}},
		{},
	}
	m := &contract.Module{Tasks: []contract.Task{{Title: "Tickets", Recipe: contract.RecipeReport, Steps: steps}, {Title: "A job", Steps: steps}}}
	in := func(category string) []string {
		m.Category = category
		r := reports(m)
		if len(r) != 1 || !reflect.DeepEqual(r[0].Shows, []string{"Opened", "Solved", "Oldest open tickets"}) {
			t.Fatalf("%s: got %+v", category, r)
		}
		return r[0].In
	}
	weekly := ready.Bundled().Title("helpdesk_report")
	if !slices.Contains(in("helpdesk"), weekly) {
		t.Error("the helpdesk report lacks a helpdesk's section")
	}
	if got := in("website"); slices.Contains(got, weekly) || !slices.Contains(got, ready.Bundled().Title(contract.RecipeReport)) {
		t.Errorf("a website's section is in %v", got)
	}
}

func TestAsks(t *testing.T) {
	step := []contract.Step{{}}
	m := &contract.Module{Tasks: []contract.Task{
		{Title: "One", Request: "In {system}, list tickets. Change nothing.", Steps: step},
		{Title: "Part", Request: "Not this", Recipe: "someone_leaving", Steps: step},
		{Title: "Two", Request: "In {system}, close ticket 12.", Steps: step},
		{Title: "Three", Request: "Nor this", Steps: step},
	}}
	want := []Job{{"One", "In Desk, list tickets."}, {"Two", "In Desk, close ticket 12."}}
	if got := asks(m, "Desk"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	m.Tasks = append(m.Tasks, contract.Task{Title: "Four", Request: "In {system}, draft a reply. Show it to me."})
	want = []Job{{"Four", "In Desk, draft a reply. Show it to me."}}
	if got := asks(m, "Desk"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestByArea(t *testing.T) {
	all := []*Integration{{Key: "cloudflare", Category: "website"}, {Key: "gitea", Category: "code"}, {Key: "new", Category: ""}, {Key: "wordpress", Category: "website"}}
	got := map[string][]string{}
	for _, a := range byArea(all) {
		for _, in := range a.Integrations {
			got[a.Key] = append(got[a.Key], in.Key)
		}
	}
	want := map[string][]string{"website": {"wordpress", "cloudflare"}, "more": {"gitea", "new"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
