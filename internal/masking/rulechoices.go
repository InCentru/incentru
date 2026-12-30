// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import "strings"

// Rules lists the rules, strictest first.
var Rules = []string{Never, Standin, Hints, Summary, Record, Real}

// What decides the rule in force on a field (RuleChoices).
const (
	// ByCredential: the field holds a credential, which is never sent.
	ByCredential = "credential"
	// ByFloor: the operator's floor makes the field stricter than the settings would.
	ByFloor = "floor"
	// ByConnection: an exception for this connection alone.
	ByConnection = "connection"
	// ByEverySystem: an exception for every connection.
	ByEverySystem = "every-system"
	// ByClass: a class rule, for the field's class.
	ByClass = "class"
	// ByLevel: the level, for the field's class.
	ByLevel = "level"
	// ByStructure: the field says what kind of thing an entry is, which is shown at every level.
	ByStructure = "structure"
)

// RuleChoices tells what happens to field on conn (Rule), what decides it (one of the By
// constants), and the rules an exception for conn alone can give the field. A choice for one
// connection never loosens an exception for every connection, the floor or a credential: the
// rules those forbid are left out.
func (s Settings) RuleChoices(field, conn string) (inForce, by string, allowed []string) {
	name := strings.ToLower(strings.TrimSpace(field))
	inForce = s.Rule(name, conn)
	class := s.Class(name, conn).Class
	switch {
	case class == Credential:
		by = ByCredential
	case inForce != s.rule(name, conn, class):
		by = ByFloor
		if inForce == Real && s.structure(name, conn, class) {
			by = ByStructure
		}
	default:
		by = ByLevel
		if r, _ := s.classRule(class, conn); r == inForce {
			by = ByClass
		}
		for _, e := range s.Exceptions {
			if e.Field != name || e.Rule != inForce {
				continue
			}
			if e.Conn == "" {
				by = ByEverySystem
				break
			}
			if e.Conn == conn {
				by = ByConnection
			}
		}
	}
	for _, rule := range Rules {
		if rule == Hints && (class == FreeText || class == Organisational) {
			continue // hints is for personal details and identifiers
		}
		with := s
		with.Exceptions = []Exception{{Field: name, Conn: conn, Rule: rule}}
		for _, e := range s.Exceptions {
			if e.Field != name || e.Conn != conn {
				with.Exceptions = append(with.Exceptions, e)
			}
		}
		if with.Rule(name, conn) == rule {
			allowed = append(allowed, rule)
		}
	}
	return inForce, by, allowed
}
