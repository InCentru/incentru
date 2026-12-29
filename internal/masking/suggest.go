// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"regexp"
	"slices"
	"strings"
)

// NeededMost ranks the fields worth suggesting before the first call.
var NeededMost = []string{"status", "state", "stage", "priority", "department", "departmentnumber", "category", "type", "kind"}

func (s Settings) hasException(field, conn string) bool {
	return slices.ContainsFunc(s.Exceptions, func(e Exception) bool {
		return (e.Conn == "" || e.Conn == conn) && strings.EqualFold(e.Field, field)
	})
}

// Suggestions can appear in commands and links. Other names stay editable in Privacy.
var simpleField = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,127}$`)
var idField = regexp.MustCompile(`(?i)id$`)

// Suggestible limits offers to plain fields the person can choose to show.
func (s Settings) Suggestible(field, conn string) bool {
	// A department number is no number of one thing: directories keep the department's name in it.
	numbered := notCount.MatchString(field) && !slices.Contains(NeededMost, strings.ToLower(field))
	if !simpleField.MatchString(field) || SecretShaped(field) || numbered || idField.MatchString(field) || s.hasException(field, conn) {
		return false
	}
	if rule, _ := s.ClassRuleOn(Organisational, conn); rule != Standin || s.Floor == Layout {
		return false
	}
	s = s.forConn(conn)
	kind := s.Kind(field, conn) // a department or a team has the kind group
	if s.Class(field, conn).Class != Organisational || kind != "value" && kind != "group" || personKinds[kindOf(field)] {
		return false
	}
	rule, by, allowed := s.RuleChoices(field, conn)
	return rule == Standin && (by == ByLevel || by == ByClass) && slices.Contains(allowed, Real)
}
