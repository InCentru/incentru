// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"regexp"
	"slices"
	"strings"
)

func (s Settings) hasException(field, conn string) bool {
	return slices.ContainsFunc(s.Exceptions, func(e Exception) bool {
		return (e.Conn == "" || e.Conn == conn) && strings.EqualFold(e.Field, field)
	})
}

// Suggestions can appear in commands and links. Other names stay editable in Privacy.
var simpleField = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,127}$`)
var idField = regexp.MustCompile(`(?i)id$`)

// otherPeople matches names of fields that say who did or has something. Only fields whose class is
// not known are kept from being offered by it.
var otherPeople = regexp.MustCompile(`(?i:owner|assignee|assigned|author|creator|manager|requester|customer|contact|person|(^|_)by$)|[a-z]By$`)

// SaysWho says a field's name, written as the system writes it, tells who did or has something.
func SaysWho(field string) bool { return otherPeople.MatchString(field) }

// Suggestible limits offers to plain fields the person can choose to show.
func (s Settings) Suggestible(field, conn string) bool {
	if rule, _ := s.ClassRuleOn(Organisational, conn); rule != Standin {
		return false
	}
	s = s.forConn(conn)
	return s.Class(field, conn).Class == Organisational && s.canShow(field, conn)
}

// SuggestibleByValues says a field that nothing classes may be offered to the person together with
// its values, for them to judge. It is for the person alone: an AI tool is told of the fields that are
// Suggestible.
func (s Settings) SuggestibleByValues(field, conn string) bool {
	s = s.forConn(conn)
	return s.Class(field, conn).Source == "" && !SaysWho(field) && s.canShow(field, conn)
}

// canShow says the field's name and kind say nothing of a person, a secret or one single thing, and
// that the person can choose to show it.
func (s Settings) canShow(field, conn string) bool {
	// A department number is no number of one thing: directories keep the department's name in it.
	numbered := notCount.MatchString(field) && !strings.EqualFold(field, "departmentNumber")
	if !simpleField.MatchString(field) || SecretShaped(field) || numbered || idField.MatchString(field) || s.hasException(field, conn) || s.Floor == Layout {
		return false
	}
	kind := s.Kind(field, conn) // a department or a team has the kind group
	if kind != "value" && kind != "group" || personKinds[kindOf(field)] {
		return false
	}
	rule, by, allowed := s.RuleChoices(field, conn)
	return rule == Standin && (by == ByLevel || by == ByClass) && slices.Contains(allowed, Real)
}
