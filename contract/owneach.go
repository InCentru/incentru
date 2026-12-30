// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// OwnEach makes a step run once for each thing in a list an earlier step found or in a table of the
// task, or for those of them that meet every condition of Where.
type OwnEach struct {
	Step string `json:"step,omitempty"`
	// Table is the key of the table, in place of Step. Version 2.
	Table string `json:"table,omitempty"`
	// List is where the list stands in what the step gave, as names with dots between them; empty
	// when the step gave the list itself.
	List string `json:"list,omitempty"`
	// Only is OnlyChanged to take the rows of the table that are new or not as they were the last
	// time the task was done with them. Version 2.
	Only  string     `json:"only,omitempty"`
	Where []OwnWhere `json:"where,omitempty"`
	// Steps run in order for each thing, in place of an action of the step's own. Version 2.
	Steps []OwnStep `json:"steps,omitempty"`
}

// OnlyChanged is what OwnEach.Only can be.
const OnlyChanged = "changed"

// OwnWhere is one condition on a field of a thing in the list. It is a word of a closed list with
// a value to compare with: nothing in it is worked out.
type OwnWhere struct {
	Field string `json:"field"`
	Is    string `json:"is"`
	// Value is what the field is compared with. A list means any of them, and for WhereIsNot and
	// WhereContainsNot none of them. WhereEmpty and WhereNotEmpty have none.
	Value any `json:"value,omitempty"`
}

// What OwnWhere.Is can be. Texts are compared without regard to capitals.
const (
	WhereIs          = "is"
	WhereIsNot       = "is_not"
	WhereContains    = "contains"
	WhereContainsNot = "contains_not"
	WhereStartsWith  = "starts_with"
	WhereEndsWith    = "ends_with"
	WhereEmpty       = "empty"
	WhereNotEmpty    = "not_empty"
	WhereMoreThan    = "more_than"
	WhereLessThan    = "less_than"
	// WhereNewer and WhereOlder count days back from the moment the task runs.
	WhereNewer = "newer_than_days"
	WhereOlder = "older_than_days"
	// WhereLooks is what a login, or an email address before the "@", looks like, and
	// WhereMailDomain whose mail domain an address is at.
	WhereLooks      = "looks"
	WhereMailDomain = "mail_domain"
)

// OwnConditions are the words OwnWhere.Is can be.
var OwnConditions = []string{WhereIs, WhereIsNot, WhereContains, WhereContainsNot, WhereStartsWith, WhereEndsWith,
	WhereEmpty, WhereNotEmpty, WhereMoreThan, WhereLessThan, WhereNewer, WhereOlder, WhereLooks, WhereMailDomain}

// OwnLooks are the values of WhereLooks, and OwnMailDomains those of WhereMailDomain.
var (
	OwnLooks       = []string{"number", "random", "word and number", "word", "promotional word"}
	OwnMailDomains = []string{"public", "disposable", "own"}
)

// Limits on a step that goes through a list.
const (
	MaxOwnWhere       = 8
	MaxOwnWhereValues = 20
	MaxOwnDays        = 3660
)

// Values are the values the condition compares with.
func (w OwnWhere) Values() []any {
	if list, ok := w.Value.([]any); ok {
		return list
	}
	if w.Value == nil {
		return nil
	}
	return []any{w.Value}
}

func checkOwnEach(s OwnStep, before map[string]OwnStep) error {
	uses := false
	for _, v := range s.Input {
		uses = uses || v.Item != ""
	}
	if s.Each == nil {
		if uses {
			return errors.New("item is only for a step with each")
		}
		return nil
	}
	src, ok := before[s.Each.Step]
	switch {
	case s.Action == "":
		return errors.New("only a step that runs a single action goes through a list")
	case !ok:
		return fmt.Errorf("each: %w", NotEarlierError(s.Each.Step))
	case src.Action == "":
		return errors.New("each: only a step that runs a single action gives a list to later steps")
	case src.Each != nil:
		return fmt.Errorf("each: the step %q goes through a list itself, so it gives none to a later step", s.Each.Step)
	case !uses:
		return errors.New("each: at least one detail of the step has to take an item")
	case len(s.Each.Where) > MaxOwnWhere:
		return fmt.Errorf("each: at most %d conditions", MaxOwnWhere)
	}
	if s.Each.List != "" {
		if err := CheckOwnPath(s.Each.List); err != nil {
			return fmt.Errorf("each: the list: %w", err)
		}
	}
	for i, w := range s.Each.Where {
		if err := checkOwnWhere(w); err != nil {
			return fmt.Errorf("condition %d: %w", i+1, err)
		}
	}
	return nil
}

// Check says what is wrong with the condition, or nil.
func (w OwnWhere) Check() error { return checkOwnWhere(w) }

func checkOwnWhere(w OwnWhere) error {
	if err := CheckOwnPath(w.Field); err != nil {
		return fmt.Errorf("the field: %w", err)
	}
	if !slices.Contains(OwnConditions, w.Is) {
		return fmt.Errorf("%q is not a condition: use one of %s", w.Is, strings.Join(OwnConditions, ", "))
	}
	if err := ownPlainValue("the value", w.Value); err != nil {
		return err
	}
	list, several := w.Value.([]any)
	values := w.Values()
	switch {
	case w.Is == WhereEmpty || w.Is == WhereNotEmpty:
		if w.Value != nil {
			return fmt.Errorf("%s has no value", w.Is)
		}
		return nil
	case len(values) == 0:
		return fmt.Errorf("%s needs a value", w.Is)
	case len(list) > MaxOwnWhereValues:
		return fmt.Errorf("at most %d values", MaxOwnWhereValues)
	}
	for _, v := range values {
		if err := checkWhereValue(w.Is, v, several); err != nil {
			return err
		}
	}
	return nil
}

func checkWhereValue(is string, v any, several bool) error {
	n, number := v.(float64)
	switch is {
	case WhereMoreThan, WhereLessThan, WhereNewer, WhereOlder:
		switch {
		case !number || several:
			return fmt.Errorf("%s takes one number", is)
		case is != WhereMoreThan && is != WhereLessThan && !ownDays(n):
			return fmt.Errorf("%s takes whole days from 0 to %d", is, MaxOwnDays)
		}
		return nil
	case WhereLooks, WhereMailDomain:
		words := OwnLooks
		if is == WhereMailDomain {
			words = OwnMailDomains
		}
		if s, _ := v.(string); !slices.Contains(words, s) {
			return fmt.Errorf("%s takes one of %s, or a list of them", is, strings.Join(words, ", "))
		}
		return nil
	}
	switch x := v.(type) {
	case float64, bool:
		return nil
	case string:
		if strings.TrimSpace(x) == "" {
			return fmt.Errorf("%s has an empty value: use %s or %s", is, WhereEmpty, WhereNotEmpty)
		}
		return nil
	case map[string]any:
		return errors.New("the value is fixed: a text, a number, true or false, or a list of them. " +
			"To pick by an answer, give the answer to the search of the step that finds the list")
	}
	return errors.New("the value is a text, a number, true or false, or a list of them")
}

func ownDays(n float64) bool { return n == float64(int(n)) && n >= 0 && n <= MaxOwnDays }
