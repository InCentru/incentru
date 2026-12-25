// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

// settled is a machine with nothing to recommend.
func settled() State {
	return State{
		Connections: []Conn{{Name: "crm", Connector: "rest", Tested: true, Works: true, Discovered: true,
			Config: map[string]string{"base_url": "http://127.0.0.1:8080", "username": "reader"},
			Set:    map[string]bool{"base_url": true, "username": true}}},
		AIUsed: true, ApproveChanges: true, ReadOnly: true, LocalModelSet: true,
	}
}

func ids(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func TestEachRuleFiresOnlyWhenItShould(t *testing.T) {
	cases := map[string]struct {
		fire func(*State)
		want string
	}{
		"no-connection":       {func(s *State) { s.Connections = nil }, "no-connection"},
		"connection-failing":  {func(s *State) { s.Connections[0].Works = false }, "connection-failing:crm"},
		"no-ai-tool":          {func(s *State) { s.AIUsed = false }, "no-ai-tool"},
		"not-discovered":      {func(s *State) { s.Connections[0].Discovered, s.Connections[0].Tested = false, false }, "not-discovered:crm"},
		"fields-to-review":    {func(s *State) { s.Connections[0].ToReview = 2 }, "fields-to-review:crm"},
		"approve-changes-off": {func(s *State) { s.ApproveChanges = false }, "approve-changes-off"},
		"read-only-admin": {func(s *State) {
			s.ReadOnly = false
			s.Connections[0].Config["username"] = "Administrator"
		}, "read-only-admin:crm"},
		"free-text-as-written": {func(s *State) { s.Connections[0].AsWritten = []string{"notes"} }, "free-text-as-written:crm"},
		"egress-unlimited": {func(s *State) {
			s.Connections[0].Config["base_url"] = "https://api.example.org/v1"
		}, "egress-unlimited:crm"},
		"summary-without-model": {func(s *State) { s.SummaryChosen, s.LocalModelSet = true, false }, "summary-without-model"},
		"update-available":      {func(s *State) { s.UpdateLatest = "v1.4.0" }, "update-available"},
		"integration-withdrawn": {func(s *State) {
			s.Withdrawn = []Withdrawn{{Key: "example_helpdesk", Name: "Example Helpdesk", Version: "1.0.0", Reason: "It posted comments twice."}}
		}, "integration-withdrawn"},
	}
	if got := Evaluate(settled(), nil, nil); len(got) != 0 {
		t.Fatalf("a settled machine: %v", ids(got))
	}
	for _, r := range Rules {
		c, ok := cases[r.ID]
		if !ok {
			t.Errorf("rule %s has no test case", r.ID)
			continue
		}
		s := settled()
		c.fire(&s)
		got := Evaluate(s, nil, nil)
		if !slices.Contains(ids(got), c.want) {
			t.Errorf("%s: got %v", r.ID, ids(got))
		}
		for _, it := range got {
			if it.Message == "" || it.Action == "" || !strings.HasPrefix(it.Link, "#") {
				t.Errorf("%s: incomplete %+v", r.ID, it)
			}
		}
	}
}

func TestRulesThatDoNotApply(t *testing.T) {
	s := settled()
	s.Connections[0].Config["username"] = "admin" // read only is on
	s.Connections[0].Config["base_url"] = "https://api.example.org"
	s.EgressLimited = true
	s.SummaryChosen = true // a local model is set
	s.AIUsed, s.AIToolConfigured = false, true
	if got := Evaluate(s, nil, nil); len(got) != 0 {
		t.Fatalf("got %v", ids(got))
	}
	s = settled()
	s.Connections[0].Tested = false // never tested: no failure to report
	s.Connections[0].Works = false
	if got := Evaluate(s, nil, nil); len(got) != 0 {
		t.Fatalf("untested: %v", ids(got))
	}
	s.Connections[0].Tested, s.Connections[0].Discovered = true, false // failing: say that, not "test it"
	if got := ids(Evaluate(s, nil, nil)); !slices.Equal(got, []string{"connection-failing:crm"}) {
		t.Fatalf("failing: %v", got)
	}
}

func TestEvaluateKeepsTheOrderOfRulesAndMarksDismissed(t *testing.T) {
	s := State{UpdateLatest: "v2.0.0", AIUsed: true}
	got := Evaluate(s, nil, []string{"approve-changes-off"})
	want := []string{"no-connection", "approve-changes-off", "update-available"}
	if !slices.Equal(ids(got), want) {
		t.Fatalf("got %v", ids(got))
	}
	for _, it := range got {
		if it.Dismissed != (it.ID == "approve-changes-off") {
			t.Errorf("%s dismissed %v", it.ID, it.Dismissed)
		}
	}
	if !slices.Contains(got[0].Where, Sessions) {
		t.Errorf("no-connection where: %v", got[0].Where)
	}
}

func TestFreeTextNamesAtMostThreeFields(t *testing.T) {
	s := settled()
	s.Connections[0].AsWritten = []string{"a", "b", "c", "d", "e"}
	got := Evaluate(s, nil, nil)
	if len(got) != 1 || !strings.Contains(got[0].Message, "(a, b, c and 2 more)") || !slices.Contains(got[0].Where, Connection) {
		t.Fatalf("got %+v", got)
	}
}

func TestModuleRules(t *testing.T) {
	s := settled()
	s.Connections = append(s.Connections, Conn{Name: "desk", Connector: "helpdesk", Tested: true, Works: true, Discovered: true,
		Config: map[string]string{"region": "legacy"}, Set: map[string]bool{"region": true, "token": true}})
	rules := []Rule{
		ModuleRule("helpdesk", nil, contract.Recommendation{Key: "region", Message: "Move to a current region.", Field: "region", When: "equals", Value: "legacy"}),
		ModuleRule("helpdesk", nil, contract.Recommendation{Key: "sandbox", Message: "Set a sandbox.", Field: "sandbox", When: "empty"}),
		ModuleRule("helpdesk", nil, contract.Recommendation{Key: "token", Message: "Use OAuth instead of a token.", Field: "token", When: "set", Action: "Edit"}),
		ModuleRule("helpdesk", nil, contract.Recommendation{Key: "other", Message: "x", Field: "region", When: "equals", Value: "eu"}),
	}
	got := Evaluate(s, rules, nil)
	want := []string{"module:helpdesk:region:desk", "module:helpdesk:sandbox:desk", "module:helpdesk:token:desk"}
	if !slices.Equal(ids(got), want) {
		t.Fatalf("got %v", ids(got))
	}
	if got[0].Message != "desk: Move to a current region." || got[0].Link != "#connections/desk" || got[0].Action != "Open the system" || got[2].Action != "Edit" {
		t.Fatalf("got %+v", got)
	}
}

func TestModuleRuleUsesTheModulesTranslation(t *testing.T) {
	s := settled()
	s.Lang = "ro"
	s.Connections = append(s.Connections, Conn{Name: "desk", Connector: "helpdesk", Tested: true, Works: true, Discovered: true,
		Set: map[string]bool{"token": true}})
	mod := &contract.Module{Translations: map[string]map[string]string{"ro": {"Use OAuth.": "Folosește OAuth.", "Edit": "Editează"}}}
	got := Evaluate(s, []Rule{ModuleRule("helpdesk", mod, contract.Recommendation{Key: "token", Message: "Use OAuth.", Field: "token", When: "set", Action: "Edit"})}, nil)
	if len(got) != 1 || got[0].Message != "desk: Folosește OAuth." || got[0].Action != "Editează" {
		t.Fatalf("got %+v", got)
	}
}

func TestAdminAccount(t *testing.T) {
	for account, want := range map[string]bool{
		"admin": true, "Administrator": true, "root": true, "sa": true, "postgres": true,
		"admin@example.org": true, `EXAMPLE\Administrator`: true, "cn=admin,dc=example,dc=org": true,
		"CN=Administrator,CN=Users,DC=example,DC=org": true,
		"": false, "reader": false, "jane.doe@example.org": false, "admin-reader": false,
		"cn=reader,ou=admins,dc=example,dc=org": false, "sam": false,
	} {
		if got := AdminAccount(account); got != want {
			t.Errorf("%q: %v", account, got)
		}
	}
	if got := Account(map[string]string{"Bind_DN": "cn=admin,dc=example,dc=org", "base_url": "x"}); got != "cn=admin,dc=example,dc=org" {
		t.Errorf("account: %q", got)
	}
}

func TestHostAndPublic(t *testing.T) {
	for config, want := range map[string]string{
		"https://api.example.org:8443/v1": "api.example.org",
		"ldap.example.org:636":            "ldap.example.org",
		"10.0.0.5":                        "10.0.0.5",
		"[2001:db8::1]:443":               "2001:db8::1",
	} {
		if got := Host(map[string]string{"url": config}); got != want {
			t.Errorf("%q: %q", config, got)
		}
	}
	if Host(map[string]string{"name": "x"}) != "" {
		t.Error("host without a host setting")
	}
	for host, want := range map[string]bool{
		"api.example.org": true, "8.8.8.8": true, "2606:4700::1111": true, "example.com.": true,
		"": false, "localhost": false, "127.0.0.1": false, "10.1.2.3": false, "192.168.0.10": false,
		"fd00::1": false, "::1": false, "intranet": false, "dc1.example.local": false, "nas.lan": false,
		"svc.cluster.internal": false, "printer.home.arpa": false,
	} {
		if got := Public(host); got != want {
			t.Errorf("%q: %v", host, got)
		}
	}
}

func TestWithdrawnMessage(t *testing.T) {
	got := Evaluate(State{Withdrawn: []Withdrawn{{Key: "example_helpdesk", Name: "Example Helpdesk", Version: "1.0.0",
		Reason: "It posted comments twice."}}, AIUsed: true, ApproveChanges: true}, nil, nil)
	for _, it := range got {
		if it.ID == "integration-withdrawn" {
			if it.Message != "Example Helpdesk 1.0.0 was withdrawn: It posted comments twice." || it.Link != "#connect" {
				t.Fatalf("%+v", it)
			}
			return
		}
	}
	t.Fatalf("no withdrawn item in %v", ids(got))
}

func TestAdviceAboutAIWaitsForAnAITool(t *testing.T) {
	s := settled()
	s.ApproveChanges, s.ReadOnly, s.Connections[0].ToReview = false, false, 2
	s.Connections[0].Config["username"] = "admin"
	s.Connections[0].AsWritten = []string{"notes"}
	if got := ids(Evaluate(s, nil, nil)); len(got) < 4 {
		t.Fatalf("with an AI tool: %v", got)
	}
	s.AIUsed = false
	if got := ids(Evaluate(s, nil, nil)); !slices.Equal(got, []string{"no-ai-tool"}) {
		t.Fatalf("without one: %v", got)
	}
}
