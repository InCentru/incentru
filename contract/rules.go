// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/InCentru/incentru/internal/strictjson"
)

// RulesSchema is a JSON Schema of a rules document.
//
//go:embed rules.schema.json
var RulesSchema []byte

// MaxRules is the size of the largest rules document, in bytes.
const MaxRules = 1 << 20

// RulesDocument says who may do what in which system. An administrator signs the document as a whole; each
// new one has a higher number and replaces the one before. What it doesn't allow is not allowed.
type RulesDocument struct {
	V int `json:"v"`
	// Org is the id of the organisation the rules are for.
	Org string `json:"org"`
	// Number grows with every document of the organisation, starting at 1.
	Number    int64     `json:"number"`
	CreatedAt time.Time `json:"created_at"`
	// Open says no rules are in force: everything is open to whoever reaches incentru. Such a
	// document holds nothing else.
	Open    bool         `json:"open,omitempty"`
	Groups  []RuleGroup  `json:"groups,omitempty"`
	People  []RulePerson `json:"people,omitempty"`
	Systems []RuleSystem `json:"systems,omitempty"`
	Rules   []Rule       `json:"rules,omitempty"`
}

// RuleGroup is a group of people.
type RuleGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RulePerson is a person and how incentru recognises them.
type RulePerson struct {
	// ID is the person's id in the organisation, the one the administrators' list uses.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Groups are the ids of the groups the person is in.
	Groups []string `json:"groups,omitempty"`
	// Apps are the key fingerprints of the person's paired apps: 52 letters and digits, without
	// spaces.
	Apps []string `json:"apps,omitempty"`
	// Nodes are the ids of the person's own computers. Whoever uses incentru there is this person.
	Nodes []string `json:"nodes,omitempty"`
}

// RuleSystem is a system the rules are about.
type RuleSystem struct {
	// ID is the id of the connection.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Integration and Version are the integration the actions were read from.
	Integration string `json:"integration"`
	Version     string `json:"version"`
	// Actions are all actions the integration had, by key, and what each does. An action that is
	// missing here is one the rules' author has not seen.
	Actions map[string]ActionDoes `json:"actions"`
}

// ActionDoes is what an action does to a system.
type ActionDoes string

// What an action does.
const (
	DoesLook   ActionDoes = "look"
	DoesChange ActionDoes = "change"
	// DoesBoth is an action that reads or changes depending on its input.
	DoesBoth ActionDoes = "both"
)

// RuleLevel is how much a rule allows.
type RuleLevel string

// The levels, from the narrowest to the widest.
const (
	LevelNothing RuleLevel = "nothing"
	LevelLook    RuleLevel = "look"
	// LevelAsk allows a change after somebody's OK.
	LevelAsk    RuleLevel = "ask"
	LevelChange RuleLevel = "change"
)

// Rank orders the levels: a wider level has a higher rank. An unknown level ranks with nothing.
func (l RuleLevel) Rank() int {
	return max(0, slices.Index([]RuleLevel{LevelNothing, LevelLook, LevelAsk, LevelChange}, l))
}

// Rule allows a person or a group a level of use of a system. Several rules for one person add up,
// and the widest wins.
type Rule struct {
	ID  string  `json:"id"`
	Who RuleWho `json:"who"`
	// System is the id of one of the document's systems.
	System string    `json:"system"`
	Level  RuleLevel `json:"level"`
	// Actions are the keys of the actions the rule is about; without it, all of them.
	Actions []string `json:"actions,omitempty"`
	// Fields are the fields of the system whose values an AI tool of the person may see.
	Fields []string `json:"fields,omitempty"`
	// OK are the people and groups who may give the OK of a rule with the level ask; without it,
	// the person gives it themselves.
	OK []RuleWho `json:"ok,omitempty"`
	// Until is when the rule ends. At that moment it no longer holds.
	Until *time.Time `json:"until,omitempty"`
}

// RuleWho is a person or a group, by id: one of the two.
type RuleWho struct {
	Person string `json:"person,omitempty"`
	Group  string `json:"group,omitempty"`
}

// ParseRules reads a rules document and checks it. It refuses anything it doesn't know, since a
// part it skipped could be one that narrows a rule.
func ParseRules(data []byte) (*RulesDocument, error) {
	const what = "rules document"
	if len(data) > MaxRules {
		return nil, errors.New("the rules document is too large")
	}
	r := &RulesDocument{}
	if err := strictjson.Decode(data, what, r); err != nil {
		return nil, err
	}
	if err := r.check(); err != nil {
		return nil, fmt.Errorf("the rules document %w", err)
	}
	return r, nil
}

func (r *RulesDocument) check() error {
	switch {
	case r.V != 1:
		return errors.New("is not v1")
	case r.Org == "":
		return errors.New("names no organisation")
	case r.Number < 1 || r.Number > strictjson.MaxSafe:
		return errors.New("has no usable number")
	case r.CreatedAt.IsZero():
		return errors.New("doesn't say when it was made")
	case r.Open && (r.Groups != nil || r.People != nil || r.Systems != nil || r.Rules != nil):
		return errors.New("is open and holds rules")
	}
	groups, people, systems, rules := map[string]bool{}, map[string]bool{}, map[string]*RuleSystem{}, map[string]bool{}
	for _, g := range r.Groups {
		if err := fresh(groups, "group", g.ID, g.Name); err != nil {
			return err
		}
	}
	apps, nodes := map[string]bool{}, map[string]bool{}
	for _, p := range r.People {
		if err := fresh(people, "person", p.ID, p.Name); err != nil {
			return err
		}
		if err := known(groups, p.Groups, "group"); err != nil {
			return fmt.Errorf("has a person %q who %w", p.ID, err)
		}
		// An app or a computer of two people would make it unclear who is asking.
		for _, a := range p.Apps {
			if !isFingerprint(a) {
				return fmt.Errorf("has a person %q with an app that is not a fingerprint", p.ID)
			}
			if err := fresh(apps, "app", a, a); err != nil {
				return err
			}
		}
		for _, n := range p.Nodes {
			if err := fresh(nodes, "computer", n, n); err != nil {
				return err
			}
		}
	}
	seen := map[string]bool{}
	for i := range r.Systems {
		s := &r.Systems[i]
		if err := fresh(seen, "system", s.ID, s.Name); err != nil {
			return err
		}
		if s.Integration == "" || s.Version == "" || s.Actions == nil {
			return fmt.Errorf("doesn't say what the system %q can do", s.ID)
		}
		for key, does := range s.Actions {
			if key == "" || (does != DoesLook && does != DoesChange && does != DoesBoth) {
				return fmt.Errorf("has a system %q with an unknown kind of action", s.ID)
			}
		}
		systems[s.ID] = s
	}
	for _, rule := range r.Rules {
		if err := fresh(rules, "rule", rule.ID, rule.ID); err != nil {
			return err
		}
		if err := rule.check(groups, people, systems[rule.System]); err != nil {
			return fmt.Errorf("has a rule %q that %w", rule.ID, err)
		}
	}
	return nil
}

func (r Rule) check(groups, people map[string]bool, system *RuleSystem) error {
	if system == nil {
		return fmt.Errorf("names an unknown system %q", r.System)
	}
	if !slices.Contains([]RuleLevel{LevelNothing, LevelLook, LevelAsk, LevelChange}, r.Level) {
		return fmt.Errorf("has an unknown level %q", r.Level)
	}
	if err := r.Who.check(groups, people); err != nil {
		return err
	}
	// An empty list could be read as "none" or as "all", which are opposites.
	if r.Actions != nil && len(r.Actions) == 0 {
		return errors.New("has an empty list of actions")
	}
	for i, a := range r.Actions {
		if _, ok := system.Actions[a]; !ok {
			return fmt.Errorf("names an unknown action %q", a)
		}
		if slices.Contains(r.Actions[:i], a) {
			return fmt.Errorf("names the action %q twice", a)
		}
	}
	if slices.Contains(r.Fields, "") {
		return errors.New("has a field without a name")
	}
	if r.OK != nil && r.Level != LevelAsk {
		return errors.New("says who gives the OK, but needs none")
	}
	if r.OK != nil && len(r.OK) == 0 {
		return errors.New("has an empty list of who gives the OK")
	}
	for _, w := range r.OK {
		if err := w.check(groups, people); err != nil {
			return err
		}
	}
	if r.Until != nil && r.Until.IsZero() {
		return errors.New("has no usable end")
	}
	return nil
}

func (w RuleWho) check(groups, people map[string]bool) error {
	if (w.Person == "") == (w.Group == "") {
		return errors.New("must name either a person or a group")
	}
	if w.Person != "" {
		return known(people, []string{w.Person}, "person")
	}
	return known(groups, []string{w.Group}, "group")
}

// fresh adds id to seen, and refuses an empty id or name and an id that is there already.
func fresh(seen map[string]bool, what, id, name string) error {
	if id == "" || name == "" {
		return fmt.Errorf("has a %s without an id or a name", what)
	}
	if seen[id] {
		return fmt.Errorf("lists the %s %q twice", what, id)
	}
	seen[id] = true
	return nil
}

func known(ids map[string]bool, list []string, what string) error {
	for _, id := range list {
		if !ids[id] {
			return fmt.Errorf("names an unknown %s %q", what, id)
		}
	}
	return nil
}

// isFingerprint reports whether s is a SHA-256 in base32 without padding.
func isFingerprint(s string) bool {
	if len(s) != 52 {
		return false
	}
	for _, c := range s {
		if (c < 'A' || c > 'Z') && (c < '2' || c > '7') {
			return false
		}
	}
	return true
}
