// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
)

var noon = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// system reads the actions of a bundled integration, as whoever writes rules sees them.
func system(t *testing.T, id, integration string) contract.RuleSystem {
	t.Helper()
	raw, err := os.ReadFile("../connector/modules/" + integration + "/connector.json")
	if err != nil {
		t.Fatal(err)
	}
	var m contract.Module
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	s := contract.RuleSystem{ID: id, Name: id, Integration: integration, Version: m.Version, Actions: map[string]contract.ActionDoes{}}
	for key, a := range m.Actions {
		s.Actions[key] = contract.DoesChange
		if a.ReadOnly {
			s.Actions[key] = contract.DoesLook
		}
	}
	return s
}

func group(id string) contract.RuleWho  { return contract.RuleWho{Group: id} }
func person(id string) contract.RuleWho { return contract.RuleWho{Person: id} }

// set checks the document as ParseRules does, so no test rests on one that would be refused.
func set(t *testing.T, node string, rules ...contract.Rule) *Set {
	t.Helper()
	files := system(t, "files", "nextcloud")
	files.Actions["call"] = contract.DoesBoth
	doc := contract.RulesDocument{
		V: 1, Org: "org-example", Number: 1, CreatedAt: noon,
		Groups: []contract.RuleGroup{{ID: "help", Name: "Helpdesk"}, {ID: "leads", Name: "Leads"}},
		People: []contract.RulePerson{
			{ID: "priya", Name: "Priya Nair", Groups: []string{"help"}, Nodes: []string{"agt_priya"}},
			{ID: "tomas", Name: "Tomas Berg", Groups: []string{"help", "leads"}, Apps: []string{"ABCDEFGHIJKLMNOPQRSTUVWXYZ234567ABCDEFGHIJKLMNOPQRST"}},
			{ID: "ana", Name: "Ana Silva"},
		},
		Systems: []contract.RuleSystem{system(t, "directory", "ldap"), system(t, "shop", "woocommerce"), files},
		Rules:   rules,
	}
	for i := range doc.Rules {
		doc.Rules[i].ID = string(rune('a' + i))
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := contract.ParseRules(raw)
	if err != nil {
		t.Fatal(err)
	}
	return newSet(parsed, node)
}

func TestMay(t *testing.T) {
	const (
		nothing, look, ask, change = contract.LevelNothing, contract.LevelLook, contract.LevelAsk, contract.LevelChange
	)
	rule := func(who contract.RuleWho, system string, level contract.RuleLevel, actions ...string) contract.Rule {
		return contract.Rule{Who: who, System: system, Level: level, Actions: actions}
	}
	help := group("help")
	for name, c := range map[string]struct {
		rules  []contract.Rule
		who    string
		system string
		action string
		reads  bool
		want   contract.RuleLevel
	}{
		"look reads a directory":                         {[]contract.Rule{rule(help, "directory", look)}, "priya", "directory", "search", true, look},
		"look changes no directory":                      {[]contract.Rule{rule(help, "directory", look)}, "priya", "directory", "set_password", false, nothing},
		"look reads a shop":                              {[]contract.Rule{rule(help, "shop", look)}, "priya", "shop", "find_orders", true, look},
		"look refunds nothing":                           {[]contract.Rule{rule(help, "shop", look)}, "priya", "shop", "refund_order", false, nothing},
		"look reads files":                               {[]contract.Rule{rule(help, "files", look)}, "priya", "files", "list_folder", true, look},
		"look shares no file":                            {[]contract.Rule{rule(help, "files", look)}, "priya", "files", "create_share_link", false, nothing},
		"ask changes after an OK":                        {[]contract.Rule{rule(help, "shop", ask)}, "priya", "shop", "set_stock", false, ask},
		"ask reads without one":                          {[]contract.Rule{rule(help, "shop", ask)}, "priya", "shop", "find_orders", true, look},
		"change changes":                                 {[]contract.Rule{rule(help, "files", change)}, "priya", "files", "delete_user", false, change},
		"nothing gives nothing":                          {[]contract.Rule{rule(help, "files", nothing)}, "priya", "files", "list_folder", true, nothing},
		"nothing takes nothing away":                     {[]contract.Rule{rule(help, "files", nothing), rule(person("priya"), "files", look)}, "priya", "files", "list_folder", true, look},
		"a named action":                                 {[]contract.Rule{rule(help, "directory", change, "unlock")}, "priya", "directory", "unlock", false, change},
		"an action left out":                             {[]contract.Rule{rule(help, "directory", change, "unlock")}, "priya", "directory", "delete", false, nothing},
		"a read left out":                                {[]contract.Rule{rule(help, "directory", change, "unlock")}, "priya", "directory", "search", true, nothing},
		"a new action that reads":                        {[]contract.Rule{rule(help, "directory", change, "unlock")}, "priya", "directory", "new_report", true, look},
		"a new action that changes":                      {[]contract.Rule{rule(help, "directory", change, "unlock")}, "priya", "directory", "new_wipe", false, nothing},
		"a new change under a rule for all":              {[]contract.Rule{rule(help, "directory", change)}, "priya", "directory", "new_wipe", false, nothing},
		"a new read under nothing":                       {[]contract.Rule{rule(help, "directory", nothing)}, "priya", "directory", "new_report", true, nothing},
		"a read that changes something now":              {[]contract.Rule{rule(help, "directory", change)}, "priya", "directory", "search", false, nothing},
		"the reading half":                               {[]contract.Rule{rule(help, "files", look)}, "priya", "files", "call", true, look},
		"the changing half of look":                      {[]contract.Rule{rule(help, "files", look)}, "priya", "files", "call", false, nothing},
		"the changing half":                              {[]contract.Rule{rule(help, "files", ask)}, "priya", "files", "call", false, ask},
		"a person and a group add up":                    {[]contract.Rule{rule(help, "directory", look), rule(person("priya"), "directory", ask, "set_password")}, "priya", "directory", "set_password", false, ask},
		"what adds up stays per action":                  {[]contract.Rule{rule(help, "directory", look), rule(person("priya"), "directory", ask, "set_password")}, "priya", "directory", "delete", false, nothing},
		"the widest wins":                                {[]contract.Rule{rule(help, "directory", ask), rule(person("priya"), "directory", change, "unlock")}, "priya", "directory", "unlock", false, change},
		"somebody else's rule":                           {[]contract.Rule{rule(person("priya"), "directory", change)}, "tomas", "directory", "search", true, nothing},
		"a person without rules":                         {[]contract.Rule{rule(help, "directory", change)}, "ana", "directory", "search", true, nothing},
		"somebody unknown":                               {[]contract.Rule{rule(help, "directory", change)}, "eve", "directory", "search", true, nothing},
		"nobody":                                         {[]contract.Rule{rule(help, "directory", change)}, "", "directory", "search", true, nothing},
		"another system":                                 {[]contract.Rule{rule(help, "directory", change)}, "priya", "shop", "find_orders", true, nothing},
		"a system the rules don't name":                  {[]contract.Rule{rule(help, "directory", change)}, "priya", "notes", "read", true, nothing},
		"a system without an id":                         {[]contract.Rule{rule(help, "directory", change)}, "priya", "", "read", true, nothing},
		"a group's rule is no rule for its members' ids": {[]contract.Rule{rule(person("tomas"), "directory", change)}, "help", "directory", "search", true, nothing},
	} {
		s := set(t, "", c.rules...)
		if got := s.May(Caller{Person: c.who}, c.system, c.action, c.reads, noon); got.Level != c.want || (got.Why == "") != got.Allowed() {
			t.Errorf("%s: got %+v, want %s", name, got, c.want)
		}
	}
}

// Every action of three integrations with different shapes, under a rule of each level.
func TestLevelsOverWholeIntegrations(t *testing.T) {
	for _, id := range []string{"directory", "shop", "files"} {
		for _, level := range []contract.RuleLevel{contract.LevelNothing, contract.LevelLook, contract.LevelAsk, contract.LevelChange} {
			s := set(t, "", contract.Rule{Who: group("help"), System: id, Level: level})
			for key, does := range s.systems[id].Actions {
				reads := s.May(Caller{Person: "priya"}, id, key, true, noon).Level
				changes := s.May(Caller{Person: "priya"}, id, key, false, noon).Level
				wantReads, wantChanges := contract.LevelNothing, contract.LevelNothing
				if level != contract.LevelNothing {
					wantReads = contract.LevelLook
				}
				if does != contract.DoesLook && level.Rank() >= contract.LevelAsk.Rank() {
					wantChanges = level
				}
				if reads != wantReads || changes != wantChanges {
					t.Errorf("%s %s with %s: reads %s, changes %s", id, key, level, reads, changes)
				}
			}
		}
	}
}

func TestARuleEndsAtItsMinute(t *testing.T) {
	until := noon.Add(time.Hour)
	s := set(t, "",
		contract.Rule{Who: group("help"), System: "directory", Level: contract.LevelLook},
		contract.Rule{Who: person("priya"), System: "directory", Level: contract.LevelAsk, Actions: []string{"set_password"}, Fields: []string{"mail"}, Until: &until},
		contract.Rule{Who: person("priya"), System: "shop", Level: contract.LevelChange, Until: &until})
	priya := Caller{Person: "priya"}
	for after, holds := range map[time.Duration]bool{-time.Second: true, 0: false, time.Second: false} {
		now := until.Add(after)
		fields, _ := s.Fields(priya, "directory", now)
		if s.May(priya, "directory", "set_password", false, now).Allowed() != holds || s.Sees(priya, "shop", now) != holds ||
			s.Searches(priya, "shop", now) != holds || (len(fields) == 1) != holds {
			t.Errorf("%v after the end", after)
		}
		if !s.May(priya, "directory", "search", true, now).Allowed() {
			t.Errorf("%v after the end the other rule no longer holds", after)
		}
	}
}

func TestSeesSearchesAndFields(t *testing.T) {
	s := set(t, "",
		contract.Rule{Who: group("help"), System: "shop", Level: contract.LevelLook, Actions: []string{"find_products"}, Fields: []string{"stock", "product"}},
		contract.Rule{Who: person("priya"), System: "shop", Level: contract.LevelLook, Actions: []string{"get_order"}, Fields: []string{"product", "status"}},
		contract.Rule{Who: person("priya"), System: "files", Level: contract.LevelNothing, Fields: []string{"path"}},
		contract.Rule{Who: person("priya"), System: "directory", Level: contract.LevelLook})
	priya := Caller{Person: "priya"}
	if !s.Sees(priya, "shop", noon) || s.Sees(priya, "files", noon) || s.Sees(priya, "notes", noon) || s.Sees(Caller{}, "shop", noon) {
		t.Error("sees the wrong systems")
	}
	if s.Searches(priya, "shop", noon) || !s.Searches(priya, "directory", noon) {
		t.Error("searches the wrong systems")
	}
	if !s.SeesKind(priya, "shop", "find_products", noon) || s.SeesKind(priya, "shop", "find_customers", noon) {
		t.Error("sees the wrong kinds")
	}
	if f, all := s.Fields(priya, "shop", noon); all || !slices.Equal(f, []string{"product", "status", "stock"}) {
		t.Errorf("fields %v %v", f, all)
	}
	if f, all := s.Fields(priya, "files", noon); all || len(f) != 0 {
		t.Errorf("fields of a closed system: %v %v", f, all)
	}
}

func TestAPersonsOwnComputer(t *testing.T) {
	rule := contract.Rule{Who: group("help"), System: "directory", Level: contract.LevelLook}
	here := set(t, "agt_priya", rule)
	if here.Here() != "priya" || here.App("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567ABCDEFGHIJKLMNOPQRST") != "tomas" || here.App("") != "" {
		t.Error("doesn't recognise people")
	}
	priya, tomas := Caller{Person: "priya"}, Caller{Person: "tomas"}
	if a := here.May(priya, "notes", "write", false, noon); a.Level != contract.LevelChange {
		t.Errorf("her own system: %+v", a)
	}
	if _, all := here.Fields(priya, "notes", noon); !all || !here.Searches(priya, "notes", noon) {
		t.Error("her own system is narrowed")
	}
	if here.May(priya, "directory", "unlock", false, noon).Allowed() {
		t.Error("the organisation's system is open on her computer")
	}
	if here.Sees(tomas, "notes", noon) || here.May(tomas, "notes", "read", true, noon).Allowed() {
		t.Error("somebody else sees her system")
	}
	server := set(t, "agt_server", rule)
	if server.Here() != "" || server.Sees(priya, "notes", noon) || set(t, "", rule).Here() != "" {
		t.Error("a server is somebody's computer")
	}
}

func TestWhoseOK(t *testing.T) {
	ask := func(who contract.RuleWho, ok ...contract.RuleWho) contract.Rule {
		return contract.Rule{Who: who, System: "directory", Level: contract.LevelAsk, OK: ok}
	}
	need := func(s *Set, who string) Need {
		return s.May(Caller{Person: who}, "directory", "unlock", false, noon).Need
	}
	s := set(t, "", ask(group("help"), group("leads")))
	n := need(s, "priya")
	if n.Self || !s.MayOK("tomas", "priya", n) || s.MayOK("priya", "priya", n) || s.MayOK("ana", "priya", n) || s.MayOK("", "priya", n) {
		t.Errorf("leads: %+v", n)
	}
	if s.MayOK("tomas", "tomas", need(s, "tomas")) {
		t.Error("somebody gives their own OK through a group")
	}
	ctx := As(t.Context(), "priya")
	if s.HasOK(ctx, n) || s.HasOK(WithOK(ctx, "priya"), n) || !s.HasOK(WithOK(ctx, "ana", "tomas"), n) {
		t.Error("the wrong OK counts")
	}
	s = set(t, "", ask(group("help")))
	if n = need(s, "priya"); !n.Self || !s.MayOK("priya", "priya", n) || s.MayOK("tomas", "priya", n) {
		t.Errorf("her own: %+v", n)
	}
	s = set(t, "", ask(group("help"), person("ana"), group("leads")), ask(person("priya"), group("leads")))
	if n = need(s, "priya"); !n.Equal(Need{By: []contract.RuleWho{group("leads"), person("ana")}}) {
		t.Errorf("joined: %+v", n)
	}
	s = set(t, "", ask(group("help"), group("leads")), contract.Rule{Who: person("priya"), System: "directory", Level: contract.LevelChange, Actions: []string{"unlock"}})
	if a := s.May(Caller{Person: "priya"}, "directory", "unlock", false, noon); a.Asks() || !reflect.DeepEqual(a.Need, Need{}) {
		t.Errorf("a wider rule still asks: %+v", a)
	}
}

func TestItselfOnlyReads(t *testing.T) {
	s := set(t, "")
	c := From(Itself(t.Context()))
	if !s.May(c, "directory", "search", true, noon).Allowed() || s.May(c, "directory", "unlock", false, noon).Allowed() || !s.Sees(c, "notes", noon) {
		t.Error("incentru's own work")
	}
	if From(t.Context()) != (Caller{}) {
		t.Error("a context without a caller is somebody")
	}
}

func TestWithoutRulesEverythingIsOpen(t *testing.T) {
	var s *Set
	if _, all := s.Fields(Caller{}, "x", noon); !all || !s.Sees(Caller{}, "x", noon) || !s.Searches(Caller{}, "x", noon) ||
		s.May(Caller{}, "x", "y", false, noon).Level != contract.LevelChange || !s.MayOK("", "", Need{}) || s.Broken() != nil || s.Here() != "" {
		t.Error("no rules narrow something")
	}
}

func TestRulesThatCantBeReadRefuseEverything(t *testing.T) {
	s := &Set{broken: errors.New("damaged")}
	for c := range maps.Keys(map[Caller]bool{{}: true, {Person: "priya"}: true, {Itself: true}: true}) {
		if _, all := s.Fields(c, "x", noon); all || s.Sees(c, "x", noon) || s.Searches(c, "x", noon) || s.May(c, "x", "y", true, noon).Allowed() {
			t.Errorf("%+v gets something", c)
		}
	}
	if s.MayOK("priya", "priya", Need{Self: true}) || s.Here() != "" || s.App("x") != "" || s.Name(person("priya")) != "" {
		t.Error("somebody is recognised")
	}
}
