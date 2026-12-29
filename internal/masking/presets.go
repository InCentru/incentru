// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"slices"

	"github.com/InCentru/incentru/internal/i18n"
)

// ClassRule decides for every field of one class instead of the level. Conn "" applies it on
// every connection; a rule for one connection takes the place of that one.
type ClassRule struct {
	Class Class
	Conn  string
	Rule  string
}

// RuledClasses are the classes a class rule can be given, strictest first. A credential is never
// sent, so it has none.
var RuledClasses = []Class{Personal, Identifier, FreeText, Organisational}

// ClassRules lists the rules a class rule for class c may give, strictest first: never, standin
// or real; for personal details and identifiers also hints; for free text also summary and record.
// Nil for a credential or an unknown class.
func ClassRules(c Class) []string {
	switch c {
	case FreeText:
		return []string{Never, Standin, Summary, Record, Real}
	case Personal, Identifier:
		return []string{Never, Standin, Hints, Real}
	case Organisational:
		return []string{Never, Standin, Real}
	}
	return nil
}

// ValidClassRule reports whether a class rule may give class c the rule r.
func ValidClassRule(c Class, r string) bool { return slices.Contains(ClassRules(c), r) }

// Preset is a named choice of what the AI may see: a rule for each class in RuledClasses.
type Preset struct {
	// Key names the preset on the command line and in a connector's manifest.
	Key string
	// Title and Help say what it does, for a person who has never heard of masking.
	Title string
	Help  string
	// Rules holds the rule for each class in RuledClasses.
	Rules map[Class]string
}

// Preset keys.
const (
	HideEverything = "hide-everything"
	HidePeople     = "hide-people"
	HidePersonal   = "hide-personal"
	ShowEverything = "show-everything"
)

// StartPreset is the choice for a new installation.
const StartPreset = HideEverything

// RecommendedPreset fills in a module's missing recommendation.
const RecommendedPreset = HidePeople

// Presets lists the presets, strictest first.
var Presets = []Preset{
	{
		Key: HideEverything, Title: i18n.T(i18n.English, "Hide everything"),
		Help:  i18n.T(i18n.English, "Your AI sees field names and how many records there are, no values. It can still count, compare and plan."),
		Rules: map[Class]string{Personal: Standin, Identifier: Standin, FreeText: Standin, Organisational: Standin},
	},
	{
		Key: HidePeople, Title: i18n.T(i18n.English, "Hide people"),
		Help:  i18n.T(i18n.English, "Names, emails, phone numbers, addresses, logins and text people wrote are replaced by placeholders such as [name 1]. Plain fields such as status, dates and departments are shown."),
		Rules: map[Class]string{Personal: Standin, Identifier: Standin, FreeText: Standin, Organisational: Real},
	},
	{
		Key: HidePersonal, Title: i18n.T(i18n.English, "Hide personal details only"),
		Help:  i18n.T(i18n.English, "Names, emails, phone numbers and addresses are replaced by placeholders. Logins and ids are shown, and text people wrote is shown with the names it holds replaced."),
		Rules: map[Class]string{Personal: Standin, Identifier: Real, FreeText: Record, Organisational: Real},
	},
	{
		Key: ShowEverything, Title: i18n.T(i18n.English, "Show everything (I trust this AI)"),
		Help:  i18n.T(i18n.English, "Your AI sees the data as it is. Passwords and keys are still never sent."),
		Rules: map[Class]string{Personal: Real, Identifier: Real, FreeText: Real, Organisational: Real},
	},
}

// PresetByKey finds a preset by its key.
func PresetByKey(key string) (Preset, bool) {
	for _, p := range Presets {
		if p.Key == key {
			return p, true
		}
	}
	return Preset{}, false
}

// EverySystem is how the preset is written for every connection: the level closest to it, and a
// class rule on every connection for each class the level treats otherwise.
func (p Preset) EverySystem() (level string, rules []ClassRule) {
	level = Masked
	switch p.Key {
	case HideEverything:
		level = Layout
	case ShowEverything:
		level = Real
	}
	for _, c := range RuledClasses {
		if r := p.Rules[c]; r != ruleAt(level, c) {
			rules = append(rules, ClassRule{Class: c, Rule: r})
		}
	}
	return level, rules
}

// OnConnection is the preset as class rules for connection conn.
func (p Preset) OnConnection(conn string) []ClassRule {
	out := make([]ClassRule, 0, len(RuledClasses))
	for _, c := range RuledClasses {
		out = append(out, ClassRule{Class: c, Conn: conn, Rule: p.Rules[c]})
	}
	return out
}

// Class rule sources (ClassRuleOn).
const (
	// FromConnection: a class rule for the connection.
	FromConnection = "connection"
	// FromEverySystem: a class rule for every connection.
	FromEverySystem = "every-system"
	// FromLevel: the level.
	FromLevel = "level"
)

func (s Settings) classRule(class Class, conn string) (rule, from string) {
	every := ""
	for _, r := range s.ClassRules {
		if r.Class != class {
			continue
		}
		if r.Conn == conn && conn != "" {
			return r.Rule, FromConnection
		}
		if r.Conn == "" {
			every = r.Rule
		}
	}
	if every != "" {
		return every, FromEverySystem
	}
	return "", ""
}

// ClassRuleOn is what the settings do with a field of class on connection conn ("" for every
// connection), before field exceptions and the floor, and where that comes from: FromConnection,
// FromEverySystem or FromLevel.
func (s Settings) ClassRuleOn(class Class, conn string) (rule, from string) {
	if s.Allowed != nil {
		if _, all := s.Allowed(conn); !all {
			return s.allowed("", conn, class, nil), FromLevel
		}
	}
	if r, from := s.classRule(class, conn); r != "" {
		return s.forCopy(r, class), from
	}
	return s.forCopy(ruleAt(s.Level, class), class), FromLevel
}

// PresetOn tells which preset the settings follow on connection conn ("" for every connection).
// When they follow none exactly, it is the nearest one, which differs in the fewest classes (the
// stricter of two as near), and changed lists the classes that differ from it.
func (s Settings) PresetOn(conn string) (key string, exact bool, changed []Class) {
	best := -1
	for _, p := range Presets {
		var diff []Class
		for _, c := range RuledClasses {
			if r, _ := s.ClassRuleOn(c, conn); r != p.Rules[c] {
				diff = append(diff, c)
			}
		}
		if best < 0 || len(diff) < best {
			best, key, changed = len(diff), p.Key, diff
		}
	}
	return key, best == 0, changed
}

// ClassText says what a class holds and why the AI may or may not see it, in plain words.
type ClassText struct {
	Title string
	Why   string
}

// ClassTexts describes each class for the owner.
var ClassTexts = map[Class]ClassText{
	Personal:       {i18n.T(i18n.English, "Names, emails, phone numbers and addresses"), i18n.T(i18n.English, "They tell who a person is.")},
	Identifier:     {i18n.T(i18n.English, "Logins, ids and account numbers"), i18n.T(i18n.English, "They point at one person or record.")},
	FreeText:       {i18n.T(i18n.English, "Text people wrote: notes, tickets, comments, posts"), i18n.T(i18n.English, "It can name anybody, and text from outsiders can carry instructions for the AI.")},
	Organisational: {i18n.T(i18n.English, "Plain fields: status, dates, counts, departments"), i18n.T(i18n.English, "They identify nobody.")},
	Credential:     {i18n.T(i18n.English, "Passwords and keys"), i18n.T(i18n.English, "Never sent, whatever you choose.")},
}
