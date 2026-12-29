// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"slices"
	"strings"
)

// KindsLanguage is the declarative language version a module needs for Action.Removes and
// Action.TurnsOff.
const KindsLanguage = 25

// The kinds of change an action can make.
const (
	KindMade      = "made"
	KindChanged   = "changed"
	KindTurnedOff = "turned_off"
	KindRemoved   = "removed"
)

// ChangeKinds are the kinds of change, the gravest last.
var ChangeKinds = []string{KindMade, KindChanged, KindTurnedOff, KindRemoved}

// The words of an action's key that say it takes something away.
var (
	removeWords  = []string{"delete", "remove", "revoke", "cancel", "purge", "wipe"}
	turnOffWords = []string{"disable", "deactivate", "suspend", "block", "lock", "archive"}
)

// The first words of a database statement, by the kind of change they make. One that is not here,
// such as WITH or CALL, can do anything.
var statementKinds = map[string]string{
	"INSERT": KindMade, "UPDATE": KindChanged, "REPLACE": KindChanged, "ALTER": KindChanged, "CREATE": KindChanged, "GRANT": KindChanged,
	"DELETE": KindRemoved, "TRUNCATE": KindRemoved, "DROP": KindRemoved, "REVOKE": KindRemoved,
}

// Kind is the kind of change the action with the key makes with the input. sure is false when a raw
// request or a statement is not in the input, or does not tell: such an action can make any change.
// It is "" for an action that only reads.
func (a *Action) Kind(key string, input map[string]any) (kind string, sure bool) {
	switch {
	case a.ReadOnly:
		return "", true
	case a.Removes:
		return KindRemoved, true
	case a.TurnsOff:
		return KindTurnedOff, true
	case a.MakesNew(key):
		return KindMade, true
	case a.takesMethod():
		m, _ := input["method"].(string)
		switch strings.ToUpper(strings.TrimSpace(m)) {
		case "":
			return KindChanged, false
		case "DELETE":
			return KindRemoved, true
		}
		return KindChanged, true
	case a.takes("statement"):
		s, _ := input["statement"].(string)
		word := strings.TrimRight(strings.TrimSpace(s), "; \t\r\n")
		if strings.Contains(word, ";") {
			return KindChanged, false // the first of several does not speak for the others
		}
		if i := strings.IndexFunc(word, func(r rune) bool { return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') }); i >= 0 {
			word = word[:i]
		}
		if k := statementKinds[strings.ToUpper(word)]; k != "" {
			return k, true
		}
		return KindChanged, false
	}
	words := strings.Split(strings.ToLower(key), "_")
	has := func(list []string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return slices.Contains(list, w) })
	}
	switch {
	case has(removeWords):
		return KindRemoved, true
	case has(turnOffWords), strings.Contains("_"+strings.ToLower(key)+"_", "_turn_off_"):
		return KindTurnedOff, true
	}
	return KindChanged, true
}

func (a *Action) takes(input string) bool {
	props, _ := a.InputSchema["properties"].(map[string]any)
	return props[input] != nil
}

// takesMethod says the action has an input for the method of a web request.
func (a *Action) takesMethod() bool {
	props, _ := a.InputSchema["properties"].(map[string]any)
	p, _ := props["method"].(map[string]any)
	if p == nil {
		return false
	}
	list, ok := p["enum"].([]any)
	return !ok || slices.Contains(list, any("DELETE")) || slices.Contains(list, any("POST"))
}

func (a *Action) checkKinds() error {
	switch {
	case (a.Removes || a.TurnsOff) && a.ReadOnly:
		return errors.New("removes and turns_off are for actions that change something, not read_only ones")
	case a.Removes && a.TurnsOff:
		return errors.New("give removes or turns_off, not both")
	case (a.Removes || a.TurnsOff) && a.Makes:
		return errors.New("an action that makes something new neither removes nor turns off")
	}
	return nil
}
