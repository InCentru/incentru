// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// OwnStop is one rule that stops a task before it changes anything: when it would change more than
// a number of things, or more than a share of the list a step goes through. Exactly one of MoreThan
// and MoreThanPercent is set.
type OwnStop struct {
	MoreThan        *int `json:"more_than,omitempty"`
	MoreThanPercent *int `json:"more_than_percent,omitempty"`
	// Of is the kind of change that counts (ChangeKinds); empty for all of them.
	Of string `json:"of,omitempty"`
}

// OwnResult says what the table of what a task did has: a row for each thing or finding.
type OwnResult struct {
	// Of names blocks or watch steps. Empty selects all blocks, or all watch steps if there are no blocks.
	Of      []string          `json:"of,omitempty"`
	Columns []OwnResultColumn `json:"columns"`
}

// OwnResultColumn is a column of the result.
type OwnResultColumn struct {
	Name  string   `json:"name"`
	Value OwnValue `json:"value"`
}

// MaxOwnStops is the most rules a task has.
const MaxOwnStops = 8

// CheckOwnStops says what is wrong with the rules. lists says the task goes through a list, which a
// share needs.
func CheckOwnStops(stops []OwnStop, lists bool) error {
	if len(stops) > MaxOwnStops {
		return fmt.Errorf("stop_if: at most %d rules", MaxOwnStops)
	}
	for i, s := range stops {
		var err error
		switch {
		case (s.MoreThan == nil) == (s.MoreThanPercent == nil):
			err = errors.New("give exactly one of more_than and more_than_percent")
		case s.MoreThan != nil && *s.MoreThan < 0:
			err = errors.New("more_than is 0 or more")
		case s.MoreThanPercent != nil && (*s.MoreThanPercent < 1 || *s.MoreThanPercent > 100):
			err = errors.New("more_than_percent is from 1 to 100")
		case s.MoreThanPercent != nil && !lists:
			err = errors.New("more_than_percent needs a step that goes through a list")
		case s.Of != "" && !slices.Contains(ChangeKinds, s.Of):
			err = fmt.Errorf("of is one of %s, or is left out for all of them", strings.Join(ChangeKinds, ", "))
		}
		if err != nil {
			return fmt.Errorf("stop_if %d: %w", i+1, err)
		}
	}
	return nil
}

// hasBlock says a step at the top of the task goes through a list.
func (t OwnTask) hasBlock() bool {
	return slices.ContainsFunc(t.Steps, func(s OwnStep) bool { return s.Each != nil })
}

// ResultBlocks are the blocks and watch steps whose rows are in the result.
func (t OwnTask) ResultBlocks() []OwnStep {
	var out []OwnStep
	blocks := t.hasBlock()
	for _, s := range t.Steps {
		include := s.Each != nil || !blocks && s.Watch != nil
		if t.Result != nil && len(t.Result.Of) > 0 {
			include = slices.Contains(t.Result.Of, s.Key)
		}
		if include {
			out = append(out, s)
		}
	}
	return out
}

func (o ownSight) result() error {
	r := o.t.Result
	if r == nil {
		return nil
	}
	for i, k := range r.Of {
		if !slices.ContainsFunc(o.t.Steps, func(s OwnStep) bool { return s.Key == k && (s.Each != nil || s.Watch != nil) }) {
			return fmt.Errorf("of: %q is not a step that goes through a list or checks watches", k)
		}
		if slices.Contains(r.Of[:i], k) {
			return fmt.Errorf("of: %q is there twice", k)
		}
	}
	blocks := o.t.ResultBlocks()
	switch {
	case len(blocks) == 0:
		return errors.New("the task has no step that goes through a list")
	case len(r.Columns) == 0:
		return errors.New("name its columns")
	case len(r.Columns) > MaxOwnColumns:
		return fmt.Errorf("at most %d columns", MaxOwnColumns)
	}
	in := o
	in.item, in.depth, in.inside, in.before = true, 1, nil, map[string]OwnStep{}
	for _, b := range blocks {
		for _, s := range b.Block() {
			in.before[s.Key] = s
		}
	}
	names := map[string]bool{}
	for i, c := range r.Columns {
		where := fmt.Sprintf("column %d", i+1)
		if err := ownText(where+": the name", c.Name, MaxOwnLabel, true, false); err != nil {
			return err
		}
		if n := strings.ToLower(strings.TrimSpace(c.Name)); names[n] {
			return fmt.Errorf("the column %q is there twice", c.Name)
		} else {
			names[n] = true
		}
		if err := o.wrong("", fmt.Sprintf("result.%d", i), in.value(c.Value)); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
	}
	return nil
}
