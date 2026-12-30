// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// OwnWhen is a start a task suggests, such as "on the 1st of the month": a routine that runs the
// task, which a person turns on. Version 2.
type OwnWhen struct {
	// Key names the start, and with it the ready-made routine of a ready-made task.
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// On is what starts it, and If the condition that has to hold, as in Routine.
	On When   `json:"on"`
	If string `json:"if,omitempty"`
	// Asks are what a person fills in when they turn it on.
	Asks []RoutineInput `json:"asks,omitempty"`
	// Input maps the task's inputs to CEL expressions, and Systems limits the task, as in DoTask.
	Input   map[string]string `json:"input,omitempty"`
	Systems []string          `json:"systems,omitempty"`
	// Then is what the routine does after the task: tell, list or result.
	Then []Do `json:"then,omitempty"`
}

// Limits on what a task suggests.
const (
	MaxOwnWhens    = 4
	MaxOwnWhenAsks = 6
	MaxOwnHelp     = 200
)

// Routine is the routine that runs the task with the id.
func (w OwnWhen) Routine(id string) Routine {
	do := append([]Do{{Task: &DoTask{ID: id, Input: w.Input, Systems: slices.Clone(w.Systems)}}}, w.Then...)
	return Routine{Name: w.Name, When: w.On, If: w.If, Do: do}
}

// Topics are what the watches that start it are about.
func (w OwnWhen) Topics() []string {
	switch {
	case w.On.Change != nil && w.On.Change.Watch != "":
		return []string{w.On.Change.Watch}
	case w.On.Found != nil:
		return slices.Clone(w.On.Found.Watches)
	}
	return nil
}

// checkOwnWhens checks the starts a task suggests, but for their expressions, which are those of a
// routine and are checked as one.
func checkOwnWhens(t OwnTask) error {
	if len(t.When) > MaxOwnWhens {
		return fmt.Errorf("when: a task suggests at most %d starts", MaxOwnWhens)
	}
	seen := map[string]bool{}
	for i, w := range t.When {
		if err := checkOwnWhen(t, w); err != nil {
			return fmt.Errorf("when %d: %w", i+1, err)
		}
		if seen[w.Key] {
			return fmt.Errorf("when %d: the key %q is there twice", i+1, w.Key)
		}
		seen[w.Key] = true
	}
	return nil
}

func checkOwnWhen(t OwnTask, w OwnWhen) error {
	if !ownKey.MatchString(w.Key) {
		return errors.New("a key is lower-case letters, digits and _, starting with a letter")
	}
	if err := ownText("the name", w.Name, MaxOwnName, true, false); err != nil {
		return err
	}
	if err := ownText("the description", w.Description, MaxOwnDescription, false, false); err != nil {
		return err
	}
	n := 0
	for _, set := range []bool{w.On.Schedule != nil, w.On.Change != nil, w.On.Found != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return errors.New("on: give exactly one of schedule, change and found")
	}
	if w.On.Schedule != nil {
		if err := w.On.Schedule.Check(); err != nil {
			return fmt.Errorf("on: %w", err)
		}
	}
	if len(w.Asks) > MaxOwnWhenAsks {
		return fmt.Errorf("it asks for at most %d things", MaxOwnWhenAsks)
	}
	asks := map[string]bool{}
	for _, in := range w.Asks {
		switch {
		case !ownKey.MatchString(in.Key):
			return errors.New("asks: a key is lower-case letters, digits and _, starting with a letter")
		case asks[in.Key]:
			return fmt.Errorf("asks: %q is there twice", in.Key)
		case !slices.Contains([]string{"number", "text", "emails", "connection"}, in.Type):
			return fmt.Errorf("asks: %q: the type is number, text, emails or connection", in.Key)
		}
		if err := ownText("asks: the label", in.Label, MaxOwnLabel, true, false); err != nil {
			return err
		}
		if err := ownText("asks: the help", in.Help, MaxOwnHelp, false, false); err != nil {
			return err
		}
		if err := ownPlainValue("asks: the default", in.Default); err != nil {
			return err
		}
		asks[in.Key] = true
	}
	for _, k := range ownKeys(w.Input) {
		i := slices.IndexFunc(t.Inputs, func(in OwnInput) bool { return in.Key == k })
		switch {
		case i < 0:
			return fmt.Errorf("input: the task does not ask for %q", k)
		case t.Inputs[i].Type == "password":
			return errors.New("input: a routine cannot fill in a password")
		}
		if err := visible("input: the expression", w.Input[k]); err != nil {
			return err
		}
	}
	if err := visible("if: the expression", w.If); err != nil {
		return err
	}
	for _, s := range w.Systems {
		if err := ownText("systems: a name", s, 128, true, false); err != nil {
			return err
		}
	}
	// What it asks for has to go somewhere.
	refs := append(slices.Clone(w.Systems), w.If)
	for _, e := range w.Input {
		refs = append(refs, e)
	}
	for _, d := range w.Then {
		switch {
		case d.Tell != nil:
			refs = append(refs, d.Tell.To...)
		case d.Result != nil:
			refs = append(refs, d.Result.To...)
		}
		n := 0
		for _, set := range []bool{d.Tell != nil, d.List != nil, d.Result != nil} {
			if set {
				n++
			}
		}
		if n != 1 || d.Check != nil || d.Task != nil || d.Review != nil || d.CheckUp != nil || d.Reports != nil {
			return errors.New("then: give exactly one of tell, list and result")
		}
	}
	for _, in := range w.Asks {
		if !slices.ContainsFunc(refs, func(e string) bool { return ReadsInput(e, in.Key) }) {
			return fmt.Errorf("asks: nothing uses the answer to %q", strings.TrimSpace(in.Label))
		}
	}
	return nil
}
