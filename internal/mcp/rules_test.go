// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/rules"
)

// ruledConfig is holding without the lock, for Priya on the computer "laptop", with a second system
// called vault. set changes the rules.
func ruledConfig(t *testing.T, ran *int, rs ...contract.Rule) (cfg Config, st *approval.Store, entries *[]activity.Entry, set func(...contract.Rule)) {
	t.Helper()
	cfg, st, entries = holding(t, &people{}, ran)
	cfg.Locks = locks.Locks{}
	cfg.Load = func() (local.Data, error) {
		return local.Data{Connections: []local.Connection{{ID: "c1", Name: "crm", Connector: "people"}, {ID: "c2", Name: "vault", Connector: "people"}}}, nil
	}
	does := map[string]contract.ActionDoes{"find": contract.DoesLook, "remove": contract.DoesChange}
	source := rules.Fixed(nil, "laptop")
	set = func(rs ...contract.Rule) {
		source.Set(&contract.RulesDocument{Groups: []contract.RuleGroup{{ID: "leads", Name: "Leads"}},
			People: []contract.RulePerson{{ID: "priya", Name: "Priya Nair", Nodes: []string{"laptop"}, Groups: []string{"leads"}},
				{ID: "tomas", Name: "Tomas Berg", Groups: []string{"leads"}}},
			Systems: []contract.RuleSystem{{ID: "c1", Name: "crm", Integration: "people", Version: "1.0.0", Actions: does},
				{ID: "c2", Name: "vault", Integration: "people", Version: "1.0.0", Actions: does}}, Rules: rs}, "laptop")
	}
	set(rs...)
	cfg.Rules = source
	return cfg, st, entries, set
}

func priya(system string, level contract.RuleLevel, actions ...string) contract.Rule {
	return contract.Rule{Who: contract.RuleWho{Person: "priya"}, System: system, Level: level, Actions: actions}
}

func textOf(t *testing.T, answer map[string]any) string {
	t.Helper()
	res, ok := answer["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", answer)
	}
	return res["content"].([]any)[0].(map[string]any)["text"].(string)
}

func TestTheToolsOfAPersonWhoMayOnlyLook(t *testing.T) {
	ran := 0
	cfg, _, entries, _ := ruledConfig(t, &ran, priya("c1", contract.LevelLook))
	got := session(t, cfg, initialize, listTools, call(3, "connections", `{}`), call(4, "test_connection", `{"connection":"vault"}`),
		call(5, "crm__remove", removeBob), call(6, "vault__find", `{"input":{}}`), call(7, "no_such__tool", `{}`),
		call(8, "read_action", `{"connection":"vault","action":"find","input":{}}`), call(9, "read_crm__find", find))
	if tools := slices.Sorted(maps.Keys(hints(t, got[2]))); !slices.Equal(tools,
		[]string{"connections", "discover", "read_crm__find", "read_more", "search", "test_connection"}) {
		t.Errorf("offered %v", tools)
	}
	for id := 1.0; id <= 9; id++ {
		if raw, _ := json.Marshal(got[id]); strings.Contains(string(raw), "vault") {
			t.Errorf("answer %v names the hidden system: %s", id, raw)
		}
	}
	for id := 4.0; id <= 8; id++ {
		if text := textOf(t, got[id]); text != rules.Refusal {
			t.Errorf("answer %v: %q", id, text)
		}
	}
	if ran != 1 {
		t.Errorf("%d calls ran, want only the read", ran)
	}
	var refused []string
	for _, e := range *entries {
		if e.Person != "priya" {
			t.Errorf("an entry of %q: %+v", e.Person, e)
		}
		if e.RefusedBy == activity.RefusedByRules {
			refused = append(refused, e.Connection+" "+e.Action)
			if !e.Refused || e.OK {
				t.Errorf("a refusal logged as %+v", e)
			}
		}
	}
	if want := []string{"vault test_connection", "crm remove", "vault find", " tools/call", "vault find"}; !slices.Equal(refused, want) {
		t.Errorf("logged %q, want %q", refused, want)
	}
}

func TestNobodyIsOfferedNothing(t *testing.T) {
	ran := 0
	cfg, _, _, set := ruledConfig(t, &ran)
	for name, rs := range map[string][]contract.Rule{"no rule": nil, "nothing": {priya("c1", contract.LevelNothing)}} {
		set(rs...)
		got := session(t, cfg, initialize, listTools, call(3, "read_crm__find", find))
		if tools := slices.Sorted(maps.Keys(hints(t, got[2]))); !slices.Equal(tools, []string{"connections", "read_more"}) {
			t.Errorf("%s: offered %v", name, tools)
		}
		if text := textOf(t, got[3]); text != rules.Refusal || ran != 0 {
			t.Errorf("%s: %q, %d calls", name, text, ran)
		}
	}
}

func TestAChangeWaitsForWhoTheRulesName(t *testing.T) {
	ran := 0
	ask := priya("c1", contract.LevelAsk)
	ask.OK = []contract.RuleWho{{Group: "leads"}}
	cfg, st, _, set := ruledConfig(t, &ran, ask)
	approve := func(by string, want error) func() {
		return func() {
			t.Helper()
			list, _ := st.List()
			for _, c := range list {
				if c.State != approval.Pending {
					continue
				}
				if c.Asker != "priya" || len(c.Needs) != 1 {
					t.Errorf("kept %+v", c)
				}
				if _, err := st.DecideAs(c.ID, true, "", approval.Decider{Person: by, Rules: cfg.Rules.Current()}); err != want {
					t.Errorf("%s: %v, want %v", by, err, want)
				}
			}
		}
	}
	got := stepSession(t, cfg, initialize, listTools,
		call(3, "crm__remove", removeBob),
		approve("priya", approval.ErrNotYours), // she is in the group, and it never counts for who asks
		call(4, "crm__remove", removeBob),
		func() { approve("tomas", nil)() },
		call(5, "crm__remove", removeBob),
		call(6, "crm__remove", removeBob),
		func() { approve("tomas", nil)() },
		func() { set(priya("c1", contract.LevelLook)) }, // the rule ends between the OK and the call
		call(7, "crm__remove", removeBob))
	if raw, _ := json.Marshal(got[2]); !strings.Contains(string(raw), "somebody else in Leads approves it") {
		t.Errorf("the tool doesn't say whose OK it needs: %s", raw)
	}
	for id, want := range map[float64]string{3: "somebody else in Leads must approve it", 4: "Still not run", 6: "Not run yet", 7: rules.Refusal} {
		if text := textOf(t, got[id]); !strings.Contains(text, want) || strings.Contains(text, "Tomas") {
			t.Errorf("answer %v: %q", id, text)
		}
	}
	if ran != 1 {
		t.Errorf("%d changes ran, want 1", ran)
	}
}

func TestOnlyTheFieldsTheRulesNameShow(t *testing.T) {
	ran := 0
	look := priya("c1", contract.LevelLook)
	look.Fields = []string{"email"}
	cfg, _, _, set := ruledConfig(t, &ran, look)
	text := textOf(t, session(t, cfg, initialize, call(2, "read_crm__find", find))[2])
	if !strings.Contains(text, "ann@example.com") || strings.Contains(text, "new laptop") {
		t.Errorf("with the field: %s", text)
	}
	set(priya("c1", contract.LevelLook))
	if text := textOf(t, session(t, cfg, initialize, call(2, "read_crm__find", find))[2]); strings.Contains(text, "ann@example.com") {
		t.Errorf("without: %s", text)
	}
}

// both has one action that reads or changes, by its input.
type both struct{ people }

func (b *both) Manifest() connector.Manifest {
	return connector.Manifest{Key: "people", Version: "1.0.0", Actions: []connector.Action{{Key: "request"}}}
}

func (b *both) ReadsOnly(_ string, input map[string]any) bool { return input["method"] == "GET" }

func TestOnlyTheAllowedHalfIsOffered(t *testing.T) {
	ran := 0
	cfg, _, _, _ := ruledConfig(t, &ran)
	cfg.Registry = connector.NewRegistry(&both{})
	source := rules.Fixed(&contract.RulesDocument{People: []contract.RulePerson{{ID: "priya", Name: "Priya Nair", Nodes: []string{"laptop"}}},
		Systems: []contract.RuleSystem{{ID: "c1", Name: "crm", Integration: "people", Version: "1.0.0", Actions: map[string]contract.ActionDoes{"request": contract.DoesBoth}}},
		Rules:   []contract.Rule{priya("c1", contract.LevelLook)}}, "laptop")
	cfg.Rules = source
	got := session(t, cfg, initialize, listTools, call(3, "crm__request", `{"input":{"method":"POST"}}`),
		call(4, "read_crm__request", `{"input":{"method":"POST"}}`), call(5, "read_crm__request", `{"input":{"method":"GET"}}`))
	tools := hints(t, got[2])
	if tools["read_crm__request"] == nil || tools["crm__request"] != nil {
		t.Errorf("offered %v", slices.Sorted(maps.Keys(tools)))
	}
	if text := textOf(t, got[3]); text != rules.Refusal || ran != 1 {
		t.Errorf("%q, %d calls ran, want only the GET", text, ran)
	}
}
