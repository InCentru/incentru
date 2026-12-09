// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"slices"
	"testing"
)

// classed returns settings whose fields name, uid, note and status are personal, identifier,
// free text and organisational.
func classed(level string, rules ...ClassRule) Settings {
	s := Default("")
	s.Level = level
	s.ClassRules = rules
	s.Classes = ClassesFrom([]ClassChoice{
		{Field: "name", Class: Personal}, {Field: "uid", Class: Identifier},
		{Field: "note", Class: FreeText}, {Field: "status", Class: Organisational},
	})
	return s
}

var classField = map[Class]string{Personal: "name", Identifier: "uid", FreeText: "note", Organisational: "status"}

func TestPresetsOnAConnection(t *testing.T) {
	for _, p := range Presets {
		s := classed(Masked, p.OnConnection("c1")...)
		for _, c := range RuledClasses {
			if got := s.Rule(classField[c], "c1"); got != p.Rules[c] {
				t.Errorf("%s: %s on c1 = %s, want %s", p.Key, c, got, p.Rules[c])
			}
			if got := s.Rule(classField[c], "c2"); got != ruleAt(Masked, c) {
				t.Errorf("%s: %s on c2 = %s, want the level's", p.Key, c, got)
			}
		}
		if got := s.Rule("password", "c1"); got != Never {
			t.Errorf("%s: password = %s", p.Key, got)
		}
		if key, exact, _ := s.PresetOn("c1"); key != p.Key || !exact {
			t.Errorf("PresetOn(c1) = %s %v, want %s", key, exact, p.Key)
		}
	}
}

func TestPresetsForEverySystem(t *testing.T) {
	for _, p := range Presets {
		level, rules := p.EverySystem()
		s := classed(level, rules...)
		for _, c := range RuledClasses {
			if got := s.Rule(classField[c], "any"); got != p.Rules[c] {
				t.Errorf("%s: %s = %s, want %s", p.Key, c, got, p.Rules[c])
			}
		}
		if key, exact, _ := s.PresetOn(""); key != p.Key || !exact {
			t.Errorf("PresetOn() = %s %v, want %s", key, exact, p.Key)
		}
	}
}

func TestClassRulePrecedence(t *testing.T) {
	s := classed(Masked,
		ClassRule{Class: Personal, Rule: Never},
		ClassRule{Class: Personal, Conn: "c1", Rule: Real},
	)
	s.Exceptions = []Exception{{Field: "name", Conn: "c2", Rule: Real}}
	if got := s.Rule("name", "c1"); got != Real {
		t.Errorf("the connection's class rule: %s", got)
	}
	if got := s.Rule("name", "c3"); got != Never {
		t.Errorf("the class rule for every system: %s", got)
	}
	if got := s.Rule("name", "c2"); got != Real {
		t.Errorf("a field exception: %s", got)
	}
	if _, by, _ := s.RuleChoices("name", "c1"); by != ByClass {
		t.Errorf("by = %s", by)
	}
}

func TestFloorHoldsOverClassRules(t *testing.T) {
	p, _ := PresetByKey(HidePersonal)
	s := classed(Masked, p.OnConnection("c1")...)
	s.Floor = Masked
	if got := s.Rule("uid", "c1"); got != Standin {
		t.Errorf("uid under floor masked = %s", got)
	}
	if got := s.Loosened(); !slices.Contains(got, "class identifier=real") {
		t.Errorf("Loosened = %v", got)
	}
}

func TestNearestPreset(t *testing.T) {
	s := classed(Masked, ClassRule{Class: FreeText, Conn: "c1", Rule: Real})
	key, exact, changed := s.PresetOn("c1")
	if key != HidePeople || exact || !slices.Equal(changed, []Class{FreeText}) {
		t.Errorf("PresetOn = %s %v %v", key, exact, changed)
	}
}

func TestClassRuleChecks(t *testing.T) {
	if !ValidClassRule(FreeText, Summary) || ValidClassRule(Personal, Summary) || ValidClassRule(Credential, Real) {
		t.Error("ValidClassRule")
	}
}
