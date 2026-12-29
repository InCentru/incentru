// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"maps"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
)

// localSettings are the masking settings the local data gives, without the floor.
func localSettings(m *local.Masking) masking.Settings {
	if m == nil {
		return masking.Default("")
	}
	return masking.From(m.Proto(), "")
}

// recommendedPrivacy is what the connector's module recommends for connection connID: the
// preset's rule for each class, changed by the module's defaults, and an exception for each field
// of a privacy control that has a default. ok is false when the module recommends nothing.
func recommendedPrivacy(mod *connector.Module, connID string) (rules []local.ClassRule, exc []local.Exception, ok bool) {
	if mod == nil {
		return nil, nil, false
	}
	p := mod.Privacy
	controls := slices.ContainsFunc(p.Controls, func(c contract.PrivacyControl) bool { return c.Default != "" })
	if p.Preset == "" && len(p.Defaults) == 0 && !controls {
		return nil, nil, false
	}
	preset, found := masking.PresetByKey(p.Preset)
	if !found {
		preset, _ = masking.PresetByKey(masking.RecommendedPreset)
	}
	for _, c := range masking.RuledClasses {
		rule := preset.Rules[c]
		if d, ok := p.Defaults[string(c)]; ok {
			rule = d.Rule
		}
		rules = append(rules, local.ClassRule{Class: string(c), ConnectionID: connID, Rule: rule})
	}
	for _, c := range p.Controls {
		if c.Default == "" {
			continue
		}
		for _, f := range c.Fields {
			exc = append(exc, local.Exception{Field: f, ConnectionID: connID, Rule: c.Default})
		}
	}
	return rules, exc, true
}

// setRecommended replaces connection c's class rules, and the exceptions of the module's privacy
// controls on it, with what the module recommends. A class rule is written only where it differs
// from the settings for every system, so the connection keeps following those elsewhere. It
// reports false, changing nothing, when the module recommends nothing.
func setRecommended(data *local.Data, c local.Connection, mod *connector.Module) bool {
	rules, exc, ok := recommendedPrivacy(mod, c.ID)
	if !ok {
		return false
	}
	if data.Settings.Masking == nil {
		data.Settings.Masking = &local.Masking{Level: masking.Masked}
	}
	m := data.Settings.Masking
	m.ClassRules = slices.DeleteFunc(m.ClassRules, func(r local.ClassRule) bool { return r.ConnectionID == c.ID })
	every := localSettings(m)
	for _, r := range rules {
		if rule, _ := every.ClassRuleOn(masking.Class(r.Class), ""); rule != r.Rule {
			m.ClassRules = append(m.ClassRules, r)
		}
	}
	var controlled []string
	for _, ctl := range mod.Privacy.Controls {
		if ctl.Default != "" {
			controlled = append(controlled, ctl.Fields...)
		}
	}
	m.Exceptions = slices.DeleteFunc(m.Exceptions, func(e local.Exception) bool {
		return e.ConnectionID == c.ID && slices.Contains(controlled, e.Field)
	})
	m.Exceptions = append(m.Exceptions, exc...)
	return true
}

// presetTitle is a preset's title, or the key when there is no such preset.
func presetTitle(key string) string {
	if p, ok := masking.PresetByKey(key); ok {
		return p.Title
	}
	return key
}

// privacySummary says in a few words what the AI sees of connection id ("" for every system):
// the preset its settings follow, or the nearest one and what differs from it.
func privacySummary(s masking.Settings, id string) string {
	key, _, changed := s.PresetOn(id)
	var what []string
	for _, c := range changed {
		r, _ := s.ClassRuleOn(c, id)
		what = append(what, strings.ToLower(masking.ClassTexts[c].Title)+" "+ruleWords(r))
	}
	seen := map[string]bool{}
	for _, e := range s.Exceptions {
		if (e.Conn == "" || e.Conn == id) && !seen[e.Field] {
			seen[e.Field] = true
			what = append(what, e.Field+" "+ruleWords(s.Rule(e.Field, id)))
		}
	}
	if len(what) == 0 {
		return presetTitle(key)
	}
	return presetTitle(key) + ", except: " + strings.Join(what, "; ")
}

// ruleWords says what a rule does to a value, in a few plain words.
func ruleWords(rule string) string {
	switch rule {
	case masking.Never:
		return "left out"
	case masking.Standin:
		return "hidden"
	case masking.Hints:
		return "hidden, with facts that name nobody"
	case masking.Summary:
		return "summarised on this computer"
	case masking.Record:
		return "shown with names replaced"
	case masking.Real:
		return "shown"
	}
	return rule
}

// aiSees says in short what an AI tool gets to see on conns: nothing, only the fields the owner
// made an exception for, or more than that.
func aiSees(s masking.Settings, conns []string) client.AISees {
	fields := map[string]bool{}
	for _, conn := range append([]string{""}, conns...) {
		if preset, exact, _ := s.PresetOn(conn); !exact || preset != masking.HideEverything {
			return client.AISees{}
		}
		for _, e := range s.Exceptions {
			if e.Conn != "" && e.Conn != conn {
				continue
			}
			if r := s.Rule(e.Field, conn); r != masking.Never && r != masking.Standin {
				fields[e.Field] = true
			}
		}
	}
	return client.AISees{None: len(fields) == 0, Fields: slices.Sorted(maps.Keys(fields))}
}
