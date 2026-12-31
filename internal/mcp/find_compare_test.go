// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
)

// comparing is a session over the systems crm, vault and shop, which all know Ann. set changes what
// they say before it is saved.
func comparing(t *testing.T, cfg *Config, set func(crm, vault, shop *index.Snapshot)) {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	store := index.NewStore(t.TempDir(), env)
	snap := func(id, name string) *index.Snapshot {
		return &index.Snapshot{Conn: id, ConnName: name, Connector: "people", At: time.Now(), LastFull: time.Now(),
			Labels:  map[string]string{index.KindPerson: "People", index.KindGroup: "Groups"},
			Entries: []index.SnapshotEntry{{Kind: index.KindPerson, Label: "People"}, {Kind: index.KindGroup, Label: "Groups"}}, Accounts: []index.Account{
				{ID: "u1", Name: "Ann Example", Email: "ann@example.com", Facts: []index.Fact{{Label: "Department", Value: "Finance"}}},
				{ID: "u2", Name: "Bo Example", Email: "bo@example.com", Facts: []index.Fact{{Label: "Department", Value: "Harbour"}}}}}
	}
	crm, vault, shop := snap("c1", "crm"), snap("c2", "vault"), snap("c3", "shop")
	set(crm, vault, shop)
	for _, s := range []*index.Snapshot{crm, vault, shop} {
		if err := store.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	cfg.Index = &index.Cache{Store: store}
	cfg.Registry = connector.NewRegistry(taskPeople{&people{}, &contract.Module{Key: "people", Index: &contract.Index{Kinds: []contract.IndexKind{
		{Kind: index.KindPerson, Label: "People", Action: "find", Fields: map[string]string{"id": "row.id", "title": "row.name", "email": "row.email"},
			Facts: []contract.IndexFact{{Label: "Department", Value: "row.department"}}}}}}})
	cfg.Load = func() (local.Data, error) {
		return local.Data{Connections: []local.Connection{{ID: "c1", Name: "crm", Connector: "people"},
			{ID: "c2", Name: "vault", Connector: "people"}, {ID: "c3", Name: "shop", Connector: "people"}}}, nil
	}
}

type toldComparison struct {
	Systems []comparedSystem `json:"systems"`
	Details []comparedLine   `json:"details"`
}

func (c toldComparison) state(detail string) string {
	if i := slices.IndexFunc(c.Details, func(l comparedLine) bool { return l.Detail == detail }); i >= 0 {
		return c.Details[i].State
	}
	return "no line"
}

func comparedAnn(t *testing.T, cfg Config) (toldComparison, string) {
	t.Helper()
	text, isErr := resultText(t, session(t, cfg, initialize, call(2, "find", `{"query":"ann example","compare":true}`))[2])
	var got toldComparison
	if err := json.Unmarshal([]byte(text), &got); isErr || err != nil {
		t.Fatalf("got %s", text)
	}
	return got, text
}

func department(s *index.Snapshot, value string) { s.Accounts[0].Facts[0].Value = value }

func TestFindComparesOnePersonUnderMasking(t *testing.T) {
	rule := func(conn, rule string) masking.Exception {
		return masking.Exception{Field: "department", Conn: conn, Rule: rule}
	}
	hidden := []masking.Exception{rule("", masking.Standin)}
	onlyCRM, onlyVault := []masking.Exception{rule("c1", masking.Standin)}, []masking.Exception{rule("c2", masking.Standin)}
	for name, c := range map[string]struct {
		crm, vault string
		exceptions []masking.Exception
		want       string
	}{
		"hidden in both, the same":                    {"Finance", "Finance", hidden, "same"},
		"hidden in both, different":                   {"Finance", "Legal", hidden, "different"},
		"hidden in both, the same in other letters":   {"Finance", "finance", hidden, notTold},
		"readable in both, different":                 {"Finance", "Legal", nil, "different"},
		"readable in both, the same in other letters": {"Finance", "finance", nil, "same"},
		"hidden in one, different":                    {"Finance", "Legal", onlyCRM, notTold},
		"hidden in one, the same in other letters":    {"Finance", "finance", onlyVault, notTold},
		// Any later read hides a value the session already hides, so both read alike.
		"hidden in one before it is read in the other": {"Finance", "finance", onlyCRM, "same"},
		"never sent from one":                          {"Finance", "Finance", []masking.Exception{rule("c2", masking.Never)}, notTold},
		"never sent":                                   {"Finance", "Finance", []masking.Exception{rule("", masking.Never)}, notTold},
		"never sent, empty in one":                     {"Finance", "", []masking.Exception{rule("", masking.Never)}, notTold},
		"readable, empty in one":                       {"Finance", "", nil, "only_in"},
		// A read hides that a hidden field is empty.
		"hidden, empty in one": {"Finance", "", hidden, notTold},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := config(&people{}, locks.Locks{})
			cfg.Masking.Exceptions = c.exceptions
			comparing(t, &cfg, func(crm, vault, shop *index.Snapshot) {
				department(crm, c.crm)
				department(vault, c.vault)
				if c.vault == "" {
					vault.Accounts[0].Empty = []string{"Department"}
					vault.Accounts[0].Facts = nil
				}
				shop.Accounts = nil
			})
			got, text := comparedAnn(t, cfg)
			if state := got.state("department"); state != c.want {
				t.Errorf("department is %s, want %s: %s", state, c.want, text)
			}
			if got.state("name") != "same" || strings.Contains(text, "Ann") || strings.Contains(text, "ann@example.com") {
				t.Errorf("got %s", text)
			}
			if c.exceptions != nil && strings.Contains(text, "Finance") && c.exceptions[0].Conn != "c2" {
				t.Errorf("shows a hidden value: %s", text)
			}
		})
	}
}

func TestFindComparesADetailAsStrictlyAsTheFieldItIsReadFrom(t *testing.T) {
	for expression, want := range map[string][]string{
		"row.department":                                     {"department"},
		"get(row, 'attributes.manager')":                     {"manager"},
		"row.?work.?boss.orValue('')":                        {"boss"},
		"row['line manager']":                                {"line manager"},
		"get(conn, 'directory_type') == 'x' ? row.a : row.b": {"a", "b"},
		"row.tags.join(', ')":                                {"tags"},
	} {
		if got := fieldsRead(expression); !slices.Equal(got, want) {
			t.Errorf("%s reads %v, want %v", expression, got, want)
		}
	}
	cfg := config(&people{}, locks.Locks{})
	cfg.Masking.Level = masking.Masked
	m := &maskedSide{conn: &local.Connection{ID: "c1"}, settings: cfg.Masking,
		entry: &contract.IndexKind{Facts: []contract.IndexFact{{Label: "Department", Value: "row.manager"}}}}
	fields := m.fields(&index.Line{Detail: "department"}, &index.LineValue{Label: "Department"})
	m.put("Bo Example", fields...)
	if _, ok := m.objects[0]["manager"]; !ok || !slices.Equal(fields, []string{"manager"}) {
		t.Errorf("read from %v as %v", fields, m.objects)
	}
}

func TestFindCompareSaysNothingOfASystemThePersonMayNotUse(t *testing.T) {
	cfg := config(&people{}, locks.Locks{})
	cfg.Rules = rules.Fixed(&contract.RulesDocument{People: []contract.RulePerson{{ID: "priya", Name: "Priya Nair", Nodes: []string{"laptop"}}},
		Systems: []contract.RuleSystem{{ID: "c3", Name: "shop", Integration: "people", Version: "1.0.0"}}}, "laptop")
	comparing(t, &cfg, func(crm, vault, shop *index.Snapshot) {
		department(vault, "Legal")
		department(shop, "Harbour")
	})
	got, text := comparedAnn(t, cfg)
	if len(got.Systems) != 2 || strings.Contains(text, "shop") || got.state("department") != "different" {
		t.Errorf("got %s", text)
	}
}

func TestFindComparesOnlyWhatOneNameFits(t *testing.T) {
	cfg := config(&people{}, locks.Locks{})
	comparing(t, &cfg, func(_, _, _ *index.Snapshot) {})
	text, isErr := resultText(t, session(t, cfg, initialize, call(2, "find", `{"query":"example","compare":true}`))[2])
	if isErr || !strings.HasPrefix(text, "[") || strings.Count(text, `"connection"`) != 3 {
		t.Errorf("got %s", text)
	}
	text, isErr = resultText(t, session(t, cfg, initialize, call(2, "find", `{"query":"example","compare":true,"limit":1}`))[2])
	if isErr || !strings.HasPrefix(text, "[") {
		t.Errorf("with room for one of those that fit: %s", text)
	}
}

func TestFindCompareSaysNoMoreOfGroupsThanTheirNamesDo(t *testing.T) {
	for name, c := range map[string]struct {
		group string
		want  string
	}{
		"the same name":                  {"Sales", "only_in"},
		"the same name in other letters": {"SALES", "no line"},
	} {
		cfg := config(&people{}, locks.Locks{})
		comparing(t, &cfg, func(crm, vault, shop *index.Snapshot) {
			crm.Accounts[0].Groups = []string{"Sales"}
			crm.Groups = []index.Group{{ID: "g1", Name: "Sales"}}
			vault.Groups = []index.Group{{ID: "g2", Name: c.group}}
			shop.Accounts = nil
		})
		if got, text := comparedAnn(t, cfg); got.state("group") != c.want || strings.Contains(strings.ToLower(text), "sales") {
			t.Errorf("%s: got %s", name, text)
		}
	}
}
